// Package control is the loopback JSON control channel that lets "eddy.exe
// mcp" operate the already-running desktop app. It is separate from the
// WebSocket session protocol and protected by a per-run bearer token in a
// user-private file (the same shape as the Python brain's control endpoint).
package control

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
	"github.com/d3uceY/eddy/desktop/internal/server"
)

type Info struct {
	Port  int    `json:"port"`
	Token string `json:"token"`
}

// InfoPath sits beside the config folder: %APPDATA%Eddycontrol.json for
// the default config path.
func InfoPath(configPath string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(configPath)), "control.json")
}

func readInfo(path string) (Info, error) {
	var i Info
	b, err := os.ReadFile(path)
	if err != nil {
		return i, err
	}
	if err := json.Unmarshal(b, &i); err != nil {
		return i, err
	}
	if i.Port < 1 || i.Port > 65535 || len(i.Token) < 32 {
		return i, errors.New("invalid control endpoint")
	}
	return i, nil
}

type Request struct {
	Op        string             `json:"op"`
	Text      string             `json:"text,omitempty"`
	Mode      string             `json:"mode,omitempty"`
	Provider  string             `json:"provider,omitempty"`
	Decider   string             `json:"decider,omitempty"`
	ID        int64              `json:"id,omitempty"`
	Lines     []string           `json:"lines,omitempty"`
	Questions []decider.Question `json:"questions,omitempty"`
}
type Response struct {
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

// Serve starts the control HTTP server for srv and writes path atomically.
// It binds 127.0.0.1 on an ephemeral port and refuses any request without the
// exact bearer token.
type Service struct {
	srv  *http.Server
	ln   net.Listener
	path string
	once sync.Once
}

func Serve(srv *server.Server, path string) (*Service, error) {
	token, err := protocol.NewOwnerToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/call" {
			http.NotFound(w, r)
			return
		}
		values := r.Header.Values("Authorization")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req Request
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
			writeResponse(w, Response{Error: "invalid request"})
			return
		}
		value, callErr := call(r.Context(), srv, req)
		if callErr != nil {
			writeResponse(w, Response{Error: callErr.Error()})
			return
		}
		b, err := json.Marshal(value)
		if err != nil {
			writeResponse(w, Response{Error: "encode response"})
			return
		}
		writeResponse(w, Response{OK: true, Value: b})
	})
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	svc := &Service{srv: hs, ln: ln, path: path}
	if err := svc.writeInfo(Info{Port: ln.Addr().(*net.TCPAddr).Port, Token: token}); err != nil {
		_ = ln.Close()
		return nil, err
	}
	go func() { _ = hs.Serve(ln) }()
	return svc, nil
}

func writeResponse(w http.ResponseWriter, resp Response) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Service) writeInfo(info Info) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, _ := json.Marshal(info)
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".control-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, s.path)
}

// Close stops the listener and removes the endpoint if it still names us.
func (s *Service) Close() {
	s.once.Do(func() {
		if s.ln != nil {
			_ = s.ln.Close()
		}
		if s.srv != nil {
			c, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = s.srv.Shutdown(c)
			cancel()
		}
		_ = os.Remove(s.path)
	})
}

func call(ctx context.Context, srv *server.Server, r Request) (any, error) {
	if srv == nil {
		return nil, errors.New("the desktop app has no running brain")
	}
	switch r.Op {
	case "ping":
		return "pong", nil
	case "observe":
		return srv.Observe(ctx)
	case "run_task":
		return srv.RunTask(ctx, r.Text, r.Mode, r.Provider, r.Decider)
	case "task_status":
		return srv.TaskStatus(r.ID)
	case "tasks":
		return srv.Tasks(), nil
	case "act":
		return srv.Act(ctx, r.Lines)
	case "decide":
		return srv.Decide(ctx, r.Questions)
	case "stop":
		return nil, srv.Stop(ctx)
	case "set_mode":
		return nil, srv.SetMode(ctx, r.Mode)
	default:
		return nil, errors.New("unknown control op")
	}
}

// Client talks to a running app's control service.
type Client struct {
	base  string
	token string
	http  *http.Client
}

func NewClient(i Info) *Client {
	return &Client{base: fmt.Sprintf("http://127.0.0.1:%d", i.Port), token: i.Token, http: &http.Client{Timeout: 15 * time.Second}}
}
func ReadInfo(path string) (Info, error) { return readInfo(path) }

func (c *Client) call(ctx context.Context, req Request, out any) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/call", bytes.NewReader(b))
	if err != nil {
		return err
	}
	hreq.Header.Set("Authorization", "Bearer "+c.token)
	hreq.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(hreq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("control HTTP %d", resp.StatusCode)
	}
	var rr Response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&rr); err != nil {
		return err
	}
	if !rr.OK {
		if rr.Error == "" {
			rr.Error = "control request failed"
		}
		return errors.New(rr.Error)
	}
	if out != nil && len(rr.Value) > 0 {
		return json.Unmarshal(rr.Value, out)
	}
	return nil
}

func (c *Client) Ping(ctx context.Context) error {
	var v string
	if err := c.call(ctx, Request{Op: "ping"}, &v); err != nil {
		return err
	}
	if v != "pong" {
		return errors.New("unexpected control reply")
	}
	return nil
}

// RemoteController implements mcp.Controller structurally, forwarding each
// tool call to the desktop app's already-running Go server.
type RemoteController struct{ C *Client }

func (r RemoteController) Observe(ctx context.Context) (server.ObserveResult, error) {
	var v server.ObserveResult
	return v, r.C.call(ctx, Request{Op: "observe"}, &v)
}
func (r RemoteController) RunTask(ctx context.Context, text, mode, provider, d string) (server.TaskRecord, error) {
	var v server.TaskRecord
	return v, r.C.call(ctx, Request{Op: "run_task", Text: text, Mode: mode, Provider: provider, Decider: d}, &v)
}
func (r RemoteController) TaskStatus(ctx context.Context, id int64) (server.TaskRecord, error) {
	var v server.TaskRecord
	return v, r.C.call(ctx, Request{Op: "task_status", ID: id}, &v)
}
func (r RemoteController) Tasks(ctx context.Context) []server.TaskRecord {
	var v []server.TaskRecord
	_ = r.C.call(ctx, Request{Op: "tasks"}, &v)
	return v
}
func (r RemoteController) Act(ctx context.Context, lines []string) ([]string, error) {
	var v []string
	return v, r.C.call(ctx, Request{Op: "act", Lines: lines}, &v)
}
func (r RemoteController) Decide(ctx context.Context, qs []decider.Question) ([]decider.Answer, error) {
	var v []decider.Answer
	return v, r.C.call(ctx, Request{Op: "decide", Questions: qs}, &v)
}
func (r RemoteController) Stop(ctx context.Context) error {
	return r.C.call(ctx, Request{Op: "stop"}, nil)
}
func (r RemoteController) SetMode(ctx context.Context, mode string) error {
	return r.C.call(ctx, Request{Op: "set_mode", Mode: mode}, nil)
}
