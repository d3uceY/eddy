// Package memory is the small local store of the user's recent tasks and
// stated preferences (reference: app/Sources/EddyCore/Memory.swift). It
// is only read when the user turns memory on and is sent to the chosen planner
// as untrusted context, never to any other service.
package memory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	MaxTasks        = 12
	MaxPreferences  = 12
	MaxEntryChars   = 200
	MaxContextChars = 1500
)

type Entry struct {
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

type Contents struct {
	Version     int     `json:"version"`
	Tasks       []Entry `json:"tasks"`
	Preferences []Entry `json:"preferences"`
}

type Store struct {
	mu   sync.Mutex
	path string
	c    Contents
}

// Open reads path (an absent or invalid file is an empty memory, as in the
// Swift store). It does not create the file until something is recorded.
func Open(path string) (*Store, error) {
	s := &Store{path: path, c: Contents{Version: 1, Tasks: []Entry{}, Preferences: []Entry{}}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var c Contents
	if json.Unmarshal(data, &c) == nil {
		if c.Version == 0 {
			c.Version = 1
		}
		if c.Tasks == nil {
			c.Tasks = []Entry{}
		}
		if c.Preferences == nil {
			c.Preferences = []Entry{}
		}
		s.c = c
	}
	return s, nil
}

func (s *Store) Snapshot() Contents {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.c
	c.Tasks = append([]Entry{}, s.c.Tasks...)
	c.Preferences = append([]Entry{}, s.c.Preferences...)
	return c
}

func (s *Store) Context() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Context(s.c)
}

func Context(c Contents) string {
	if len(c.Tasks) == 0 && len(c.Preferences) == 0 {
		return ""
	}
	lines := []string{}
	if len(c.Preferences) > 0 {
		texts := make([]string, 0, len(c.Preferences))
		for _, e := range c.Preferences {
			texts = append(texts, e.Text)
		}
		lines = append(lines, "Stated preferences: "+strings.Join(texts, " | "))
	}
	if len(c.Tasks) > 0 {
		texts := make([]string, 0, len(c.Tasks))
		for _, e := range c.Tasks {
			texts = append(texts, e.Text)
		}
		lines = append(lines, "Recent tasks (newest first): "+strings.Join(texts, " | "))
	}
	runes := []rune(strings.Join(lines, "\n"))
	if len(runes) > MaxContextChars {
		runes = runes[:MaxContextChars]
	}
	return string(runes)
}

// StatedPreference mirrors MemoryStore.statedPreference.
func StatedPreference(text string) (string, bool) {
	t := strings.TrimSpace(text)
	lower := strings.ToLower(t)
	for _, p := range []string{"remember that ", "remember: ", "remember "} {
		if strings.HasPrefix(lower, p) {
			return strings.TrimSpace(t[len(p):]), true
		}
	}
	for _, p := range []string{"i prefer ", "i always ", "i never ", "i like ", "i use ", "call me ", "always ", "never ", "my name is "} {
		if strings.HasPrefix(lower, p) {
			return t, true
		}
	}
	return "", false
}

// Clean drops an explicit-secret sentence and token-looking words, collapses
// whitespace, and caps one entry at MaxEntryChars.
func Clean(text string) (string, bool) {
	lower := strings.ToLower(text)
	for _, word := range []string{"password", "passcode", "api key", "secret", "token"} {
		if strings.Contains(lower, word) {
			return "", false
		}
	}
	words := strings.Fields(text)
	keep := make([]string, 0, len(words))
	for _, w := range words {
		if !looksSecret(w) {
			keep = append(keep, w)
		}
	}
	t := strings.Join(keep, " ")
	if t == "" {
		return "", false
	}
	runes := []rune(t)
	if len(runes) > MaxEntryChars {
		t = string(runes[:MaxEntryChars])
	}
	return t, true
}

func looksSecret(w string) bool {
	core := strings.TrimFunc(w, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) })
	if len([]rune(core)) < 20 {
		return false
	}
	hasDigit, hasLetter := false, false
	for _, r := range core {
		if unicode.IsDigit(r) {
			hasDigit = true
			continue
		}
		if unicode.IsLetter(r) {
			hasLetter = true
			continue
		}
		if r == '-' || r == '_' || r == '.' || r == '/' || r == '+' || r == '=' {
			continue
		}
		return false
	}
	return hasDigit && hasLetter
}

// Record remembers a user-started task and, when the sentence states one, a
// preference. Like the reference, equal entries move to the front (case
// insensitive) and the lists are capped.
func (s *Store) Record(task string, now time.Time) {
	if _, ok := Clean(task); !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, _ := Clean(task)
	removeEntry := func(list []Entry, text string) []Entry {
		out := list[:0]
		for _, e := range list {
			if !strings.EqualFold(e.Text, text) {
				out = append(out, e)
			}
		}
		return out
	}
	s.c.Tasks = append([]Entry{{Text: t, At: now}}, removeEntry(s.c.Tasks, t)...)
	if len(s.c.Tasks) > MaxTasks {
		s.c.Tasks = s.c.Tasks[:MaxTasks]
	}
	if p, ok := StatedPreference(task); ok {
		if pc, ok := Clean(p); ok {
			s.c.Preferences = append([]Entry{{Text: pc, At: now}}, removeEntry(s.c.Preferences, pc)...)
			if len(s.c.Preferences) > MaxPreferences {
				s.c.Preferences = s.c.Preferences[:MaxPreferences]
			}
		}
	}
	_ = s.saveLocked()
}

func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.c = Contents{Version: 1, Tasks: []Entry{}, Preferences: []Entry{}}
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.c, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".memory.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(s.path, 0o600)
	return nil
}
