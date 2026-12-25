package imageprocessor

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/davidbyttow/govips/v2/vips"
)

func animatedGIF(t *testing.T, width, height, frames int) []byte {
	t.Helper()
	animation := gif.GIF{}
	for i := range frames {
		frame := image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{color.Transparent, color.RGBA{uint8(40 * i), 90, 200, 255}})
		for x := range width / 2 {
			for y := range height {
				frame.SetColorIndex(x, y, 1)
			}
		}
		animation.Image = append(animation.Image, frame)
		animation.Delay = append(animation.Delay, 12)
	}
	buffer := bytes.Buffer{}
	if err := gif.EncodeAll(&buffer, &animation); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestSaveStickerKeepsAnimationAndRatio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.webp")
	if err := SaveSticker(animatedGIF(t, 400, 300, 4), path, 200); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	params := vips.NewImportParams()
	params.NumPages.Set(-1)
	result, err := vips.LoadImageFromBuffer(saved, params)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Close()
	if result.Format() != vips.ImageTypeWEBP || result.Pages() != 4 || result.Width() != 200 || result.PageHeight() != 150 || !result.HasAlpha() {
		t.Fatalf("saved %v pages=%d %dx%d alpha=%v", result.Format(), result.Pages(), result.Width(), result.PageHeight(), result.HasAlpha())
	}
	if delays, err := result.PageDelay(); err != nil || len(delays) != 4 || delays[0] != 120 {
		t.Fatalf("delay = %v, %v", delays, err)
	}
}

func TestSaveStickerKeepsSmallImagesAndRejectsOthers(t *testing.T) {
	buffer := bytes.Buffer{}
	if err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 90, 60))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "b.webp")
	if err := SaveSticker(buffer.Bytes(), path, 200); err != nil {
		t.Fatal(err)
	}
	small, err := vips.NewImageFromFile(path)
	if err != nil || small.Width() != 90 || small.Height() != 60 {
		t.Fatalf("small image changed: %v", err)
	}
	small.Close()
	wide := bytes.Buffer{}
	if err := png.Encode(&wide, image.NewRGBA(image.Rect(0, 0, 2100, 10))); err != nil {
		t.Fatal(err)
	}
	for name, input := range map[string][]byte{
		"svg":       []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`),
		"text":      []byte("not an image, just some words"),
		"too wide":  wide.Bytes(),
		"truncated": buffer.Bytes()[:20],
	} {
		if err := SaveSticker(input, filepath.Join(t.TempDir(), "c.webp"), 200); !errors.Is(err, ErrStickerImage) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
