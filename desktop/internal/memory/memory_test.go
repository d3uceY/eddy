package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMemoryRecordLoadClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.json")
	m, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.Context() != "" {
		t.Fatal("new memory has context")
	}
	t0 := time.Unix(1800000000, 0)
	m.Record("Open my calendar", t0)
	m.Record("Remember that I use Arc for work", t0.Add(time.Second))
	m.Record("open my calendar", t0.Add(2*time.Second))
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Snapshot()
	if len(got.Tasks) != 2 || got.Tasks[0].Text != "open my calendar" || got.Tasks[1].Text != "Remember that I use Arc for work" {
		t.Fatalf("tasks: %+v", got.Tasks)
	}
	if len(got.Preferences) != 1 || got.Preferences[0].Text != "I use Arc for work" {
		t.Fatalf("prefs: %+v", got.Preferences)
	}
	ctx := again.Context()
	if !strings.Contains(ctx, "Stated preferences: I use Arc for work") || !strings.Contains(ctx, "Recent tasks (newest first): open my calendar") {
		t.Fatalf("ctx: %q", ctx)
	}
	if err := again.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("memory file still there: %v", err)
	}
	if again.Context() != "" {
		t.Fatal("clear left context")
	}
}
func TestMemoryCapsAndSkipsSecrets(t *testing.T) {
	m, _ := Open(filepath.Join(t.TempDir(), "memory.json"))
	for i := 0; i < 30; i++ {
		m.Record("task "+string(rune('A'+i%26)), time.Now())
	}
	if len(m.Snapshot().Tasks) != MaxTasks {
		t.Fatalf("tasks: %d", len(m.Snapshot().Tasks))
	}
	m.Record("log in with my password hunter2", time.Now())
	if strings.Contains(m.Context(), "hunter2") {
		t.Fatal("password sentence remembered")
	}
	m.Record("paste sk-proj-AbC123dEf456GhI789jKl0 into the field", time.Now())
	if m.Snapshot().Tasks[0].Text != "paste into the field" {
		t.Fatalf("secret token not dropped: %q", m.Snapshot().Tasks[0].Text)
	}
	m.Record(strings.Repeat("x", 900), time.Now())
	if len([]rune(m.Snapshot().Tasks[0].Text)) != MaxEntryChars {
		t.Fatal("entry not capped")
	}
	if len([]rune(m.Context())) > MaxContextChars {
		t.Fatal("context too long")
	}
	if _, ok := StatedPreference("open Safari"); ok {
		t.Fatal("plain task read as preference")
	}
	if p, ok := StatedPreference("Always reply in French"); !ok || p != "Always reply in French" {
		t.Fatalf("pref: %q %v", p, ok)
	}
}
