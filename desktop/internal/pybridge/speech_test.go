package pybridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSpeechStatusSeesDownloadedWhisperModel(t *testing.T) {
	base, _ := filepath.Abs("../..")
	models := filepath.Join(base, "..", ".scratch", "local-stt", "models")
	if st, err := os.Stat(filepath.Join(models, "whisper-small-quantized")); err != nil || !st.IsDir() {
		t.Skip("dev Whisper Small model not downloaded")
	}
	t.Setenv("EDDY_MODELS_DIR", models)
	py, script := bundledPython(t)
	c, err := Start(py, script, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rows, err := c.SpeechStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		if r.ID == "whisper:small" {
			found = true
			if !r.Installed || r.Problem != "" {
				t.Fatalf("whisper status: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("no whisper status: %+v", rows)
	}
	if _, err := c.SpeechInstall(ctx, "not-a-model"); err == nil || !strings.Contains(err.Error(), "unknown speech model") {
		t.Fatalf("bad model error: %v", err)
	}
}

func TestSpeechTranscribeRunsWhisperOnSapiWav(t *testing.T) {
	base, _ := filepath.Abs("../..")
	models := filepath.Join(base, "..", ".scratch", "local-stt", "models")
	wavPath := filepath.Join(base, "..", ".scratch", "local-stt", "sapi-test.wav")
	if _, err := os.Stat(filepath.Join(models, "whisper-small-quantized")); err != nil {
		t.Skip("dev Whisper Small model not downloaded")
	}
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		t.Skip("dev SAPI WAV not generated")
	}
	t.Setenv("EDDY_MODELS_DIR", models)
	py, script := bundledPython(t)
	c, err := Start(py, script, os.Environ())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	text, err := c.SpeechTranscribe(ctx, "whisper:small", wav, "en")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(text) != "Open the calendar and find my dentist appointment." {
		t.Fatalf("transcript: %q", text)
	}
}
