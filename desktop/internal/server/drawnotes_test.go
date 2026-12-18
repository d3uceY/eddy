package server

import (
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestDrawFeedbackLineMatchesReference(t *testing.T) {
	cases := []struct {
		kind     string
		ids      []string
		by, want string
	}{
		{"cleared", nil, "user", "The user cleared your drawings. Do not draw them again unless asked."},
		{"cleared", nil, "client", "Your drawings were cleared."},
		{"dismissed", nil, "user", "The user dismissed a drawing. Do not draw it again unless asked."},
		{"dismissed", []string{"a1", "b2"}, "client", "The client removed @a1, @b2."},
		{"moved", []string{"a1"}, "client", "@a1 moved with its window or element: the screen changed, look again before clicking."},
		{"paused", nil, "user", "The user paused drawing: draw lines are not shown until they turn it back on. Answer with say."},
		{"resumed", nil, "user", "Drawing is back on."},
	}
	for _, c := range cases {
		if got := drawFeedbackLine(c.kind, c.ids, c.by); got != c.want {
			t.Fatalf("%s/%s: %q", c.kind, c.by, got)
		}
	}
}

func TestDrawEventValidationAndNotes(t *testing.T) {
	if validDrawEvent(protocol.DrawEventData{Kind: "bogus"}) {
		t.Fatal("bogus kind accepted")
	}
	if validDrawEvent(protocol.DrawEventData{Kind: "cleared", IDs: []string{"bad id!"}}) {
		t.Fatal("bad id accepted")
	}
	if !validDrawEvent(protocol.DrawEventData{Kind: "cleared", IDs: []string{"a_1-B"}}) {
		t.Fatal("valid event refused")
	}
	s := &Session{}
	line := drawFeedbackLine("paused", nil, "user")
	s.addDrawNote(line)
	s.addDrawNote(line)
	if got := s.takeDrawNotes(); len(got) != 1 || got[0] != line {
		t.Fatalf("notes: %v", got)
	}
	if got := s.takeDrawNotes(); got != nil {
		t.Fatalf("taken notes left: %v", got)
	}
}
