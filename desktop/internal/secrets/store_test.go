package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreRoundTripAndNoPlaintext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	secret := "sk-not-a-real-key-1234567890"
	if err := s.Save("OPENAI_API_KEY", secret); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), secret) {
		t.Fatal("plaintext API key was written to disk")
	}
	if !s.Has("OPENAI_API_KEY") || s.Has("OTHER") {
		t.Fatal("Has is wrong")
	}
	got, err := s.Read("OPENAI_API_KEY")
	if err != nil {
		t.Fatal(err)
	}
	if got != secret {
		t.Fatalf("roundtrip: %q", got)
	}
	if err := s.Delete("OPENAI_API_KEY"); err != nil {
		t.Fatal(err)
	}
	if s.Has("OPENAI_API_KEY") {
		t.Fatal("delete did not remove")
	}
	if err := s.Save("", "x"); err == nil {
		t.Fatal("empty account accepted")
	}
	if err := s.Save("X", ""); err == nil {
		t.Fatal("empty key accepted")
	}
}
