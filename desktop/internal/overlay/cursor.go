package overlay

import (
	"math"
	"time"
)

// vec is a point in global screen points.
type vec struct{ X, Y float64 }

type trailDot struct {
	Pt   vec
	Size float64
	Amax float64
}

// cursorFlight is the SwiftUI Flight.swift drop flight: a quadratic Bezier that
// arcs upward to its target, with a short trail, a tilt into the turn, and a
// small swell in the middle. It is pure math so the animation can be tested
// without a window.
type cursorFlight struct {
	start, control, end vec
	started             time.Time
	duration            time.Duration
	hold                time.Duration
}

func planCursorFlight(from, to vec, at time.Time, hold time.Duration) *cursorFlight {
	dx, dy := to.X-from.X, to.Y-from.Y
	d := math.Hypot(dx, dy)
	var nx, ny float64
	if d > 1e-9 {
		nx, ny = -dy/d, dx/d
		if ny > 0 || (ny == 0 && nx > 0) {
			nx, ny = -nx, -ny
		}
	}
	lift := math.Min(d*0.22, 110)
	control := vec{(from.X+to.X)/2 + nx*lift, (from.Y+to.Y)/2 + ny*lift}
	dur := math.Min(math.Max(d/900, 0.55), 1.2)
	if d < 1 {
		dur = 0
	}
	return &cursorFlight{start: from, control: control, end: to, started: at, duration: time.Duration(dur * float64(time.Second)), hold: hold}
}

func (f *cursorFlight) progress(at time.Time) float64 {
	if f == nil || f.duration <= 0 {
		return 1
	}
	u := float64(at.Sub(f.started)) / float64(f.duration)
	if u < 0 {
		return 0
	}
	if u > 1 {
		return 1
	}
	return u
}

func easeInOutCubic(u float64) float64 {
	if u < 0.5 {
		return 4 * u * u * u
	}
	return 1 - math.Pow(-2*u+2, 3)/2
}

func add(a, b vec) vec { return vec{a.X + b.X, a.Y + b.Y} }

func (f *cursorFlight) point(e float64) vec {
	a := (1 - e) * (1 - e)
	b := 2 * (1 - e) * e
	c := e * e
	return vec{a*f.start.X + b*f.control.X + c*f.end.X, a*f.start.Y + b*f.control.Y + c*f.end.Y}
}

// pose mirrors Flight.swift pose(at:): position, clockwise tilt in degrees
// (the Drop's tip points up-left, -135 degrees, at rest), and scale.
func (f *cursorFlight) pose(at time.Time) (p vec, tilt, scale float64) {
	u := f.progress(at)
	if u >= 1 {
		return f.end, 0, 1
	}
	e := easeInOutCubic(u)
	tx := 2*(1-e)*(f.control.X-f.start.X) + 2*e*(f.end.X-f.control.X)
	ty := 2*(1-e)*(f.control.Y-f.start.Y) + 2*e*(f.end.Y-f.control.Y)
	angle := math.Atan2(ty, tx)*180/math.Pi + 135
	for angle > 180 {
		angle -= 360
	}
	for angle < -180 {
		angle += 360
	}
	w := math.Sin(math.Pi * u)
	tilt = math.Max(-40, math.Min(40, angle*w))
	scale = 1 + 0.12*w
	return f.point(e), tilt, scale
}

// trail returns the last 12 dots, newest first, as Flight.swift does: each dot
// is (diameter 7 down to 1, opacity 0.45 down to 0) along 22 ms of the path.
func (f *cursorFlight) trail(at time.Time) []trailDot {
	if f == nil || !at.Before(f.started.Add(f.duration)) {
		return nil
	}
	const n = 12
	out := make([]trailDot, 0, n)
	for i := 1; i <= n; i++ {
		t := at.Add(-time.Duration(i) * 22 * time.Millisecond)
		if !t.After(f.started) {
			break
		}
		k := float64(i-1) / float64(n-1)
		out = append(out, trailDot{Pt: f.point(easeInOutCubic(f.progress(t))), Size: 7 - 6*k, Amax: 0.45 * (1 - k)})
	}
	return out
}

type rippleState struct {
	Pt    vec
	Start time.Time
}

// cursorModel is the small portable part of the macOS BuddyModel: follows the
// real pointer at rest, flies to a target, then settles back. The OS calls
// only supply the pointer position and the clock.
type cursorModel struct {
	X, Y, VX, VY float64
	Tilt, Scale  float64
	Ready        bool
	Label        string // protocol state label shown under the Drop
	StopHover    bool
	last         time.Time
	Flight       *cursorFlight
	HoldUntil    time.Time
	Ripple       *rippleState
}

const (
	restOffsetX = 24.0
	restOffsetY = 20.0
	springK     = 120.0
	springDamp  = 2 * 10.95445115010332 * 0.72 // 2*sqrt(springK)*0.72
)

func (c *cursorModel) init(at time.Time, px, py float64) {
	c.X, c.Y = px+restOffsetX, py+restOffsetY
	c.VX, c.VY = 0, 0
	c.last = at
	c.Ready = true
}

// flyTo starts a flight from the current pose. It is the Windows port of
// BuddyModel.fly(to:). The real mouse pointer is not moved.
func (c *cursorModel) flyTo(x, y float64, at time.Time, hold time.Duration) {
	c.HoldUntil = time.Time{}
	c.Flight = planCursorFlight(vec{c.X, c.Y}, vec{x, y}, at, hold)
}

// step advances the model to now. It reports whether anything visible changed
// so the caller can avoid repainting a static overlay at 60 Hz.
func (c *cursorModel) step(now time.Time, px, py float64) bool {
	if !c.Ready {
		c.init(now, px, py)
		return true
	}
	dt := now.Sub(c.last).Seconds()
	c.last = now
	if dt < 0 {
		dt = 0
	} else if dt > 0.05 {
		dt = 0.05
	}
	changed := false
	if c.Ripple != nil && now.Sub(c.Ripple.Start) >= 600*time.Millisecond {
		c.Ripple = nil
		changed = true
	}
	if c.Flight != nil {
		f := c.Flight
		if f.progress(now) >= 1 {
			c.X, c.Y = f.end.X, f.end.Y
			c.Tilt, c.Scale = 0, 1
			c.VX, c.VY = 0, 0
			c.Flight = nil
			c.HoldUntil = now.Add(f.hold)
			c.Ripple = &rippleState{Pt: f.end, Start: now}
			return true
		}
		pos, tilt, scale := f.pose(now)
		c.X, c.Y, c.Tilt, c.Scale = pos.X, pos.Y, tilt, scale
		return true // an in-flight trailing Drop is redrawn every tick
	}
	if c.Ripple != nil {
		changed = true
	}
	if now.Before(c.HoldUntil) {
		return changed
	}
	// Critically-damped-ish spring toward pointer + rest offset, from
	// BuddyModel.advance: k = 120, damping = 2*sqrt(k)*0.72.
	tx, ty := px+restOffsetX, py+restOffsetY
	ax := springK*(tx-c.X) - springDamp*c.VX
	ay := springK*(ty-c.Y) - springDamp*c.VY
	c.VX += ax * dt
	c.VY += ay * dt
	nx, ny := c.X+c.VX*dt, c.Y+c.VY*dt
	if math.Abs(nx-c.X) > 0.01 || math.Abs(ny-c.Y) > 0.01 {
		changed = true
	}
	c.X, c.Y = nx, ny
	if math.Abs(c.X-tx) < 0.05 && math.Abs(c.Y-ty) < 0.05 && math.Abs(c.VX) < 0.5 && math.Abs(c.VY) < 0.5 {
		if c.X != tx || c.Y != ty || c.VX != 0 || c.VY != 0 {
			changed = true
		}
		c.X, c.Y = tx, ty
		c.VX, c.VY = 0, 0
	}
	return changed
}

// translated is the same shift for the Drop. The model stays in screen
// coordinates; the copied snapshot handed to the painter is in window space.
func (c cursorModel) translated(dx, dy float64) cursorModel {
	c.X += dx
	c.Y += dy
	if c.Flight != nil {
		f := *c.Flight
		f.start = vec{f.start.X + dx, f.start.Y + dy}
		f.control = vec{f.control.X + dx, f.control.Y + dy}
		f.end = vec{f.end.X + dx, f.end.Y + dy}
		c.Flight = &f
	}
	if c.Ripple != nil {
		r := *c.Ripple
		r.Pt = vec{r.Pt.X + dx, r.Pt.Y + dy}
		c.Ripple = &r
	}
	return c
}
