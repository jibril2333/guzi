package thumb

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func save(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func load(t *testing.T, path string) image.Image {
	t.Helper()
	img, err := decode(path)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func near(c color.Color, r, g, b uint32) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(a, b uint32) bool { return max(a>>8, b)-min(a>>8, b) < 12 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

func TestFile(t *testing.T) {
	src := t.TempDir()
	m := &Maker{Src: src, Dir: filepath.Join(t.TempDir(), "thumb")}
	ctx := context.Background()

	// Red with a green middle: a wide picture is cut at the sides.
	wide := image.NewRGBA(image.Rect(0, 0, 3000, 1000))
	draw.Draw(wide, wide.Bounds(), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(wide, image.Rect(1000, 0, 2000, 1000), image.NewUniform(color.RGBA{0, 255, 0, 255}), image.Point{}, draw.Src)
	save(t, src, "wide.png", wide)
	p, err := m.File(ctx, "mini", "wide.png")
	if err != nil {
		t.Fatal(err)
	}
	got := load(t, p)
	if got.Bounds().Size() != Sizes["mini"] {
		t.Errorf("size = %v", got.Bounds().Size())
	}
	if !near(got.At(4, 100), 0, 255, 0) || !near(got.At(211, 100), 0, 255, 0) {
		t.Errorf("not cropped to the middle: %v %v", got.At(4, 100), got.At(211, 100))
	}

	// A small picture is not blown up; clear parts turn white.
	save(t, src, "small.png", image.NewNRGBA(image.Rect(0, 0, 100, 300)))
	if p, err = m.File(ctx, "tile", "small.png"); err != nil {
		t.Fatal(err)
	}
	got = load(t, p)
	if got.Bounds().Size() != image.Pt(100, 100) || !near(got.At(50, 50), 255, 255, 255) {
		t.Errorf("small: %v %v", got.Bounds().Size(), got.At(50, 50))
	}

	if err := os.WriteFile(filepath.Join(src, "odd.avif"), []byte("not a picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.File(ctx, "mini", "odd.avif"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unreadable picture: %v", err)
	}
	if _, err := m.File(ctx, "mini", "none.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing picture: %v", err)
	}
	if _, err := m.File(ctx, "9999x9999", "wide.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("unknown size: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(m.Dir, "*", ".tmp-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}
