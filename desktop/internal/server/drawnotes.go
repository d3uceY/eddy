package server

import (
	"regexp"
	"strings"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

var drawIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)

var drawEventKinds = map[string]bool{"cleared": true, "dismissed": true, "moved": true, "paused": true, "resumed": true}

func validDrawEvent(d protocol.DrawEventData) bool {
	if !drawEventKinds[d.Kind] || (d.By != "" && d.By != "user" && d.By != "client") {
		return false
	}
	if len(d.IDs) > 32 {
		return false
	}
	for _, id := range d.IDs {
		if !drawIDRe.MatchString(id) {
			return false
		}
	}
	return true
}

// drawFeedbackLine is the reference's one-line planner feedback for a draw.event.
func drawFeedbackLine(kind string, ids []string, by string) string {
	tagged := make([]string, 0, len(ids))
	for _, id := range ids {
		tagged = append(tagged, "@"+id)
	}
	names := strings.Join(tagged, ", ")
	if names == "" {
		names = "a drawing"
	}
	switch kind {
	case "cleared":
		if by == "user" {
			return "The user cleared your drawings. Do not draw them again unless asked."
		}
		return "Your drawings were cleared."
	case "dismissed":
		if by == "client" {
			return "The client removed " + names + "."
		}
		return "The user dismissed " + names + ". Do not draw it again unless asked."
	case "moved":
		return names + " moved with its window or element: the screen changed, look again before clicking."
	case "paused":
		return "The user paused drawing: draw lines are not shown until they turn it back on. Answer with say."
	case "resumed":
		return "Drawing is back on."
	}
	return "drawing event " + kind
}

func (s *Session) addDrawNote(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, old := range s.drawNotes {
		if old == line {
			return
		}
	}
	s.drawNotes = append(s.drawNotes, line)
	if len(s.drawNotes) > 4 {
		s.drawNotes = s.drawNotes[len(s.drawNotes)-4:]
	}
}

func (s *Session) takeDrawNotes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.drawNotes) == 0 {
		return nil
	}
	out := append([]string(nil), s.drawNotes...)
	s.drawNotes = nil
	return out
}
