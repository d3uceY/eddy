//go:build windows

package overlay

import (
	"math"
	"time"
)

// ---------------------------------------------------- drawing interactions --
// The overlay is click-through everywhere except over a drawing, its hover
// close button, or an answer card. These are the Go ports of DrawHitTest and
// DrawMetrics.closeRect: the pointer is tested in screen space, topmost first.

// closeRectFor is DrawMetrics.closeRect: an 18x18 circle at the shape's
// top-right corner (the tail for a line or arrow, the anchor for a badge or
// label, the bounding corner for everything else).
func closeRectFor(s Shape) frect {
	var cx, cy float64
	switch s.Kind {
	case "arrow", "line":
		cx, cy = float64(s.X), float64(s.Y)
	case "step", "label", "text":
		cx, cy = float64(s.X)+14, float64(s.Y)-14
	default:
		if s.Kind == "stroke" || s.Kind == "pen" || s.Kind == "marker" {
			r := s.bounds()
			cx, cy = r.X+r.W, r.Y
		} else {
			cx, cy = float64(s.X+s.W), float64(s.Y)
		}
	}
	return frect{cx - 9, cy - 9, 18, 18}
}

func distPointSegment(p, a, b vec) float64 {
	dx, dy := b.X-a.X, b.Y-a.Y
	if dx == 0 && dy == 0 {
		return math.Hypot(p.X-a.X, p.Y-a.Y)
	}
	t := ((p.X-a.X)*dx + (p.Y-a.Y)*dy) / (dx*dx + dy*dy)
	t = clamp01(t)
	return math.Hypot(p.X-(a.X+t*dx), p.Y-(a.Y+t*dy))
}

func polylineNear(pts []vec, p vec, half float64) bool {
	for i := 0; i+1 < len(pts); i++ {
		if distPointSegment(p, pts[i], pts[i+1]) <= half {
			return true
		}
	}
	return false
}

// shapeLabelPill is the pill rect a shape's label draws, when it has one.
func shapeLabelPill(s Shape, fs *inkFonts, cw, ch int) (frect, bool) {
	if s.Label == "" {
		return frect{}, false
	}
	w := math.Ceil(stringWidth(fs.label, s.Label)) + 38
	h := math.Max(22, math.Ceil(fs.label.height+8))
	switch s.Kind {
	case "label":
		return frect{float64(s.X) - w/2, float64(s.Y), w, h}, true
	case "text":
		f := fs.text
		if f.face == nil {
			return frect{}, false
		}
		return frect{float64(s.X), float64(s.Y) - f.height/2, stringWidth(f, s.Label) + 18, f.height}, true
	default:
		cx, top := shapeLabelAnchor(s, w, h, cw, ch)
		return frect{cx - w/2, top, w, h}, true
	}
}

// hitShapes returns the topmost hit at screen point p: "close" for the hovered
// shape's close button, "shape" for a drawing, or "answer" for an answer card.
// A note card, a fade and the empty interior of a box are click-through.
func hitShapes(shapes []Shape, p vec, now time.Time, hoverUID uint64, fs *inkFonts, cw, ch int) (string, uint64) {
	if hoverUID != 0 {
		for _, s := range shapes {
			if s.uid == hoverUID && closeRectFor(s).inset(-3, -3).contains(p) {
				return "close", hoverUID
			}
		}
	}
	for i := len(shapes) - 1; i >= 0; i-- {
		s := shapes[i]
		if s.uid == 0 || shapeOpacity(s, now) <= 0.3 {
			continue
		}
		if s.Kind == "answer" {
			if shapeCardRect(s, fs, cw, ch).contains(p) {
				return "answer", s.uid
			}
			continue
		}
		if s.Kind == "card" || s.Kind == "erase" {
			continue
		}
		// Solids: badges, labels, text and their pills.
		if pill, ok := shapeLabelPill(s, fs, cw, ch); ok && pill.contains(p) {
			return "shape", s.uid
		}
		if s.Kind == "step" {
			if math.Hypot(p.X-float64(s.X), p.Y-float64(s.Y)) <= 13 {
				return "shape", s.uid
			}
		}
		// The stroked path, with the reference's hit band (at least 12 wide).
		var pts []vec
		if s.Kind == "stroke" || s.Kind == "pen" || s.Kind == "marker" {
			pts = catmullPolyline(s.Pts)
		} else {
			pts, _ = s.outline()
		}
		if len(pts) > 1 {
			half := math.Max(12, shapeStrokeWidth(s)+8) / 2
			if polylineNear(pts, p, half) {
				return "shape", s.uid
			}
		}
	}
	return "", 0
}

// drawCloseButton paints the hover-only close disc (DrawRenderer.closeButton).
func drawCloseButton(p *painter, r frect) {
	c := r.mid()
	disc := ellipsePoints(c.X, c.Y, 9, 9)
	p.fillPolygon(ellipsePoints(c.X, c.Y+1, 9.5, 9.5), cursorShadowRGB, 0.22)
	p.fillPolygon(disc, 0xF5F6F9, 0.96)
	p.strokePolyline(append(disc, disc[0]), 1, cardHairlineRGB, 0.15)
	l := 4.0
	p.strokePolyline([]vec{{c.X - l, c.Y - l}, {c.X + l, c.Y + l}}, 1.6, cardInkRGB, 0.8)
	p.strokePolyline([]vec{{c.X + l, c.Y - l}, {c.X - l, c.Y + l}}, 1.6, cardInkRGB, 0.8)
}

// ---- overlay wiring --------------------------------------------------------

// SetOnDismiss registers the callback for a user click that dismissed a
// drawing. ids holds the drawing's @id when it had one (the reference sends
// none for unnamed drawings).
func (o *Overlay) SetOnDismiss(f func(ids []string)) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.onDismiss = f
	o.mu.Unlock()
}

// pointerHit tests the overlay's current shapes at a screen point.
func (o *Overlay) pointerHit(px, py float64) (kind string, uid uint64, hit bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	fs := inkFontSetUp()
	kind, uid = hitShapes(o.shapes, vec{px, py}, time.Now(), o.hover, fs, o.width, o.height)
	if kind == "" && o.cursor.Label != "" {
		_, stop := statePillGeometry(&o.cursor, fs)
		if stop.contains(vec{px, py}) {
			return "stop", 0, true
		}
	}
	return kind, uid, kind != ""
}

// SetStateLabel is the protocol state word (sendLabel) the Drop shows in its
// pill. An empty label hides the pill.
func (o *Overlay) SetStateLabel(label string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	same := o.cursor.Label == label
	o.cursor.Label = label
	o.mu.Unlock()
	if !same {
		// Do not block on UpdateWindow here: this runs inside the session
		// handshake. InvalidateRect alone lets GetMessage deliver WM_PAINT.
		o.invalidateSoon()
	}
}

// SetOnStop registers what the label pill's stop button calls.
func (o *Overlay) SetOnStop(f func()) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.onStop = f
	o.mu.Unlock()
}

func (o *Overlay) triggerStop() {
	o.mu.Lock()
	cb := o.onStop
	o.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// setHover records a new hover key and repaints when it changed (the close
// button is visible only while its drawing is hovered).
func (o *Overlay) setHover(uid uint64) {
	o.mu.Lock()
	changed := o.hover != uid
	o.hover = uid
	o.mu.Unlock()
	if changed {
		o.invalidate()
	}
}

// dismissUID removes one drawing by its hover key and tells the server about
// the user's dismissal. It mirrors DrawingStore.dismiss.
func (o *Overlay) dismissUID(uid uint64) {
	if uid == 0 {
		return
	}
	var ids []string
	o.mu.Lock()
	kept := o.shapes[:0]
	for _, s := range o.shapes {
		if s.uid == uid {
			if s.ID != "" {
				ids = append(ids, s.ID)
			}
			continue
		}
		kept = append(kept, s)
	}
	o.shapes = kept
	if o.hover == uid {
		o.hover = 0
	}
	cb := o.onDismiss
	o.mu.Unlock()
	if cb != nil {
		cb(ids)
	}
	o.invalidate()
}
