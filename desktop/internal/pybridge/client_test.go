package pybridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func bundledPython(t *testing.T) (string, string) {
	t.Helper()
	base, _ := filepath.Abs("../..")
	python := filepath.Join(base, "bundled", "python", "python.exe")
	script := filepath.Join(base, "bundled", "python", "eddy_pybridge.py")
	if _, err := os.Stat(python); err != nil {
		t.Skipf("bundled Python not built: %v", err)
	}
	return python, script
}

func TestPythonBridgePingAndFakePlanner(t *testing.T) {
	py, script := bundledPython(t)
	c, err := Start(py, script, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	res, err := c.Plan(ctx, PlanRequest{Provider: "fake:demo", Task: "do the demo", Mode: "dry-run", Width: 200, Height: 100, JPEG: []byte{0xff, 0xd8, 0xff, 0xd9}, AppName: "notepad", AppNotes: []string{"Keep line breaks simple"}, Memory: "Recent tasks (newest first): open my calendar", TasksSummary: "#1 [active] do the demo"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "move 100 50") || !strings.Contains(res.Text, "done \"dry run finished") {
		t.Fatalf("fake plan: %q", res.Text)
	}
	if res.Space != "pixels" {
		t.Fatalf("space: %q", res.Space)
	}

	// A provider error must be a tool-level error, and the bridge stays alive.
	if _, err := c.Plan(ctx, PlanRequest{Provider: "unknown:x", Task: "x", Mode: "dry-run", Width: 10, Height: 10}); err == nil {
		t.Fatal("unknown provider accepted")
	}
	if _, err := c.Plan(ctx, PlanRequest{Provider: "fake:demo", Task: "zoom", Mode: "dry-run", Width: 200, Height: 100, FrameSeq: 2, ZoomImages: [][]byte{{0xff, 0xd8, 0xff, 0xd9}}, ZoomLabels: []string{"inspect (0, 0, 100, 50)"}}); err != nil {
		t.Fatalf("zoom plan: %v", err)
	}
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("bridge died after an error: %v", err)
	}
}
func TestPythonChatBridgeUsesProviderAdapters(t *testing.T) {
	py, script := bundledPython(t)
	c, err := Start(py, script, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	text, err := c.Chat(ctx, ChatRequest{Provider: "fake:demo", Messages: []ChatMessage{{Role: "system", Content: "instructions"}, {Role: "user", Content: "hello"}}, MaxTokens: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "done \"dry run finished") {
		t.Fatalf("chat text: %q", text)
	}
}
