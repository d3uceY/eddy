package server

import (
	"context"
	"strings"
	"unicode"

	"github.com/d3uceY/eddy/desktop/internal/modes"
)

// insertText matches the reference: one printable line, whitespace collapsed,
// Cc/Cf control and format characters removed.
func insertText(s string) string {
	words := strings.Fields(s)
	out := make([]string, 0, len(words))
	for _, w := range words {
		var b strings.Builder
		for _, r := range w {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				continue
			}
			b.WriteRune(r)
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	return strings.Join(out, " ")
}

// insertAnswer handles answer.insert: type Eddy's answer into the focused
// field through the regular gate/mode/runParsed path as one type line.
func (s *Session) insertAnswer(text string) {
	text = insertText(text)
	if text == "" || len([]rune(text)) > 2000 {
		_ = s.emitError("bad_event", "invalid answer")
		return
	}
	if s.mode == modes.Drive && s.targetApp != nil {
		s.mu.Lock()
		front := ""
		if s.state.FrontmostApp != nil {
			front = *s.state.FrontmostApp
		}
		s.mu.Unlock()
		if front != "" && front != *s.targetApp {
			_ = s.emitError("insert", "Private mode inserts only into the shared app; switch to it first")
			return
		}
	}
	go func() {
		if _, err := s.Act(context.Background(), []string{"type " + quoteElementText(text)}); err != nil {
			_ = s.emitError("insert", "Insert did not run: "+err.Error())
		}
	}()
}
