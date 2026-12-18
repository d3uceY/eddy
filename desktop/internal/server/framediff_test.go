package server

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func solidJPEG(t *testing.T, c color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 128, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFrameChangedUsesThumbnailDifference(t *testing.T) {
	black, white := solidJPEG(t, color.RGBA{0, 0, 0, 255}), solidJPEG(t, color.RGBA{255, 255, 255, 255})
	if frameChanged(black, black, 1.5) {
		t.Fatal("identical frame counted as changed")
	}
	if !frameChanged(black, white, 1.5) {
		t.Fatal("black to white not changed")
	}
	// A tiny pixel-level tweak unlikely to move a 96x60 gray mean above 1.5.
	img := image.NewRGBA(image.Rect(0, 0, 128, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 128; x++ {
			img.SetRGBA(x, y, color.RGBA{100, 100, 100, 255})
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	img.SetRGBA(0, 0, color.RGBA{255, 255, 255, 255})
	var c bytes.Buffer
	_ = jpeg.Encode(&c, img, &jpeg.Options{Quality: 90})
	if frameChanged(b.Bytes(), c.Bytes(), 1.5) {
		t.Fatal("one-pixel tweak counted as screen reaction")
	}
}
