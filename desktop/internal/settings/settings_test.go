package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenCreatesDefaultsOnFirstLaunch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Eddy", "config", "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.Mode != "background" || got.Countdown != 3 || got.ConfirmRisky != true || got.ShowBuddy != true {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("file is not JSON: %v", err)
	}
	if disk["version"].(float64) != SchemaVersion {
		t.Fatalf("version = %v", disk["version"])
	}
	if disk["mode"] != "background" {
		t.Fatalf("mode = %v", disk["mode"])
	}
	if strings.Contains(string(raw), "api_key") {
		t.Fatal("API keys must not be in config.json")
	}
}

func TestSavePersistsAndNormalizes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	next := s.Get()
	next.Mode = "drive" // no consent: Normalize turns it into background
	next.Countdown = 99
	next.Speed = -2
	next.CaptureMode = "app"
	next.PrivateApp = "Notepad"
	next.DisclosureRecipients = []string{"OpenAI"}
	if _, err := s.Save(next); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.Get()
	if got.Mode != "background" || got.Countdown != 10 || got.Speed != 0 {
		t.Fatalf("not normalized: %+v", got)
	}
	if got.CaptureMode != "app" || got.PrivateApp != "Notepad" || len(got.DisclosureRecipients) != 1 {
		t.Fatalf("not persisted: %+v", got)
	}
	next2 := got
	next2.DriveConsent = true
	next2.Mode = "drive"
	if _, err := reopened.Save(next2); err != nil {
		t.Fatal(err)
	}
	third, _ := Open(path)
	if third.Get().Mode != "drive" {
		t.Fatalf("drive with consent: %q", third.Get().Mode)
	}
}

func TestBadJSONIsAnErrorNotAReset(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("want parse error")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != "{not json" {
		t.Fatal("must not overwrite a corrupt file")
	}
}

func TestOldFileWithUnknownFieldsStillLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"mode":"guide","countdown":2,"future_field":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.Mode != "guide" || got.Countdown != 2 {
		t.Fatalf("got %+v", got)
	}
	if got.ShowBuddy != true {
		t.Fatal("missing fields must take defaults")
	}
}

func TestDefaultPathIsAppDataConfig(t *testing.T) {
	t.Setenv("AppData", filepath.Join(t.TempDir(), "roaming"))
	path, err := DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(path, filepath.Join("Eddy", "config", "config.json")) {
		t.Fatalf("path = %s", path)
	}
}
