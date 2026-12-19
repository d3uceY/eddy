//go:build windows

package overlay

import (
	"image"
	"math"
	"testing"
)

func TestCursorArtGeometryAndPose(t *testing.T) {
	if len(cursorSil) < 100 || len(cursorLid) < 50 || len(cursorDip) < 50 {
		t.Fatalf("cursor contours were not smoothed: %d/%d/%d", len(cursorSil), len(cursorLid), len(cursorDip))
	}
	var minX, minY, maxX, maxY float64 = 1e9, 1e9, -1e9, -1e9
	for _, p := range cursorSil {
		minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
		maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
	}
	if minX < 17 || maxX > 49 || minY < 18 || maxY > 50 {
		t.Fatalf("silhouette bounds = %v..%v x %v..%v; want the 64x67 reference box", minX, maxX, minY, maxY)
	}
	// The hotspot is the top-left of the opaque body and must land on X/Y at rest.
	pose := dropPoseFor(&cursorModel{X: 100, Y: 200, Scale: 1})
	if got := pose.point(vec{cursorHotX, cursorHotY}); math.Abs(got.X-100) > 1e-9 || math.Abs(got.Y-200) > 1e-9 {
		t.Fatalf("rest hotspot = %+v, want 100,200", got)
	}
	// A tilt rotates about the centre; the centre stays under the pose.
	c := &cursorModel{X: 100, Y: 200, Scale: 1, Tilt: 35}
	pose = dropPoseFor(c)
	if got := pose.point(vec{cursorCenterX, cursorCenterY}); math.Abs(got.X-(100+14.5)) > 1e-9 || math.Abs(got.Y-(200+14.5)) > 1e-9 {
		t.Fatalf("centre under tilt = %+v", got)
	}
	// The artwork is drawn from paths, not a bitmap: rendering must put blue
	// plate pixels and a darker shadow around them on a transparent canvas.
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	p := &painter{img: img, w: 200, h: 200}
	drawDrop(p, &cursorModel{X: 80, Y: 80, Scale: 1, Ready: true})
	blue, dark := 0, 0
	for i := 0; i+3 < len(img.Pix); i += 4 {
		b, r, a := int(img.Pix[i]), int(img.Pix[i+2]), int(img.Pix[i+3])
		if a > 200 && b > 180 && b-r > 100 {
			blue++
		}
		if a > 8 && a < 120 {
			dark++
		}
	}
	if blue < 200 {
		t.Fatalf("blue plate pixels = %d, want a filled blue cursor", blue)
	}
	if dark < 200 {
		t.Fatalf("shadow pixels = %d, want the soft navy halo", dark)
	}
}

func TestCursorArtGradientAndBlurHelpers(t *testing.T) {
	if got := mixRGB(0x000000, 0xFFFFFF, 0.5); got != 0x808080 {
		t.Fatalf("mixRGB mid = %#x", got)
	}
	if got := mixRGB(0x2B80FD, 0x4697FF, 0); got != 0x2B80FD {
		t.Fatalf("mixRGB start = %#x", got)
	}
	a := make([]float32, 25)
	a[12] = 1
	boxBlurFloat(a, 5, 5, 1)
	if a[12] == 0 || a[12] >= 255 || a[7] == 0 {
		t.Fatalf("box blur did not spread the mask: %v", a)
	}
	// A tiny render should stay inside the frame and not panic on a partial clip.
	img := image.NewRGBA(image.Rect(0, 0, 24, 24))
	p := &painter{img: img, w: 24, h: 24}
	drawDrop(p, &cursorModel{X: -30, Y: -30, Scale: 1, Ready: true, Tilt: 20})
	drawDrop(p, &cursorModel{X: 20, Y: 20, Scale: 1.1, Ready: true})
}
