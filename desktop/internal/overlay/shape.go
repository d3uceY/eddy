package overlay

import (
	"math"
	"time"
)

// Shape is one visible drawing. Geometry follows the parsed draw line:
// box/highlight/ellipse/circle keep their rectangle in X,Y,W,H; arrow and
// line keep the tail in X,Y and the head in W,H; stroke, pen and marker keep
// the absolute path in Pts; step, label, text, card and answer keep their
// anchor in X,Y. Element-addressed shapes carry the mapped element rect in
// TX,TY,TW,TH.
type Shape struct {
	Kind       string
	X, Y, W, H int
	Label      string
	Color      uint32 // 0xAARRGGBB; 0 means the default blue ink
	Width      float64
	Straight   bool
	Pts        []vec
	Step       int
	ID         string
	uid        uint64 // unique per applied drawing; the hover key
	OnElement  bool
	HasTarget  bool
	TX, TY     float64
	TW, TH     float64
	Connector  bool // cards drawn for a point/element get a dashed leader

	start    time.Time
	drawTime time.Duration
	until    time.Time
	keep     bool
}

// frect is a rectangle in the same coordinate space as vec.
type frect struct{ X, Y, W, H float64 }

func (r frect) inset(dx, dy float64) frect {
	return frect{r.X + dx, r.Y + dy, r.W - 2*dx, r.H - 2*dy}
}

func (r frect) contains(p vec) bool {
	return p.X >= r.X && p.X <= r.X+r.W && p.Y >= r.Y && p.Y <= r.Y+r.H
}

func (r frect) intersects(o frect) bool {
	return r.X < o.X+o.W && o.X < r.X+r.W && r.Y < o.Y+o.H && o.Y < r.Y+r.H
}

func (r frect) mid() vec { return vec{r.X + r.W/2, r.Y + r.H/2} }

func (r frect) clientBounds() frect {
	if r.W < 0 {
		r.X += r.W
		r.W = -r.W
	}
	if r.H < 0 {
		r.Y += r.H
		r.H = -r.H
	}
	return r
}

// bounds is the placement rectangle reference DrawBoard.erase and the hit
// test use: the shape's own rect, the bounding of a path, or the small anchor
// box of a badge, label, text or card.
func (s Shape) bounds() frect {
	switch s.Kind {
	case "line", "arrow":
		return frect{math.Min(float64(s.X), float64(s.W)), math.Min(float64(s.Y), float64(s.H)), math.Abs(float64(s.W) - float64(s.X)), math.Abs(float64(s.H) - float64(s.Y))}
	case "stroke", "pen", "marker":
		if len(s.Pts) == 0 {
			return frect{}
		}
		minX, minY, maxX, maxY := s.Pts[0].X, s.Pts[0].Y, s.Pts[0].X, s.Pts[0].Y
		for _, p := range s.Pts[1:] {
			minX, maxX = math.Min(minX, p.X), math.Max(maxX, p.X)
			minY, maxY = math.Min(minY, p.Y), math.Max(maxY, p.Y)
		}
		return frect{minX, minY, maxX - minX, maxY - minY}
	case "step", "label", "text":
		return frect{float64(s.X) - 13, float64(s.Y) - 13, 26, 26}
	case "card", "answer":
		if s.HasTarget {
			return frect{s.TX, s.TY, s.TW, s.TH}
		}
		return frect{float64(s.X) - 13, float64(s.Y) - 13, 26, 26}
	}
	return frect{float64(s.X), float64(s.Y), float64(s.W), float64(s.H)}
}

// anchor is the placement anchor: the end of a line or arrow, the centre of
// a badge, the top-centre of a label (or its point), and the point a card or
// text attaches to. Used by erase-by-area.
func (s Shape) anchor() vec {
	switch s.Kind {
	case "line", "arrow":
		return vec{float64(s.W), float64(s.H)}
	case "stroke", "pen", "marker":
		if len(s.Pts) > 0 {
			return s.Pts[0]
		}
	}
	return vec{float64(s.X), float64(s.Y)}
}

func (s Shape) isInk() bool { return s.Kind == "pen" || s.Kind == "marker" }

func (s Shape) isCard() bool { return s.Kind == "card" || s.Kind == "answer" }

// translated moves every screen coordinate in the shape. The painter draws
// in overlay-window coordinates: on a layout whose virtual screen begins left
// of or above the primary display, the origin is negative and everything
// coming from the frame map has to be shifted into the window.
func (s Shape) translated(dx, dy int) Shape {
	switch s.Kind {
	case "line", "arrow":
		s.X += dx
		s.Y += dy
		s.W += dx
		s.H += dy
	case "stroke", "pen", "marker":
		if len(s.Pts) > 0 {
			pts := make([]vec, len(s.Pts))
			for i, p := range s.Pts {
				pts[i] = vec{p.X + float64(dx), p.Y + float64(dy)}
			}
			s.Pts = pts
		}
	default:
		s.X += dx
		s.Y += dy
		if s.HasTarget {
			s.TX += float64(dx)
			s.TY += float64(dy)
		}
	}
	return s
}
