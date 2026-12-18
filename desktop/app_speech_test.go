package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppInstallSpeechModelFromDownloadedScratch(t *testing.T) {
	base, _ := filepath.Abs("..")
	models := filepath.Join(base, ".scratch", "local-stt", "models")
	if st, err := os.Stat(filepath.Join(models, "whisper-small-quantized")); err != nil || !st.IsDir() {
		t.Skip("dev Whisper Small model not downloaded")
	}
	dir := t.TempDir()
	t.Setenv("EDDY_CONFIG_PATH", filepath.Join(dir, "config.json"))
	t.Setenv("EDDY_SECRETS_PATH", filepath.Join(dir, "secrets.json"))
	t.Setenv("EDDY_MEMORY_PATH", filepath.Join(dir, "memory.json"))
	t.Setenv("EDDY_MODELS_DIR", models)
	a := NewApp()
	if err := a.InstallSpeechModel("whisper:small"); err != nil {
		t.Fatal(err)
	}
	snap := a.GetSnapshot()
	found := false
	for _, m := range snap.SpeechModels {
		if m.ID == "whisper:small" {
			found = true
			if !m.Installed || m.Problem != "" {
				t.Fatalf("speech model status: %+v", m)
			}
		}
	}
	if !found {
		t.Fatalf("no speech model status in snapshot: %+v", snap.SpeechModels)
	}
}
