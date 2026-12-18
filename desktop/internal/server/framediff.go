package server

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
)

// The reference ChangeGate compares 96x60 gray thumbnails and treats a mean
// absolute difference >= 1.5 as a changed frame. This avoids calling a
// heartbeat frame with identical pixels a screen reaction.
const thumbW, thumbH = 96, 60

func grayThumb(jpegBytes []byte) ([]uint8, bool) {
	img, err := jpeg.Decode(bytes.NewReader(jpegBytes))
	if err != nil || img == nil {
		return nil, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, false
	}
	out := make([]uint8, thumbW*thumbH)
	for dy := 0; dy < thumbH; dy++ {
		sy := (float64(dy)+0.5)*float64(h)/thumbH - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(h-1) {
			sy = float64(h - 1)
		}
		y0 := int(math.Floor(sy))
		y1 := y0 + 1
		if y1 >= h {
			y1 = h - 1
		}
		ty := sy - float64(y0)
		for dx := 0; dx < thumbW; dx++ {
			sx := (float64(dx)+0.5)*float64(w)/thumbW - 0.5
			if sx < 0 {
				sx = 0
			}
			if sx > float64(w-1) {
				sx = float64(w - 1)
			}
			x0 := int(math.Floor(sx))
			x1 := x0 + 1
			if x1 >= w {
				x1 = w - 1
			}
			tx := sx - float64(x0)
			g00 := grayAt(img, b.Min.X+x0, b.Min.Y+y0)
			g10 := grayAt(img, b.Min.X+x1, b.Min.Y+y0)
			g01 := grayAt(img, b.Min.X+x0, b.Min.Y+y1)
			g11 := grayAt(img, b.Min.X+x1, b.Min.Y+y1)
			top := g00*(1-tx) + g10*tx
			bottom := g01*(1-tx) + g11*tx
			out[dy*thumbW+dx] = uint8(math.Round(top*(1-ty) + bottom*ty))
		}
	}
	return out, true
}

func grayAt(img image.Image, x, y int) float64 {
	r, g, b, _ := img.At(x, y).RGBA()
	return 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(b>>8)
}

func frameChanged(a, b []byte, threshold float64) bool {
	if bytes.Equal(a, b) {
		return false
	}
	ta, ok := grayThumb(a)
	if !ok {
		return true
	}
	tb, ok := grayThumb(b)
	if !ok {
		return true
	}
	var sum float64
	for i := range ta {
		d := float64(ta[i]) - float64(tb[i])
		if d < 0 {
			d = -d
		}
		sum += d
	}
	return sum/float64(len(ta)) >= threshold
}
