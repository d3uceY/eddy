package server

import (
	"context"
	"github.com/gorilla/websocket"
	"strings"
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func routineSample() protocol.RoutinesSetData {
	return protocol.RoutinesSetData{Routines: []struct {
		Name string               `json:"name"`
		Plan protocol.RoutinePlan `json:"plan"`
	}{{
		Name: "find jev",
		Plan: protocol.RoutinePlan{Request: "find jev in the browser", Target: "chrome", Steps: []protocol.RoutineStep{{Action: "plan"}}},
	}}}
}

func TestRoutineCatalogValidation(t *testing.T) {
	good := routineSample()
	if _, err := parseRoutineCatalog(good); err != nil {
		t.Fatal(err)
	}
	bad := routineSample()
	bad.Routines = append(bad.Routines, bad.Routines[0])
	if _, err := parseRoutineCatalog(bad); err == nil {
		t.Fatal("duplicate routine names accepted")
	}
	empty := routineSample()
	empty.Routines[0].Plan.Steps = nil
	if _, err := parseRoutineCatalog(empty); err == nil {
		t.Fatal("empty routine steps accepted")
	}
	typ := routineSample()
	typ.Routines[0].Plan.Steps = []protocol.RoutineStep{{Action: "type", Role: "AXTextField", Label: "Search", Word: 9}}
	if _, err := parseRoutineCatalog(typ); err == nil {
		t.Fatal("out-of-range routine word accepted")
	}
}

func TestRoutineRunNameHandsStoredRequestToPlanner(t *testing.T) {
	got := make(chan string, 1)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		select {
		case got <- q.Task:
		default:
		}
		return "done \"ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	sc := baseSession()
	sc.Capabilities = []string{"routines"}
	handshake(t, c, sc)
	writeEnv(t, c, protocol.RoutinesSet, routineSample())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "run find jev"})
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
	case title := <-got:
		if title != "find jev in the browser" {
			t.Fatalf("routine request = %q", title)
		}
	default:
		t.Fatal("planner not called")
	}
}

func TestRoutineElementReplayRunsWithoutPlanner(t *testing.T) {
	plannerCalled := make(chan struct{}, 1)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		select {
		case plannerCalled <- struct{}{}:
		default:
		}
		return "done \"planner should not run\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	sc := baseSession()
	sc.TargetApp = protocol.Str("notepad")
	sc.Capture = "app"
	handshake(t, c, sc)
	jpg := tinyJPEG(200, 100)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpg)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 200, Height: 100})
	writeEnv(t, c, protocol.AXElements, sampleAXElements())
	writeEnv(t, c, protocol.RoutinesSet, protocol.RoutinesSetData{Routines: []struct {
		Name string               `json:"name"`
		Plan protocol.RoutinePlan `json:"plan"`
	}{{Name: "press send", Plan: protocol.RoutinePlan{Request: "press send", Target: "notepad", Steps: []protocol.RoutineStep{{Action: "press", Role: "AXButton", Label: "Send"}}}}}})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "run press send"})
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
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if len(plannerCalled) != 0 {
					t.Fatal("planner ran instead of routine replay")
				}
				if ts := s.Tasks(); len(ts) != 1 || !strings.Contains(strings.Join(ts[0].Notes, " "), "Routine finished") {
					t.Fatalf("task: %+v", ts)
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
