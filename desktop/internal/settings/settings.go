// Package settings owns the persistent desktop configuration.
//
// Unlike the macOS build, Windows writes one plain JSON file below
// %APPDATA%\Eddy\config. It is created on first load and replaced
// atomically on save. API keys are never part of this file.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	SchemaVersion = 1
	AppDir        = "Eddy"
)

// Shortcuts uses human-readable chords on Windows. Empty means "not set".
type Shortcuts struct {
	Talk string `json:"talk"`
	Open string `json:"open"`
	Stop string `json:"stop"`
}

// Settings mirrors the preferences the SwiftUI settings window exposes.
// JSON names are stable; adding a field must keep old files readable.
type Settings struct {
	Version              int                 `json:"version"`
	Mode                 string              `json:"mode"`
	BrainURL             string              `json:"brain_url"`
	Provider             string              `json:"provider"`
	Decider              string              `json:"decider"`
	Model                string              `json:"model"`
	ProviderPickedForMe  bool                `json:"provider_picked_for_me"`
	DriveConsent         bool                `json:"drive_consent"`
	ConfirmRisky         bool                `json:"confirm_risky"`
	Countdown            int                 `json:"countdown"`
	ShowBuddy            bool                `json:"show_buddy"`
	FollowCursor         bool                `json:"follow_cursor"`
	Speed                float64             `json:"speed"`
	LetModelSeeEddy      bool                `json:"let_model_see_eddy"`
	DrawingOn            bool                `json:"drawing_on"`
	DrawingsVisible      bool                `json:"drawings_visible"`
	CursorSpeed          string              `json:"cursor_speed"`
	Onboarded            bool                `json:"onboarded"`
	CaptureMode          string              `json:"capture_mode"`
	PrivateApp           string              `json:"private_app"`
	DisclosureRecipients []string            `json:"disclosure_recipients"`
	AutoStartBrain       bool                `json:"auto_start_brain"`
	UpdateDaily          bool                `json:"update_daily"`
	VoiceLocal           bool                `json:"voice_local"`
	VoiceLanguage        string              `json:"voice_language"`
	VoiceOn              bool                `json:"voice_on"`
	VoiceEngine          string              `json:"voice_engine"`
	VoiceName            string              `json:"voice_name"`
	VoiceRate            float64             `json:"voice_rate"`
	PointerTolerance     string              `json:"pointer_tolerance"`
	SpeechModel          string              `json:"speech_model"`
	LiveProvider         string              `json:"live_provider"`
	MemoryEnabled        bool                `json:"memory_enabled"`
	MicrophoneUID        string              `json:"microphone_uid"`
	Shortcuts            Shortcuts           `json:"shortcuts"`
	LaunchAtLogin        bool                `json:"launch_at_login"`
	AppNotes             map[string][]string `json:"app_notes,omitempty"`
	UseRustClient        bool                `json:"use_rust_client"`
}

// Defaults follows the macOS AppState defaults, with Windows chords.
func Defaults() Settings {
	return Settings{
		Version: SchemaVersion,
		Mode:    "background", BrainURL: "ws://127.0.0.1:8765/v1/session",
		Provider: "Demo", Model: "demo", Decider: "local", ProviderPickedForMe: true,
		ConfirmRisky: true, Countdown: 3, ShowBuddy: true, FollowCursor: true, Speed: 0.5,
		DrawingOn: true, DrawingsVisible: true, CursorSpeed: "normal", CaptureMode: "screen",
		AutoStartBrain: true, VoiceEngine: "system", VoiceRate: 0.5,
		PointerTolerance: "standard", MemoryEnabled: true,
		Shortcuts:            Shortcuts{Talk: "Ctrl+Space", Open: "Ctrl+Shift+Space"},
		DisclosureRecipients: []string{},
	}
}

// Normalize clamps and repairs values the way AppState does after loading.
func Normalize(s Settings) Settings {
	if s.Version == 0 {
		s.Version = SchemaVersion
	}
	switch s.Mode {
	case "dry-run", "background", "drive", "guide":
	default:
		s.Mode = "background"
	}
	if s.Mode == "drive" && !s.DriveConsent {
		s.Mode = "background"
	}
	if s.BrainURL == "" {
		s.BrainURL = Defaults().BrainURL
	}
	if s.Provider == "" {
		s.Provider = Defaults().Provider
	}
	if s.Decider == "" {
		s.Decider = "local"
	}
	if s.Provider == "Demo" && s.Model == "" {
		s.Model = "demo"
	}
	if s.Countdown < 1 {
		s.Countdown = 1
	}
	if s.Countdown > 10 {
		s.Countdown = 10
	}
	if s.Speed < 0 {
		s.Speed = 0
	}
	if s.Speed > 1 {
		s.Speed = 1
	}
	if s.VoiceRate < 0 {
		s.VoiceRate = 0
	}
	if s.VoiceRate > 1 {
		s.VoiceRate = 1
	}
	if s.CursorSpeed != "slow" && s.CursorSpeed != "normal" && s.CursorSpeed != "fast" {
		s.CursorSpeed = "normal"
	}
	if s.CaptureMode != "app" {
		s.CaptureMode = "screen"
	}
	if s.PointerTolerance != "sensitive" && s.PointerTolerance != "assistive" {
		s.PointerTolerance = "standard"
	}
	if s.VoiceEngine != "openai" {
		s.VoiceEngine = "system"
	}
	if s.DisclosureRecipients == nil {
		s.DisclosureRecipients = []string{}
	}
	if s.AppNotes == nil {
		s.AppNotes = map[string][]string{}
	}
	return s
}

// Store is the in-memory copy plus its file. Callers get copies, never a pointer.
type Store struct {
	mu   sync.RWMutex
	path string
	s    Settings
}

// DefaultPath is %APPDATA%\Eddy\config\config.json on Windows.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find app data directory: %w", err)
	}
	return filepath.Join(dir, AppDir, "config", "config.json"), nil
}

// Open loads path, creating the directory and the defaults if no file exists.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("settings path is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	st := &Store{path: abs, s: Defaults()}
	data, err := os.ReadFile(abs)
	if errors.Is(err, os.ErrNotExist) {
		if err := st.write(st.s); err != nil {
			return nil, err
		}
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read settings: %w", err)
	}
	s := Defaults()
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("parse settings %s: %w", abs, err)
	}
	st.s = Normalize(s)
	return st, nil
}

// Path is the absolute configuration file path.
func (s *Store) Path() string { return s.path }

// Get returns a deep-enough copy for a read.
func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := s.s
	out.DisclosureRecipients = append([]string(nil), s.s.DisclosureRecipients...)
	return out
}

// Save normalizes next and atomically persists it.
func (s *Store) Save(next Settings) (Settings, error) {
	next = Normalize(next)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(next); err != nil {
		return s.s, err
	}
	s.s = next
	return next, nil
}

// Update reads a copy, applies fn, then saves when fn succeeds.
func (s *Store) Update(fn func(*Settings) error) (Settings, error) {
	cur := s.Get()
	if err := fn(&cur); err != nil {
		return cur, err
	}
	return s.Save(cur)
}

func (s *Store) write(next Settings) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create settings directory: %w", err)
	}
	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create settings temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace settings: %w", err)
	}
	return nil
}

// VoiceLocalSpec mirrors BrainLaunch.Voice: a downloaded on-device model wins
// over the generic local Whisper server; unknown values never reach a flag.
func (s Settings) VoiceLocalSpec() string {
	switch s.SpeechModel {
	case "parakeet:v3", "canary:180m-flash", "whisper:small", "whisper:turbo":
		return s.SpeechModel
	}
	if s.VoiceLocal {
		return "whisper-local"
	}
	return ""
}
