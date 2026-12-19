package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func startBrain(t *testing.T) *brainrpc.Client {
	t.Helper()
	p := os.Getenv("EDDY_BRAIN_RS")
	if p == "" {
		p = filepath.Join("..", "..", "..", "clients", "target", "debug", "eddy-brain-rs.exe")
	}
	if _, err := os.Stat(p); err != nil {
		// Try the non-Windows name for documentation and unit runs on other OSes.
		p2 := strings.TrimSuffix(p, ".exe")
		if _, err2 := os.Stat(p2); err2 == nil {
			p = p2
		} else {
			if out, buildErr := exec.Command("cargo", "build", "-p", "eddy-brain-rs", "--manifest-path", filepath.Join("..", "..", "..", "clients", "Cargo.toml")).CombinedOutput(); buildErr != nil {
				t.Skipf("Rust sidecar not built: %v\n%s", buildErr, out)
			}
			if _, err2 := os.Stat(p); err2 != nil {
				p = p2
			}
		}
	}
	c, err := brainrpc.Start(brainrpc.Options{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func startTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	cfg.Addr = "127.0.0.1:0"
	if cfg.Brain == nil {
		cfg.Brain = startBrain(t)
	}
	cfg.ConfirmSeconds = 5
	cfg.CommandTimeout = 5 * time.Second
	cfg.TaskTimeout = 20 * time.Second
	s := New(cfg)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func dial(t *testing.T, s *Server) *websocket.Conn {
	t.Helper()
	c, _, err := websocket.DefaultDialer.Dial(s.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func writeEnv(t *testing.T, c *websocket.Conn, typ string, data any) {
	t.Helper()
	e, err := protocol.New(typ, protocol.NewID("cli"), "", 0, data)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
}

func readEnv(t *testing.T, c *websocket.Conn) protocol.Envelope {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
	mt, b, err := c.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if mt != websocket.TextMessage {
		t.Fatalf("message type %d", mt)
	}
	e, err := protocol.DecodeEnvelope(b)
	if err != nil {
		t.Fatalf("bad envelope %s: %v", b, err)
	}
	return e
}

func handshake(t *testing.T, c *websocket.Conn, sc protocol.SessionCreateData) protocol.SessionCreatedData {
	t.Helper()
	writeEnv(t, c, protocol.SessionCreate, sc)
	e := readEnv(t, c)
	if e.Type != protocol.SessionCreated {
		t.Fatalf("want session.created, got %s %s", e.Type, e.Data)
	}
	got, err := protocol.DecodeData[protocol.SessionCreatedData](e.Data)
	if err != nil {
		t.Fatal(err)
	}
	// The reference sends the resting label immediately after created.
	l := readEnv(t, c)
	if l.Type != protocol.LabelUpdated {
		t.Fatalf("want label, got %s", l.Type)
	}
	return got
}

func baseSession() protocol.SessionCreateData {
	return protocol.SessionCreateData{Client: "go-test", Modes: []string{"dry-run"}, Mode: "dry-run", Capabilities: []string{"routines"}, Platform: "windows"}
}

func TestHandshakeOwnerProofAndStrictCreate(t *testing.T) {
	token := strings.Repeat("ab", 32)
	s := startTestServer(t, Config{OwnerToken: token, Provider: "fake:demo", Decider: "local"})
	c := dial(t, s)
	nonce := strings.Repeat("cd", 24)
	sc := baseSession()
	sc.OwnerNonce = nonce
	sc.OwnerProof = protocol.OwnerProof(token, protocol.OwnerAppRole, nonce)
	got := handshake(t, c, sc)
	if got.Session == "" || got.Brain != "eddy/0.2" || got.Provider == nil || *got.Provider != "fake:demo" {
		t.Fatalf("created: %+v", got)
	}
	if got.OwnerProof != protocol.OwnerProof(token, protocol.OwnerBrainRole, nonce) {
		t.Fatal("wrong brain owner proof")
	}
	if !got.Routines {
		t.Fatal("routines capability not acknowledged")
	}

	// The same nonce is a replay; the brain must reject it.
	c2 := dial(t, s)
	writeEnv(t, c2, protocol.SessionCreate, sc)
	if _, _, err := c2.ReadMessage(); err == nil {
		t.Fatal("replayed owner proof was accepted")
	} else {
		var ce *websocket.CloseError
		if !errors.As(err, &ce) || ce.Code != 1008 {
			t.Fatalf("want close 1008, got %v", err)
		}
	}

	// A strict payload rejects fields the schema does not know.
	c3 := dial(t, s)
	e, _ := protocol.New(protocol.SessionCreate, "x", "", 0, map[string]any{"mode": "dry-run", "modes": []string{"dry-run"}, "bogus_field": true})
	b, _ := json.Marshal(e)
	_ = c3.WriteMessage(websocket.TextMessage, b)
	if _, _, err := c3.ReadMessage(); err == nil {
		t.Fatal("unknown session.create field accepted")
	}
}

func TestDemoTaskStreamsCommandsAndFinishes(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	c := dial(t, s)
	got := handshake(t, c, baseSession())
	if got.OwnerProof != "" {
		t.Fatal("a hand-built brain must not send an owner proof")
	}

	// A real JPEG frame from this process: the server decodes its dimensions.
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	img.Set(0, 0, color.RGBA{200, 10, 10, 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, buf.Bytes())
	if err := c.WriteMessage(websocket.BinaryMessage, msg); err != nil {
		t.Fatal(err)
	}
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 200, Height: 100, Display: 1, Scale: 1})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "do the demo"})

	var lines, says, labels []string
	var states []string
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for {
		_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
		_, b, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read after %v %v: %v", lines, says, err)
		}
		e, err := protocol.DecodeEnvelope(b)
		if err != nil {
			t.Fatal(err)
		}
		switch e.Type {
		case protocol.Commands:
			d, err := protocol.DecodeData[protocol.CommandsData](e.Data)
			if err != nil {
				t.Fatal(err)
			}
			for _, cmd := range d.Cmds {
				lines = append(lines, cmd.Line)
				if cmd.Mode != "dry-run" {
					t.Errorf("mode = %q", cmd.Mode)
				}
				writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: []protocol.CommandResult{{CmdID: cmd.CmdID, OK: true, At: 2}}})
			}
		case protocol.Say:
			d, _ := protocol.DecodeData[protocol.SayData](e.Data)
			says = append(says, d.Text)
		case protocol.LabelUpdated:
			d, _ := protocol.DecodeData[protocol.LabelUpdatedData](e.Data)
			labels = append(labels, d.Label)
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			states = append(states, d.State)
		case protocol.Error:
			t.Fatalf("unexpected error event: %s", e.Data)
		}
		if len(states) > 0 && states[len(states)-1] == "done" && len(labels) > 0 && labels[len(labels)-1] == "Listening" {
			break
		}
		_ = ctx
	}
	if len(lines) != 3 || lines[0] != "move 100 50" || lines[1] != "click 100 50" || lines[2] != "type \"hello from Eddy\"" {
		t.Fatalf("demo lines: %#v", lines)
	}
	if len(says) < 2 || !strings.Contains(strings.Join(says, "|"), "dry run finished") {
		t.Fatalf("says: %#v", says)
	}
	if len(states) < 2 || states[0] != "active" || states[len(states)-1] != "done" {
		t.Fatalf("states: %#v", states)
	}
	if got := s.Tasks(); len(got) != 1 || got[0].State != "done" || got[0].Outcome == nil || *got[0].Outcome != "completed" {
		t.Fatalf("tasks: %+v", got)
	}
	obs, err := s.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if obs.Seq != 1 || len(obs.JPEG) == 0 || obs.Mode != "dry-run" || obs.Label != "Listening" {
		t.Fatalf("observe: %+v", obs)
	}
}

func TestGuideNeverSendsAnActingCommand(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	c := dial(t, s)
	sc := baseSession()
	sc.Modes = []string{"dry-run", "guide"}
	sc.Mode = "guide"
	handshake(t, c, sc)
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "teach me"})
	for {
		_ = c.SetReadDeadline(time.Now().Add(8 * time.Second))
		_, b, err := c.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		e, _ := protocol.DecodeEnvelope(b)
		if e.Type == protocol.Commands {
			t.Fatalf("guide mode sent acting commands: %s", e.Data)
		}
		if e.Type == protocol.Error {
			d, _ := protocol.DecodeData[protocol.ErrorData](e.Data)
			if d.Code != "guide_mode" {
				t.Fatalf("guide error: %+v", d)
			}
		}
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "stopped" {
				break
			}
		}
	}
	if ts := s.Tasks(); len(ts) != 1 || ts[0].State != "stopped" {
		t.Fatalf("tasks: %+v", ts)
	}
}

func TestActUsesGateAndConfirmation(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	s.cfg.ConfirmSeconds = 1
	c := dial(t, s)
	handshake(t, c, baseSession())
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, nil)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, buf.Bytes())
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	for i := 0; i < 200; i++ {
		if _, e := s.Observe(context.Background()); e == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	done := make(chan error, 1)
	go func() { _, err := s.Act(context.Background(), []string{"press control+w"}); done <- err }()
	var confirmID string
	for {
		e := readEnv(t, c)
		if e.Type == protocol.ConfirmRequest {
			d, _ := protocol.DecodeData[protocol.ConfirmRequestData](e.Data)
			confirmID = d.ConfirmID
			writeEnv(t, c, protocol.ConfirmReply, protocol.ConfirmReplyData{ConfirmID: confirmID, Approved: false})
			break
		}
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Fatalf("act error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("act did not return after denied confirmation")
	}
	// No computer.commands may have been sent for the denied line.
	_ = c.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	for {
		_, b, err := c.ReadMessage()
		if err != nil {
			break
		}
		e, _ := protocol.DecodeEnvelope(b)
		if e.Type == protocol.Commands {
			t.Fatalf("denied line was sent: %s", e.Data)
		}
	}
}

func TestConfigDefaultsMatchTheReferenceCaptureTimings(t *testing.T) {
	var c Config
	c.defaults()
	if c.AppResponseTimeout != 1500*time.Millisecond {
		t.Fatalf("app response timeout = %v, want 1.5s (the reference value)", c.AppResponseTimeout)
	}
	if c.ChangeThreshold != 1.5 {
		t.Fatalf("change threshold = %v, want 1.5 (the reference ChangeGate)", c.ChangeThreshold)
	}
}
