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
}
