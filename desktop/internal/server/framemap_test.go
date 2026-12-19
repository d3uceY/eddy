package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

func decodeArg(t *testing.T, args map[string]json.RawMessage, key string) int {
	t.Helper()
	var n int
	if err := json.Unmarshal(args[key], &n); err != nil {
		t.Fatalf("%s = %s: %v", key, args[key], err)
	}
	return n
}

func TestOverlayArgsMapSecondDisplay(t *testing.T) {
	m := frameMap{X: 1920, Y: 0, W: 1920, H: 1080, FrameW: 960, FrameH: 540}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }

	got := overlayArgs("circle", map[string]json.RawMessage{"x": raw("480"), "y": raw("270"), "r": raw("60")}, m)
	if got["x"] == nil || decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 || decodeArg(t, got, "r") != 120 {
		t.Fatalf("circle mapped to %s", got)
	}

	got = overlayArgs("box", map[string]json.RawMessage{"x": raw("400"), "y": raw("200"), "w": raw("100"), "h": raw("50")}, m)
	if decodeArg(t, got, "x") != 2720 || decodeArg(t, got, "y") != 400 || decodeArg(t, got, "w") != 200 || decodeArg(t, got, "h") != 100 {
		t.Fatalf("box mapped to %s", got)
	}

	got = overlayArgs("arrow", map[string]json.RawMessage{"x1": raw("10"), "y1": raw("20"), "x2": raw("30"), "y2": raw("40")}, m)
	if decodeArg(t, got, "x1") != 1941 || decodeArg(t, got, "y1") != 41 || decodeArg(t, got, "x2") != 1981 || decodeArg(t, got, "y2") != 81 {
		t.Fatalf("arrow mapped to %s", got)
	}

	got = overlayArgs("point_at", map[string]json.RawMessage{"x": raw("480"), "y": raw("270"), "label": raw(`"Brave"`)}, m)
	if decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 || string(got["label"]) != `"Brave"` {
		t.Fatalf("point_at mapped to %s", got)
	}
}

func TestFrameMapUsesDisplayAndRegionGeometry(t *testing.T) {
	displays := []protocol.Display{
		{ID: 1, WidthPT: 1920, HeightPT: 1080, Origin: []float64{0, 0}},
		{ID: 2, WidthPT: 1920, HeightPT: 1200, Origin: []float64{1920, -1}},
	}
	m := frameMapFor(protocol.FrameMetaData{Width: 960, Height: 600, Display: 2}, displays, 960, 600)
	if m.X != 1920 || m.Y != -1 || m.W != 1920 || m.H != 1200 || m.FrameW != 960 || m.FrameH != 600 {
		t.Fatalf("display map = %+v", m)
	}
	// Private mode sends the cropped region instead of the whole display.
	m = frameMapFor(protocol.FrameMetaData{Width: 500, Height: 400, Display: 2, Region: []float64{-10, 30, 1000, 800}}, displays, 500, 400)
	if m.X != -10 || m.Y != 30 || m.W != 1000 || m.H != 800 {
		t.Fatalf("region map = %+v", m)
	}
}

type drawCall struct {
	verb string
	args map[string]json.RawMessage
}
type recordingOverlay struct {
	calls   []drawCall
	flights [][2]int
}

func (r *recordingOverlay) ApplyDraw(verb string, args map[string]json.RawMessage) {
	r.calls = append(r.calls, drawCall{verb, args})
}
func (r *recordingOverlay) DrawEvent(string) {}
func (r *recordingOverlay) FlyTo(x, y int)   { r.flights = append(r.flights, [2]int{x, y}) }

func TestActDrawUsesFrameDisplayOrigin(t *testing.T) {
	rec := &recordingOverlay{}
	s := startTestServer(t, Config{Provider: "fake:demo", Decider: "local", Overlay: rec})
	c := dial(t, s)
	sc := baseSession()
	sc.Displays = []protocol.Display{
		{ID: 1, WidthPT: 1920, HeightPT: 1080, Origin: []float64{0, 0}},
		{ID: 2, WidthPT: 1920, HeightPT: 1080, Origin: []float64{1920, 0}},
	}
	handshake(t, c, sc)

	img := image.NewRGBA(image.Rect(0, 0, 960, 540))
	img.Set(0, 0, color.RGBA{10, 20, 30, 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	msg, _ := protocol.PackMedia(protocol.MediaHeader{Kind: protocol.MediaJPEG, TS: 1, Seq: 1}, buf.Bytes())
	if err := c.WriteMessage(websocket.BinaryMessage, msg); err != nil {
		t.Fatal(err)
	}
	writeEnv(t, c, protocol.FrameMeta, protocol.FrameMetaData{Seq: 1, Width: 960, Height: 540, Display: 2, Scale: 0.5})
	ss, err := s.singleSession()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		ss.mu.Lock()
		_, mapped := ss.frameMaps[1]
		ss.mu.Unlock()
		if mapped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("frame.meta was not mapped")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := s.Act(context.Background(), []string{`circle 480 270 60`}); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("draw calls = %+v", rec.calls)
	}
	if got := rec.calls[0].args; decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 || decodeArg(t, got, "r") != 120 {
		t.Fatalf("Act painted in frame coordinates: %s", got)
	}
	if len(rec.flights) != 0 {
		t.Fatalf("a drawing should animate its ink, not fly the Drop: %v", rec.flights)
	}

	// A pointer action should fly the Drop to the action's mapped point
	// before the wire command is acknowledged.
	errCh := make(chan error, 1)
	go func() {
		_, err := s.Act(context.Background(), []string{`click 480 270`})
		errCh <- err
	}()
	for {
		e := readEnv(t, c)
		if e.Type != protocol.Commands {
			continue
		}
		d, err := protocol.DecodeData[protocol.CommandsData](e.Data)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Cmds) != 1 || d.Cmds[0].Line != "click 480 270" {
			t.Fatalf("commands = %+v", d.Cmds)
		}
		writeEnv(t, c, protocol.CommandResults, protocol.CommandResultsData{Results: []protocol.CommandResult{{CmdID: d.Cmds[0].CmdID, OK: true, At: 2}}})
		break
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
	if len(rec.flights) != 1 || rec.flights[0] != [2]int{2881, 541} {
		t.Fatalf("click flights = %v, want the mapped centre (2881,541)", rec.flights)
	}
}

func TestActionTargetUsesFrameMappingAndCommandPoint(t *testing.T) {
	m := frameMap{X: 1920, Y: 0, W: 1920, H: 1080, FrameW: 960, FrameH: 540}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	cases := []struct {
		verb string
		args map[string]json.RawMessage
		x, y int
		ok   bool
	}{
		{"click", map[string]json.RawMessage{"x": raw("480"), "y": raw("270")}, 2881, 541, true},
		{"move", map[string]json.RawMessage{"x": raw("480"), "y": raw("270")}, 2881, 541, true},
		{"scroll", map[string]json.RawMessage{"x": raw("480"), "y": raw("270"), "dx": raw("0"), "dy": raw("300")}, 2881, 541, true},
		{"drag", map[string]json.RawMessage{"x1": raw("10"), "y1": raw("20"), "x2": raw("30"), "y2": raw("40")}, 1941, 41, true},
		{"inspect", map[string]json.RawMessage{"x": raw("100"), "y": raw("200"), "w": raw("50"), "h": raw("40")}, 2171, 441, true},
		{"type", map[string]json.RawMessage{"text": raw("hello")}, 0, 0, false},
	}
	for _, c := range cases {
		x, y, ok := actionTarget(c.verb, c.args, m)
		if ok != c.ok || (ok && (x != c.x || y != c.y)) {
			t.Fatalf("actionTarget(%s) = %d,%d,%v; want %d,%d,%v", c.verb, x, y, ok, c.x, c.y, c.ok)
		}
	}
}

func TestOverlayArgsMapLineLabelAndText(t *testing.T) {
	m := frameMap{X: 1920, Y: 0, W: 1920, H: 1080, FrameW: 960, FrameH: 540}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }
	got := overlayArgs("line", map[string]json.RawMessage{"x1": raw("10"), "y1": raw("20"), "x2": raw("30"), "y2": raw("40")}, m)
	if decodeArg(t, got, "x1") != 1941 || decodeArg(t, got, "y2") != 81 {
		t.Fatalf("line mapped to %s", got)
	}
	for _, verb := range []string{"label", "text"} {
		got = overlayArgs(verb, map[string]json.RawMessage{"x": raw("480"), "y": raw("270"), "text": raw(`"Brave"`)}, m)
		if decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 || string(got["text"]) != `"Brave"` {
			t.Fatalf("%s mapped to %s", verb, got)
		}
	}
}

func TestOverlayArgsMapInkAndCards(t *testing.T) {
	m := frameMap{X: 1920, Y: 0, W: 1920, H: 1080, FrameW: 960, FrameH: 540}
	raw := func(s string) json.RawMessage { return json.RawMessage(s) }

	got := overlayArgs("stroke", map[string]json.RawMessage{"pts": raw("[[10,20],[30,40]]")}, m)
	var pts [][2]int
	if err := json.Unmarshal(got["pts"], &pts); err != nil || len(pts) != 2 || pts[0] != [2]int{1941, 41} || pts[1] != [2]int{1981, 81} {
		t.Fatalf("stroke pts = %s (%v)", got["pts"], err)
	}
	got = overlayArgs("pen", map[string]json.RawMessage{"x": raw("10"), "y": raw("20"), "moves": raw("[[5,5],[5,-5]]")}, m)
	if err := json.Unmarshal(got["pts"], &pts); err != nil || len(pts) != 3 || pts[0] != [2]int{1941, 41} || pts[1] != [2]int{1951, 51} || pts[2] != [2]int{1961, 41} {
		t.Fatalf("pen pts = %s (%v)", got["pts"], err)
	}
	got = overlayArgs("marker", map[string]json.RawMessage{"x": raw("10"), "y": raw("20"), "moves": raw("[[5,5]]")}, m)
	if err := json.Unmarshal(got["pts"], &pts); err != nil || len(pts) != 2 || pts[1] != [2]int{1951, 51} {
		t.Fatalf("marker pts = %s (%v)", got["pts"], err)
	}

	got = overlayArgs("step", map[string]json.RawMessage{"n": raw("2"), "x": raw("480"), "y": raw("270")}, m)
	if decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 || decodeArg(t, got, "n") != 2 {
		t.Fatalf("step mapped to %s", got)
	}
	for _, verb := range []string{"card", "answer"} {
		got = overlayArgs(verb, map[string]json.RawMessage{"x": raw("480"), "y": raw("270"), "text": raw("\"hi\"")}, m)
		if decodeArg(t, got, "x") != 2881 || decodeArg(t, got, "y") != 541 {
			t.Fatalf("%s mapped to %s", verb, got)
		}
	}
	got = overlayArgs("answer", map[string]json.RawMessage{"text": raw("\"hi\"")}, m)
	if _, ok := got["x"]; ok {
		t.Fatalf("a free answer has no point: %s", got)
	}
	got = overlayArgs("erase", map[string]json.RawMessage{"x": raw("400"), "y": raw("200"), "w": raw("100"), "h": raw("50")}, m)
	if decodeArg(t, got, "x") != 2720 || decodeArg(t, got, "y") != 400 || decodeArg(t, got, "w") != 200 || decodeArg(t, got, "h") != 100 {
		t.Fatalf("erase rect mapped to %s", got)
	}
	got = overlayArgs("erase", map[string]json.RawMessage{"id": raw("\"note\"")}, m)
	if string(got["id"]) != "\"note\"" {
		t.Fatalf("erase id changed: %s", got)
	}

	got = overlayArgs("el_box", map[string]json.RawMessage{"element": raw(`{"role":"AXButton","x":100,"y":50,"w":200,"h":100}`), "el": raw("1")}, m)
	var el struct{ X, Y, W, H int }
	if err := json.Unmarshal(got["element"], &el); err != nil || el.X != 2120 || el.Y != 100 || el.W != 400 || el.H != 200 {
		t.Fatalf("element rect = %s (%v)", got["element"], err)
	}
	var b []float64
	if json.Unmarshal(got["bounds"], &b) != nil || len(b) != 4 || b[0] != 1920 || b[2] != 1920 {
		t.Fatalf("el bounds = %s", got["bounds"])
	}
	if string(got["el"]) != "1" {
		t.Fatalf("el number lost: %s", got["el"])
	}
}
