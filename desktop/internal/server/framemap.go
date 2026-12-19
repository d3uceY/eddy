package server

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/d3uceY/eddy/desktop/internal/protocol"
)

// frameMap is where one screenshot sits on the virtual screen. The reference
// client's Mapping (clients/brain/lines/src/mapping.rs) does the same job for
// input events: overlay coordinates are frame pixels, not screen points.
type frameMap struct {
	X, Y, W, H float64
	FrameW     int
	FrameH     int
}

func identityFrameMap(w, h int) frameMap {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return frameMap{W: float64(w), H: float64(h), FrameW: w, FrameH: h}
}

// frameMapFor applies the reference's mapping rules: a private-mode frame's
// Region is its own rect; otherwise Display names the full display from
// session.create. A client that sends neither (the offline Demo) keeps the
// old pixel-for-point mapping.
func frameMapFor(d protocol.FrameMetaData, displays []protocol.Display, fallbackW, fallbackH int) frameMap {
	w, h := d.Width, d.Height
	if w < 1 {
		w = fallbackW
	}
	if h < 1 {
		h = fallbackH
	}
	if w < 1 || h < 1 {
		return frameMap{}
	}
	if len(d.Region) == 4 && d.Region[2] > 0 && d.Region[3] > 0 {
		return frameMap{X: d.Region[0], Y: d.Region[1], W: d.Region[2], H: d.Region[3], FrameW: w, FrameH: h}
	}
	for _, display := range displays {
		if display.ID == d.Display && display.WidthPT > 0 && display.HeightPT > 0 {
			x, y := 0.0, 0.0
			if len(display.Origin) == 2 {
				x, y = display.Origin[0], display.Origin[1]
			}
			return frameMap{X: x, Y: y, W: display.WidthPT, H: display.HeightPT, FrameW: w, FrameH: h}
		}
	}
	return identityFrameMap(w, h)
}

func (m frameMap) valid() bool { return m.FrameW > 0 && m.FrameH > 0 && m.W > 0 && m.H > 0 }

func (s *Session) rememberFrameMapLocked(seq uint32, m frameMap) {
	if !m.valid() {
		return
	}
	if s.frameMaps == nil {
		s.frameMaps = map[uint32]frameMap{}
	}
	if _, ok := s.frameMaps[seq]; !ok {
		s.frameMapOrder = append(s.frameMapOrder, seq)
	}
	s.frameMaps[seq] = m
	for len(s.frameMapOrder) > 16 {
		delete(s.frameMaps, s.frameMapOrder[0])
		s.frameMapOrder = s.frameMapOrder[1:]
	}
}

// mappingForSeq is the geometry for the frame a command was planned on. A
// client that never sent frame.meta (older fake tests, the Demo) maps one
// point per screenshot pixel, like the reference Mapping.for_frame fallback.
func (s *Session) mappingForSeq(seq uint32) frameMap {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m, ok := s.frameMaps[seq]; ok {
		return m
	}
	return identityFrameMap(s.lastFrameW, s.lastFrameH)
}

func (m frameMap) sx() float64 { return m.W / float64(m.FrameW) }
func (m frameMap) sy() float64 { return m.H / float64(m.FrameH) }

// point is the centre of screenshot pixel (x, y) in global points, clamped to
// the frame as the reference Mapping.toGlobal does.
func (m frameMap) point(x, y float64) (float64, float64) {
	x = math.Max(0, math.Min(x, float64(m.FrameW-1)))
	y = math.Max(0, math.Min(y, float64(m.FrameH-1)))
	return m.X + (x+0.5)*m.sx(), m.Y + (y+0.5)*m.sy()
}

func numArg(args map[string]json.RawMessage, key string) (float64, bool) {
	b, ok := args[key]
	if !ok {
		return 0, false
	}
	var n float64
	if json.Unmarshal(b, &n) != nil {
		return 0, false
	}
	return n, true
}

// overlayArgs turns the parser's screenshot-pixel arguments into the global
// points the Win32 overlay paints. Arguments that are not valid numbers are
// left for the overlay to ignore, as before.
func overlayArgs(verb string, args map[string]json.RawMessage, m frameMap) map[string]json.RawMessage {
	if !m.valid() {
		return args
	}
	out := make(map[string]json.RawMessage, len(args))
	for k, v := range args {
		out[k] = v
	}
	set := func(key string, v float64) { out[key], _ = json.Marshal(int(math.Round(v))) }
	point := func(xk, yk string) bool {
		x, ok1 := numArg(args, xk)
		y, ok2 := numArg(args, yk)
		if !ok1 || !ok2 {
			return false
		}
		gx, gy := m.point(x, y)
		set(xk, gx)
		set(yk, gy)
		return true
	}
	if strings.HasPrefix(verb, "el_") {
		// The parser hands over the element's frame-pixel rect. Placements
		// that need it (card anchors, arrow starts) read the mapped rect.
		if el := mapElementArgs(args, m); el != nil {
			out["element"], _ = json.Marshal(el)
			out["bounds"], _ = json.Marshal([4]float64{m.X, m.Y, m.W, m.H})
		}
		return out
	}
	switch verb {
	case "point_at", "circle", "label", "text", "step", "card", "answer":
		if point("x", "y") && verb == "circle" {
			if r, ok := numArg(args, "r"); ok {
				set("r", r*m.sx())
			}
		}
	case "arrow", "line":
		xf, ok1 := numArg(args, "x1")
		yf, ok2 := numArg(args, "y1")
		xt, ok3 := numArg(args, "x2")
		yt, ok4 := numArg(args, "y2")
		if ok1 && ok2 && ok3 && ok4 {
			gx1, gy1 := m.point(xf, yf)
			gx2, gy2 := m.point(xt, yt)
			set("x1", gx1)
			set("y1", gy1)
			set("x2", gx2)
			set("y2", gy2)
		}
	case "box", "highlight", "ellipse", "erase":
		x, ok1 := numArg(args, "x")
		y, ok2 := numArg(args, "y")
		w, ok3 := numArg(args, "w")
		h, ok4 := numArg(args, "h")
		if ok1 && ok2 && ok3 && ok4 {
			// toGlobal is the pixel centre; a box starts at its corner.
			gx, gy := m.point(x, y)
			halfX, halfY := m.sx()/2, m.sy()/2
			set("x", gx-halfX)
			set("y", gy-halfY)
			set("w", w*m.sx())
			set("h", h*m.sy())
		}
	case "stroke", "pen", "marker":
		if pts, ok := framePoints(verb, args); ok {
			mapped := make([][2]int, 0, len(pts))
			for _, p := range pts {
				gx, gy := m.point(p[0], p[1])
				mapped = append(mapped, [2]int{int(math.Round(gx)), int(math.Round(gy))})
			}
			out["pts"], _ = json.Marshal(mapped)
		}
	}
	return out
}

// framePoints is the absolute frame-pixel path of a stroke. Pen and marker
// write relative moves; the overlay only needs the resulting polyline.
func framePoints(verb string, args map[string]json.RawMessage) ([][2]float64, bool) {
	if verb == "stroke" {
		var pts [][2]float64
		if json.Unmarshal(args["pts"], &pts) != nil || len(pts) < 2 {
			return nil, false
		}
		return pts, true
	}
	x, ok1 := numArg(args, "x")
	y, ok2 := numArg(args, "y")
	if !ok1 || !ok2 {
		return nil, false
	}
	var moves [][2]float64
	if json.Unmarshal(args["moves"], &moves) != nil || len(moves) == 0 {
		return nil, false
	}
	pts := make([][2]float64, 0, len(moves)+1)
	pts = append(pts, [2]float64{x, y})
	cx, cy := x, y
	for _, d := range moves {
		cx, cy = cx+d[0], cy+d[1]
		pts = append(pts, [2]float64{cx, cy})
	}
	return pts, true
}

// mapElementArgs rewrites an accessibility element's frame-pixel rect into
// global points. The other fields are passed through untouched.
func mapElementArgs(args map[string]json.RawMessage, m frameMap) map[string]json.RawMessage {
	var el map[string]json.RawMessage
	if json.Unmarshal(args["element"], &el) != nil {
		return nil
	}
	x, ok1 := numArg(el, "x")
	y, ok2 := numArg(el, "y")
	w, ok3 := numArg(el, "w")
	h, ok4 := numArg(el, "h")
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return nil
	}
	setNum := func(k string, v float64) { el[k], _ = json.Marshal(int(math.Round(v))) }
	setNum("x", m.X+x*m.sx())
	setNum("y", m.Y+y*m.sy())
	setNum("w", w*m.sx())
	setNum("h", h*m.sy())
	return el
}

// actionTarget is the screenshot point a pointer action acts on, in the same
// screen space as the overlay. It mirrors reference Commands.point: first
// point for drag, centre for inspect, the coordinate for move/click/double/
// scroll. The Drop flies there for visual feedback; the action is not delayed.
func actionTarget(verb string, args map[string]json.RawMessage, m frameMap) (int, int, bool) {
	if !m.valid() {
		return 0, 0, false
	}
	var x, y float64
	var ok bool
	switch verb {
	case "move", "click", "double", "scroll":
		x, ok = numArg(args, "x")
		if ok {
			var yok bool
			y, yok = numArg(args, "y")
			ok = yok
		}
	case "drag":
		x, ok = numArg(args, "x1")
		if ok {
			var yok bool
			y, yok = numArg(args, "y1")
			ok = yok
		}
	case "inspect":
		x, ok = numArg(args, "x")
		y, y = 0, 0
		if ok {
			var w, h float64
			w, ok = numArg(args, "w")
			if ok {
				h, ok = numArg(args, "h")
			}
			if ok {
				y, ok = numArg(args, "y")
				if ok {
					x, y = x+w/2, y+h/2
				}
			}
		}
	default:
		return 0, 0, false
	}
	if !ok {
		return 0, 0, false
	}
	gx, gy := m.point(x, y)
	return int(math.Round(gx)), int(math.Round(gy)), true
}
