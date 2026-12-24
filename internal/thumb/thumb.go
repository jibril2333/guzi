// Package thumb serves pictures scaled to the boxes the pages show them in.
// Announcement pictures run to several megabytes, and a front page shows
// hundreds of them.
package thumb

import (
	"bufio"
	"context"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Sizes are the boxes pictures are shown in, by the name used in URLs. They
// are about twice the CSS size, for phone screens.
var Sizes = map[string]image.Point{
	"cover": {X: 800, Y: 500},   // theme card
	"tile":  {X: 480, Y: 480},   // gallery
	"mini":  {X: 216, Y: 216},   // product thumbnail
	"hero":  {X: 1200, Y: 1200}, // top of a theme page, not cropped
}

// light is the size in bytes up to which a picture that is not cropped is
// served as it is.
const light = 300 << 10

// maxPixels bounds the memory one picture takes to decode.
const maxPixels = 60_000_000

// ErrUnsupported marks a picture that is to be served as it is.
var ErrUnsupported = errors.New("thumb: picture is not scaled")

// Maker scales pictures from Src into Dir, each once.
type Maker struct {
	Src string
	Dir string

	sem  chan struct{}
	once sync.Once
}

func (m *Maker) path(size, name string) string {
	return filepath.Join(m.Dir, size, name+".jpg")
}

// File returns the path of a picture at a size, making it on first use.
func (m *Maker) File(ctx context.Context, size, name string) (string, error) {
	box, ok := Sizes[size]
	if !ok {
		return "", fs.ErrNotExist
	}
	whole := size == "hero"
	if whole {
		st, err := os.Stat(filepath.Join(m.Src, name))
		if err != nil {
			return "", err
		}
		if st.Size() <= light {
			return "", ErrUnsupported
		}
	}
	out := m.path(size, name)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}
	// Decoding is the expensive part; two at a time leaves the machine alone.
	m.once.Do(func() { m.sem = make(chan struct{}, 2) })
	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if _, err := os.Stat(out); err == nil {
		return out, nil // made while waiting
	}
	img, err := decode(filepath.Join(m.Src, name))
	if err != nil {
		return "", err
	}
	if whole {
		return out, write(out, scale(img, img.Bounds(), within(img.Bounds().Size(), box)))
	}
	return out, write(out, fit(img, box))
}

func decode(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(bufio.NewReader(f))
	if err != nil || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrUnsupported
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bufio.NewReader(f))
	if err != nil {
		return nil, ErrUnsupported
	}
	return img, nil
}

// fit crops the middle of img to the shape of box, as object-fit: cover does,
// and scales it down to box. A smaller picture keeps its size.
func fit(img image.Image, box image.Point) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	cw, ch := w, w*box.Y/box.X
	if ch > h {
		cw, ch = h*box.X/box.Y, h
	}
	cw, ch = max(cw, 1), max(ch, 1)
	crop := image.Rect(0, 0, cw, ch).Add(b.Min).Add(image.Pt((w-cw)/2, (h-ch)/2))
	size := box
	if cw < box.X {
		size = image.Pt(cw, ch)
	}
	return scale(img, crop, size)
}

// within returns the largest size of the shape of p that fits box, and p
// itself when it does.
func within(p, box image.Point) image.Point {
	switch {
	case p.X <= box.X && p.Y <= box.Y:
		return p
	case p.X*box.Y > p.Y*box.X:
		return image.Pt(box.X, max(p.Y*box.X/p.X, 1))
	default:
		return image.Pt(max(p.X*box.Y/p.Y, 1), box.Y)
	}
}

// scale draws the crop of img at a size, on white.
func scale(img image.Image, crop image.Rectangle, size image.Point) image.Image {
	out := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(out, out.Bounds(), img, crop, draw.Over, nil)
	return out
}

func write(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = jpeg.Encode(f, img, &jpeg.Options{Quality: 82})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
