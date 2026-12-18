package control

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
	"github.com/d3uceY/eddy/desktop/internal/demoagent"
	"github.com/d3uceY/eddy/desktop/internal/server"
)

func startServer(t *testing.T) *server.Server {
	t.Helper()
	p, _ := filepath.Abs("../../bundled/eddy-brain-rs.exe")
	if _, err := os.Stat(p); err != nil {
		t.Skipf("Rust sidecar not built: %v", err)
	}
	brain, err := brainrpc.Start(brainrpc.Options{Path: p})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = brain.Close() })
	s := server.New(server.Config{Addr: "127.0.0.1:0", Provider: "fake:demo", Decider: "local", Brain: brain, ConfirmSeconds: 1, CommandTimeout: 5 * time.Second, TaskTimeout: 30 * time.Second})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = (&demoagent.Agent{URL: s.URL()}).Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := s.Observe(context.Background()); err == nil {
			return s
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatal("demo agent did not connect")
	return nil
}

func TestControlBridgeDrivesRunningServer(t *testing.T) {
	s := startServer(t)
	path := filepath.Join(t.TempDir(), "control.json")
	svc, err := Serve(s, path)
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	info, err := ReadInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(info)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	rc := RemoteController{C: c}
	o, err := rc.Observe(ctx)
	if err != nil || len(o.JPEG) == 0 || o.Seq == 0 {
		t.Fatalf("observe: %+v %v", o, err)
	}
	task, err := rc.RunTask(ctx, "do the demo", "dry-run", "", "")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		got, err := rc.TaskStatus(ctx, task.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State == "done" {
			if got.Outcome == nil || *got.Outcome != "completed" {
				t.Fatalf("outcome: %+v", got)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("task never completed: %+v", got)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if len(rc.Tasks(ctx)) == 0 {
		t.Fatal("no tasks over control")
	}
	if err := rc.SetMode(ctx, "dry-run"); err != nil {
		t.Fatal(err)
	}
	_ = rc.Stop(ctx)
	// A wrong token must be refused with 401.
	bad := NewClient(Info{Port: info.Port, Token: "00000000000000000000000000000000"})
	if err := bad.Ping(ctx); err == nil {
		t.Fatal("wrong token accepted")
	}
	svc.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("control file not removed: %v", err)
	}
}
