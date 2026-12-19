//go:build windows

package overlay

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Palette taken from the blue cursor reference: light blue body, deeper blue
// interior, pale outline, and a dark navy shadow.
const (
	defaultInkRGB    uint32 = 0x2C80FC
	cursorEffectRGB  uint32 = 0x4A9BFF
	cursorOutlineRGB uint32 = 0xD0E1FC
	cursorShadowRGB  uint32 = 0x111623
)

// draw palette, from FreefallCore DrawColor. Golden/other colours are not
// needed for the default ink; the parser passes its own named colour too.
var drawColorNames = map[string]uint32{
	"red": 0xFF3B30, "orange": 0xFF9500, "yellow": 0xFFCC00, "green": 0x34C759,
	"mint": 0x00C7BE, "teal": 0x30B0C7, "cyan": 0x32ADE6, "blue": 0x007AFF,
	"indigo": 0x5856D6, "purple": 0xAF52DE, "pink": 0xFF2D55, "brown": 0xA2845E,
	"gray": 0x8E8E93, "white": 0xFFFFFF, "black": 0x000000,
}

// parseDrawColor returns 0xAARRGGBB, or 0 when the value is not a colour.
func parseDrawColor(s string) uint32 {
	s = strings.ToLower(strings.TrimSpace(s))
	if v, ok := drawColorNames[s]; ok {
		return 0xFF000000 | v
	}
	if !strings.HasPrefix(s, "#") {
		return 0
	}
	hex := s[1:]
	if len(hex) != 6 && len(hex) != 8 {
		return 0
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0
	}
	if len(hex) == 6 {
		return 0xFF000000 | uint32(v)
	}
	// #RRGGBBAA: parse the last byte as alpha, not as blue.
	alpha := uint32(v & 0xFF)
	rgb := uint32(v >> 8)
	return alpha<<24 | rgb
}

// tint converts a usual 0xRRGGBB + alpha to a Go image colour. The R and B
// fields are intentionally swapped: image.RGBA's raw bytes are then B,G,R,A,
// which is what UpdateLayeredWindow wants; all compositing stays consistent.
func tint(rgb uint32, alpha float64) color.RGBA {
	if alpha < 0 {
		alpha = 0
	}
	if alpha > 1 {
		alpha = 1
	}
	r := float64((rgb >> 16) & 0xFF)
	g := float64((rgb >> 8) & 0xFF)
	b := float64(rgb & 0xFF)
	return color.RGBA{
		R: uint8(b*alpha + 0.5),
		G: uint8(g*alpha + 0.5),
		B: uint8(r*alpha + 0.5),
		A: uint8(alpha*255 + 0.5),
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ---------------------------------------------------------------- fonts --

type inkFace struct {
	face                    font.Face
	height, ascent, descent float64
}

type inkFonts struct {
	label, text, mark   inkFace
	card, answer, title inkFace
}

var (
	inkFontOnce sync.Once
	inkFontSet  *inkFonts
)

func firstFont(dir string, names ...string) []byte {
	for _, name := range names {
		if b, err := os.ReadFile(filepath.Join(dir, "Fonts", name)); err == nil {
			return b
		}
	}
	return nil
}

func loadInkFonts() *inkFonts {
	dir := os.Getenv("WINDIR")
	if dir == "" {
		dir = `C:\Windows`
	}
	semibold := firstFont(dir, "seguisb.ttf", "segoeuib.ttf", "segoeui.ttf")
	regular := firstFont(dir, "segoeui.ttf", "seguisb.ttf")
	if semibold == nil && regular == nil {
		return &inkFonts{}
	}
	var semiTf, regTf *opentype.Font
	if semibold != nil {
		semiTf, _ = opentype.Parse(semibold)
	}
	if regular != nil {
		regTf, _ = opentype.Parse(regular)
	}
	makeFace := func(tf *opentype.Font, size float64) inkFace {
		if tf == nil {
			return inkFace{}
		}
		f, err := opentype.NewFace(tf, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return inkFace{}
		}
		m := f.Metrics()
		return inkFace{face: f, height: float64(m.Height) / 64, ascent: float64(m.Ascent) / 64, descent: float64(m.Descent) / 64}
	}
	return &inkFonts{
		label: makeFace(semiTf, 12.5), text: makeFace(semiTf, 15), mark: makeFace(semiTf, 9.5),
		card: makeFace(regTf, 12.5), answer: makeFace(regTf, 13), title: makeFace(semiTf, 13.5),
	}
}

func inkFontSetUp() *inkFonts {
	inkFontOnce.Do(func() { inkFontSet = loadInkFonts() })
	return inkFontSet
}

func stringWidth(f inkFace, s string) float64 {
	if f.face == nil {
		return float64(len([]rune(s))) * 7.2
	}
	return float64(font.MeasureString(f.face, s)) / 64
}

func (f inkFace) baseline(centerY float64) float64 {
	return centerY + (f.ascent-f.descent)/2
}

func drawInkString(dst *image.RGBA, f inkFace, s string, x, baseline float64, rgb uint32, alpha float64) {
	if f.face == nil || s == "" || alpha <= 0 {
		return
	}
	d := font.Drawer{
		Dst: dst, Src: image.NewUniform(tint(rgb, alpha)), Face: f.face,
		Dot: fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(baseline * 64))},
	}
	d.DrawString(s)
}

// ----------------------------------------------------------- rasterizer --

type painter struct {
	img  *image.RGBA
	w, h int
}

func (p *painter) screen() image.Rectangle { return image.Rect(0, 0, p.w, p.h) }

func pointsRect(pts []vec, pad float64) (minX, minY, maxX, maxY float64) {
	if len(pts) == 0 {
		return 0, 0, 0, 0
	}
	minX, maxX = pts[0].X, pts[0].X
	minY, maxY = pts[0].Y, pts[0].Y
	for _, q := range pts[1:] {
		if q.X < minX {
			minX = q.X
		}
		if q.X > maxX {
			maxX = q.X
		}
		if q.Y < minY {
			minY = q.Y
		}
		if q.Y > maxY {
			maxY = q.Y
		}
	}
	minX -= pad
	minY -= pad
	maxX += pad
	maxY += pad
	return
}

func (p *painter) clip(minX, minY, maxX, maxY float64) (image.Rectangle, bool) {
	r := image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX)), int(math.Ceil(maxY))).Intersect(p.screen())
	if r.Empty() {
		return image.Rectangle{}, false
	}
	return r, true
}

func (p *painter) fillPolygon(pts []vec, rgb uint32, alpha float64) {
	if len(pts) < 3 || alpha <= 0 {
		return
	}
	minX, minY, maxX, maxY := pointsRect(pts, 1.5)
	b, ok := p.clip(minX, minY, maxX, maxY)
	if !ok {
		return
	}
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	ox, oy := float64(b.Min.X), float64(b.Min.Y)
	z.MoveTo(float32(pts[0].X-ox), float32(pts[0].Y-oy))
	for _, q := range pts[1:] {
		z.LineTo(float32(q.X-ox), float32(q.Y-oy))
	}
	z.ClosePath()
	z.Draw(p.img, b, image.NewUniform(tint(rgb, alpha)), image.Point{})
}

// addDisc adds a clockwise (negative winding) disc to z, in local coordinates.
func addDisc(z *vector.Rasterizer, cx, cy, radius, ox, oy float64) {
	n := 16
	if radius > 5 {
		n = 24
	}
	for i := 0; i < n; i++ {
		a := -2 * math.Pi * float64(i) / float64(n)
		x := float32(cx + radius*math.Cos(a) - ox)
		y := float32(cy + radius*math.Sin(a) - oy)
		if i == 0 {
			z.MoveTo(x, y)
		} else {
			z.LineTo(x, y)
		}
	}
	z.ClosePath()
}

// addStroke builds a round-capped, round-joined stroke as the union of one
// quad per segment plus a disc at each vertex. This is what gives the ink
// the reference's StrokeStyle qualities without GDI's jagged pens.
func addStroke(z *vector.Rasterizer, pts []vec, half, ox, oy float64) {
	for _, q := range pts {
		addDisc(z, q.X, q.Y, half, ox, oy)
	}
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		dx, dy := b.X-a.X, b.Y-a.Y
		d := math.Hypot(dx, dy)
		if d < 0.01 {
			continue
		}
		nx, ny := -dy/d*half, dx/d*half
		q := [4]vec{{a.X + nx, a.Y + ny}, {b.X + nx, b.Y + ny}, {b.X - nx, b.Y - ny}, {a.X - nx, a.Y - ny}}
		z.MoveTo(float32(q[0].X-ox), float32(q[0].Y-oy))
		for _, v := range q[1:] {
			z.LineTo(float32(v.X-ox), float32(v.Y-oy))
		}
		z.ClosePath()
	}
}

func (p *painter) strokePolyline(pts []vec, width float64, rgb uint32, alpha float64) {
	if len(pts) == 0 || width <= 0 || alpha <= 0 {
		return
	}
	half := width / 2
	minX, minY, maxX, maxY := pointsRect(pts, half+2)
	b, ok := p.clip(minX, minY, maxX, maxY)
	if !ok {
		return
	}
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	addStroke(z, pts, half, float64(b.Min.X), float64(b.Min.Y))
	z.Draw(p.img, b, image.NewUniform(tint(rgb, alpha)), image.Point{})
}

func (p *painter) fillDisc(cx, cy, radius float64, rgb uint32, alpha float64) {
	if radius <= 0 || alpha <= 0 {
		return
	}
	minX, minY, maxX, maxY := cx-radius-1.5, cy-radius-1.5, cx+radius+1.5, cy+radius+1.5
	b, ok := p.clip(minX, minY, maxX, maxY)
	if !ok {
		return
	}
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	addDisc(z, cx, cy, radius, float64(b.Min.X), float64(b.Min.Y))
	z.Draw(p.img, b, image.NewUniform(tint(rgb, alpha)), image.Point{})
}

// -------------------------------------------------------------- geometry --

func ellipsePoints(cx, cy, rx, ry float64) []vec {
	n := 72
	out := make([]vec, 0, n)
	for i := 0; i < n; i++ {
		a := -math.Pi/2 + 2*math.Pi*float64(i)/float64(n)
		out = append(out, vec{cx + rx*math.Cos(a), cy + ry*math.Sin(a)})
	}
	return out
}

func roundedRectPoints(x, y, w, h, r float64) []vec {
	r = math.Min(r, math.Min(w, h)/2)
	if r < 0 {
		r = 0
	}
	corners := [4]vec{{x + w - r, y + r}, {x + w - r, y + h - r}, {x + r, y + h - r}, {x + r, y + r}}
	starts := [4]float64{-math.Pi / 2, 0, math.Pi / 2, math.Pi}
	pts := []vec{{x + r, y}}
	for c, center := range corners {
		for i := 0; i <= 6; i++ {
			if c == 3 && i == 6 {
				break // back at the start
			}
			a := starts[c] + math.Pi/2*float64(i)/6
			pts = append(pts, vec{center.X + r*math.Cos(a), center.Y + r*math.Sin(a)})
		}
	}
	return pts
}

func arrowControlPoint(a, b vec, straight bool) *vec {
	if straight {
		return nil
	}
	dx, dy := b.X-a.X, b.Y-a.Y
	d := math.Hypot(dx, dy)
	if d <= 1 {
		return nil
	}
	nx, ny := -dy/d, dx/d
	if ny > 0 || (ny == 0 && nx > 0) {
		nx, ny = -nx, -ny
	}
	bend := math.Min(d*0.2, 80)
	return &vec{(a.X+b.X)/2 + nx*bend, (a.Y+b.Y)/2 + ny*bend}
}

func quadraticPoints(a, c, b vec, n int) []vec {
	out := make([]vec, 0, n+1)
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		out = append(out, vec{u*u*a.X + 2*u*t*c.X + t*t*b.X, u*u*a.Y + 2*u*t*c.Y + t*t*b.Y})
	}
	return out
}

func (s Shape) outline() (pts []vec, closed bool) {
	switch s.Kind {
	case "circle", "ellipse":
		return ellipsePoints(float64(s.X)+float64(s.W)/2, float64(s.Y)+float64(s.H)/2, float64(s.W)/2, float64(s.H)/2), true
	case "box", "highlight":
		r := math.Min(8, math.Min(float64(s.W), float64(s.H))/3)
		return roundedRectPoints(float64(s.X), float64(s.Y), float64(s.W), float64(s.H), r), true
	case "arrow":
		a, b := vec{float64(s.X), float64(s.Y)}, vec{float64(s.W), float64(s.H)}
		if c := arrowControlPoint(a, b, s.Straight); c != nil {
			return quadraticPoints(a, *c, b, 36), false
		}
		return []vec{a, b}, false
	case "line":
		return []vec{{float64(s.X), float64(s.Y)}, {float64(s.W), float64(s.H)}}, false
	}
	return nil, false
}

// trimPolyline is Path.trimmedPath(from:to:) for our flattened paths.
func trimPolyline(pts []vec, k float64, closed bool) []vec {
	if len(pts) == 0 || k <= 0 {
		return nil
	}
	if k >= 1 {
		out := append([]vec(nil), pts...)
		if closed {
			out = append(out, pts[0])
		}
		return out
	}
	total := 0.0
	for i := 1; i < len(pts); i++ {
		total += math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
	}
	if closed {
		total += math.Hypot(pts[0].X-pts[len(pts)-1].X, pts[0].Y-pts[len(pts)-1].Y)
	}
	target := total * k
	out := []vec{pts[0]}
	used := 0.0
	for i := 1; i < len(pts); i++ {
		d := math.Hypot(pts[i].X-pts[i-1].X, pts[i].Y-pts[i-1].Y)
		if used+d < target {
			out = append(out, pts[i])
			used += d
			continue
		}
		if d > 0 {
			t := (target - used) / d
			out = append(out, vec{pts[i-1].X + (pts[i].X-pts[i-1].X)*t, pts[i-1].Y + (pts[i].Y-pts[i-1].Y)*t})
		}
		return out
	}
	if closed {
		d := math.Hypot(pts[0].X-pts[len(pts)-1].X, pts[0].Y-pts[len(pts)-1].Y)
		if d > 0 && target > used {
			t := (target - used) / d
			out = append(out, vec{pts[len(pts)-1].X + (pts[0].X-pts[len(pts)-1].X)*t, pts[len(pts)-1].Y + (pts[0].Y-pts[len(pts)-1].Y)*t})
		}
	}
	return out
}

// --------------------------------------------------------------- shapes --

const (
	shapeDrawTime   = 450 * time.Millisecond
	shapeLife       = 6 * time.Second
	shapeFadeIn     = 150 * time.Millisecond
	shapeFadeOut    = 800 * time.Millisecond
	pointAtLabelGap = 34.0
)

func shapeOpacity(s Shape, now time.Time) float64 {
	age := now.Sub(s.start).Seconds()
	inK := clamp01(age / shapeFadeIn.Seconds())
	if s.keep || s.until.IsZero() {
		return inK
	}
	outK := clamp01(float64(s.until.Add(shapeFadeOut).Sub(now)) / float64(shapeFadeOut))
	return inK * outK
}

func shapeProgress(s Shape, now time.Time) float64 {
	if s.drawTime <= 0 {
		return 1
	}
	u := clamp01(float64(now.Sub(s.start)) / float64(s.drawTime))
	// Ink is paced by length: straight progress, not the shapes' ease-out.
	if s.Kind == "stroke" || s.isInk() {
		return u
	}
	return 1 - math.Pow(1-u, 3)
}

func shapeColors(s Shape) (uint32, float64) {
	if s.Color == 0 {
		return defaultInkRGB, 1
	}
	return s.Color & 0xFFFFFF, float64((s.Color>>24)&0xFF) / 255
}

func shapeStrokeWidth(s Shape) float64 {
	if s.Width > 0 {
		return s.Width
	}
	switch s.Kind {
	case "marker":
		return 16
	case "arrow", "stroke", "pen":
		return 3.5
	}
	return 3
}

// shapeLabelAnchor returns the top-centre of a label pill per DrawMetrics.labelAnchor.
func shapeLabelAnchor(s Shape, w, h float64, canvasW, canvasH int) (float64, float64) {
	switch s.Kind {
	case "arrow", "line":
		ax, ay := float64(s.X), float64(s.Y)
		if ay <= float64(s.H) {
			return ax, ay - h - 8
		}
		return ax, ay + 8
	case "box", "highlight", "circle", "ellipse":
		x, y := float64(s.X), float64(s.Y)
		rw, rh := float64(s.W), float64(s.H)
		cx := x + rw + 10 + w/2
		if cx+w/2 <= float64(canvasW)-8 {
			return cx, y + rh/2 - h/2
		}
		if below := y + rh + 8; below+h+8 <= float64(canvasH) {
			return x + rw/2, below
		}
		return x + rw/2, y - h - 8
	case "step":
		// Left of the badge (the margin), else right of it.
		left := float64(s.X) - 13 - 6 - w/2
		if left-w/2 >= 8 {
			return left, float64(s.Y) - h/2
		}
		return float64(s.X) + 13 + 6 + w/2, float64(s.Y) - h/2
	}
	return float64(s.X), float64(s.Y) - h - 8
}

func drawPill(p *painter, text string, cx, top float64, rgb uint32, alpha float64, fs *inkFonts) {
	if text == "" || alpha <= 0 {
		return
	}
	f := fs.label
	tw := math.Ceil(stringWidth(f, text))
	h := math.Max(22, math.Ceil(f.height+8))
	w := tw + 20 + 18 // mark + padding, same as DrawMetrics.labelRect
	x := cx - w/2
	y := top
	shape := func(xx, yy, ww, hh, rr float64) []vec {
		return roundedRectPoints(xx, yy, ww, hh, rr)
	}
	// soft two-step shadow instead of a crisp 6-px border
	p.fillPolygon(shape(x-2, y+1, w+4, h+4, (h+4)/2), cursorShadowRGB, alpha*0.16)
	p.fillPolygon(shape(x, y+2, w, h, h/2), cursorShadowRGB, alpha*0.28)
	p.fillPolygon(shape(x, y, w, h, h/2), rgb, alpha)
	p.strokePolyline(shape(x, y, w, h, h/2), 1.0, cursorOutlineRGB, alpha*0.85)

	midY := y + h/2
	p.fillDisc(x+15, midY, 7, 0xFFFFFF, alpha)
	ff := fs.mark
	fl := stringWidth(ff, "F")
	drawInkString(p.img, ff, "F", x+15-fl/2, ff.baseline(midY), rgb, alpha)
	drawInkString(p.img, f, text, x+28, f.baseline(midY), 0xFFFFFF, alpha)
}

func drawShapeLabel(p *painter, s Shape, k, alpha float64, fs *inkFonts) {
	if s.Label == "" || k <= 0.6 {
		return
	}
	if a := math.Min(1, (k-0.6)/0.4) * alpha; a > 0 {
		w := math.Ceil(stringWidth(fs.label, s.Label)) + 38
		h := math.Max(22, math.Ceil(fs.label.height+8))
		rgb, _ := shapeColors(s)
		cx, top := shapeLabelAnchor(s, w, h, p.w, p.h)
		// shapeLabelAnchor's anchor is already a top-centre.
		drawPill(p, s.Label, cx, top, rgb, a, fs)
	}
}

func drawPlainText(p *painter, s Shape, alpha float64, fs *inkFonts) {
	rgb, ca := shapeColors(s)
	alpha *= ca
	if alpha <= 0 || s.Label == "" {
		return
	}
	x, y := float64(s.X), float64(s.Y)
	p.fillDisc(x+7, y, 7, rgb, alpha)
	ff := fs.mark
	fl := stringWidth(ff, "F")
	drawInkString(p.img, ff, "F", x+7-fl/2, ff.baseline(y), 0xFFFFFF, alpha)
	ft := fs.text
	base := ft.baseline(y)
	drawInkString(p.img, ft, s.Label, x+18, base+1.2, cursorShadowRGB, alpha*0.55)
	drawInkString(p.img, ft, s.Label, x+18, base, rgb, alpha)
}

func drawArrowHead(p *painter, s Shape, width, k, alpha float64) {
	if k <= 0.8 {
		return
	}
	a, b := vec{float64(s.X), float64(s.Y)}, vec{float64(s.W), float64(s.H)}
	var from vec
	if c := arrowControlPoint(a, b, s.Straight); c != nil {
		from = *c
	} else {
		from = a
	}
	angle := math.Atan2(b.Y-from.Y, b.X-from.X)
	size := 11 + width*1.6
	spread := math.Pi / 7
	l := vec{b.X - math.Cos(angle-spread)*size, b.Y - math.Sin(angle-spread)*size}
	r := vec{b.X - math.Cos(angle+spread)*size, b.Y - math.Sin(angle+spread)*size}
	al := alpha * math.Min(1, (k-0.8)/0.2)
	tri := []vec{b, l, r}
	p.strokePolyline(append(append([]vec{}, tri...), b), 2.5, cursorShadowRGB, al*0.28)
	p.fillPolygon(tri, func() uint32 { c, _ := shapeColors(s); return c }(), al)
}

func drawOneShape(p *painter, s Shape, now time.Time, fs *inkFonts) {
	alpha0 := shapeOpacity(s, now)
	if alpha0 <= 0.001 {
		return
	}
	rgb, ca := shapeColors(s)
	alpha := alpha0 * ca
	if s.Kind == "point_at" {
		if s.Label != "" {
			h := math.Max(22, math.Ceil(fs.label.height+8))
			cx := float64(s.X) + float64(s.W)/2
			below := float64(s.Y) + float64(s.H)/2 + pointAtLabelGap
			if below+h+8 > float64(p.h) {
				below = float64(s.Y) + float64(s.H)/2 - pointAtLabelGap - h
			}
			drawPill(p, s.Label, cx, below, rgb, alpha, fs)
		}
		return
	}
	if s.Kind == "label" {
		drawPill(p, s.Label, float64(s.X), float64(s.Y), rgb, alpha, fs)
		return
	}
	if s.Kind == "text" {
		drawPlainText(p, s, alpha, fs)
		return
	}
	if s.Kind == "step" {
		drawStepBadge(p, s, shapeProgress(s, now), alpha, rgb, fs)
		return
	}
	if s.isCard() {
		drawCardShape(p, s, now, alpha, rgb, fs)
		return
	}
	if s.Kind == "stroke" || s.isInk() {
		k := shapeProgress(s, now)
		visible := trimPolyline(catmullPolyline(s.Pts), k, false)
		width := shapeStrokeWidth(s)
		if s.Kind == "marker" {
			p.strokePolyline(visible, width, rgb, alpha*0.38)
		} else if len(visible) > 0 {
			p.strokePolyline(visible, width+10, rgb, alpha*0.16)
			p.strokePolyline(visible, width+5, rgb, alpha*0.22)
			p.strokePolyline(visible, width+2.5, cursorShadowRGB, alpha*0.28)
			p.strokePolyline(visible, width, rgb, alpha)
		}
		return
	}
	pts, closed := s.outline()
	if len(pts) == 0 {
		return
	}
	k := shapeProgress(s, now)
	width := shapeStrokeWidth(s)
	if (s.Kind == "highlight" || s.Kind == "box") && k >= 1 {
		p.fillPolygon(pts, rgb, alpha*0.08)
	}
	visible := trimPolyline(pts, k, closed)
	if len(visible) > 0 {
		// SwiftUI: blurred colour glow, a dark halo for light backgrounds, ink.
		p.strokePolyline(visible, width+10, rgb, alpha*0.16)
		p.strokePolyline(visible, width+5, rgb, alpha*0.22)
		p.strokePolyline(visible, width+2.5, cursorShadowRGB, alpha*0.28)
		p.strokePolyline(visible, width, rgb, alpha)
	}
	if s.Kind == "arrow" {
		drawArrowHead(p, s, width, k, alpha)
	}
	if s.Label != "" {
		drawShapeLabel(p, s, k, alpha, fs)
	}
}

// --------------------------------------------------------------- cursor --

func drawRipple(p *painter, r *rippleState, now time.Time) {
	if r == nil {
		return
	}
	k := clamp01(float64(now.Sub(r.Start)) / float64(600*time.Millisecond))
	if k >= 1 {
		return
	}
	radius := 13 * (0.4 + 1.2*k)
	pts := ellipsePoints(r.Pt.X, r.Pt.Y, radius, radius)
	pts = append(pts, pts[0])
	p.strokePolyline(pts, 2, cursorEffectRGB, 0.7*(1-k))
}

func (p *painter) drawTrail(f *cursorFlight, now time.Time) {
	for _, d := range f.trail(now) {
		p.fillDisc(d.Pt.X, d.Pt.Y, d.Size/2, cursorEffectRGB, d.Amax)
	}
}

func renderOverlay(p *painter, shapes []Shape, c *cursorModel, now time.Time, fs *inkFonts, hover uint64) {
	clear(p.img.Pix)
	for _, s := range shapes {
		drawOneShape(p, s, now, fs)
	}
	for _, s := range shapes {
		if hover != 0 && s.uid == hover {
			drawCloseButton(p, closeRectFor(s))
		}
	}
	if c.Flight != nil {
		p.drawTrail(c.Flight, now)
	}
	drawRipple(p, c.Ripple, now)
	drawDrop(p, c)
	if c.Label != "" {
		drawStatePill(p, c, fs)
	}
}
