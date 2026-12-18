package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	serverpkg "github.com/mark3labs/mcp-go/server"

	"github.com/d3uceY/eddy/desktop/internal/decider"
	"github.com/d3uceY/eddy/desktop/internal/server"
)

type fakeControl struct {
	tasks                                         []server.TaskRecord
	mode                                          string
	stopped                                       bool
	lastText, lastMode, lastProvider, lastDecider string
	lastLines                                     []string
}

func (f *fakeControl) Observe(ctx context.Context) (server.ObserveResult, error) {
	return server.ObserveResult{JPEG: []byte{0xff, 0xd8, 0xff}, Seq: 4, Label: "Listening", Mode: "dry-run", Tasks: f.tasks}, nil
}
func (f *fakeControl) RunTask(ctx context.Context, text, mode, provider, d string) (server.TaskRecord, error) {
	f.lastText, f.lastMode, f.lastProvider, f.lastDecider = text, mode, provider, d
	t := server.TaskRecord{TaskID: 42, Title: text, State: "active", Origin: "model", Notes: []string{}}
	f.tasks = append(f.tasks, t)
	return t, nil
}
func (f *fakeControl) TaskStatus(ctx context.Context, id int64) (server.TaskRecord, error) {
	for _, t := range f.tasks {
		if t.TaskID == id {
			return t, nil
		}
	}
	return server.TaskRecord{}, fmt.Errorf("unknown task")
}
func (f *fakeControl) Tasks(ctx context.Context) []server.TaskRecord { return f.tasks }
func (f *fakeControl) Act(ctx context.Context, lines []string) ([]string, error) {
	f.lastLines = lines
	return lines, nil
}
func (f *fakeControl) Decide(ctx context.Context, qs []decider.Question) ([]decider.Answer, error) {
	return decider.Local{}.Decide(ctx, qs, decider.Input{Text: "send the email"})
}
func (f *fakeControl) Stop(ctx context.Context) error { f.stopped = true; return nil }
func (f *fakeControl) SetMode(ctx context.Context, mode string) error {
	if mode == "drive" {
		return fmt.Errorf("drive requires explicit app consent")
	}
	f.mode = mode
	return nil
}

func call(t *testing.T, s *mcpserverT, method string, params any) map[string]any {
	t.Helper()
	req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		req["params"] = params
	}
	b, _ := json.Marshal(req)
	resp := s.HandleMessage(context.Background(), b)
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

type mcpserverT = serverpkg.MCPServer

func TestToolNamesAndSchema(t *testing.T) {
	s := New(&fakeControl{})
	m := call(t, s, "tools/list", map[string]any{})
	result, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("tools/list: %v", m)
	}
	tools, _ := result["tools"].([]any)
	got := map[string]bool{}
	for _, it := range tools {
		got[it.(map[string]any)["name"].(string)] = true
	}
	want := []string{"eddy_observe", "eddy_run_task", "eddy_task_status", "eddy_tasks", "eddy_act", "eddy_point", "eddy_decide", "eddy_stop", "eddy_set_mode"}
	if len(tools) != len(want) {
		t.Fatalf("got %d tools: %v", len(tools), got)
	}
	for _, w := range want {
		if !got[w] {
			t.Errorf("missing tool %s", w)
		}
	}
}

func TestEveryToolReachesTheController(t *testing.T) {
	f := &fakeControl{}
	s := New(f)
	m := call(t, s, "tools/call", map[string]any{"name": "eddy_run_task", "arguments": map[string]any{"text": "do it", "mode": "dry-run", "provider": "fake:demo", "decider": "local"}})
	res := m["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("run_task error: %v", res)
	}
	if f.lastText != "do it" || f.lastMode != "dry-run" || f.lastProvider != "fake:demo" || f.lastDecider != "local" {
		t.Fatalf("controller args: %+v", f)
	}
	if !strings.Contains(fmt.Sprint(res), "task_id") {
		t.Fatalf("result has no task: %v", res)
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_task_status", "arguments": map[string]any{"id": 42}})
	if m["result"].(map[string]any)["isError"] == true {
		t.Fatalf("task_status: %v", m)
	}
	m = call(t, s, "tools/call", map[string]any{"name": "eddy_task_status", "arguments": map[string]any{"id": 99}})
	if m["result"].(map[string]any)["isError"] != true {
		t.Fatalf("unknown task should be a tool error: %v", m)
	}
	m = call(t, s, "tools/call", map[string]any{"name": "eddy_tasks", "arguments": map[string]any{}})
	if m["result"].(map[string]any)["isError"] == true {
		t.Fatalf("tasks: %v", m)
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_observe", "arguments": map[string]any{}})
	res = m["result"].(map[string]any)
	content, _ := res["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("observe content: %v", res)
	}
	img := content[1].(map[string]any)
	if img["type"] != "image" || img["mimeType"] != "image/jpeg" {
		t.Fatalf("observe image: %v", img)
	}
	if img["data"] != base64.StdEncoding.EncodeToString([]byte{0xff, 0xd8, 0xff}) {
		t.Fatalf("image data: %v", img["data"])
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_act", "arguments": map[string]any{"lines": []string{"move 1 2", "click 1 2"}}})
	if m["result"].(map[string]any)["isError"] == true {
		t.Fatalf("act: %v", m)
	}
	if len(f.lastLines) != 2 {
		t.Fatalf("act lines: %v", f.lastLines)
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_point", "arguments": map[string]any{"instruction": "Click \"Apply\""}})
	if m["result"].(map[string]any)["isError"] == true {
		t.Fatalf("point: %v", m)
	}
	if len(f.lastLines) != 1 || f.lastLines[0] != "point \"Click \\\"Apply\\\"\"" {
		t.Fatalf("point line: %q", f.lastLines)
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_decide", "arguments": map[string]any{"questions": []any{map[string]any{"name": "risk", "kind": "score", "instructions": "How risky?", "levels": 5}}}})
	res = m["result"].(map[string]any)
	if res["isError"] == true {
		t.Fatalf("decide: %v", res)
	}
	if !strings.Contains(fmt.Sprint(res), "backend") || !strings.Contains(fmt.Sprint(res), "score") {
		t.Fatalf("decide result: %v", res)
	}
	m = call(t, s, "tools/call", map[string]any{"name": "eddy_decide", "arguments": map[string]any{"questions": []any{map[string]any{"name": "risk", "kind": "bogus", "instructions": "x"}}}})
	if m["result"].(map[string]any)["isError"] != true {
		t.Fatalf("invalid question accepted: %v", m)
	}

	m = call(t, s, "tools/call", map[string]any{"name": "eddy_set_mode", "arguments": map[string]any{"mode": "guide"}})
	if m["result"].(map[string]any)["isError"] == true {
		t.Fatalf("set mode: %v", m)
	}
	if f.mode != "guide" {
		t.Fatalf("mode: %q", f.mode)
	}
	m = call(t, s, "tools/call", map[string]any{"name": "eddy_stop", "arguments": map[string]any{}})
	if m["result"].(map[string]any)["isError"] == true || !f.stopped {
		t.Fatalf("stop: %v", m)
	}
}
