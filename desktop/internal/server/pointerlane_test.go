package server

import (
	"testing"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func TestBestPointerElementMatchesAccessibleName(t *testing.T) {
	els := []protocol.AXElement{
		{N: 1, Role: "AXButton", Title: "Cancel", X: 0, Y: 0, W: 80, H: 30},
		{N: 2, Role: "AXButton", Title: "Apply", X: 100, Y: 0, W: 80, H: 30},
		{N: 3, Role: "AXTextField", Label: "Search", X: 200, Y: 0, W: 200, H: 30},
	}
	for _, c := range []struct {
		q    string
		want int
	}{{"click the Apply button", 1}, {"type in search", 2}, {"press cancel", 0}} {
		got, ok := bestPointerElement(c.q, els)
		if !ok || got != c.want {
			t.Fatalf("%q -> %d %v, want %d", c.q, got, ok, c.want)
		}
	}
	if _, ok := bestPointerElement("click the unrelated thing", els); ok {
		t.Fatal("matched unrelated element")
	}
}

func TestPointerWantsClickAndOverlayVerbs(t *testing.T) {
	if !pointerWantsClick("Click the Apply button") || pointerWantsClick("draw attention to Apply") {
		t.Fatal("click intent")
	}
	if !isOverlayVerb("circle") || !isOverlayVerb("point_at") || isOverlayVerb("click") {
		t.Fatal("overlay verb")
	}
	for _, v := range []string{"box", "highlight", "circle", "ellipse", "line", "arrow", "stroke", "step",
		"label", "card", "text", "pen", "marker", "erase", "answer", "clear",
		"el_box", "el_highlight", "el_circle", "el_ellipse", "el_arrow", "el_step", "el_label", "el_card", "el_answer"} {
		if !isOverlayVerb(v) {
			t.Errorf("%s should go to the overlay", v)
		}
	}
	for _, v := range []string{"el_stroke", "el_erase", "el_line", "el_pen", "el_text", "done", "say"} {
		if isOverlayVerb(v) {
			t.Errorf("%s is not an overlay verb", v)
		}
	}
}
