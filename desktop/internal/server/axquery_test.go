package server

import (
	"context"
	"strings"
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
	"github.com/gorilla/websocket"
)

func TestInspectQueriesAXAndAddsFocusedFeedback(t *testing.T) {
	var secondFeedback []string
	calls := 0
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Planner: func(ctx context.Context, q PlanRequest) (string, string, error) {
		calls++
		if calls == 1 {
			return "inspect 20 10 100 40\n", "pixels", nil
		}
		secondFeedback = append([]string(nil), q.Feedback...)
		return "done \"looked\"\n", "pixels", nil
	}})
	defer s.Close()
	c := dial(t, s)
	sc := baseSession()
	sc.Capabilities = append(sc.Capabilities, "ax.query")
	handshake(t, c, sc)
	jpg := tinyJPEG(200, 100)
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, jpg)
	_ = c.WriteMessage(websocket.BinaryMessage, msg)
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 200, Height: 100})
	writeEnv(t, c, protocol.InputTextAppend, protocol.InputTextAppendData{Text: "look at send"})
	for {
		e := readEnv(t, c)
		switch e.Type {
		case protocol.AXQuery:
			d, _ := protocol.DecodeData[protocol.AXQueryData](e.Data)
			if d.QueryID == "" {
				t.Fatal("ax.query has no query id")
			}
			writeEnv(t, c, protocol.AXResult, protocol.AXResultData{QueryID: d.QueryID, Frame: []int{200, 100}, Elements: []protocol.AXElement{{N: 1, Role: "AXButton", Title: "Send", X: 60, Y: 20, W: 40, H: 40}}})
		case protocol.TaskUpdated:
			d, _ := protocol.DecodeData[protocol.Task](e.Data)
			if d.State == "done" {
				if len(secondFeedback) == 0 {
					t.Fatal("second planner got no feedback")
				}
				joined := strings.Join(secondFeedback, " | ")
				if !strings.Contains(joined, "AX at inspect (20, 10, 120, 50) center: button \"Send\"") {
					t.Fatalf("feedback: %q", secondFeedback)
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
