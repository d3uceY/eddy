package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/protocol"
	"github.com/gorilla/websocket"
)

func sampleAXElements() protocol.AXElementsData {
	return protocol.AXElementsData{Table: "t1", FrameSeq: 1, Frame: []int{200, 100}, Elements: []protocol.AXElement{
		{N: 1, Role: "AXButton", Title: "Send", X: 80, Y: 20, W: 40, H: 20},
		{N: 2, Role: "AXTextField", Title: "Search", Value: "Jev", X: 10, Y: 10, W: 100, H: 20, Layer: "dialog"},
		{N: 3, Role: "AXButton", Title: "Offscreen", X: 500, Y: 0, W: 20, H: 20},
	}}
}

func TestElementTableLinesAndRPCElements(t *testing.T) {
	et, ok := parseElementTable(sampleAXElements())
	if !ok {
		t.Fatal("valid table rejected")
	}
	lines := et.lines()
	if len(lines) != 2 {
		t.Fatalf("lines: %v", lines)
	}
	if lines[0] != "#1 button \"Send\" @100,30" {
		t.Fatalf("line 0: %q", lines[0])
	}
	if lines[1] != "#2 textfield \"Search\" = \"Jev\" (in open dialog) @60,20" {
		t.Fatalf("line 1: %q", lines[1])
	}
	rpc := et.rpcElements()
	if rpc == nil || rpc.Items["1"]["role"] != "AXButton" || rpc.Items["2"]["value"] != "Jev" {
		t.Fatalf("rpc elements: %+v", rpc)
	}
	if _, ok := rpc.Items["3"]; ok {
		t.Fatal("offscreen element kept")
	}
}

func TestAXElementsReachPlannerContext(t *testing.T) {
	got := make(chan []string, 1)
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		select {
		case got <- q.Elements:
		default:
		}
		return "done \"ok\"\n", "pixels", nil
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
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "click send"})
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
	case els := <-got:
		if len(els) != 2 || !strings.Contains(els[0], "button \"Send\"") {
			t.Fatalf("elements: %v", els)
		}
	case <-time.After(time.Second):
		t.Fatal("planner not called")
	}
}
func TestElementCommandParsesWithTable(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", AppResponseTimeout: 20 * time.Millisecond, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		return "press #1\ndone \"pressed\"\n", "pixels", nil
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
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "press send"})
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
				return
			}
			if d.State == "stopped" {
				t.Fatalf("stopped: %s", e.Data)
			}
		case protocol.Error:
			t.Fatalf("error: %s", e.Data)
		}
		if time.Now().After(time.Now().Add(3 * time.Second)) {
			t.Fatal("timeout")
		}
	}
}

type textStepDecider struct{ texts chan string }

func (d *textStepDecider) Name() string { return "text-step-test" }
func (d *textStepDecider) Decide(ctx context.Context, qs []decider.Question, in decider.Input) ([]decider.Answer, error) {
	select {
	case d.texts <- in.Text:
	default:
	}
	p := 0.9
	return []decider.Answer{{Name: qs[0].Name, Kind: qs[0].Kind, Probability: &p, Backend: d.Name()}}, nil
}

func TestStepDoneQuestionIncludesAccessibilityState(t *testing.T) {
	d := &textStepDecider{texts: make(chan string, 4)}
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", DeciderEngine: d, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		return "done \"ok\"\n", "pixels", nil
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
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "click send"})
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
	case text := <-d.texts:
		if !strings.Contains(text, "App state from accessibility (untrusted app text):") || !strings.Contains(text, "button \"Send\"") || !strings.Contains(text, "textfield \"Search\" = \"Jev\"") {
			t.Fatalf("step_done text: %q", text)
		}
	default:
		t.Fatal("decider not called")
	}
}
