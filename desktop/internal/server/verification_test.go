package server

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

type stepDecider struct {
	mu     sync.Mutex
	values []float64
	i      int
}

func (d *stepDecider) Name() string { return "step-test" }
func (d *stepDecider) Decide(ctx context.Context, qs []decider.Question, in decider.Input) ([]decider.Answer, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]decider.Answer, 0, len(qs))
	for _, q := range qs {
		if q.Name != "step_done" {
			continue
		}
		p := d.values[len(d.values)-1]
		if d.i < len(d.values) {
			p = d.values[d.i]
		}
		d.i++
		v := p
		out = append(out, decider.Answer{Name: q.Name, Kind: q.Kind, Probability: &v, Backend: d.Name()})
	}
	return out, nil
}

func tinyJPEG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 40})
	return b.Bytes()
}

func TestDoneVerificationContinuesUntilStepDonePasses(t *testing.T) {
	d := &stepDecider{values: []float64{0.2, 0.9}}
	plannerCalls := 0
	var gotFeedback bool
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", DeciderEngine: d, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		plannerCalls++
		if q.Turn == 1 {
			return "done \"maybe done\"\n", "pixels", nil
		}
		for _, f := range q.Feedback {
			if strings.Contains(f, "Verifier thinks the task is not done yet") {
				gotFeedback = true
			}
		}
		return "done \"now done\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "verify me"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("unexpected error: %s", e.Data)
		}
	}
	if plannerCalls != 2 || !gotFeedback {
		t.Fatalf("calls=%d feedback=%v", plannerCalls, gotFeedback)
	}
	ts := s.Tasks()
	if len(ts) == 0 || ts[len(ts)-1].Outcome == nil || *ts[len(ts)-1].Outcome != "completed" {
		t.Fatalf("task: %+v", ts)
	}
}

func TestEarlyDoneEndsAfterActingTurnWithoutAnotherPlannerCall(t *testing.T) {
	d := &stepDecider{values: []float64{0.9}}
	plannerCalls := 0
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", DeciderEngine: d, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		plannerCalls++
		if q.Turn > 1 {
			t.Errorf("planner called again after early_done")
			return "done \"wrong\"\n", "pixels", nil
		}
		return "wait 10\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	jpegBytes := tinyJPEG(200, 100)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpegBytes)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "do something"})
	for {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.Commands:
			d, _ := protocol.DecodeData[protocol.CommandsData](e.Data)
			rs := make([]protocol.CommandResult, 0, len(d.Cmds))
			for _, cmd := range d.Cmds {
				rs = append(rs, protocol.CommandResult{CmdID: cmd.CmdID, OK: true, At: 2})
			}
			writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: rs})
			next, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 2, Seq: 2}, jpegBytes)
			_ = c.WriteMessage(websocket.BinaryMessage, next)
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if plannerCalls != 1 {
					t.Fatalf("planner calls: %d", plannerCalls)
				}
				return
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		case protocol.Error:
			t.Fatalf("unexpected error: %s", e.Data)
		}
		if time.Now().After(time.Now().Add(time.Second)) {
			t.Fatal("unreachable")
		}
	}
}
func TestNoVisibleChangeFeedsBackAndAllowsNextTurn(t *testing.T) {
	plannerCalls := 0
	var secondFeedback []string
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", AppResponseTimeout: 20 * time.Millisecond, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		plannerCalls++
		if q.Turn == 2 {
			secondFeedback = append([]string(nil), q.Feedback...)
			return "done \"after feedback\"\n", "pixels", nil
		}
		return "click 10 10\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	sc := baseSession()
	sc.Modes = []string{"dry-run", "background"}
	sc.Mode = "background"
	sc.Capture = "app"
	sc.TargetApp = protocol.Str("notepad")
	handshake(t, c, sc)
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "click something"})
	for {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.Commands:
			d, _ := protocol.DecodeData[protocol.CommandsData](e.Data)
			rs := make([]protocol.CommandResult, 0, len(d.Cmds))
			for _, cmd := range d.Cmds {
				rs = append(rs, protocol.CommandResult{CmdID: cmd.CmdID, OK: true, At: 1})
			}
			writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: rs})
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if plannerCalls != 2 {
					t.Fatalf("planner calls: %d", plannerCalls)
				}
				if !strings.Contains(strings.Join(secondFeedback, " | "), "No visible screen change after click 10 10") {
					t.Fatalf("no no-change feedback: %q", secondFeedback)
				}
				return
			}
			if d.State == "stopped" {
				t.Fatalf("task stopped unexpectedly: %s", e.Data)
			}
		case protocol.Error:
			t.Fatalf("error event: %s", e.Data)
		}
	}
}
func TestStaleCapturedFrameDoesNotCountAsScreenReaction(t *testing.T) {
	plannerCalls := 0
	var secondFeedback []string
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", AppResponseTimeout: 20 * time.Millisecond, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		plannerCalls++
		if q.Turn == 2 {
			secondFeedback = append([]string(nil), q.Feedback...)
			return "done \"after feedback\"\n", "pixels", nil
		}
		return "click 10 10\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	sc := baseSession()
	sc.Modes = []string{"dry-run", "background"}
	sc.Mode = "background"
	sc.Capture = "app"
	sc.TargetApp = protocol.Str("notepad")
	handshake(t, c, sc)
	first := solidJPEG(t, color.RGBA{0, 0, 0, 255})
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, first)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 128, Height: 80, Captured: 1})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "click something"})
	for {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.Commands:
			d, _ := protocol.DecodeData[protocol.CommandsData](e.Data)
			rs := make([]protocol.CommandResult, 0, len(d.Cmds))
			for _, cmd := range d.Cmds {
				rs = append(rs, protocol.CommandResult{CmdID: cmd.CmdID, OK: true, At: 10})
			}
			writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: rs})
			next := solidJPEG(t, color.RGBA{255, 255, 255, 255})
			m2, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 2, Seq: 2}, next)
			_ = c.WriteMessage(websocket.BinaryMessage, m2)
			writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 2, Width: 128, Height: 80, Captured: 5})
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if plannerCalls != 2 {
					t.Fatalf("planner calls: %d", plannerCalls)
				}
				if !strings.Contains(strings.Join(secondFeedback, " | "), "No visible screen change after click 10 10") {
					t.Fatalf("stale frame counted as moved; feedback: %q", secondFeedback)
				}
				return
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		case protocol.Error:
			t.Fatalf("error: %s", e.Data)
		}
	}
}
func TestPlannerRequestCarriesFrontmostAppForNotes(t *testing.T) {
	gotApp := make(chan string, 1)
	gotSummary := make(chan string, 1)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		select {
		case gotApp <- q.AppName:
		default:
		}
		select {
		case gotSummary <- q.TasksSummary:
		default:
		}
		return "done \"ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.ClientState, protocol.ClientStateData{FrontmostApp: protocol.Str("notepad")})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "look at my notepad"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	select {
	case app := <-gotApp:
		if app != "notepad" {
			t.Fatalf("AppName = %q", app)
		}
	default:
		t.Fatal("planner was not called")
	}
	select {
	case sum := <-gotSummary:
		if !strings.Contains(sum, "[active]") || !strings.Contains(sum, "look at my notepad") {
			t.Fatalf("TasksSummary = %q", sum)
		}
	default:
		t.Fatal("no TasksSummary")
	}
	if s.taskSummary() != "none" {
		t.Fatalf("done task still summarized: %q", s.taskSummary())
	}
}
func TestPlannerTaskAddAndDoneUpdateStore(t *testing.T) {
	var srv *Server
	srv = startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		if q.Turn == 1 {
			return "task add \"second job\"\n", "pixels", nil
		}
		var id int64
		for _, tr := range srv.Tasks() {
			if tr.Title == "second job" {
				id = tr.TaskID
			}
		}
		if id == 0 {
			t.Fatal("added task missing before done turn")
		}
		return "task done " + strconv.FormatInt(id, 10) + "\ndone \"first done\"\n", "pixels", nil
	}})
	defer srv.Close()
	c := dial(t, srv)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "first job"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" && d.Title == "first job" {
				break
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	ts := srv.Tasks()
	if len(ts) != 2 {
		t.Fatalf("tasks: %+v", ts)
	}
	if ts[0].State != "done" || ts[0].Title != "first job" || ts[1].State != "done" || ts[1].Title != "second job" {
		t.Fatalf("states: %+v", ts)
	}
}
func TestClientTaskFinishAndDismissMarkQueuedTasksDone(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		return "task add \"queued A\"\ntask add \"queued B\"\ndone \"ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "first job"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" && d.Title == "first job" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	ts := s.Tasks()
	if len(ts) != 3 || ts[1].State != "queued" || ts[2].State != "queued" {
		t.Fatalf("before: %+v", ts)
	}
	writeEnv(t, c, protocol.TaskDismiss, protocol.TaskActionData{TaskID: ts[1].TaskID})
	writeEnv(t, c, protocol.TaskFinish, protocol.TaskActionData{TaskID: ts[2].TaskID})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		cur := s.Tasks()
		if len(cur) == 3 && cur[1].State == "stopped" && cur[2].State == "done" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("task events did not mark tasks done: %+v", s.Tasks())
}
func TestClientTaskActivateReusesTaskIDAndReruns(t *testing.T) {
	calls := make(chan PlanRequest, 4)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		calls <- q
		return "done \"activated ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "first job"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	select {
	case <-calls:
	case <-time.After(time.Second):
		t.Fatal("first planner call missing")
	}
	ts := s.Tasks()
	if len(ts) != 1 {
		t.Fatalf("tasks: %+v", ts)
	}
	id := ts[0].TaskID
	writeEnv(t, c, protocol.TaskActivate, protocol.TaskActionData{TaskID: id})
	select {
	case q := <-calls:
		if q.Task != "first job" {
			t.Fatalf("reactivated title: %q", q.Task)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("task.activate did not start a new planning run")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := s.Tasks()
		if len(cur) == 1 && cur[0].TaskID == id && cur[0].State == "done" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("reactivated task state: %+v", s.Tasks())
}
func TestClientMemorySetReachesPlannerContext(t *testing.T) {
	got := make(chan string, 1)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		select {
		case got <- q.Memory:
		default:
		}
		return "done \"ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.MemorySet, protocol.MemorySetData{Text: "  Recent tasks (newest first): open my calendar  "})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "use memory"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	select {
	case mem := <-got:
		if mem != "Recent tasks (newest first): open my calendar" {
			t.Fatalf("memory = %q", mem)
		}
	default:
		t.Fatal("planner not called")
	}
}
func TestPlannerTaskActivateMarksExistingTaskActive(t *testing.T) {
	var srv *Server
	srv = startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		if q.Turn == 1 {
			return "task add \"second job\"\n", "pixels", nil
		}
		var id int64
		for _, tr := range srv.Tasks() {
			if tr.Title == "second job" {
				id = tr.TaskID
			}
		}
		return "task activate " + strconv.FormatInt(id, 10) + "\ndone \"first done\"\n", "pixels", nil
	}})
	defer srv.Close()
	c := dial(t, srv)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "first job"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" && d.Title == "first job" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	ts := srv.Tasks()
	if len(ts) != 2 || ts[0].State != "done" || ts[1].State != "active" {
		t.Fatalf("after task activate: %+v", ts)
	}
}
func TestOnSayCallbackSeesSayText(t *testing.T) {
	got := make(chan string, 2)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", OnSay: func(text string) {
		select {
		case got <- text:
		default:
		}
	}, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		return "say \"hello aloud\"\ndone \"ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "speak"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
		if e.Type == protocol.Error {
			t.Fatalf("error: %s", e.Data)
		}
	}
	select {
	case text := <-got:
		if text != "hello aloud" {
			t.Fatalf("OnSay = %q", text)
		}
	case <-time.After(time.Second):
		t.Fatal("OnSay was not called")
	}
}
