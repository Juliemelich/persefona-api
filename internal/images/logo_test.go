package images

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func decodedLogo(t *testing.T, src []byte) image.Image {
	t.Helper()
	out, err := ProcessLogoContext(context.Background(), src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.HasPrefix(out, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("logo variant must be a PNG")
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode logo variant: %v", err)
	}
	return img
}

// transparentLogo is a synthetic logo: a transparent canvas with an opaque
// red bar in the middle third and a half-transparent blue square top left.
func transparentLogo(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := h / 3; y < 2*h/3; y++ {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: 200, A: 255})
		}
	}
	for y := range h / 4 {
		for x := range w / 4 {
			img.SetNRGBA(x, y, color.NRGBA{B: 255, A: 128})
		}
	}
	return img
}

func alphaAt(img image.Image, x, y int) uint8 {
	return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA).A
}

func TestProcessLogoKeepsTransparency(t *testing.T) {
	img := decodedLogo(t, encodePNG(t, transparentLogo(400, 120)))
	if got := img.Bounds().Size(); got != (image.Point{400, 120}) {
		t.Fatalf("a logo within the box keeps its size, got %v", got)
	}
	if a := alphaAt(img, 399, 119); a != 0 {
		t.Errorf("transparent corner must stay transparent, alpha %d", a)
	}
	if a := alphaAt(img, 200, 60); a != 255 {
		t.Errorf("opaque bar must stay opaque, alpha %d", a)
	}
	if a := alphaAt(img, 10, 10); a < 120 || a > 136 {
		t.Errorf("half-transparent area must keep its alpha, got %d", a)
	}
	if c := color.NRGBAModel.Convert(img.At(200, 60)).(color.NRGBA); c.R < 190 || c.G > 10 || c.B > 10 {
		t.Errorf("colours must not be composited on white, got %v", c)
	}
}

func TestProcessLogoFitsTheBoxWithoutCropOrEnlargement(t *testing.T) {
	for name, tc := range map[string]struct {
		src, want image.Point
	}{
		"very wide":      {image.Point{4000, 200}, image.Point{760, 38}},
		"very tall":      {image.Point{200, 4000}, image.Point{19, 384}},
		"large 2:1":      {image.Point{1520, 768}, image.Point{760, 384}},
		"wider than 2:1": {image.Point{1600, 400}, image.Point{760, 190}},
		"square":         {image.Point{1000, 1000}, image.Point{384, 384}},
		"small":          {image.Point{120, 60}, image.Point{120, 60}},
		"one pixel":      {image.Point{1, 1}, image.Point{1, 1}},
		"thin line":      {image.Point{8000, 1}, image.Point{760, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			img := decodedLogo(t, encodePNG(t, transparentLogo(tc.src.X, tc.src.Y)))
			if got := img.Bounds().Size(); got != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, got)
			}
		})
	}
}

func TestProcessLogoKeepsTheWholeFrame(t *testing.T) {
	// Opaque marks in the four corners must survive scaling: nothing is cut.
	src := image.NewNRGBA(image.Rect(0, 0, 3000, 600))
	for _, p := range []image.Point{{0, 0}, {2900, 0}, {0, 500}, {2900, 500}} {
		for y := p.Y; y < p.Y+100; y++ {
			for x := p.X; x < p.X+100; x++ {
				src.SetNRGBA(x, y, color.NRGBA{G: 255, A: 255})
			}
		}
	}
	img := decodedLogo(t, encodePNG(t, src))
	b := img.Bounds()
	for _, p := range []image.Point{{2, 2}, {b.Dx() - 3, 2}, {2, b.Dy() - 3}, {b.Dx() - 3, b.Dy() - 3}} {
		if a := alphaAt(img, p.X, p.Y); a < 200 {
			t.Errorf("corner mark at %v was cut or faded, alpha %d", p, a)
		}
	}
	if a := alphaAt(img, b.Dx()/2, b.Dy()/2); a != 0 {
		t.Errorf("transparent centre must stay transparent, alpha %d", a)
	}
}

func TestProcessLogoAcceptsJPEGAndWebPAndStripsMetadata(t *testing.T) {
	src := withExifGPS(t, encodeJPEG(t, gradient(320, 200)))
	out, err := ProcessLogoContext(context.Background(), src)
	if err != nil {
		t.Fatalf("jpeg: %v", err)
	}
	if bytes.Contains(out, []byte("Exif")) || bytes.Contains(out, []byte(gpsMarkerText)) {
		t.Error("Exif/GPS metadata survived")
	}
	if _, err := ProcessLogoContext(context.Background(), solidWebP(64, 32, color.NRGBA{R: 1, A: 255})); err != nil {
		t.Errorf("webp: %v", err)
	}
}

func TestProcessLogoRejectsSVGOversizeAndUnsupportedInput(t *testing.T) {
	small := encodePNG(t, transparentLogo(16, 8))
	padded := append(append([]byte{}, small...), make([]byte, MaxLogoUploadBytes-len(small))...)
	if _, err := ProcessLogoContext(context.Background(), padded); err != nil {
		t.Errorf("exactly MaxLogoUploadBytes must be accepted, got %v", err)
	}
	cases := map[string]struct {
		src  []byte
		want error
	}{
		"svg":           {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><script>alert(1)</script></svg>`), ErrUnsupportedImage},
		"svg with xml":  {[]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`), ErrUnsupportedImage},
		"over 5 MiB":    {append(padded, 0), ErrImageTooLarge},
		"too wide":      {encodePNG(t, gradient(8001, 1)), ErrImageDimensions},
		"malformed png": {corruptPNG(t), ErrUnsupportedImage},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ProcessLogoContext(context.Background(), tc.src); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

func TestProcessLogoHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ProcessLogoContext(ctx, encodePNG(t, transparentLogo(8, 8))); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
