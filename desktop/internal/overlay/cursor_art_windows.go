//go:build windows

package overlay

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

// The blue Drop is drawn as vector art, not a bitmap: three closed paths
// (silhouette, body, and the deep inner fold) traced from the supplied
// reference and scaled into the old sprite's 64x67 box. The anchors below are
// the same ones the sprite used, so flight, tilt, swell, and landing land on
// the same points.
var (
	cursorSilhouette = []vec{{19.85, 19.45}, {21.1, 19.53}, {24.45, 20.7}, {28.34, 22.26}, {29.74, 23.11}, {30.83, 23.19}, {39.55, 26.85}, {40.8, 27.08}, {46.09, 29.34}, {47.34, 30.66}, {47.57, 31.59}, {47.42, 33.15}, {46.33, 34.39}, {36.98, 37.35}, {35.27, 38.67}, {32.08, 47.23}, {31.61, 48.09}, {30.21, 49.1}, {28.5, 49.1}, {27.02, 47.78}, {23.75, 39.06}, {23.82, 38.52}, {22.89, 36.73}, {22.42, 34.63}, {21.64, 33.31}, {21.49, 31.98}, {20.55, 30.27}, {20.24, 28.4}, {19.7, 27.78}, {17.91, 22.33}, {17.91, 21.24}, {18.3, 20.47}, {19, 19.77}}
	cursorBody       = []vec{{20.4, 21.17}, {22.97, 21.94}, {45, 30.66}, {45.7, 31.36}, {45.78, 32.29}, {44.92, 33.23}, {35.89, 36.03}, {34.73, 36.65}, {33.71, 38.05}, {30.52, 46.38}, {29.66, 47}, {28.81, 46.92}, {27.95, 45.91}, {19.62, 22.72}, {19.62, 21.87}}
	cursorFold       = []vec{{30.91, 28.48}, {34.8, 28.79}, {44.07, 30.58}, {45.39, 31.36}, {45.55, 32.22}, {44.61, 33.07}, {35.58, 35.87}, {34.41, 36.57}, {33.4, 38.13}, {30.36, 46.15}, {29.9, 46.61}, {29.12, 46.77}, {28.42, 46.3}, {27.64, 44.04}, {26.86, 38.91}, {26.55, 33.62}, {26.86, 31.67}, {27.64, 30.11}, {28.96, 29.03}}
)

const (
	cursorHotX    = 18.0
	cursorHotY    = 20.0
	cursorCenterX = 32.5
	cursorCenterY = 34.5
)

// Gradient stops sampled from the reference: a pale rim, a light-blue plate
// towards the top-left, and a deeper blue fold towards the bottom.
const (
	cursorRimTop      = 0xE8F1FE
	cursorRimBottom   = 0xC7DAFB
	cursorPlateTop    = 0x2B80FD
	cursorPlateBottom = 0x4697FF
	cursorFoldTop     = 0x0D5DF8
	cursorFoldBottom  = 0x0238C9
)

var (
	cursorSil = closedCatmull(cursorSilhouette)
	cursorLid = closedCatmull(cursorBody)
	cursorDip = closedCatmull(cursorFold)
)

// dropPose is the affine pose from sprite-local points to the screen: scale
// and tilt about the body centre, then place the body centre so the hotspot
// (the top-left of the opaque body) lands on cursorModel.X/Y at rest.
type dropPose struct{ a0, a1, a2, a3, a4, a5 float64 }

func dropPoseFor(c *cursorModel) dropPose {
	scale := c.Scale
	if scale <= 0 {
		scale = 1
	}
	rad := c.Tilt * math.Pi / 180
	cosR, sinR := math.Cos(rad), math.Sin(rad)
	a0, a1 := scale*cosR, -scale*sinR
	a3, a4 := scale*sinR, scale*cosR
	dcx := c.X + (cursorCenterX-cursorHotX)*scale
	dcy := c.Y + (cursorCenterY-cursorHotY)*scale
	return dropPose{
		a0: a0, a1: a1, a3: a3, a4: a4,
		a2: dcx - a0*cursorCenterX - a1*cursorCenterY,
		a5: dcy - a3*cursorCenterX - a4*cursorCenterY,
	}
}

func (t dropPose) point(p vec) vec {
	return vec{t.a0*p.X + t.a1*p.Y + t.a2, t.a3*p.X + t.a4*p.Y + t.a5}
}

func (t dropPose) all(pts []vec) []vec {
	out := make([]vec, len(pts))
	for i, p := range pts {
		out[i] = t.point(p)
	}
	return out
}

// closedCatmull walks a closed contour with the reference's Catmull-Rom cubic
// (tension 1/6) so the traced polygon reads as the drawn curves, not facets.
func closedCatmull(pts []vec) []vec {
	n := len(pts)
	if n < 3 {
		return pts
	}
	const steps = 5
	out := make([]vec, 0, n*steps)
	for i := 0; i < n; i++ {
		p0, p1 := pts[(i-1+n)%n], pts[i]
		p2, p3 := pts[(i+1)%n], pts[(i+2)%n]
		c1 := vec{p1.X + (p2.X-p0.X)/6, p1.Y + (p2.Y-p0.Y)/6}
		c2 := vec{p2.X - (p3.X-p1.X)/6, p2.Y - (p3.Y-p1.Y)/6}
		for s := 0; s < steps; s++ {
			t := float64(s) / steps
			u := 1 - t
			out = append(out, vec{
				u*u*u*p1.X + 3*u*u*t*c1.X + 3*u*t*t*c2.X + t*t*t*p2.X,
				u*u*u*p1.Y + 3*u*u*t*c1.Y + 3*u*t*t*c2.Y + t*t*t*p2.Y,
			})
		}
	}
	return out
}

func scaleAbout(pts []vec, c vec, k float64) []vec {
	out := make([]vec, len(pts))
	for i, p := range pts {
		out[i] = vec{c.X + (p.X-c.X)*k, c.Y + (p.Y-c.Y)*k}
	}
	return out
}

// drawDrop paints the blue reference cursor: its soft navy shadow, the pale
// rim, the light-blue plate, and the deep inner fold. Tilt and swell use the
// same pose as the previous Drop; the geometry stays vector at every angle.
func drawDrop(p *painter, c *cursorModel) {
	if p == nil || p.img == nil || !c.Ready {
		return
	}
	pose := dropPoseFor(c)
	centre := vec{cursorCenterX, cursorCenterY}

	// A wider, blurred copy of the silhouette is the reference's soft shadow.
	shadow := pose.all(scaleAbout(cursorSil, centre, 1.04))
	drawCursorShadow(p, shadow, 0.30)

	p.fillPolygonGradient(pose.all(cursorSil), pose.point(vec{20, 18}), pose.point(vec{44, 50}), cursorRimTop, cursorRimBottom, 1)
	p.fillPolygonGradient(pose.all(cursorLid), pose.point(vec{21, 22}), pose.point(vec{45, 40}), cursorPlateTop, cursorPlateBottom, 1)
	p.fillPolygonGradient(pose.all(cursorDip), pose.point(vec{31, 28}), pose.point(vec{30, 47}), cursorFoldTop, cursorFoldBottom, 1)
}

// drawCursorShadow blurs a silhouette mask into a soft dark halo. The box
// passes approximate a Gaussian; the gamma opens the midtones the way the
// reference's blur does.
func drawCursorShadow(p *painter, pts []vec, alpha float64) {
	if len(pts) < 3 || alpha <= 0 {
		return
	}
	minX, minY, maxX, maxY := pointsRect(pts, 10)
	r, ok := p.clip(minX, minY, maxX, maxY)
	if !ok {
		return
	}
	w, h := r.Dx(), r.Dy()
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z := vector.NewRasterizer(w, h)
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	z.MoveTo(float32(pts[0].X-ox), float32(pts[0].Y-oy))
	for _, q := range pts[1:] {
		z.LineTo(float32(q.X-ox), float32(q.Y-oy))
	}
	z.ClosePath()
	z.Draw(mask, mask.Bounds(), image.NewUniform(color.Alpha{255}), image.Point{})

	vals := make([]float32, w*h)
	for i, v := range mask.Pix {
		vals[i] = float32(v) / 255
	}
	for i := 0; i < 3; i++ {
		boxBlurFloat(vals, w, h, 2)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := float64(vals[y*w+x])
			if m <= 0.001 {
				continue
			}
			m = math.Pow(m, 0.8) * alpha
			overPixel(p.img, r.Min.X+x, r.Min.Y+y, tint(cursorShadowRGB, m))
		}
	}
}

// boxBlurFloat runs one separable box blur in place. It stays in float so
// the faint outer tail of the halo is not rounded away by the mask's bytes.
func boxBlurFloat(a []float32, w, h, radius int) {
	if radius < 1 || w <= 0 || h <= 0 {
		return
	}
	tmp := make([]float32, len(a))
	pre := make([]float64, w+1)
	for y := 0; y < h; y++ {
		base := y * w
		for x := 0; x < w; x++ {
			pre[x+1] = pre[x] + float64(a[base+x])
		}
		for x := 0; x < w; x++ {
			lo, hi := x-radius, x+radius+1
			if lo < 0 {
				lo = 0
			}
			if hi > w {
				hi = w
			}
			tmp[base+x] = float32((pre[hi] - pre[lo]) / float64(hi-lo))
		}
	}
	col := make([]float64, h+1)
	for x := 0; x < w; x++ {
		col[0] = 0
		for y := 0; y < h; y++ {
			col[y+1] = col[y] + float64(tmp[y*w+x])
		}
		for y := 0; y < h; y++ {
			lo, hi := y-radius, y+radius+1
			if lo < 0 {
				lo = 0
			}
			if hi > h {
				hi = h
			}
			a[y*w+x] = float32((col[hi] - col[lo]) / float64(hi-lo))
		}
	}
}

// fillPolygonGradient fills a flattened path with a linear gradient from the
// normal-RGB stops c0 (at a) to c1 (at b). Each pixel takes the path's
// antialiased coverage as its alpha, so the vector edge stays smooth.
func (p *painter) fillPolygonGradient(pts []vec, a, b vec, c0, c1 uint32, alpha float64) {
	if len(pts) < 3 || alpha <= 0 {
		return
	}
	minX, minY, maxX, maxY := pointsRect(pts, 1.5)
	r, ok := p.clip(minX, minY, maxX, maxY)
	if !ok {
		return
	}
	w, h := r.Dx(), r.Dy()
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z := vector.NewRasterizer(w, h)
	ox, oy := float64(r.Min.X), float64(r.Min.Y)
	z.MoveTo(float32(pts[0].X-ox), float32(pts[0].Y-oy))
	for _, q := range pts[1:] {
		z.LineTo(float32(q.X-ox), float32(q.Y-oy))
	}
	z.ClosePath()
	z.Draw(mask, mask.Bounds(), image.NewUniform(color.Alpha{255}), image.Point{})

	dx, dy := b.X-a.X, b.Y-a.Y
	den := dx*dx + dy*dy
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m := mask.Pix[y*w+x]
			if m == 0 {
				continue
			}
			t := 0.0
			if den > 0 {
				t = ((float64(r.Min.X+x)-a.X)*dx + (float64(r.Min.Y+y)-a.Y)*dy) / den
				t = clamp01(t)
			}
			overPixel(p.img, r.Min.X+x, r.Min.Y+y, tint(mixRGB(c0, c1, t), alpha*float64(m)/255))
		}
	}
}

func mixRGB(a, b uint32, t float64) uint32 {
	ar, ag, ab := float64(a>>16&0xFF), float64(a>>8&0xFF), float64(a&0xFF)
	br, bg, bb := float64(b>>16&0xFF), float64(b>>8&0xFF), float64(b&0xFF)
	r := uint32(math.Round(ar + (br-ar)*t))
	g := uint32(math.Round(ag + (bg-ag)*t))
	bl := uint32(math.Round(ab + (bb-ab)*t))
	return r<<16 | g<<8 | bl
}

// overPixel composites one premultiplied (and channel-swapped, as tint makes
// it) colour over the frame pixel.
func overPixel(dst *image.RGBA, x, y int, c color.RGBA) {
	if x < dst.Rect.Min.X || x >= dst.Rect.Max.X || y < dst.Rect.Min.Y || y >= dst.Rect.Max.Y {
		return
	}
	i := dst.PixOffset(x, y)
	ia := int(255 - int(c.A))
	composite := func(d uint8, s uint8) uint8 {
		v := int(s) + int(d)*ia/255
		if v > 255 {
			v = 255
		}
		return uint8(v)
	}
	dst.Pix[i] = composite(dst.Pix[i], c.R)
	dst.Pix[i+1] = composite(dst.Pix[i+1], c.G)
	dst.Pix[i+2] = composite(dst.Pix[i+2], c.B)
	dst.Pix[i+3] = composite(dst.Pix[i+3], c.A)
}
