package thumb

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"math/rand"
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

	// The top of a theme page shows the whole picture: a large file scaled to
	// the box, a light one as it is.
	noise := image.NewNRGBA(image.Rect(0, 0, 1500, 500))
	rand.New(rand.NewSource(1)).Read(noise.Pix)
	save(t, src, "large.png", noise)
	if p, err = m.File(ctx, "hero", "large.png"); err != nil {
		t.Fatal(err)
	}
	if got := load(t, p).Bounds().Size(); got != image.Pt(1200, 400) {
		t.Errorf("hero: %v", got)
	}
	if _, err := m.File(ctx, "hero", "wide.png"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("light picture: %v", err)
	}
	if _, err := m.File(ctx, "hero", "none.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing hero: %v", err)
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

func TestWithin(t *testing.T) {
	box := image.Pt(1200, 1200)
	for p, want := range map[image.Point]image.Point{
		image.Pt(800, 600):   image.Pt(800, 600),
		image.Pt(3125, 3125): image.Pt(1200, 1200),
		image.Pt(2000, 3000): image.Pt(800, 1200),
		image.Pt(2400, 600):  image.Pt(1200, 300),
		image.Pt(9000, 2):    image.Pt(1200, 1),
	} {
		if got := within(p, box); got != want {
			t.Errorf("within(%v) = %v, want %v", p, got, want)
		}
	}
}
