package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"math"

	"github.com/d3uceY/eddy/desktop/internal/brainrpc"
)

// cropInspect reproduces the local inspect command: clamp the requested
// rectangle to the screenshot, upscale a small crop (up to 4x, max edge 640),
// and return a JPEG for the next planner turn. It never reaches the client.
func cropInspect(jpg []byte, p *brainrpc.Parsed) (zooms [][]byte, label, fail string) {
	var x, y, w, h int
	_ = json.Unmarshal(p.Args["x"], &x)
	_ = json.Unmarshal(p.Args["y"], &y)
	_ = json.Unmarshal(p.Args["w"], &w)
	_ = json.Unmarshal(p.Args["h"], &h)
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return nil, "", "could not decode the screenshot"
	}
	b := img.Bounds()
	left, top := maxInt(0, x), maxInt(0, y)
	right, bottom := minInt(b.Dx(), x+w), minInt(b.Dy(), y+h)
	if right <= left || bottom <= top {
		return nil, "", "region outside the screenshot"
	}
	cw, ch := right-left, bottom-top
	src := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(src, src.Bounds(), img, image.Pt(b.Min.X+left, b.Min.Y+top), draw.Src)
	dst := src
	dw, dh := cw, ch
	scale := math.Min(4, 640/float64(maxInt(cw, ch)))
	if scale > 1 {
		dw, dh = int(float64(cw)*scale), int(float64(ch)*scale)
		if dw < 1 {
			dw = 1
		}
		if dh < 1 {
			dh = 1
		}
		big := image.NewRGBA(image.Rect(0, 0, dw, dh))
		for yy := 0; yy < dh; yy++ {
			sy := yy * ch / dh
			for xx := 0; xx < dw; xx++ {
				big.Set(xx, yy, src.At(xx*cw/dw, sy))
			}
		}
		dst = big
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return nil, "", "could not encode the crop"
	}
	return [][]byte{buf.Bytes()}, fmt.Sprintf("inspect (%d, %d, %d, %d)", left, top, right, bottom), ""
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
