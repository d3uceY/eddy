package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

type Session struct {
	srv *Server
	ws  *websocket.Conn
	id  string

	writeMu sync.Mutex
	mu      sync.Mutex

	ctx    context.Context
	cancel context.CancelFunc
	closed bool

	modes             []modes.Mode
	mode              modes.Mode
	owner             bool
	ownerProof        string
	confirmations     bool
	driveConsent      bool
	platform          string
	targetApp         *string
	capture           string
	capabilities      map[string]bool
	appNotes          bool
	state             protocol.ClientStateData
	memory            string
	elements          *elementTable
	frameChanges      uint64
	routines          routineSet
	pendingRoutine    *routine
	status            string
	gateHandle        string
	audio             []byte
	audioOverflow     bool
	lastFrameSeq      uint32
	lastFrameCaptured float64
	lastFrameW        int
	lastFrameH        int
	lastFrameJPEG     []byte
	displays          []protocol.Display
	frameMaps         map[uint32]frameMap
	frameMapOrder     []uint32

	busy            bool
	currentTask     int64
	taskCancel      context.CancelFunc
	pendingResults  map[string]chan protocol.CommandResult
	pendingConfirms map[string]chan bool
	pendingAX       map[string]chan protocol.AXResultData
	drawNotes       []string
}

type handshakeFailure struct {
	ownerOnly bool
	err       error
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b)
}

func (s *Server) accept(conn *websocket.Conn) {
	ctx, cancel := context.WithCancel(context.Background())
	ss := &Session{
		srv: s, ws: conn, id: "s_" + randomHex(12), ctx: ctx, cancel: cancel,
		pendingResults: map[string]chan protocol.CommandResult{}, pendingConfirms: map[string]chan bool{}, pendingAX: map[string]chan protocol.AXResultData{},
		status: "Listening", audio: []byte{},
	}
	if hf := ss.handshake(); hf != nil {
		msg := "invalid session.create or missing consent"
		if hf.ownerOnly {
			msg = "this brain serves only the app that started it"
		}
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, msg), time.Now().Add(time.Second))
		_ = conn.Close()
		cancel()
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		_ = conn.Close()
		return
	}
	s.sessions[ss] = struct{}{}
	s.mu.Unlock()
	defer ss.close()
	if err := ss.afterHandshake(); err != nil {
		_ = ss.emitError("brain_error", err.Error())
		return
	}
	ss.readLoop()
}

// handshake consumes and validates the one allowed session.create message.
func (s *Session) handshake() *handshakeFailure {
	_ = s.ws.SetReadDeadline(time.Now().Add(10 * time.Second))
	mt, raw, err := s.ws.ReadMessage()
	if err != nil || mt != websocket.TextMessage {
		return &handshakeFailure{err: errors.New("no session.create")}
	}
	_ = s.ws.SetReadDeadline(time.Time{})
	env, err := protocol.DecodeEnvelope(raw)
	if err != nil || env.Type != protocol.SessionCreate {
		return &handshakeFailure{err: errors.New("not session.create")}
	}
	sc, err := protocol.DecodeData[protocol.SessionCreateData](env.Data)
	if err != nil {
		return &handshakeFailure{err: err}
	}

	allowed := map[modes.Mode]bool{modes.DryRun: true}
	for _, r := range sc.Modes {
		if m, ok := modes.Parse(r); ok {
			allowed[m] = true
		}
	}
	md, ok := modes.Parse(sc.Mode)
	if !ok || !allowed[md] {
		return &handshakeFailure{err: errors.New("mode unavailable on this client")}
	}

	owner := false
	ownerProof := ""
	if s.srv.cfg.OwnerToken != "" {
		reply, good := protocol.VerifyOwner(s.srv.cfg.OwnerToken, sc.OwnerNonce, sc.OwnerProof)
		if !good {
			return &handshakeFailure{ownerOnly: true, err: errors.New("bad owner proof")}
		}
		s.srv.mu.Lock()
		if s.srv.nonces[sc.OwnerNonce] {
			s.srv.mu.Unlock()
			return &handshakeFailure{ownerOnly: true, err: errors.New("reused owner nonce")}
		}
		s.srv.nonces[sc.OwnerNonce] = true
		s.srv.mu.Unlock()
		owner = true
		ownerProof = reply
	}
	driveConsent := sc.DriveConsent && owner
	ordered := []modes.Mode{modes.DryRun}
	for _, m := range modes.All {
		if m != modes.DryRun && allowed[m] {
			ordered = append(ordered, m)
		}
	}
	if err := modes.ValidateAvailable(md, ordered, driveConsent); err != nil {
		return &handshakeFailure{err: err}
	}

	s.modes = ordered
	s.mode = md
	s.owner = owner
	s.ownerProof = ownerProof
	s.driveConsent = driveConsent
	s.platform = sc.Platform
	if s.platform == "" {
		s.platform = s.srv.cfg.PlatformDefault
	}
	if s.platform != "windows" && s.platform != "macos" && s.platform != "linux" {
		return &handshakeFailure{err: errors.New("invalid platform")}
	}
	s.confirmations = true
	if sc.Confirmations != nil {
		if *sc.Confirmations {
			s.confirmations = true
		} else if owner {
			s.confirmations = false
		}
	}
	if sc.TargetApp != nil {
		t := strings.TrimSpace(*sc.TargetApp)
		if t != "" {
			s.targetApp = &t
		}
	}
	s.capture = sc.Capture
	if s.capture == "" {
		if s.targetApp != nil {
			s.capture = "app"
		} else {
			s.capture = "screen"
		}
	}
	if s.capture != "screen" && s.capture != "app" {
		return &handshakeFailure{err: errors.New("invalid capture")}
	}
	s.appNotes = true
	if sc.AppNotes != nil && !*sc.AppNotes {
		s.appNotes = false
	}
	s.displays = append([]protocol.Display(nil), sc.Displays...)
	s.capabilities = map[string]bool{}
	for _, c := range sc.Capabilities {
		s.capabilities[c] = true
	}
	return nil
}

func (s *Session) afterHandshake() error {
	provider := s.srv.cfg.Provider
	deciderName := s.srv.cfg.Decider
	data := protocol.SessionCreatedData{Session: s.id, Brain: "eddy/0.2", Provider: &provider, Decider: &deciderName}
	if s.srv.cfg.STT != "" {
		stt := s.srv.cfg.STT
		data.STT = &stt
	}
	data.Routines = s.capabilities["routines"]
	data.VoiceLocal = s.srv.cfg.VoiceLocal
	data.OwnerProof = s.ownerProof
	if err := s.emit(protocol.SessionCreated, data); err != nil {
		return err
	}
	s.srv.setLabel("Listening")
	if err := s.sendLabel("Listening"); err != nil {
		return err
	}
	if s.srv.cfg.Brain != nil {
		h, err := s.srv.cfg.Brain.NewGate(s.ctx, brainrpc.GateOptions{Platform: s.platform, Confirmations: s.confirmations})
		if err != nil {
			return fmt.Errorf("brain gate: %w", err)
		}
		s.mu.Lock()
		s.gateHandle = h
		s.mu.Unlock()
	}
	return nil
}

func (s *Session) readLoop() {
	for {
		mt, data, err := s.ws.ReadMessage()
		if err != nil {
			return
		}
		switch mt {
		case websocket.TextMessage:
			s.handleText(data)
		case websocket.BinaryMessage:
			s.handleBinary(data)
		}
	}
}

func (s *Session) handleText(raw []byte) {
	env, err := protocol.DecodeEnvelope(raw)
	if err != nil {
		_ = s.emitError("bad_event", "Invalid event or busy session")
		return
	}
	if env.Session != "" && env.Session != s.id {
		_ = s.emitError("bad_event", "Invalid event or busy session")
		return
	}
	bad := func() { _ = s.emitError("bad_event", "Invalid event or busy session") }
	switch env.Type {
	case protocol.InputTextAppend:
		d, err := protocol.DecodeData[protocol.InputTextAppendData](env.Data)
		if err != nil {
			bad()
			return
		}
		if r := s.matchRoutine(d.Text); r != nil {
			s.setPendingRoutine(r)
			if _, e := s.startTask("user", r.Request, nil, "", ""); e != nil {
				s.clearPendingRoutine(r)
				_ = s.emitError(e.Code, e.Message)
			}
			return
		}
		if _, e := s.startTask("user", d.Text, nil, "", ""); e != nil {
			_ = s.emitError(e.Code, e.Message)
		}
	case protocol.ConfirmReply:
		d, err := protocol.DecodeData[protocol.ConfirmReplyData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		ch := s.pendingConfirms[d.ConfirmID]
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- d.Approved:
			default:
			}
		}
	case protocol.CommandResults:
		d, err := protocol.DecodeData[protocol.CommandResultsData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		for _, r := range d.Results {
			if ch := s.pendingResults[r.CmdID]; ch != nil {
				select {
				case ch <- r:
				default:
				}
			}
		}
		s.mu.Unlock()
	case protocol.InputNack:
		d, err := protocol.DecodeData[protocol.InputNackData](env.Data)
		if err != nil {
			bad()
			return
		}
		// The client releases everything before it sends a NACK. Drop the
		// gate's copy too, or its next check sees modifiers that are up.
		s.clearHeldInput()
		if d.Scope == "escape" {
			s.stopCurrent("escape")
		}
	case protocol.ClientState:
		d, err := protocol.DecodeData[protocol.ClientStateData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		s.state = d
		s.mu.Unlock()
	case protocol.FrameMeta:
		d, err := protocol.DecodeData[protocol.FrameMetaData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		if d.Seq == s.lastFrameSeq {
			s.lastFrameCaptured = d.Captured
		}
		if d.Width > 0 {
			s.lastFrameW = d.Width
		}
		if d.Height > 0 {
			s.lastFrameH = d.Height
		}
		if s.lastFrameW > 0 && s.lastFrameH > 0 {
			s.rememberFrameMapLocked(d.Seq, frameMapFor(d, s.displays, s.lastFrameW, s.lastFrameH))
		}
		s.mu.Unlock()
	case protocol.LiveStart:
		d, err := protocol.DecodeData[protocol.LiveStartData](env.Data)
		if err != nil {
			bad()
			return
		}
		_ = s.emit(protocol.LiveState, protocol.LiveStateData{On: false, Provider: d.Provider, Error: "Live mode is not available in this Windows port yet"})
	case protocol.TaskActivate:
		d, err := protocol.DecodeData[protocol.TaskActionData](env.Data)
		if err != nil {
			bad()
			return
		}
		id, ok := taskIDFromAny(d.TaskID)
		if !ok {
			_ = s.emitError("bad_event", "unknown task")
			break
		}
		s.activateTaskByClient(id)
	case protocol.TaskDismiss, protocol.TaskFinish:
		d, err := protocol.DecodeData[protocol.TaskActionData](env.Data)
		if err != nil {
			bad()
			return
		}
		id, ok := taskIDFromAny(d.TaskID)
		if !ok {
			_ = s.emitError("bad_event", "unknown task")
			break
		}
		if _, exists := s.srv.getTask(id); !exists {
			_ = s.emitError("bad_event", "unknown task")
			break
		}
		s.mu.Lock()
		current := s.currentTask == id
		s.mu.Unlock()
		if current {
			s.stopCurrent("app " + env.Type)
		}
		state := "done"
		if env.Type == protocol.TaskDismiss {
			state = "stopped"
		}
		if rec, found := s.srv.setTaskState(id, state); found {
			_ = s.emitTask(rec)
		}
	case protocol.MemorySet:
		d, err := protocol.DecodeData[protocol.MemorySetData](env.Data)
		if err != nil || len(d.Text) > 2000 {
			bad()
			return
		}
		s.mu.Lock()
		s.memory = strings.TrimSpace(d.Text)
		s.mu.Unlock()
	case protocol.AXResult:
		d, err := protocol.DecodeData[protocol.AXResultData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		ch := s.pendingAX[d.QueryID]
		s.mu.Unlock()
		if ch != nil {
			select {
			case ch <- d:
			default:
			}
		}
	case protocol.AXElements:
		d, err := protocol.DecodeData[protocol.AXElementsData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.mu.Lock()
		hasTarget := s.targetApp != nil
		s.mu.Unlock()
		if !hasTarget {
			_ = s.emitError("bad_event", "element tables need a client with a target app")
			break
		}
		s.setElementTable(d)
	case protocol.RoutinesSet:
		d, err := protocol.DecodeData[protocol.RoutinesSetData](env.Data)
		if err != nil {
			bad()
			return
		}
		if err := s.setRoutines(d); err != nil {
			_ = s.emitError("bad_event", err.Error())
		}
	case protocol.AnswerInsert:
		d, err := protocol.DecodeData[protocol.AnswerInsertData](env.Data)
		if err != nil {
			bad()
			return
		}
		s.insertAnswer(d.Text)
	case protocol.DrawEvent:
		d, err := protocol.DecodeData[protocol.DrawEventData](env.Data)
		if err != nil {
			bad()
			return
		}
		if !validDrawEvent(d) {
			_ = s.emitError("bad_event", "invalid draw event")
			break
		}
		s.addDrawNote(drawFeedbackLine(d.Kind, d.IDs, d.By))
		if s.srv.cfg.Overlay != nil {
			s.srv.cfg.Overlay.DrawEvent(d.Kind)
		}
	case protocol.LiveStop:
		// Accepted and ignored by this phase. It cannot post input.
	case protocol.InputAudioEnd:
		_ = s.emitError("audio", "Speech input is not available in this Windows preview")
	default:
		// A future/unknown client event cannot act; report it the same way the
		// Python hub reports a bad event rather than silently pretending it ran.
		if env.Type != "" {
			bad()
		}
	}
}

func (s *Session) handleBinary(data []byte) {
	h, payload, err := protocol.ParseMedia(data)
	if err != nil {
		_ = s.emitError("bad_event", "Invalid event or busy session")
		return
	}
	switch h.Kind {
	case protocol.MediaJPEG:
		if h.Seq <= s.lastFrameSeq {
			_ = s.emitError("bad_event", "Invalid event or busy session")
			return
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(payload))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 16_000_000 {
			_ = s.emitError("bad_event", "Invalid event or busy session")
			return
		}
		cp := append([]byte(nil), payload...)
		s.mu.Lock()
		if len(s.lastFrameJPEG) > 0 && frameChanged(s.lastFrameJPEG, cp, s.srv.cfg.ChangeThreshold) {
			s.frameChanges++
		}
		s.lastFrameSeq = h.Seq
		s.lastFrameW, s.lastFrameH = cfg.Width, cfg.Height
		s.lastFrameJPEG = cp
		s.mu.Unlock()
		s.srv.storeFrame(&Frame{JPEG: cp, Seq: h.Seq, Width: cfg.Width, Height: cfg.Height})
	case protocol.MediaAudio:
		if len(payload)%2 != 0 {
			_ = s.emitError("bad_event", "Invalid event or busy session")
			return
		}
		s.mu.Lock()
		if !s.audioOverflow && len(s.audio)+len(payload) <= protocol.MaxTalkBytes {
			s.audio = append(s.audio, payload...)
		} else {
			s.audioOverflow = true
		}
		s.mu.Unlock()
	default:
		// kind 3 is the agent's own voice (not sent to this brain in phase 1).
	}
}

func (s *Session) writeEnvelope(e protocol.Envelope) error {
	b, err := e.MarshalJSON()
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return s.ws.WriteMessage(websocket.TextMessage, b)
}

func (s *Session) emit(typ string, data any) error {
	e, err := protocol.New(typ, protocol.NewID("evt"), s.id, s.srv.now(), data)
	if err != nil {
		return err
	}
	err = s.writeEnvelope(e)
	if err == nil && typ == protocol.Say && s.srv.cfg.OnSay != nil {
		if d, ok := data.(protocol.SayData); ok && strings.TrimSpace(d.Text) != "" {
			s.srv.cfg.OnSay(d.Text)
		}
	}
	return err
}

func (s *Session) emitError(code, message string) error {
	return s.emit(protocol.Error, protocol.ErrorData{Code: code, Message: message})
}

func (s *Session) sendLabel(label string) error {
	s.mu.Lock()
	s.status = label
	s.mu.Unlock()
	s.srv.setLabel(label)
	if sl, ok := s.srv.cfg.Overlay.(interface{ SetStateLabel(string) }); ok {
		sl.SetStateLabel(label)
	}
	return s.emit(protocol.LabelUpdated, protocol.LabelUpdatedData{Label: label})
}

// clearHeldInput aligns the gate and the stored client report with input the
// client has just released. The gate owns a second held set (from committed
// holds); a synthetic release-all clears it without sending any input.
func (s *Session) clearHeldInput() {
	s.mu.Lock()
	h := s.gateHandle
	s.state.Held = nil
	s.mu.Unlock()
	if h == "" || s.srv.cfg.Brain == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = s.srv.cfg.Brain.ClearGateHeld(ctx, h)
}

func (s *Session) emitTask(t TaskRecord) error {
	notes := any(append([]string(nil), t.Notes...))
	return s.emit(protocol.TaskUpdated, protocol.Task{TaskID: t.TaskID, State: t.State, Title: t.Title, Notes: notes, Origin: t.Origin})
}

func (s *Session) close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	taskID := s.currentTask
	taskCancel := s.taskCancel
	gate := s.gateHandle
	s.gateHandle = ""
	s.mu.Unlock()
	cancel()
	if taskCancel != nil {
		taskCancel()
	}
	_ = s.ws.Close()
	if taskID != 0 {
		s.srv.stopTaskIfActive(taskID)
	}
	s.srv.mu.Lock()
	delete(s.srv.sessions, s)
	s.srv.mu.Unlock()
	if gate != "" && s.srv.cfg.Brain != nil {
		ctx, c := context.WithTimeout(context.Background(), time.Second)
		_ = s.srv.cfg.Brain.DropGate(ctx, gate)
		c()
	}
}

func (s *Session) stopCurrent(reason string) {
	s.mu.Lock()
	id := s.currentTask
	cancel := s.taskCancel
	s.mu.Unlock()
	if id != 0 {
		if t, changed := s.srv.stopTaskIfActive(id); changed {
			_ = s.emitTask(t)
		}
	}
	if cancel != nil {
		cancel()
	}
}
func taskIDFromAny(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		i := int64(n)
		return i, float64(i) == n
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case int:
		return int64(n), true
	case int64:
		return n, true
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		return i, err == nil
	}
	return 0, false
}
func (s *Session) memoryValue() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.memory
}
func (s *Session) changeCount() uint64 { s.mu.Lock(); defer s.mu.Unlock(); return s.frameChanges }
