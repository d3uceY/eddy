package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/modes"
	"github.com/d3uceY/eddy/desktop/internal/server"
	"github.com/d3uceY/eddy/desktop/internal/settings"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}
func (b *lockedBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return b.b.String() }

// findWindowsClient locates the original Rust Windows capture/input client.
// It ships inside the same executable's embedded bundle, with source-tree
// paths as a developer fallback.
func findWindowsClient() string {
	name := "eddy-windows.exe"
	if p := os.Getenv("EDDY_WINDOWS_CLIENT"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p := bundledFile(name); p != "" {
		return p
	}
	if wd, err := os.Getwd(); err == nil {
		d := wd
		for {
			for _, rel := range []string{filepath.Join("clients", "target", "release", name), filepath.Join("clients", "target", "debug", name)} {
				if st, err := os.Stat(filepath.Join(d, rel)); err == nil && !st.IsDir() {
					return filepath.Join(d, rel)
				}
			}
			parent := filepath.Dir(d)
			if parent == d {
				break
			}
			d = parent
		}
	}
	return ""
}

// submitWithRustClient is the real Windows streaming path: the existing Rust
// Windows client captures the screen (Windows.Graphics.Capture), reads UI
// Automation, posts input and runs the Escape hooks. It speaks the same v1
// WebSocket to our Go brain, so it reuses the Go sessions, gates and planner.
func (a *App) submitWithRustClient(sv *server.Server, st settings.Settings, text string) (server.TaskRecord, error) {
	exe := findWindowsClient()
	if exe == "" {
		return server.TaskRecord{}, errors.New("Rust Windows client (eddy-windows.exe) not found in the embedded bundle or source tree")
	}
	a.mu.Lock()
	url, token := a.backendURL, a.backendToken
	a.mu.Unlock()
	if url == "" || token == "" {
		return server.TaskRecord{}, errors.New("the Go brain is not ready")
	}
	spec := providerSpec(st.Provider, st.Model)
	md, ok := modes.Parse(st.Mode)
	if !ok {
		md = modes.DryRun
	}
	md = modes.Effective(md, spec, st.DriveConsent)
	if md == modes.Drive {
		return server.TaskRecord{}, errors.New("the Rust Windows client has no app consent flow for Drive yet; use dry-run, Guide, or Background in Private mode")
	}
	if md == modes.Background && (st.CaptureMode != "app" || strings.TrimSpace(st.PrivateApp) == "") {
		return server.TaskRecord{}, errors.New("Background mode needs Privacy > Share: Private mode: one app and an App to share (for example notepad)")
	}
	args := []string{"--brain", url, "--mode", string(md), "--text", text, "--seconds", "125", "--yes"}
	if p := strings.TrimSpace(st.PrivateApp); p != "" {
		args = append(args, "--private", p)
	}
	if os.Getenv("EDDY_WINDOWS_CLIENT_FAKE") == "1" {
		args = append(args, "--fake")
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "EDDY_OWNER_TOKEN="+token, "EDDY_OWNER_BRAIN="+url)
	hideConsoleWindow(cmd)
	logbuf := &lockedBuffer{}
	cmd.Stdout = logbuf
	cmd.Stderr = logbuf

	a.clientMu.Lock()
	if a.clientRunning {
		a.clientMu.Unlock()
		return server.TaskRecord{}, errors.New("a Rust Windows client task is already running")
	}
	a.clientRunning = true
	a.clientMu.Unlock()
	before := len(sv.Tasks())
	if err := cmd.Start(); err != nil {
		a.clientMu.Lock()
		a.clientRunning = false
		a.clientMu.Unlock()
		return server.TaskRecord{}, fmt.Errorf("start Rust Windows client: %w", err)
	}
	a.clientMu.Lock()
	a.clientCmd = cmd
	a.clientLog = logbuf
	a.clientMu.Unlock()
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		a.clientMu.Lock()
		if a.clientCmd == cmd {
			a.clientCmd = nil
		}
		a.clientRunning = false
		a.clientMu.Unlock()
		done <- err
	}()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if ts := sv.Tasks(); len(ts) > before {
			return ts[len(ts)-1], nil
		}
		select {
		case err := <-done:
			// The task may have finished so fast that the session is already gone.
			if ts := sv.Tasks(); len(ts) > before {
				return ts[len(ts)-1], nil
			}
			if err == nil {
				return server.TaskRecord{}, fmt.Errorf("Rust Windows client exited before submitting a task: %s", strings.TrimSpace(logbuf.String()))
			}
			return server.TaskRecord{}, fmt.Errorf("Rust Windows client failed: %v: %s", err, strings.TrimSpace(logbuf.String()))
		default:
		}
		time.Sleep(30 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return server.TaskRecord{}, fmt.Errorf("Rust Windows client did not submit a task: %s", strings.TrimSpace(logbuf.String()))
}

// LastClientLog exposes the latest Windows-client output to diagnostics.

// startPersistentRustClientLocked keeps one live Rust Windows client connected
// to the brain. The reference app has a long-lived client session; this port
// used to start one only for a UI Submit, leaving MCP observe/act with just
// the in-process Demo client. Callers hold a.mu; stopBackendLocked kills it.
func (a *App) startPersistentRustClientLocked(st settings.Settings) error {
	exe := findWindowsClient()
	if exe == "" {
		return errors.New("Rust Windows client (eddy-windows.exe) not found in the embedded bundle or source tree")
	}
	if a.backendURL == "" || a.backendToken == "" {
		return errors.New("the Go brain is not ready")
	}
	md, ok := modes.Parse(st.Mode)
	if !ok {
		md = modes.DryRun
	}
	if md == modes.Drive {
		return errors.New("the Rust Windows client has no app consent flow for Drive yet; use dry-run, Guide, or Background in Private mode")
	}
	if md == modes.Background && (st.CaptureMode != "app" || strings.TrimSpace(st.PrivateApp) == "") {
		return errors.New("Background mode needs Privacy > Share: Private mode: one app and an App to share (for example notepad)")
	}
	args := []string{"--brain", a.backendURL, "--mode", string(md), "--seconds", "86400", "--yes", "--idle"}
	if p := strings.TrimSpace(st.PrivateApp); p != "" {
		args = append(args, "--private", p)
	}
	if os.Getenv("EDDY_WINDOWS_CLIENT_FAKE") == "1" {
		args = append(args, "--fake")
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "EDDY_OWNER_TOKEN="+a.backendToken, "EDDY_OWNER_BRAIN="+a.backendURL)
	hideConsoleWindow(cmd)
	logbuf := &lockedBuffer{}
	cmd.Stdout = logbuf
	cmd.Stderr = logbuf
	a.clientMu.Lock()
	if a.clientRunning {
		a.clientMu.Unlock()
		return errors.New("a Rust Windows client is already running")
	}
	a.clientRunning = true
	a.clientCmd = cmd
	a.clientLog = logbuf
	if err := cmd.Start(); err != nil {
		a.clientCmd = nil
		a.clientRunning = false
		a.clientMu.Unlock()
		return fmt.Errorf("start Rust Windows client: %w", err)
	}
	a.clientMu.Unlock()
	go func() {
		_ = cmd.Wait()
		a.clientMu.Lock()
		if a.clientCmd == cmd {
			a.clientCmd = nil
			a.clientRunning = false
		}
		a.clientMu.Unlock()
	}()
	return nil
}
func (a *App) lastClientLogText() string {
	a.clientMu.Lock()
	defer a.clientMu.Unlock()
	if a.clientLog == nil {
		return ""
	}
	return a.clientLog.String()
}
