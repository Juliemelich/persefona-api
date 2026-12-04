package images

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // registers the PNG decoder

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder
)

const (
	// MaxUploadBytes is the largest accepted source file (10 MiB).
	MaxUploadBytes = 10 << 20
	// MaxDimension is the largest accepted source width and height in pixels.
	MaxDimension = 8000

	// JPEGQuality is the quality of every generated variant.
	JPEGQuality = 82

	// Variants are cropped to this aspect ratio (16:10).
	aspectWidth  = 16
	aspectHeight = 10
)

var (
	ErrImageTooLarge    = errors.New("image file is too large")
	ErrImageDimensions  = errors.New("image dimensions are too large")
	ErrUnsupportedImage = errors.New("unsupported or malformed image")
)

// variantWidths are the output widths; heights follow from the 16:10 ratio.
var variantWidths = map[Variant]int{
	VariantCard:   800,
	VariantDetail: 1600,
}

// allowedFormats are the image.DecodeConfig format names accepted as input.
// Other decoders registered in the binary (for example GIF) are rejected.
var allowedFormats = map[string]bool{"jpeg": true, "png": true, "webp": true}

type processingGate struct {
	slots chan struct{}
}

func newProcessingGate() *processingGate {
	return &processingGate{slots: make(chan struct{}, 1)}
}

func (g *processingGate) run(ctx context.Context, process func() error) error {
	select {
	case g.slots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-g.slots }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return process()
}

var coverProcessingGate = newProcessingGate()

// ProcessCover validates src by decoding its actual bytes (never the file
// name or declared MIME type) and returns freshly encoded JPEG variants,
// center-cropped to 16:10. The source is re-encoded pixel by pixel, so no
// source metadata (EXIF, GPS, ICC, comments) is carried over.
//
// The header is checked with image.DecodeConfig before the full decode, so
// oversized dimensions are rejected before any pixel buffer is allocated.
// ProcessCover processes an image with the shared single-slot processor.
// Request handlers should use ProcessCoverContext so queued work observes
// request cancellation and deadlines.
func ProcessCover(src []byte) (map[Variant][]byte, error) {
	return ProcessCoverContext(context.Background(), src)
}

// ProcessCoverContext waits for the shared processing slot and abandons its
// queue position if ctx is canceled or reaches its deadline.
func ProcessCoverContext(ctx context.Context, src []byte) (map[Variant][]byte, error) {
	var out map[Variant][]byte
	var err error
	err = coverProcessingGate.run(ctx, func() error {
		out, err = processCover(src)
		return err
	})
	return out, err
}

func processCover(src []byte) (out map[Variant][]byte, err error) {
	if len(src) > MaxUploadBytes {
		return nil, ErrImageTooLarge
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil || !allowedFormats[format] {
		return nil, ErrUnsupportedImage
	}
	if cfg.Width < 1 || cfg.Height < 1 {
		return nil, ErrUnsupportedImage
	}
	if cfg.Width > MaxDimension || cfg.Height > MaxDimension {
		return nil, ErrImageDimensions
	}

	// The standard decoders do not panic on malformed input, but a decoder
	// bug must not take the API down with it.
	defer func() {
		if recover() != nil {
			out, err = nil, ErrUnsupportedImage
		}
	}()

	orientation := jpegExifOrientation(src)
	img, decodedFormat, err := image.Decode(bytes.NewReader(src))
	if err != nil || decodedFormat != format {
		return nil, ErrUnsupportedImage
	}
	if b := img.Bounds(); b.Dx() != cfg.Width || b.Dy() != cfg.Height {
		return nil, ErrUnsupportedImage
	}

	// Apply Exif orientation before crop and scale so landscape/portrait
	// dimensions and the selected image area match what the camera displayed.
	img = orientImage(img, orientation)
	crop := centerCrop(img.Bounds())
	// The detail variant is scaled from the source, the card from the
	// detail, which is cheaper and visually equivalent.
	detail := scale(img, crop, variantWidths[VariantDetail])
	card := scale(detail, detail.Bounds(), variantWidths[VariantCard])

	out = make(map[Variant][]byte, len(variantWidths))
	for v, rendition := range map[Variant]image.Image{VariantDetail: detail, VariantCard: card} {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, rendition, &jpeg.Options{Quality: JPEGQuality}); err != nil {
			return nil, fmt.Errorf("encode %s variant: %w", v, err)
		}
		out[v] = buf.Bytes()
	}
	return out, nil
}

// centerCrop returns the largest centered 16:10 rectangle inside b. Both
// dimensions are at most MaxDimension here, so the products cannot overflow.
func centerCrop(b image.Rectangle) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	cropW, cropH := w, h
	if w*aspectHeight > h*aspectWidth {
		cropW = max(h*aspectWidth/aspectHeight, 1)
	} else {
		cropH = max(w*aspectHeight/aspectWidth, 1)
	}
	x0 := b.Min.X + (w-cropW)/2
	y0 := b.Min.Y + (h-cropH)/2
	return image.Rect(x0, y0, x0+cropW, y0+cropH)
}

// scale resamples the crop of src to width×(width·10/16), composited over
// white because JPEG has no alpha channel.
func scale(src image.Image, crop image.Rectangle, width int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, width, width*aspectHeight/aspectWidth))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	return dst
}
