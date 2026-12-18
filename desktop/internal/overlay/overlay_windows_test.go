//go:build windows

package overlay

import (
	"encoding/json"
	"testing"
	"time"
)

func TestOverlayAppliesShapesAndShowsWindow(t *testing.T) {
	o := New()
	o.ApplyDraw("circle", map[string]json.RawMessage{"x": json.RawMessage("100"), "y": json.RawMessage("120"), "r": json.RawMessage("30")})
	defer o.Close()
	time.Sleep(50 * time.Millisecond)
	o.mu.Lock()
	h := o.hwnd
	n := len(o.shapes)
	sx := o.originX
	o.mu.Unlock()
	if h == 0 {
		t.Fatalf("overlay window did not start: %v", o.startErr)
	}
	if n != 1 || o.width == 0 {
		t.Fatalf("shapes=%d originX=%d", n, sx)
	}
	o.ApplyDraw("clear", nil)
	o.mu.Lock()
	n = len(o.shapes)
	o.mu.Unlock()
	if n != 0 {
		t.Fatalf("clear left %d shapes", n)
	}
}
