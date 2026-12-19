//go:build windows

package overlay

import (
	"testing"
	"time"
)

func TestCloseRectAndHitTest(t *testing.T) {
	now := time.Now()
	fs := inkFontSetUp()
	box := Shape{Kind: "box", X: 10, Y: 20, W: 100, H: 50, uid: 1, start: now.Add(-time.Second), keep: true}
	label := Shape{Kind: "label", X: 300, Y: 200, Label: "Hello", uid: 2, start: now.Add(-time.Second), keep: true}
	shapes := []Shape{box, label}

	if r := closeRectFor(box); r != (frect{101, 11, 18, 18}) {
		t.Fatalf("box close rect = %+v", r)
	}
	if r := closeRectFor(label); r != (frect{305, 177, 18, 18}) {
		t.Fatalf("label close rect = %+v", r)
	}
	// The empty inside of a box is click-through; its stroked edge is not.
	if kind, _ := hitShapes(shapes, vec{60, 45}, now, 0, fs, 800, 600); kind != "" {
		t.Fatal("box interior should be click-through")
	}
	if kind, uid := hittest(shapes, vec{10, 45}, now, 0, fs); kind != "shape" || uid != 1 {
		t.Fatalf("box edge = %q %d", kind, uid)
	}
	// The hover-only close button takes the click once the shape is hovered.
	// Without the hover it is just the box edge (the corner is on the path).
	if kind, _ := hittest(shapes, vec{110, 20}, now, 0, fs); kind != "shape" {
		t.Fatalf("corner without hover = %q", kind)
	}
	if kind, uid := hittest(shapes, vec{110, 20}, now, 1, fs); kind != "close" || uid != 1 {
		t.Fatalf("close button = %q %d", kind, uid)
	}
	// The label pill is a solid target.
	if kind, uid := hittest(shapes, vec{300, 210}, now, 0, fs); kind != "shape" || uid != 2 {
		t.Fatalf("label hit = %q %d", kind, uid)
	}
	// Faded drawings no longer take clicks.
	faded := []Shape{{Kind: "circle", X: 500, Y: 500, W: 100, H: 100, uid: 3, start: now.Add(-time.Hour), until: now.Add(-time.Hour)}}
	if kind, _ := hitShapes(faded, vec{550, 500}, now, 0, fs, 800, 600); kind != "" {
		t.Fatal("faded drawing still hit")
	}
}

func hittest(shapes []Shape, p vec, now time.Time, hover uint64, fs *inkFonts) (string, uint64) {
	kind, uid := hitShapes(shapes, p, now, hover, fs, 800, 600)
	return kind, uid
}

func TestInkHitUsesPathBand(t *testing.T) {
	now := time.Now()
	fs := inkFontSetUp()
	ink := Shape{Kind: "stroke", Pts: []vec{{20, 20}, {220, 20}}, Color: 0xFF2C80FC, uid: 9, start: now.Add(-time.Second), keep: true}
	if kind, uid := hittest([]Shape{ink}, vec{120, 25}, now, 0, fs); kind != "shape" || uid != 9 {
		t.Fatalf("ink band = %q %d", kind, uid)
	}
	if kind, _ := hitShapes([]Shape{ink}, vec{120, 200}, now, 0, fs, 800, 600); kind != "" {
		t.Fatal("far from the ink still hit")
	}
}

func TestDismissUIDRemovesOneShapeAndReportsIt(t *testing.T) {
	o := &Overlay{shapes: []Shape{
		{Kind: "box", X: 0, Y: 0, W: 10, H: 10, uid: 1, ID: "framed"},
		{Kind: "label", X: 100, Y: 100, Label: "x", uid: 2},
	}}
	var got []string
	o.SetOnDismiss(func(ids []string) { got = ids })
	o.dismissUID(1)
	if len(o.shapes) != 1 || o.shapes[0].uid != 2 {
		t.Fatalf("shapes after dismiss = %+v", o.shapes)
	}
	if len(got) != 1 || got[0] != "framed" {
		t.Fatalf("dismiss callback ids = %v", got)
	}
	o.dismissUID(2)
	if len(o.shapes) != 0 || len(got) != 0 {
		t.Fatalf("unnamed dismiss: shapes=%d ids=%v", len(o.shapes), got)
	}
}

func TestAnswerCardHitTest(t *testing.T) {
	now := time.Now()
	fs := inkFontSetUp()
	if fs.card.face == nil {
		t.Skip("no Windows fonts available")
	}
	a := Shape{Kind: "answer", Label: "hello", uid: 4, start: now.Add(-time.Second), keep: true}
	r := answerRect(a, fs, 800, 600)
	if kind, uid := hittest([]Shape{a}, r.mid(), now, 0, fs); kind != "answer" || uid != 4 {
		t.Fatalf("answer hit = %q %d", kind, uid)
	}
	note := Shape{Kind: "card", X: 40, Y: 40, Label: "note", uid: 5, start: now.Add(-time.Second), keep: true}
	if kind, _ := hitShapes([]Shape{note}, noteCardRect(note, fs, 800, 600).mid(), now, 0, fs, 800, 600); kind != "" {
		t.Fatal("a note card should stay click-through")
	}
}

func TestStatePillGeometryAndStopHit(t *testing.T) {
	fs := inkFontSetUp()
	if fs.label.face == nil {
		t.Skip("no Windows fonts available")
	}
	c := cursorModel{X: 100, Y: 100, Label: "Listening", Ready: true}
	pill, stop := statePillGeometry(&c, fs)
	if pill.W < 60 || pill.H != 26 || stop.W != 18 || stop.H != 18 {
		t.Fatalf("state pill geometry = %+v stop %+v", pill, stop)
	}
	if !pill.contains(stop.mid()) || stop.X+stop.W > pill.X+pill.W {
		t.Fatalf("stop button outside the pill: pill=%+v stop=%+v", pill, stop)
	}
	// Off the button the pill does not take a hit; on it, pointerHit says stop.
	o := &Overlay{cursor: c, width: 800, height: 600}
	if kind, _, hit := o.pointerHit(pill.X+2, pill.Y+2); hit {
		t.Fatalf("pill body hit = %q", kind)
	}
	if kind, _, hit := o.pointerHit(stop.mid().X, stop.mid().Y); !hit || kind != "stop" {
		t.Fatalf("stop hit = %q %v", kind, hit)
	}
	if got := stateDotRGB("Waiting for you"); got != 0xF2A600 {
		t.Fatalf("waiting dot = %#x", got)
	}
}
