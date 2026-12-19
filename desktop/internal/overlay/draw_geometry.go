//go:build windows

package overlay

import (
	"math"
	"time"
)

// ---------------------------------------------------------- draw geometry --
// Ports of the pure parts of DrawGeometry.swift used by the Win32 renderer.

func polylineLen(pts []vec) float64 {
	total := 0.0
	for i := 1; i < len(pts); i++ {
		total += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	return total
}

// inkDuration follows Polyline.duration: length / speed seconds, held
// between 0.2 and 6 so a tiny dot is visible and a huge stroke still ends.
func inkDuration(pts []vec, speed float64) time.Duration {
	if speed < 1 {
		speed = 1
	}
	d := polylineLen(pts) / speed
	if d < 0.2 {
		d = 0.2
	}
	if d > 6 {
		d = 6
	}
	return time.Duration(d * float64(time.Second))
}

// catmullPolyline turns the sampled points into the same cubic Bezier per
// segment that Smooth.segments builds in SwiftUI (Catmull-Rom, tension 1/6).
// The rasterizer only fills polygons, so each cubic is broken into short
// line pieces here.
func catmullPolyline(pts []vec) []vec {
	if len(pts) < 3 {
		return pts
	}
	out := []vec{pts[0]}
	const steps = 10
	for i := 0; i+1 < len(pts); i++ {
		p0 := pts[max(0, i-1)]
		p1 := pts[i]
		p2 := pts[i+1]
		p3 := pts[min(len(pts)-1, i+2)]
		c1 := vec{p1.X + (p2.X-p0.X)/6, p1.Y + (p2.Y-p0.Y)/6}
		c2 := vec{p2.X - (p3.X-p1.X)/6, p2.Y - (p3.Y-p1.Y)/6}
		for s := 1; s <= steps; s++ {
			t := float64(s) / steps
			u := 1 - t
			x := u*u*u*p1.X + 3*u*u*t*c1.X + 3*u*t*t*c2.X + t*t*t*p2.X
			y := u*u*u*p1.Y + 3*u*u*t*c1.Y + 3*u*t*t*c2.Y + t*t*t*p2.Y
			out = append(out, vec{x, y})
		}
	}
	return out
}

// edgePoint is where the segment from p to the centre enters r.
func edgePoint(r frect, from, center vec) vec {
	dx, dy := from.X-center.X, from.Y-center.Y
	if dx == 0 && dy == 0 {
		return center
	}
	tx, ty := math.Inf(1), math.Inf(1)
	if dx != 0 {
		tx = r.W / 2 / math.Abs(dx)
	}
	if dy != 0 {
		ty = r.H / 2 / math.Abs(dy)
	}
	t := math.Min(math.Min(tx, ty), 1)
	return vec{center.X + dx*t, center.Y + dy*t}
}

// arrowToElement comes in from outside the element, up-left first, stopping
// just short of its edge. bounds is the display the drawing sits on.
func arrowToElement(el frect, bounds *frect, reach float64) (vec, vec) {
	c := el.mid()
	dirs := [4][2]float64{{-1, -1}, {1, -1}, {-1, 1}, {1, 1}}
	start := vec{el.X - reach, el.Y - reach*0.6}
	for _, d := range dirs {
		x := el.X
		if d[0] > 0 {
			x = el.X + el.W
		}
		y := el.Y
		if d[1] > 0 {
			y = el.Y + el.H
		}
		s := vec{x + d[0]*reach, y + d[1]*reach*0.6}
		if bounds == nil || bounds.inset(12, 12).contains(s) {
			start = s
			break
		}
	}
	end := edgePoint(el.inset(-6, -6), start, c)
	return start, end
}

// placeOnElement applies DrawGeometry.placeOnElement: where an element-shaped
// box, ellipse, circle, arrow, step, label or card lands around the element.
func placeOnElement(s *Shape, el frect, bounds *frect) bool {
	switch s.Kind {
	case "box", "highlight":
		r := el.inset(-4, -4)
		s.X, s.Y, s.W, s.H = int(math.Round(r.X)), int(math.Round(r.Y)), int(math.Round(r.W)), int(math.Round(r.H))
	case "ellipse":
		r := el.inset(-10, -8)
		s.X, s.Y, s.W, s.H = int(math.Round(r.X)), int(math.Round(r.Y)), int(math.Round(r.W)), int(math.Round(r.H))
	case "circle":
		r := math.Hypot(el.W, el.H)/2 + 4
		c := el.mid()
		s.X, s.Y = int(math.Round(c.X-r)), int(math.Round(c.Y-r))
		s.W, s.H = int(math.Round(2*r)), int(math.Round(2*r))
	case "arrow":
		a, b := arrowToElement(el, bounds, 90)
		s.X, s.Y = int(math.Round(a.X)), int(math.Round(a.Y))
		s.W, s.H = int(math.Round(b.X)), int(math.Round(b.Y))
	case "step":
		s.X, s.Y = int(math.Round(el.X-4)), int(math.Round(el.Y+el.H/2))
	case "label":
		s.X, s.Y = int(math.Round(el.X+el.W/2)), int(math.Round(el.Y+el.H+6))
	case "card", "answer":
		s.X, s.Y = int(math.Round(el.X+el.W+12)), int(math.Round(el.Y))
		s.HasTarget = true
		s.TX, s.TY, s.TW, s.TH = el.X, el.Y, el.W, el.H
		s.Connector = true
	default:
		return false
	}
	return true
}
