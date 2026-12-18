package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestPythonPlannerCallbackFeedsRustStreamAndGate(t *testing.T) {
	var gotMode, gotProvider, gotTask, gotLang string
	var gotW, gotH int
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Language: "es", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		gotMode, gotProvider, gotTask, gotLang, gotW, gotH = q.Mode, q.Provider, q.Task, q.Language, q.Frame.Width, q.Frame.Height
		return "say \"from the Python planner\"\ndone \"bridged ok\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "bridge this"})
	sawSay, sawDone := false, false
	for !sawDone {
		e := readEnv(t, c)
		if e.Type == protocol.Say {
			d, _ := protocol.DecodeData[protocol.SayData](e.Data)
			if d.Text == "from the Python planner" {
				sawSay = true
			}
		}
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				sawDone = true
			}
		}
	}
	if !sawSay {
		t.Fatal("planner text did not pass through the Rust parser to say")
	}
	if gotMode != "dry-run" || gotProvider != "fake:demo" || gotTask != "bridge this" || gotLang != "es" {
		t.Fatalf("planner request: %s %s %s %s", gotMode, gotProvider, gotTask, gotLang)
	}
	if gotW != 1280 || gotH != 720 {
		t.Fatalf("default frame: %dx%d", gotW, gotH)
	}
	if ts := s.Tasks(); len(ts) == 0 || !strings.Contains(strings.Join(ts[len(ts)-1].Notes, " "), "bridged ok") {
		t.Fatalf("task notes: %+v", ts)
	}
}
func TestPlannerLoopContinuesWithTurnContext(t *testing.T) {
	var turns []int
	var secondFeedback []string
	var maxTurns int
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		turns = append(turns, q.Turn)
		maxTurns = q.MaxTurns
		if q.Turn == 1 {
			return "note \"first turn\"\n", "pixels", nil
		}
		secondFeedback = append([]string(nil), q.Feedback...)
		return "done \"second turn finished\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "two turns"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
	}
	if len(turns) != 2 || turns[0] != 1 || turns[1] != 2 {
		t.Fatalf("turns: %v", turns)
	}
	if maxTurns != 6 {
		t.Fatalf("max turns: %d", maxTurns)
	}
	if len(secondFeedback) == 0 {
		t.Fatal("second turn got no feedback about the empty first turn")
	}
	if ts := s.Tasks(); len(ts) == 0 || ts[len(ts)-1].Outcome == nil || *ts[len(ts)-1].Outcome != "completed" {
		t.Fatalf("task: %+v", ts)
	}
}

func TestSayOnlyTurnIsNeedsInput(t *testing.T) {
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		return "say \"Which account should I use?\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "do something ambiguous"})
	for {
		e := readEnv(t, c)
		if e.Type == protocol.TaskUpdated {
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				break
			}
		}
	}
	ts := s.Tasks()
	if len(ts) == 0 || ts[len(ts)-1].Outcome == nil || *ts[len(ts)-1].Outcome != "needs_input" {
		t.Fatalf("task outcome: %+v", ts)
	}
}
func TestRepeatedActionsWarnThenBecomeStuckWithoutAThirdSend(t *testing.T) {
	plannerCalls := 0
	var thirdFeedback []string
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", AppResponseTimeout: 20 * time.Millisecond, Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		plannerCalls++
		if q.Turn == 3 {
			thirdFeedback = append([]string(nil), q.Feedback...)
		}
		return "type \"hi\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	handshake(t, c, baseSession())
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "repeat test"})
	commands := 0
	var gotStuck bool
	for !gotStuck {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.Commands:
			d, _ := protocol.DecodeData[protocol.CommandsData](e.Data)
			commands += len(d.Cmds)
			rs := make([]protocol.CommandResult, 0, len(d.Cmds))
			for _, cmd := range d.Cmds {
				rs = append(rs, protocol.CommandResult{CmdID: cmd.CmdID, OK: true, At: 1})
			}
			writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: rs})
		case protocol.Error:
			d, _ := protocol.DecodeData[protocol.ErrorData](e.Data)
			if d.Code != "stuck" || !strings.Contains(d.Message, "skipped a third attempt") {
				t.Fatalf("error: %+v", d)
			}
			gotStuck = true
		}
	}
	if commands != 2 {
		t.Fatalf("got %d commands, want the repeated action sent only twice", commands)
	}
	if plannerCalls != 3 {
		t.Fatalf("planner calls: %d", plannerCalls)
	}
	joined := strings.Join(thirdFeedback, " | ")
	if !strings.Contains(joined, "You wrote exactly the same actions as last turn") {
		t.Fatalf("no repeat warning in feedback: %q", joined)
	}
	ts := s.Tasks()
	if len(ts) == 0 || ts[len(ts)-1].State != "stopped" || ts[len(ts)-1].Outcome == nil || *ts[len(ts)-1].Outcome != "stopped" {
		t.Fatalf("task: %+v", ts)
	}
}
