//go:build windows

package overlay

import (
	"math"
)

// statePillGeometry lays out the label pill under the Drop (LabelPill): the
// state dot, the state word, and the 18 px stop button at its right end.
// top is derived from the Drop body centre (tip + 14.5) plus the 22 pt gap.
func statePillGeometry(c *cursorModel, fs *inkFonts) (pill frect, stop frect) {
	if c == nil || c.Label == "" {
		return frect{}, frect{}
	}
	tw := math.Ceil(stringWidth(fs.label, c.Label))
	w := 10 + 6 + 7 + tw + 7 + 18 + 4
	h := 26.0
	cx := c.X + (cursorCenterX - cursorHotX)
	cy := c.Y + (cursorCenterY - cursorHotY) + 22
	pill = frect{cx - w/2, cy, w, h}
	stop = frect{pill.X + w - 4 - 18, pill.Y + 4, 18, 18}
	return
}

// stateDotRGB is BuddyState.dot in the port's blue palette: amber while
// waiting, red on error, green when done, the cursor blue otherwise.
func stateDotRGB(label string) uint32 {
	switch label {
	case "Waiting for you", "Paused":
		return 0xF2A600
	case "Error":
		return 0xE3365A
	case "Done":
		return 0x1FA971
	}
	return defaultInkRGB
}

// drawStatePill paints the state word under the Drop. A hovered stop button
// is marked with a stronger disc.
func drawStatePill(p *painter, c *cursorModel, fs *inkFonts) {
	pill, stop := statePillGeometry(c, fs)
	if pill.W <= 0 {
		return
	}
	r := pill.H / 2
	p.fillPolygon(roundedRectPoints(pill.X+1, pill.Y+2, pill.W, pill.H, r), cursorShadowRGB, 0.16)
	p.fillPolygon(roundedRectPoints(pill.X, pill.Y, pill.W, pill.H, r), 0xFFFFFF, 0.95)
	p.strokePolyline(roundedRectPoints(pill.X, pill.Y, pill.W, pill.H, r), 1, cardHairlineRGB, 0.10)

	// State dot.
	cy := pill.Y + pill.H/2
	p.fillDisc(pill.X+10+3, cy, 3, stateDotRGB(c.Label), 1)
	// The word.
	tx := pill.X + 10 + 6 + 7
	drawInkString(p.img, fs.label, c.Label, tx, fs.label.baseline(cy), cardInkRGB, 1)

	// Stop button: an ink-tinted disc with a small square.
	sc := stop.mid()
	if stop.contains(vec{c.X, c.Y}) {
		// never reached; the stop hover state is not tracked in cursorModel
	}
	fill := 0.10
	if c.StopHover {
		fill = 0.20
	}
	p.fillDisc(sc.X, sc.Y, 9, cardInkRGB, fill)
	p.fillPolygon(roundedRectPoints(sc.X-3.5, sc.Y-3.5, 7, 7, 1.5), cardInkRGB, 0.95)
}
