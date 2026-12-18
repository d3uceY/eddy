package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The existing Rust Windows client is the system-level capture/input half of
// the architecture. This test drives it against the Go brain + Rust sidecar
// with --fake (so it captures and controls nothing), proving the protocol
// still matches after the brain was ported.
func TestRustWindowsClientFakeRunAgainstGoBrain(t *testing.T) {
	exe := filepath.Join("..", "..", "..", "clients", "target", "debug", "eddy-windows.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("eddy-windows is not built; cargo build -p eddy-windows")
	}
	s := startTestServer(t, Config{OwnerToken: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Provider: "fake:demo", Decider: "local"})
	url := s.URL()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--fake", "--brain", url, "--mode", "dry-run", "--text", "do the demo", "--seconds", "20")
	cmd.Env = append(os.Environ(), "EDDY_OWNER_TOKEN="+s.cfg.OwnerToken, "EDDY_OWNER_BRAIN="+url)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Rust Windows client failed: %v\n%s", err, out)
	}
	txt := string(out)
	if !strings.Contains(txt, "say: dry run finished") {
		t.Fatalf("no demo completion in client output:\n%s", txt)
	}
	ts := s.Tasks()
	if len(ts) == 0 || ts[len(ts)-1].State != "done" {
		t.Fatalf("tasks: %+v\n%s", ts, txt)
	}
	if s.SessionCount() != 0 {
		t.Fatalf("client did not disconnect: %d", s.SessionCount())
	}
}
