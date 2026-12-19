package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "eddy-app-test-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("LOCALAPPDATA", filepath.Join(dir, "LocalAppData"))
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func TestNewAppInitializesConfigOnDisk(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Eddy", "config", "config.json")
	t.Setenv("EDDY_CONFIG_PATH", cfg)
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "Eddy", "secrets.json"))
	a := NewApp()
	if _, err := os.Stat(cfg); err != nil {
		t.Fatalf("config not created: %v", err)
	}
	snap := a.GetSnapshot()
	if snap.ConfigError != "" {
		t.Fatalf("config error: %s", snap.ConfigError)
	}
	if snap.Settings.Provider != "Demo" || snap.Settings.Mode != "background" || snap.Settings.Countdown != 3 {
		t.Fatalf("defaults: %+v", snap.Settings)
	}
	if len(snap.Options.Providers) != 8 || snap.Settings.AppNotes == nil {
		t.Fatalf("options: %+v", snap.Options)
	}
}

func TestHeadlessModeSkipsTrayAndHotkeys(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("EDDY_CONFIG_PATH", filepath.Join(dir, "Eddy", "config", "config.json"))
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "Eddy", "secrets.json"))
	a := NewApp()
	a.headless = true
	a.startHotkeysLocked()
	a.startTrayLocked()
	if a.hotkeys != nil || a.tray != nil {
		a.stopHotkeysLocked()
		a.stopTrayLocked()
		t.Fatalf("MCP-only app started desktop chrome: hotkeys=%v tray=%v", a.hotkeys != nil, a.tray != nil)
	}
}

func TestAppBackendRunsDemoThroughPythonAndRust(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "Eddy", "config", "config.json")
	t.Setenv("EDDY_CONFIG_PATH", cfg)
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "Eddy", "secrets.json"))
	a := NewApp()
	a.noTray = true
	a.startup(context.Background())
	defer a.shutdown(context.Background())

	deadline := time.Now().Add(25 * time.Second)
	var snap Snapshot
	for time.Now().Before(deadline) {
		snap = a.GetSnapshot()
		if snap.Status == "connected" && snap.SessionCount > 0 && strings.Contains(snap.BrainNote, "Python provider bridge ready") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if snap.Status != "connected" || snap.SessionCount == 0 {
		t.Fatalf("backend did not connect: %+v", snap)
	}
	if !strings.Contains(snap.BrainNote, "Python provider bridge ready") {
		t.Fatalf("Python bridge not ready: %s", snap.BrainNote)
	}

	task, err := a.Submit("do the demo")
	if err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		for _, tr := range a.GetSnapshot().Tasks {
			if tr.TaskID == task.TaskID && tr.State == "done" {
				if tr.Outcome == nil || *tr.Outcome != "completed" {
					t.Fatalf("task: %+v", tr)
				}
				if !strings.Contains(strings.Join(tr.Notes, " "), "dry run finished") {
					t.Fatalf("notes: %v", tr.Notes)
				}
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("task did not finish: %+v", a.GetSnapshot().Tasks)
}
func TestAppRustWindowsClientFakePath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("EDDY_CONFIG_PATH", filepath.Join(dir, "Eddy", "config", "config.json"))
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "Eddy", "secrets.json"))
	t.Setenv("EDDY_WINDOWS_CLIENT_FAKE", "1")
	a := NewApp()
	st := a.GetSnapshot().Settings
	st.UseRustClient = true
	st.Mode = "dry-run"
	if _, err := a.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	a.noTray = true
	a.startup(context.Background())
	defer a.shutdown(context.Background())
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		snap := a.GetSnapshot()
		if snap.Status == "connected" && snap.SessionCount > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	task, err := a.Submit("do the demo")
	if err != nil {
		t.Fatal(err)
	}
	if task.TaskID == 0 {
		t.Fatalf("no task returned: %+v", task)
	}
	for time.Now().Before(deadline) {
		for _, tr := range a.GetSnapshot().Tasks {
			if tr.TaskID == task.TaskID && tr.State == "done" {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("Rust Windows client task did not finish: %+v\nclient log:\n%s", a.GetSnapshot().Tasks, a.lastClientLogText())
}
func TestAppRemembersSubmittedTaskAndClearMemory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("EDDY_CONFIG_PATH", filepath.Join(dir, "Eddy", "config", "config.json"))
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "Eddy", "secrets.json"))
	t.Setenv("EDDY_MEMORY_PATH", filepath.Join(dir, "Eddy", "memory.json"))
	a := NewApp()
	st := a.GetSnapshot().Settings
	st.Onboarded = true
	st.MemoryEnabled = true
	st.Mode = "dry-run"
	if _, err := a.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	a.noTray = true
	a.startup(context.Background())
	defer a.shutdown(context.Background())
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && a.GetSnapshot().SessionCount == 0 {
		time.Sleep(50 * time.Millisecond)
	}
	if a.GetSnapshot().SessionCount == 0 {
		t.Fatal("demo client did not connect")
	}
	task, err := a.Submit("Remember that I prefer dark mode")
	if err != nil {
		t.Fatal(err)
	}
	snap := a.GetSnapshot()
	if len(snap.Memory.Tasks) != 1 || snap.Memory.Tasks[0].Text != "Remember that I prefer dark mode" {
		t.Fatalf("tasks: %+v", snap.Memory.Tasks)
	}
	if len(snap.Memory.Preferences) != 1 || snap.Memory.Preferences[0].Text != "I prefer dark mode" {
		t.Fatalf("prefs: %+v", snap.Memory.Preferences)
	}
	if err := a.ClearMemory(); err != nil {
		t.Fatal(err)
	}
	if mem := a.GetSnapshot().Memory; len(mem.Tasks) != 0 || len(mem.Preferences) != 0 {
		t.Fatalf("memory not cleared: %+v", mem)
	}
	// Let the task finish before shutdown so the backend sees its normal done path.
	for time.Now().Before(deadline) {
		for _, tr := range a.GetSnapshot().Tasks {
			if tr.TaskID == task.TaskID && tr.State == "done" {
				return
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("task did not finish: %+v", a.GetSnapshot().Tasks)
}
