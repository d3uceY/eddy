package server

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func sendTestFrame(t *testing.T, c *websocket.Conn) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	msg, err := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.WriteMessage(websocket.BinaryMessage, msg); err != nil {
		t.Fatal(err)
	}
}

func sessionOf(t *testing.T, s *Server) *Session {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for ss := range s.sessions {
		return ss
	}
	t.Fatal("no session connected")
	return nil
}

func TestActStopCancelsPendingConfirmation(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	s.cfg.ConfirmSeconds = 2
	c := dial(t, s)
	handshake(t, c, baseSession())
	sendTestFrame(t, c)
	for i := 0; i < 200; i++ {
		if _, err := s.Observe(context.Background()); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Act(context.Background(), []string{"press control+w"})
		done <- err
	}()
	for {
		e := readEnv(t, c)
		if e.Type == protocol.ConfirmRequest {
			break
		}
		if e.Type == protocol.Commands {
			t.Fatal("Act sent a command without asking for confirmation")
		}
	}
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "stopped") {
			t.Fatalf("Act after Stop = %v, want stopped", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Act did not stop; it is waiting for the confirmation timeout")
	}
}

func TestPlannerTaskDoneSurvivesClientDisconnect(t *testing.T) {
	var srv *Server
	var turn2Calls atomic.Int32
	enteredTurn2 := make(chan struct{}, 1)
	planner := func(ctx context.Context, q PlanRequest) (string, string, error) {
		if q.Turn == 1 {
			for _, tr := range srv.Tasks() {
				if tr.Title == "assigned task" {
					return fmt.Sprintf("task done %d\n", tr.TaskID), "pixels", nil
				}
			}
			return "", "", fmt.Errorf("no task")
		}
		turn2Calls.Add(1)
		select {
		case enteredTurn2 <- struct{}{}:
		default:
		}
		<-ctx.Done()
		return "", "", ctx.Err()
	}
	srv = startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: planner})
	c := dial(t, srv)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "assigned task"})
	for {
		e := readEnv(t, c)
		if e.Type != protocol.TaskUpdated {
			continue
		}
		d, _ := protocol.DecodeData[protocol.Task](e.Data)
		if d.Title == "assigned task" && d.State == "done" {
			break
		}
	}
	// Before the fix the loop entered turn 2 and blocked there; closing the
	// socket then let Session.close overwrite done with stopped.
	select {
	case <-enteredTurn2:
	case <-time.After(150 * time.Millisecond):
	}
	_ = c.Close()
	time.Sleep(150 * time.Millisecond)
	tasks := srv.Tasks()
	if len(tasks) != 1 || tasks[0].State != "done" || tasks[0].Outcome == nil || *tasks[0].Outcome != "completed" {
		t.Fatalf("after the client closed: %+v", tasks)
	}
	if got := turn2Calls.Load(); got != 0 {
		t.Fatalf("planner ran %d more turns after task done", got)
	}
}

func TestGateUsesClientReportedHeldKeys(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	s.cfg.ConfirmSeconds = 2
	c := dial(t, s)
	handshake(t, c, baseSession())
	sendTestFrame(t, c)
	for i := 0; i < 200; i++ {
		if _, err := s.Observe(context.Background()); err == nil {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	writeEnv(t, c, protocol.ClientState, protocol.ClientStateData{Held: []string{"ctrl"}})
	ss := sessionOf(t, s)
	waitHeld := func() []string {
		for i := 0; i < 200; i++ {
			ss.mu.Lock()
			held := append([]string(nil), ss.state.Held...)
			ss.mu.Unlock()
			if len(held) > 0 {
				return held
			}
			time.Sleep(5 * time.Millisecond)
		}
		return nil
	}
	if got := waitHeld(); len(got) != 1 || got[0] != "ctrl" {
		t.Fatalf("stored held = %v, want ctrl", got)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Act(context.Background(), []string{"press w"})
		done <- err
	}()
	for {
		e := readEnv(t, c)
		if e.Type == protocol.Commands {
			t.Fatal("press w skipped the control+w confirmation; reported held was ignored")
		}
		if e.Type == protocol.ConfirmRequest {
			d, _ := protocol.DecodeData[protocol.ConfirmRequestData](e.Data)
			writeEnv(t, c, protocol.ConfirmReply, protocol.ConfirmReplyData{ConfirmID: d.ConfirmID, Approved: false})
			break
		}
	}
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not confirmed") {
			t.Fatalf("Act error = %v, want the confirmation refusal", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Act did not return after the confirmation refusal")
	}
}

func TestTaskEndAndNackClearGateHeldState(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local"})
	c := dial(t, s)
	handshake(t, c, baseSession())
	ss := sessionOf(t, s)
	var gate string
	for i := 0; i < 200; i++ {
		ss.mu.Lock()
		gate = ss.gateHandle
		ss.mu.Unlock()
		if gate != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if gate == "" {
		t.Fatal("session has no gate")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hold := map[string]any{"verb": "hold", "args": map[string]any{"key": "control", "modifier": true}}
	checkW := map[string]any{"verb": "press", "args": map[string]any{"keys": []string{"w"}}}
	seed := func() {
		t.Helper()
		if _, err := s.cfg.Brain.GateCommit(ctx, gate, hold); err != nil {
			t.Fatal(err)
		}
		gr, err := s.cfg.Brain.GateCheck(ctx, gate, checkW, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(gr.Held) == 0 {
			t.Fatal("seat gate: held set is empty")
		}
	}
	assertClear := func(round string) {
		t.Helper()
		gr, err := s.cfg.Brain.GateCheck(ctx, gate, checkW, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(gr.Held) != 0 {
			t.Fatalf("%s: gate still holds %v", round, gr.Held)
		}
		ss.mu.Lock()
		got := append([]string(nil), ss.state.Held...)
		ss.mu.Unlock()
		if len(got) != 0 {
			t.Fatalf("%s: stored client held = %v, want empty", round, got)
		}
	}
	// finishTaskOutcome must clear both the gate's committed hold and the
	// stored client report when the task slot ends.
	seed()
	ss.mu.Lock()
	ss.state.Held = []string{"control"}
	ss.mu.Unlock()
	task := s.newTask("held task", "user")
	ss.mu.Lock()
	ss.currentTask = task.TaskID
	ss.busy = true
	ss.mu.Unlock()
	ss.finishTaskOutcome(task.TaskID, "done", "", "")
	assertClear("task end")
	// A user-input NACK means the client let go of everything.
	seed()
	ss.mu.Lock()
	ss.state.Held = []string{"control"}
	ss.mu.Unlock()
	writeEnv(t, c, protocol.InputNack, protocol.InputNackData{Scope: "user-input", Released: []string{"control"}})
	deadline := time.Now().Add(time.Second)
	for {
		gr, err := s.cfg.Brain.GateCheck(ctx, gate, checkW, nil)
		if err != nil {
			t.Fatal(err)
		}
		ss.mu.Lock()
		held := append([]string(nil), ss.state.Held...)
		ss.mu.Unlock()
		if len(gr.Held) == 0 && len(held) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("NACK left gate held=%v, client held=%v", gr.Held, held)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
