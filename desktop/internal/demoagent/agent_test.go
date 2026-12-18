package demoagent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/server"
)

func TestDemoAgentKeepsADemoSessionAlive(t *testing.T) {
	p := os.Getenv("EDDY_BRAIN_RS")
	if p == "" {
		p = filepath.Join("..", "..", "..", "clients", "target", "debug", "eddy-brain-rs.exe")
	}
	if _, err := os.Stat(p); err != nil {
		if _, err := os.Stat(strings.TrimSuffix(p, ".exe")); err == nil {
			p = strings.TrimSuffix(p, ".exe")
		} else if out, e := exec.Command("cargo", "build", "-p", "eddy-brain-rs", "--manifest-path", filepath.Join("..", "..", "..", "clients", "Cargo.toml")).CombinedOutput(); e != nil {
			t.Skipf("Rust sidecar not built: %v\n%s", e, out)
		} else {
			p = strings.TrimSuffix(p, ".exe")
		}
	}
	brain, err := brainrpc.Start(brainrpc.Options{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	defer brain.Close()
	s := server.New(server.Config{Addr: "127.0.0.1:0", Provider: "fake:demo", Decider: "local", Brain: brain, ConfirmSeconds: 1, CommandTimeout: 5 * time.Second, TaskTimeout: 20 * time.Second})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = (&Agent{URL: s.URL()}).Run(ctx) }()
	deadline := time.Now().Add(8 * time.Second)
	var obs server.ObserveResult
	for time.Now().Before(deadline) {
		obs, err = s.Observe(context.Background())
		if err == nil {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("demo agent never connected: %v", err)
	}
	if obs.Seq == 0 || len(obs.JPEG) == 0 || obs.Mode != "dry-run" {
		t.Fatalf("observe: %+v", obs)
	}
	if s.SessionCount() != 1 {
		t.Fatalf("sessions: %d", s.SessionCount())
	}

	task, err := s.RunTask(context.Background(), "do it", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		ts := s.Tasks()
		if len(ts) > 0 && ts[len(ts)-1].State != "active" {
			if ts[len(ts)-1].State != "done" || ts[len(ts)-1].Outcome == nil || *ts[len(ts)-1].Outcome != "completed" {
				t.Fatalf("task: %+v", ts[len(ts)-1])
			}
			if task.TaskID != ts[len(ts)-1].TaskID {
				t.Fatal("task id mismatch")
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("demo task never finished")
}
