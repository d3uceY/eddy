//go:build windows

package overlay

import (
	"encoding/json"
	"image"
	"math"
	"testing"
	"time"
)

func rawArgs(t *testing.T, s string) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("args %s: %v", s, err)
	}
	return m
}

func TestShapeFromDrawCoversEveryVerb(t *testing.T) {
	now := time.Now()
	cases := []struct {
		verb, args string
		check      func(Shape) bool
	}{
		{"circle", `{"x":100,"y":120,"r":30}`, func(s Shape) bool { return s.X == 70 && s.Y == 90 && s.W == 60 }},
		{"stroke", `{"pts":[[0,0],[100,0],[100,100]]}`, func(s Shape) bool { return len(s.Pts) == 3 && s.Pts[1].X == 100 }},
		{"pen", `{"x":10,"y":10,"moves":[[10,0],[0,10]]}`, func(s Shape) bool { return len(s.Pts) == 3 && s.Pts[2].Y == 20 }},
		{"marker", `{"x":10,"y":10,"moves":[[10,0]]}`, func(s Shape) bool { return s.Kind == "marker" && shapeStrokeWidth(s) == 16 }},
		{"step", `{"n":2,"x":100,"y":200,"label":"Next"}`, func(s Shape) bool { return s.Step == 2 && s.X == 100 && s.Label == "Next" }},
		{"card", `{"x":10,"y":20,"text":"note"}`, func(s Shape) bool { return s.Kind == "card" && s.Connector && s.Label == "note" }},
		{"answer", `{"text":"hello"}`, func(s Shape) bool { return !s.Connector && s.Label == "hello" }},
		{"answer", `{"x":10,"y":20,"text":"hello"}`, func(s Shape) bool { return s.Connector && s.X == 10 && s.Y == 20 }},
		{"el_box", `{"element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X == 96 && s.Y == 96 && s.W == 208 && s.H == 108 && s.OnElement }},
		{"el_ellipse", `{"element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X == 90 && s.Y == 92 && s.W == 220 && s.H == 116 }},
		{"el_circle", `{"element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X < 100 && s.W > 200 }},
		{"el_step", `{"n":3,"element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X == 96 && s.Y == 150 && s.Step == 3 }},
		{"el_label", `{"text":"Go","element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X == 200 && s.Y == 206 && s.Label == "Go" }},
		{"el_card", `{"text":"hey","element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X == 312 && s.Y == 100 && s.HasTarget && s.Connector }},
		{"el_answer", `{"text":"hi","element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.HasTarget && s.Connector }},
		{"el_arrow", `{"element":{"x":100,"y":100,"w":200,"h":100}}`, func(s Shape) bool { return s.X < 100 && s.W <= 100 }},
	}
	for _, c := range cases {
		s, ok := shapeFromDraw(c.verb, rawArgs(t, c.args), now)
		if !ok || !c.check(s) {
			t.Errorf("%s %s -> ok=%v %+v", c.verb, c.args, ok, s)
		}
	}
	if _, ok := shapeFromDraw("bogus", nil, now); ok {
		t.Fatal("unknown verb accepted")
	}
}

func TestInkProgressIsLinearByLength(t *testing.T) {
	pan := Shape{Kind: "pen", Pts: []vec{{0, 0}, {300, 0}}, drawTime: time.Second}
	pan.start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if got := shapeProgress(pan, pan.start.Add(500*time.Millisecond)); math.Abs(got-0.5) > 1e-9 {
		t.Fatalf("ink progress = %v, want linear 0.5", got)
	}
	box := Shape{Kind: "box", drawTime: time.Second, start: pan.start}
	if got := shapeProgress(box, pan.start.Add(500*time.Millisecond)); math.Abs(got-0.875) > 1e-9 {
		t.Fatalf("shape progress = %v, want ease-out 0.875", got)
	}
	if inkDuration([]vec{{0, 0}, {1000, 0}}, 700).Round(time.Millisecond) != 1429*time.Millisecond {
		t.Fatalf("ink duration = %v", inkDuration([]vec{{0, 0}, {1000, 0}}, 700))
	}
	if inkDuration([]vec{{0, 0}, {1, 0}}, 700) != 200*time.Millisecond {
		t.Fatal("ink duration floor")
	}
}

func TestElementGeometryAndTranslation(t *testing.T) {
	el := frect{100, 100, 200, 100}
	a, b := arrowToElement(el, nil, 90)
	if a.X != 10 || a.Y != 46 {
		t.Fatalf("arrow start = %+v", a)
	}
	if b.X >= 100 || b.Y < 90 || b.Y > 200 {
		t.Fatalf("arrow end = %+v, want on the element edge", b)
	}
	if p := edgePoint(frect{0, 0, 100, 100}, vec{150, 50}, vec{50, 50}); p != (vec{100, 50}) {
		t.Fatalf("edgePoint = %+v", p)
	}

	s := Shape{Kind: "box", X: 0, Y: 0, W: 10, H: 10}.translated(-1920, 0)
	if s.X != -1920 {
		t.Fatalf("box translation = %+v", s)
	}
	ink := Shape{Kind: "stroke", Pts: []vec{{5, 5}}}.translated(100, -50)
	if ink.Pts[0] != (vec{105, -45}) {
		t.Fatalf("stroke translation = %+v", ink.Pts)
	}
	arr := Shape{Kind: "arrow", X: 1, Y: 2, W: 3, H: 4}.translated(10, 20)
	if arr.X != 11 || arr.Y != 22 || arr.W != 13 || arr.H != 24 {
		t.Fatalf("arrow translation = %+v", arr)
	}
	c := cursorModel{X: 50, Y: 60, Flight: &cursorFlight{start: vec{1, 1}, control: vec{2, 2}, end: vec{3, 3}}, Ripple: &rippleState{Pt: vec{4, 4}}}
	got := c.translated(-10, -20)
	if got.X != 40 || got.Y != 40 || got.Flight.start != (vec{-9, -19}) || got.Ripple.Pt != (vec{-6, -16}) {
		t.Fatalf("cursor translation = %+v", got)
	}
	if c.X != 50 || c.Flight.start != (vec{1, 1}) {
		t.Fatal("translation mutated the shared cursor")
	}
}

func TestEraseByNameAndRect(t *testing.T) {
	o := &Overlay{shapes: []Shape{
		{Kind: "box", X: 0, Y: 0, W: 100, H: 100, ID: "framed"},
		{Kind: "step", X: 500, Y: 500, Step: 1},
		{Kind: "label", X: 800, Y: 800, Label: "stay"},
	}}
	o.applyErase(rawArgs(t, `{"id":"framed"}`))
	if len(o.shapes) != 2 || o.shapes[0].Kind != "step" {
		t.Fatalf("erase by id left %+v", o.shapes)
	}
	o.applyErase(rawArgs(t, `{"x":490,"y":490,"w":10,"h":10}`))
	if len(o.shapes) != 1 || o.shapes[0].Kind != "label" {
		t.Fatalf("erase by rect left %+v", o.shapes)
	}
	o.applyErase(rawArgs(t, `{"x":0,"y":0,"w":1,"h":1}`))
	if len(o.shapes) != 1 {
		t.Fatal("an unrelated erase removed a shape")
	}
}

func TestPlaceCardAndAnswerBlocks(t *testing.T) {
	fs := inkFontSetUp()
	if fs.card.face == nil {
		t.Skip("no Windows fonts available")
	}
	lines, w, h := noteCardLayout("A note that is long enough to wrap over a few lines for the card", fs)
	if len(lines) < 2 || w < 120 || w > 280 || h <= 42 {
		t.Fatalf("note layout = %d lines, %v x %v", len(lines), w, h)
	}
	blocks := answerBlocks("## Heading\n- bullet one\n1. step\n\n```\ncode\n```\n---", fs)
	if len(blocks) < 5 {
		t.Fatalf("blocks = %+v", blocks)
	}
	if blocks[0].kind != "heading" || blocks[1].kind != "bullet" || blocks[2].kind != "numbered" {
		t.Fatalf("block order = %+v", blocks)
	}
	if _, h := answerLayout("## H\ntext", fs); h <= 60 || h > answerMaxHeight {
		t.Fatalf("answer height = %v", h)
	}
	r := placeCard(200, 100, &frect{300, 300, 0, 0}, frect{0, 0, 1200, 800}, 16, 40)
	if r.X != 314 || r.Y != 300 {
		t.Fatalf("placeCard right = %+v", r)
	}
	// No room right: clamps into the area.
	r = placeCard(200, 100, &frect{1100, 300, 0, 0}, frect{0, 0, 1200, 800}, 16, 40)
	if r.X+r.W > 1184 || r.Y+r.H > 784 {
		t.Fatalf("placeCard escaped its area: %+v", r)
	}
	// A free answer sits at the top-right of the area.
	r = placeCard(380, 100, nil, frect{0, 0, 1200, 800}, 16, 40)
	if r.X != 1200-16-380 || r.Y != 40 {
		t.Fatalf("free answer rect = %+v", r)
	}
}

func TestRendererDrawsInkStepAndCard(t *testing.T) {
	fs := inkFontSetUp()
	now := time.Now()
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	p := &painter{img: img, w: 640, h: 480}
	shapes := []Shape{
		{Kind: "stroke", Pts: []vec{{20, 20}, {120, 40}, {200, 100}}, Color: 0xFF2C80FC, start: now.Add(-time.Second), drawTime: time.Millisecond, until: now.Add(time.Minute)},
		{Kind: "marker", Pts: []vec{{20, 120}, {200, 120}}, Color: 0xFF2C80FC, start: now.Add(-time.Second), drawTime: time.Millisecond, until: now.Add(time.Minute)},
		{Kind: "step", X: 300, Y: 80, Step: 2, Label: "two", Color: 0xFF2C80FC, start: now.Add(-time.Second), drawTime: time.Millisecond, until: now.Add(time.Minute)},
		{Kind: "card", X: 400, Y: 200, Label: "hello note", Color: 0xFF2C80FC, Connector: true, start: now.Add(-time.Second), drawTime: time.Millisecond, until: now.Add(time.Minute)},
	}
	renderOverlay(p, shapes, &cursorModel{}, now, fs, 0)
	// count a few non-transparent pixels; the renderer's tint() layout is BGRA.
	nonZero := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			nonZero++
		}
	}
	if nonZero < 5000 {
		t.Fatalf("only %d drawn pixels", nonZero)
	}
}
