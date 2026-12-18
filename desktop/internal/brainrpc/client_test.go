package brainrpc

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sidecar(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("EDDY_BRAIN_RS"); p != "" {
		return p
	}
	root, _ := filepath.Abs("../..")
	for _, rel := range []string{"clients/target/debug/eddy-brain-rs.exe", "clients/target/debug/eddy-brain-rs"} {
		p := filepath.Join(root, "..", rel)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if out, err := exec.Command("cargo", "build", "-p", "eddy-brain-rs", "--manifest-path", filepath.Join(root, "..", "clients", "Cargo.toml")).CombinedOutput(); err != nil {
		t.Skipf("Rust sidecar is not built: %v\n%s", err, out)
	}
	p := filepath.Join(root, "..", "clients", "target", "debug", "eddy-brain-rs.exe")
	if _, err := os.Stat(p); err != nil {
		p = strings.TrimSuffix(p, ".exe")
	}
	return p
}

func start(t *testing.T) (*Client, context.Context) {
	t.Helper()
	c, err := Start(Options{Path: sidecar(t)})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(func() { cancel(); _ = c.Close() })
	return c, ctx
}

func TestPingParseAndStreamAcrossTheProcessBoundary(t *testing.T) {
	c, ctx := start(t)
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	w, h := 100, 100
	idx := 0
	p, err := c.ParseLine(ctx, "click 10 20", ParseOptions{Width: &w, Height: &h, Index: idx})
	if err != nil {
		t.Fatal(err)
	}
	if p == nil || p.Verb != "click" || string(p.Args["x"]) != "10" {
		t.Fatalf("parse: %+v", p)
	}
	if p, _ := c.ParseLine(ctx, "Just some prose", ParseOptions{}); p != nil {
		t.Fatalf("prose parsed: %+v", p)
	}
	bad, _ := c.ParseLine(ctx, "wait 999999", ParseOptions{})
	if bad == nil || !bad.Rejected || bad.Reason == "" {
		t.Fatalf("rejected: %+v", bad)
	}

	hnd, err := c.NewStream(ctx, StreamOptions{Width: &w, Height: &h})
	if err != nil {
		t.Fatal(err)
	}
	chunk, err := c.Feed(ctx, hnd, "click 10 2")
	if err != nil {
		t.Fatal(err)
	}
	if len(chunk.Items) != 0 || chunk.Buffer != "click 10 2" {
		t.Fatalf("partial chunk: %+v", chunk)
	}
	chunk, err = c.Feed(ctx, hnd, "0\ntype \"hi\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(chunk.Items) != 2 || chunk.Items[0].Verb != "click" || string(chunk.Items[1].Args["text"]) != "\"hi\"" {
		t.Fatalf("complete: %+v", chunk)
	}
	if err := c.DropStream(ctx, hnd); err != nil {
		t.Fatal(err)
	}
}

func TestGateSidecarRules(t *testing.T) {
	c, ctx := start(t)
	hnd, err := c.NewGate(ctx, GateOptions{Platform: "windows", Confirmations: true})
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.GateCheck(ctx, hnd, map[string]any{"verb": "type", "args": map[string]any{"text": "rm -rf /"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict == nil || r.Verdict.Action != "deny" {
		t.Fatalf("verdict: %+v", r)
	}
	r, _ = c.GateCheck(ctx, hnd, map[string]any{"verb": "press", "args": map[string]any{"keys": []string{"control", "w"}}}, nil)
	if r.Verdict == nil || r.Verdict.Action != "confirm" || r.Closes == nil {
		t.Fatalf("close: %+v", r)
	}
	hr, _ := c.NewGate(ctx, GateOptions{Platform: "windows", Confirmations: false})
	if hr == "" {
		t.Fatal("no gate handle")
	}
	r, _ = c.GateCheck(ctx, hr, map[string]any{"verb": "press", "args": map[string]any{"keys": []string{"control", "w"}}}, nil)
	if r.WithoutConfirmations == nil || r.WithoutConfirmations.Action != "confirm" {
		t.Fatalf("close still asks: %+v", r.WithoutConfirmations)
	}

	// Elements and gate inputs survive real JSON, not only in-process values.
	els := &Elements{Table: "t1", Items: map[string]map[string]any{"1": {"role": "AXButton", "title": "OK", "x": 0, "y": 0, "w": 10, "h": 10}}}
	p, err := c.ParseLine(ctx, "press #1", ParseOptions{Elements: els})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil || back["verb"] != "el_press" {
		t.Fatalf("element: %s %v", b, err)
	}
}
