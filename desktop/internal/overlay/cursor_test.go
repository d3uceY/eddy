package overlay

import (
	"math"
	"testing"
	"time"
)

func TestCursorFlightArcsUpAndLands(t *testing.T) {
	start := time.Unix(100, 0)
	f := planCursorFlight(vec{100, 500}, vec{900, 500}, start, 0)
	if f.duration < 550*time.Millisecond || f.duration > 1200*time.Millisecond {
		t.Fatalf("duration = %v, want the SwiftUI 0.55-1.2 s clamp", f.duration)
	}
	mid, tilt, scale := f.pose(start.Add(f.duration / 2))
	if mid.Y >= 500 {
		t.Fatalf("midpoint Y = %v, want an upward arc (control Y %v)", mid.Y, f.control.Y)
	}
	if scale <= 1 || math.Abs(tilt) > 40 {
		t.Fatalf("midpoint pose scale=%v tilt=%v, want a small tilt and swell", scale, tilt)
	}
	end, tilt, scale := f.pose(start.Add(f.duration))
	if end.X != 900 || end.Y != 500 || tilt != 0 || scale != 1 {
		t.Fatalf("landed pose = %+v tilt=%v scale=%v", end, tilt, scale)
	}
	tr := f.trail(start.Add(f.duration / 2))
	if len(tr) == 0 || tr[0].Size < tr[len(tr)-1].Size || tr[0].Amax <= 0 {
		t.Fatalf("trail = %+v, want newer dots larger and more opaque", tr)
	}
	if got := f.trail(start.Add(f.duration)); got != nil {
		t.Fatalf("trail after landing = %+v, want none", got)
	}
}

func TestCursorFollowsThenSettlesAndReturnsAfterFlight(t *testing.T) {
	now := time.Unix(200, 0)
	c := &cursorModel{}
	if !c.step(now, 100, 100) {
		t.Fatal("first step should expose the Drop")
	}
	for i := 0; i < 300; i++ {
		now = now.Add(16 * time.Millisecond)
		c.step(now, 100, 100)
	}
	if c.X != 124 || c.Y != 120 {
		t.Fatalf("resting drop at %v,%v, want pointer + (24,20)", c.X, c.Y)
	}
	if c.step(now.Add(16*time.Millisecond), 100, 100) {
		t.Fatal("a resting cursor should not repaint at 60 Hz")
	}
	now = now.Add(16 * time.Millisecond)
	c.flyTo(700, 300, now, time.Second)
	for i := 0; i < 200 && c.Flight != nil; i++ {
		now = now.Add(16 * time.Millisecond)
		c.step(now, 100, 100)
	}
	if c.Flight != nil || c.X != 700 || c.Y != 300 {
		t.Fatalf("flight did not land at (700,300): at %v,%v flight=%v", c.X, c.Y, c.Flight != nil)
	}
	if c.Ripple == nil {
		t.Fatal("landing should leave a click ripple")
	}
}
