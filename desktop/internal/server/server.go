// Package server is the Go brain's network and control plane. It owns the
// WebSocket protocol, tasks, mode checks, deciders and MCP-facing operations.
// Line parsing and hard gate rules live in the Rust sidecar (brainrpc).
package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/decider"
)

// PlanFrame is the screenshot a planner sees for one turn.
type PlanFrame struct {
	JPEG          []byte
	Width, Height int
	Seq           uint32
	Captured      float64 // client clock, from frame.meta
	// ChangedRect is frame.meta.changed_rect: the gate's changed rect in frame
	// pixels, empty for a heartbeat, nil when the client does not report one.
	ChangedRect []int
	Windows     int // window count the client reported for this frame
}

// PlanRequest is the context for one planner turn. The Go loop owns turns,
// confirmations and the gate; Python only turns this into planner text.
type PlanRequest struct {
	Provider, Task, Mode, Language string
	Turn, MaxTurns                 int
	Frame                          PlanFrame
	Confirmed, Feedback, Notes     []string
	AppName                        string // target/frontmost app for the user's app notes; empty = none
	ZoomImages                     [][]byte
	ZoomLabels                     []string
	TasksSummary                   string
	Memory                         string
	Elements                       []string
	ElementsTruncated              bool
}

// PlannerFunc lets Python's original provider adapters produce planner text.
// It returns text and the coordinate space the parser should use.
type PlannerFunc func(ctx context.Context, req PlanRequest) (text, space string, err error)

// Config describes one brain process. Provider and decider are specs, not UI
// display names (e.g. "fake:demo", "local").
type DrawOverlay interface {
	ApplyDraw(verb string, args map[string]json.RawMessage)
	DrawEvent(kind string)
	// FlyTo moves only the visual Drop along its arc; the real pointer stays put.
	FlyTo(x, y int)
}

type Config struct {
	Addr               string
	OwnerToken         string
	Provider           string
	Decider            string
	Brain              *brainrpc.Client
	DeciderEngine      decider.Decider
	Planner            PlannerFunc
	Overlay            DrawOverlay
	Language           string
	MaxTurns           int
	VerifyDone         bool
	DoneThreshold      float64
	EarlyDoneThreshold float64
	AppResponseTimeout time.Duration
	ChangeThreshold    float64
	ConfirmSeconds     float64
	CommandTimeout     time.Duration
	TaskTimeout        time.Duration
	PlatformDefault    string
}

func (c *Config) defaults() {
	if c.Addr == "" {
		c.Addr = "127.0.0.1:8765"
	}
	if c.Provider == "" {
		c.Provider = "fake:demo"
	}
	if c.Decider == "" {
		c.Decider = "local"
	}
	if c.ConfirmSeconds <= 0 {
		c.ConfirmSeconds = 60
	}
	if c.CommandTimeout <= 0 {
		c.CommandTimeout = 15 * time.Second
	}
	if c.MaxTurns <= 0 {
		c.MaxTurns = 6
	}
	if c.DoneThreshold <= 0 {
		c.DoneThreshold = 0.5
	}
	if c.EarlyDoneThreshold <= 0 {
		c.EarlyDoneThreshold = 0.8
	}
	if c.AppResponseTimeout <= 0 {
		c.AppResponseTimeout = 1500 * time.Millisecond
	}
	if c.ChangeThreshold <= 0 {
		c.ChangeThreshold = 1.5
	}
	if c.TaskTimeout <= 0 {
		c.TaskTimeout = 120 * time.Second
	}
	if c.DeciderEngine == nil {
		c.DeciderEngine = decider.Local{}
	}
	if c.PlatformDefault == "" {
		c.PlatformDefault = "windows"
	}
}

// TaskRecord is the task shape used by MCP. task.updated uses the protocol
// Task payload without outcome and without an empty notes field.
type TaskRecord struct {
	TaskID  int64    `json:"task_id"`
	Title   string   `json:"title"`
	State   string   `json:"state"`
	Notes   []string `json:"notes"`
	Origin  string   `json:"origin"`
	Outcome *string  `json:"outcome"`
}

func (t TaskRecord) clone() TaskRecord {
	c := t
	c.Notes = append([]string(nil), t.Notes...)
	if t.Outcome != nil {
		o := *t.Outcome
		c.Outcome = &o
	}
	return c
}

type Frame struct {
	JPEG          []byte
	Seq           uint32
	Width, Height int
}

type ObserveResult struct {
	JPEG  []byte
	Seq   uint32
	Label string
	Mode  string
	Tasks []TaskRecord
}

type Server struct {
	cfg     Config
	started time.Time

	mu         sync.Mutex
	ln         net.Listener
	http       *http.Server
	sessions   map[*Session]struct{}
	sessionSeq int64
	tasks      map[int64]*TaskRecord
	taskOrder  []int64
	nextTask   int64
	nonces     map[string]bool
	frame      *Frame
	label      string
	closed     bool
}

func New(cfg Config) *Server {
	cfg.defaults()
	s := &Server{cfg: cfg, started: time.Now(), sessions: map[*Session]struct{}{}, tasks: map[int64]*TaskRecord{}, nonces: map[string]bool{}, label: "Listening"}
	// Python starts each process in a random 35-bit block so a task id from an
	// earlier brain launch can never name a new task. Ids stay below 2**53.
	var b [8]byte
	_, _ = rand.Read(b[:])
	n := new(big.Int).SetBytes(b[:5])
	n.Mod(n, new(big.Int).Lsh(big.NewInt(1), 35))
	base := n.Int64() * 100000
	if base < 0 {
		base = 0
	}
	s.nextTask = base + 1
	return s
}

func (s *Server) now() float64 { return time.Since(s.started).Seconds() }

// Start listens synchronously and serves in the background. It refuses a
// non-loopback host: the v1 brain must not expose its unauthenticated default
// to the network.
func (s *Server) Start() error {
	s.mu.Lock()
	if s.ln != nil {
		s.mu.Unlock()
		return errors.New("server already started")
	}
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	host, _, _ := net.SplitHostPort(ln.Addr().String())
	if !isLoopbackHost(host) {
		ln.Close()
		s.mu.Unlock()
		return fmt.Errorf("refusing non-loopback brain address %q: loopback only", host)
	}
	s.ln = ln
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/session", s.handleWS)
	s.http = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	httpSrv := s.http
	s.mu.Unlock()
	go func() { _ = httpSrv.Serve(ln) }()
	return nil
}

func isLoopbackHost(h string) bool {
	h = strings.Trim(strings.ToLower(h), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return s.cfg.Addr
	}
	return s.ln.Addr().String()
}

func (s *Server) URL() string { return "ws://" + s.Addr() + "/v1/session" }

// Close stops the listener and all sessions, cancelling any running task.
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	sessions := make([]*Session, 0, len(s.sessions))
	for ss := range s.sessions {
		sessions = append(sessions, ss)
	}
	httpSrv := s.http
	s.mu.Unlock()
	for _, ss := range sessions {
		ss.close()
	}
	if httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}
	return nil
}

var upgrader = websocket.Upgrader{
	ReadBufferSize: 64 << 10, WriteBufferSize: 64 << 10,
	// The listener is loopback-only and the request path is fixed. Origin is
	// not a security boundary for a local desktop helper (matching v1).
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/session" {
		http.Error(w, "expected /v1/session", http.StatusNotFound)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(8 << 20)
	s.accept(conn)
}

// ---- task store ----

func (s *Server) newTask(title, origin string) TaskRecord {
	s.mu.Lock()
	id := s.nextTask
	s.nextTask++
	t := &TaskRecord{TaskID: id, Title: title, State: "active", Notes: []string{}, Origin: origin}
	s.tasks[id] = t
	s.taskOrder = append(s.taskOrder, id)
	v := t.clone()
	s.mu.Unlock()
	return v
}

// addPlannerTask is the `task add` command: a task written by the
// planner is queued while the current task is active (and never starts on
// its own).
func (s *Server) addPlannerTask(title string) TaskRecord {
	s.mu.Lock()
	id := s.nextTask
	s.nextTask++
	t := &TaskRecord{TaskID: id, Title: title, State: "queued", Notes: []string{}, Origin: "planner"}
	s.tasks[id] = t
	s.taskOrder = append(s.taskOrder, id)
	v := t.clone()
	s.mu.Unlock()
	return v
}

func (s *Server) updateTask(id int64, fn func(*TaskRecord)) (TaskRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return TaskRecord{}, false
	}
	fn(t)
	return t.clone(), true
}

func (s *Server) getTask(id int64) (TaskRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	if !ok {
		return TaskRecord{}, false
	}
	return t.clone(), true
}

// Tasks returns a stable snapshot in creation order.
func (s *Server) Tasks() []TaskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TaskRecord, 0, len(s.taskOrder))
	for _, id := range s.taskOrder {
		if t, ok := s.tasks[id]; ok {
			out = append(out, t.clone())
		}
	}
	return out
}

func (s *Server) taskError(id int64) error {
	return fmt.Errorf("unknown task: not started in this app session")
}

// TaskStatus is the MCP view: same as the task list entry.
func (s *Server) TaskStatus(id int64) (TaskRecord, error) {
	if t, ok := s.getTask(id); ok {
		return t, nil
	}
	return TaskRecord{}, s.taskError(id)
}

func stateOutcome(state string) *string {
	var o string
	switch state {
	case "done":
		o = "completed"
	case "stopped":
		o = "stopped"
	default:
		return nil
	}
	return &o
}

// setTaskState updates state and derives the MCP outcome for done/stopped.
func (s *Server) setTaskState(id int64, state string) (TaskRecord, bool) {
	return s.updateTask(id, func(t *TaskRecord) { t.State = state; t.Outcome = stateOutcome(state) })
}

// stopTaskIfActive is the stop path's transition: it never overwrites a
// terminal state that the planner or the app has already set. changed is false
// when the task was absent or already done or stopped.
func (s *Server) stopTaskIfActive(id int64) (TaskRecord, bool) {
	changed := false
	rec, found := s.updateTask(id, func(t *TaskRecord) {
		if t.State != "active" {
			return
		}
		t.State = "stopped"
		t.Outcome = stateOutcome("stopped")
		changed = true
	})
	return rec, found && changed
}

func (s *Server) appendNote(id int64, note string) (TaskRecord, bool) {
	if strings.TrimSpace(note) == "" {
		return s.getTask(id)
	}
	return s.updateTask(id, func(t *TaskRecord) { t.Notes = append(t.Notes, note) })
}

// ---- frame store ----

func (s *Server) storeFrame(f *Frame) {
	s.mu.Lock()
	if f == nil {
		s.frame = nil
	} else {
		s.frame = &Frame{JPEG: append([]byte(nil), f.JPEG...), Seq: f.Seq, Width: f.Width, Height: f.Height}
	}
	s.mu.Unlock()
}

func (s *Server) latestFrame() (*Frame, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frame == nil {
		return nil, false
	}
	f := *s.frame
	f.JPEG = append([]byte(nil), s.frame.JPEG...)
	return &f, true
}

func (s *Server) setLabel(label string) { s.mu.Lock(); s.label = label; s.mu.Unlock() }

func (s *Server) singleSession() (*Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) == 0 {
		return nil, errors.New("no app connected")
	}
	if len(s.sessions) > 1 {
		return nil, errors.New("connect only one app for MCP control")
	}
	for ss := range s.sessions {
		return ss, nil
	}
	return nil, errors.New("no app connected")
}

func (s *Server) sessionCount() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.sessions) }

// SessionCount reports connected app clients, for the desktop status panel.
func (s *Server) SessionCount() int { return s.sessionCount() }

// OwnerOnly reports whether this brain requires owner proof.
func (s *Server) OwnerOnly() bool { return s.cfg.OwnerToken != "" }

// taskSummary is the reference tasks.summary(): every task that is not done,
// oldest first, or "none".
func (s *Server) taskSummary() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := make([]string, 0, len(s.taskOrder))
	for _, id := range s.taskOrder {
		t, ok := s.tasks[id]
		if !ok || t.State == "done" {
			continue
		}
		lines = append(lines, fmt.Sprintf("#%d [%s] %s", t.TaskID, t.State, t.Title))
	}
	if len(lines) == 0 {
		return "none"
	}
	return strings.Join(lines, "\n")
}
