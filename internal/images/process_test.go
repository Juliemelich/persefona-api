package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strconv"
	"testing"
)

// gradient is a synthetic test pattern; no test image depicts a person or
// carries real metadata.
func gradient(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 255 / max(w-1, 1)), G: uint8(y * 255 / max(h-1, 1)), B: 128, A: 255})
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// bitWriter writes the LSB-first bit stream of a WebP lossless (VP8L) image.
type bitWriter struct {
	buf []byte
	acc uint64
	n   uint
}

func (b *bitWriter) write(v uint64, bits uint) {
	b.acc |= v << b.n
	b.n += bits
	for b.n >= 8 {
		b.buf = append(b.buf, byte(b.acc))
		b.acc >>= 8
		b.n -= 8
	}
}

// solidWebP builds a valid lossless WebP of one color. Every prefix code is a
// "simple" single-symbol code, so each pixel takes zero bits and the header
// may declare any size up to 16384×16384 (x/image has no WebP encoder).
func solidWebP(w, h int, c color.NRGBA) []byte {
	bw := &bitWriter{}
	bw.write(0x2f, 8)
	bw.write(uint64(w-1), 14)
	bw.write(uint64(h-1), 14)
	bw.write(1, 1) // alpha is used
	bw.write(0, 3) // version
	bw.write(0, 1) // no transform
	bw.write(0, 1) // no color cache
	bw.write(0, 1) // no meta prefix codes
	for _, sym := range []uint8{c.G, c.R, c.B, c.A, 0} {
		bw.write(1, 1) // simple code
		bw.write(0, 1) // one symbol
		bw.write(1, 1) // 8-bit symbol
		bw.write(uint64(sym), 8)
	}
	if bw.n > 0 {
		bw.buf = append(bw.buf, byte(bw.acc))
	}
	data := bw.buf
	if len(data)%2 == 1 {
		data = append(data, 0)
	}

	chunk := append([]byte("VP8L"), binary.LittleEndian.AppendUint32(nil, uint32(len(bw.buf)))...)
	chunk = append(chunk, data...)
	out := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(4+len(chunk)))...)
	out = append(out, "WEBP"...)
	return append(out, chunk...)
}

const gpsMarkerText = "PERSEFONA-SYNTHETIC-GPS"

// withExifGPS inserts an APP1 Exif segment right after SOI whose IFD0 points
// to a GPS IFD with GPSLatitudeRef "N" and a GPSAreaInformation marker text.
func withExifGPS(t *testing.T, jpg []byte) []byte {
	t.Helper()
	le := binary.LittleEndian
	tiff := []byte("II*\x00")
	tiff = le.AppendUint32(tiff, 8) // IFD0 offset

	// IFD0: one entry, GPSInfo (0x8825) -> GPS IFD at offset 26.
	tiff = le.AppendUint16(tiff, 1)
	tiff = le.AppendUint16(tiff, 0x8825)
	tiff = le.AppendUint16(tiff, 4) // LONG
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint32(tiff, 26)
	tiff = le.AppendUint32(tiff, 0) // no next IFD

	// GPS IFD at 26: GPSLatitudeRef (0x0001) and GPSAreaInformation (0x001C).
	area := append([]byte("ASCII\x00\x00\x00"), gpsMarkerText...)
	areaOffset := uint32(26 + 2 + 2*12 + 4)
	tiff = le.AppendUint16(tiff, 2)
	tiff = le.AppendUint16(tiff, 0x0001)
	tiff = le.AppendUint16(tiff, 2) // ASCII
	tiff = le.AppendUint32(tiff, 2)
	tiff = append(tiff, 'N', 0, 0, 0)
	tiff = le.AppendUint16(tiff, 0x001C)
	tiff = le.AppendUint16(tiff, 7) // UNDEFINED
	tiff = le.AppendUint32(tiff, uint32(len(area)))
	tiff = le.AppendUint32(tiff, areaOffset)
	tiff = le.AppendUint32(tiff, 0)
	tiff = append(tiff, area...)

	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{0xFF, 0xE1}
	segment = binary.BigEndian.AppendUint16(segment, uint16(len(payload)+2))
	segment = append(segment, payload...)

	out := append([]byte{}, jpg[:2]...)
	out = append(out, segment...)
	return append(out, jpg[2:]...)
}

// jpegMarkers lists the segment markers before the start of scan.
func jpegMarkers(t *testing.T, b []byte) []byte {
	t.Helper()
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		t.Fatal("not a JPEG")
	}
	markers := []byte{}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			t.Fatalf("malformed JPEG at %d", i)
		}
		m := b[i+1]
		markers = append(markers, m)
		if m == 0xDA {
			break
		}
		i += 2 + int(binary.BigEndian.Uint16(b[i+2:]))
	}
	return markers
}

func assertVariants(t *testing.T, out map[Variant][]byte) {
	t.Helper()
	want := map[Variant]image.Point{VariantCard: {800, 500}, VariantDetail: {1600, 1000}}
	if len(out) != len(want) {
		t.Fatalf("expected %d variants, got %d", len(want), len(out))
	}
	for v, size := range want {
		b, ok := out[v]
		if !ok {
			t.Fatalf("missing variant %s", v)
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || format != "jpeg" {
			t.Fatalf("%s: expected JPEG, got %q, %v", v, format, err)
		}
		if cfg.Width != size.X || cfg.Height != size.Y {
			t.Errorf("%s: expected %v, got %dx%d", v, size, cfg.Width, cfg.Height)
		}
	}
}

func TestProcessCoverAcceptsJPEGPNGAndWebPByContent(t *testing.T) {
	cases := map[string][]byte{
		"jpeg": encodeJPEG(t, gradient(400, 300)),
		"png":  encodePNG(t, gradient(300, 400)),
		"webp": solidWebP(320, 200, color.NRGBA{R: 10, G: 20, B: 30, A: 255}),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := ProcessCover(src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			assertVariants(t, out)
		})
	}
}

func TestProcessCoverCenterCropsTo16By10(t *testing.T) {
	// A wide source: left and right thirds are red, the middle is blue. A
	// center crop to 16:10 keeps only blue at the horizontal center and red
	// near the edges only if the crop were not centered.
	w, h := 3200, 1000
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{R: 255, A: 255}
			if x >= 800 && x < 2400 {
				c = color.NRGBA{B: 255, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	out, err := ProcessCover(encodePNG(t, src))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertVariants(t, out)

	img, err := jpeg.Decode(bytes.NewReader(out[VariantDetail]))
	if err != nil {
		t.Fatal(err)
	}
	// The 16:10 crop of 3200×1000 is the centered 1600×1000, all blue.
	for _, x := range []int{5, 800, 1594} {
		r, _, b, _ := img.At(x, 500).RGBA()
		if b>>8 < 200 || r>>8 > 60 {
			t.Errorf("pixel at x=%d is not blue (r=%d b=%d): crop is not centered", x, r>>8, b>>8)
		}
	}

	// A tall source keeps the full width and the vertical center.
	tall, err := ProcessCover(encodePNG(t, gradient(800, 2000)))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertVariants(t, tall)
}

func TestProcessCoverFlattensTransparencyOntoWhite(t *testing.T) {
	out, err := ProcessCover(encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 160, 100))))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out[VariantCard]))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(400, 250).RGBA()
	if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Errorf("transparent pixels should become white, got %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func withExifOrientation(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	le := binary.LittleEndian
	tiff := []byte("II*\x00")
	tiff = le.AppendUint32(tiff, 8)
	tiff = le.AppendUint16(tiff, 1)
	tiff = le.AppendUint16(tiff, 0x0112) // Orientation
	tiff = le.AppendUint16(tiff, 3)      // SHORT
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint16(tiff, orientation)
	tiff = append(tiff, 0, 0) // inline value padding
	tiff = le.AppendUint32(tiff, 0)

	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := []byte{0xFF, 0xE1}
	segment = binary.BigEndian.AppendUint16(segment, uint16(len(payload)+2))
	segment = append(segment, payload...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, segment...)
	return append(out, jpg[2:]...)
}

func TestExifOrientationCoversAllEightTransforms(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	cases := []struct {
		orientation uint16
		width       int
		height      int
		corner      image.Point
	}{
		{1, 3, 2, image.Pt(0, 0)},
		{2, 3, 2, image.Pt(2, 0)},
		{3, 3, 2, image.Pt(2, 1)},
		{4, 3, 2, image.Pt(0, 1)},
		{5, 2, 3, image.Pt(0, 0)},
		{6, 2, 3, image.Pt(1, 0)},
		{7, 2, 3, image.Pt(1, 2)},
		{8, 2, 3, image.Pt(0, 2)},
	}
	for _, tc := range cases {
		t.Run(strconv.Itoa(int(tc.orientation)), func(t *testing.T) {
			jpg := withExifOrientation(t, encodeJPEG(t, src), tc.orientation)
			if got := jpegExifOrientation(jpg); got != int(tc.orientation) {
				t.Fatalf("read orientation: got %d, want %d", got, tc.orientation)
			}
			oriented := orientImage(src, int(tc.orientation))
			if got := oriented.Bounds().Size(); got != image.Pt(tc.width, tc.height) {
				t.Fatalf("oriented size: got %v, want %dx%d", got, tc.width, tc.height)
			}
			r, g, b, _ := oriented.At(tc.corner.X, tc.corner.Y).RGBA()
			if r>>8 < 240 || g>>8 > 10 || b>>8 > 10 {
				t.Errorf("marked top-left corner landed at %v with RGB %d,%d,%d", tc.corner, r>>8, g>>8, b>>8)
			}
		})
	}
}

func TestProcessCoverAppliesExifClockwiseAndCounterclockwiseBeforeCropping(t *testing.T) {
	for _, tc := range []struct {
		name        string
		orientation uint16
		x, y        int
	}{
		{name: "clockwise", orientation: 6, x: 1500, y: 100},
		{name: "counterclockwise", orientation: 8, x: 100, y: 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srcImg := image.NewNRGBA(image.Rect(0, 0, 1000, 1600))
			for y := 0; y < 180; y++ {
				for x := 0; x < 180; x++ {
					srcImg.SetNRGBA(x, y, color.NRGBA{R: 255, A: 255})
				}
			}
			src := withExifOrientation(t, encodeJPEG(t, srcImg), tc.orientation)
			out, err := ProcessCover(src)
			if err != nil {
				t.Fatalf("ProcessCover: %v", err)
			}
			img, err := jpeg.Decode(bytes.NewReader(out[VariantDetail]))
			if err != nil {
				t.Fatalf("decode output: %v", err)
			}
			r, g, b, _ := img.At(tc.x, tc.y).RGBA()
			if r>>8 < 180 || g>>8 > 80 || b>>8 > 80 {
				t.Errorf("marked source corner did not land at expected output location (%d,%d): RGB %d,%d,%d", tc.x, tc.y, r>>8, g>>8, b>>8)
			}
		})
	}
}

func TestProcessCoverStripsExifAndGPSMetadata(t *testing.T) {
	src := withExifGPS(t, encodeJPEG(t, gradient(320, 200)))
	if !bytes.Contains(src, []byte("Exif\x00\x00")) || !bytes.Contains(src, []byte(gpsMarkerText)) {
		t.Fatal("fixture must contain Exif GPS metadata")
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(src)); err != nil {
		t.Fatalf("fixture must stay a valid JPEG: %v", err)
	}

	out, err := ProcessCover(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for v, b := range out {
		if bytes.Contains(b, []byte("Exif")) || bytes.Contains(b, []byte(gpsMarkerText)) {
			t.Errorf("%s: Exif/GPS metadata survived", v)
		}
		for _, m := range jpegMarkers(t, b) {
			if (m >= 0xE1 && m <= 0xEF) || m == 0xFE {
				t.Errorf("%s: metadata segment 0xFF%X survived", v, m)
			}
		}
	}
}

func TestProcessCoverDimensionBoundary(t *testing.T) {
	for _, size := range []image.Point{{8000, 1}, {1, 8000}} {
		if _, err := ProcessCover(encodePNG(t, gradient(size.X, size.Y))); err != nil {
			t.Errorf("%v: expected success at the boundary, got %v", size, err)
		}
	}
	for name, src := range map[string][]byte{
		"png width":   encodePNG(t, gradient(8001, 1)),
		"png height":  encodePNG(t, gradient(1, 8001)),
		"webp header": solidWebP(8001, 16000, color.NRGBA{A: 255}),
	} {
		if _, err := ProcessCover(src); !errors.Is(err, ErrImageDimensions) {
			t.Errorf("%s: expected ErrImageDimensions, got %v", name, err)
		}
	}
}

func TestProcessCoverRejectsMoreThanMaxBytes(t *testing.T) {
	src := encodePNG(t, gradient(16, 10))
	padded := append(append([]byte{}, src...), make([]byte, MaxUploadBytes-len(src))...)
	if _, err := ProcessCover(padded); err != nil {
		t.Errorf("exactly MaxUploadBytes must be accepted, got %v", err)
	}
	if _, err := ProcessCover(append(padded, 0)); !errors.Is(err, ErrImageTooLarge) {
		t.Errorf("expected ErrImageTooLarge, got %v", err)
	}
}

func TestProcessCoverRejectsUnsupportedAndMalformedInput(t *testing.T) {
	var gifBuf bytes.Buffer
	if err := gif.Encode(&gifBuf, gradient(16, 10), nil); err != nil {
		t.Fatal(err)
	}
	jpg := encodeJPEG(t, gradient(320, 200))
	webp := solidWebP(16, 10, color.NRGBA{A: 255})

	cases := map[string][]byte{
		"empty":          nil,
		"text":           []byte("not an image at all"),
		"svg":            []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"gif":            gifBuf.Bytes(), // registered by this test binary, still not allowed
		"truncated jpeg": jpg[:len(jpg)/2],
		"truncated webp": webp[:len(webp)-4],
		"bad png crc":    corruptPNG(t),
	}
	for name, src := range cases {
		if _, err := ProcessCover(src); !errors.Is(err, ErrUnsupportedImage) {
			t.Errorf("%s: expected ErrUnsupportedImage, got %v", name, err)
		}
	}
}

func corruptPNG(t *testing.T) []byte {
	t.Helper()
	b := encodePNG(t, gradient(64, 40))
	// Flip a byte inside the IDAT data so the header still parses.
	b[len(b)-20] ^= 0xFF
	return b
}

func TestProcessingGateSerializesAndReleasesCanceledWaiters(t *testing.T) {
	gate := newProcessingGate()
	entered := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- gate.run(context.Background(), func() error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered

	waitCtx, cancel := context.WithCancel(context.Background())
	secondRan := false
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- gate.run(waitCtx, func() error {
			secondRan = true
			return nil
		})
	}()
	cancel()
	if err := <-secondDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled waiter, got %v", err)
	}
	if secondRan {
		t.Fatal("canceled waiter must not enter image processing")
	}

	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first processing failed: %v", err)
	}
	if err := gate.run(context.Background(), func() error { return nil }); err != nil {
		t.Fatalf("slot was not released for the next request: %v", err)
	}
}

func decodeSize(t *testing.T, b []byte) image.Point {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || format != "jpeg" {
		t.Fatalf("expected JPEG, got %q, %v", format, err)
	}
	return image.Pt(cfg.Width, cfg.Height)
}

func TestProcessPagePhotoKeepsAspectRatioWithoutCrop(t *testing.T) {
	cases := map[string]struct {
		src    []byte
		md, lg image.Point
	}{
		"landscape 3:2":       {encodeJPEG(t, gradient(3000, 2000)), image.Pt(960, 640), image.Pt(1920, 1280)},
		"portrait":            {encodePNG(t, gradient(2000, 3000)), image.Pt(960, 1440), image.Pt(1920, 2880)},
		"very wide":           {encodePNG(t, gradient(8000, 500)), image.Pt(960, 60), image.Pt(1920, 120)},
		"between md and lg":   {encodePNG(t, gradient(1200, 800)), image.Pt(960, 640), image.Pt(1200, 800)},
		"smaller than md":     {solidWebP(640, 400, color.NRGBA{R: 10, G: 20, B: 30, A: 255}), image.Pt(640, 400), image.Pt(640, 400)},
		"one pixel tall line": {encodePNG(t, gradient(4000, 1)), image.Pt(960, 1), image.Pt(1920, 1)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := ProcessPagePhotoContext(context.Background(), tc.src)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(out) != 2 {
				t.Fatalf("expected 2 variants, got %d", len(out))
			}
			if got := decodeSize(t, out[VariantMd]); got != tc.md {
				t.Errorf("md: expected %v, got %v", tc.md, got)
			}
			if got := decodeSize(t, out[VariantLg]); got != tc.lg {
				t.Errorf("lg: expected %v, got %v", tc.lg, got)
			}
		})
	}
}

func TestProcessPagePhotoKeepsTheWholeFrame(t *testing.T) {
	// Red left and right edges around a blue middle: without a crop the
	// edges stay in the output.
	w, h := 3200, 1000
	src := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{B: 255, A: 255}
			if x < 200 || x >= 3000 {
				c = color.NRGBA{R: 255, A: 255}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	out, err := ProcessPagePhotoContext(context.Background(), encodePNG(t, src))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out[VariantLg]))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []int{20, 1890} {
		r, _, b, _ := img.At(x, 300).RGBA()
		if r>>8 < 200 || b>>8 > 60 {
			t.Errorf("pixel at x=%d is not red (r=%d b=%d): the frame was cropped", x, r>>8, b>>8)
		}
	}
}

func TestProcessPagePhotoFlattensTransparencyOntoWhite(t *testing.T) {
	out, err := ProcessPagePhotoContext(context.Background(), encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 300, 200))))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out[VariantMd]))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(150, 100).RGBA()
	if r>>8 < 245 || g>>8 < 245 || b>>8 < 245 {
		t.Errorf("transparent pixels should become white, got %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

func TestProcessPagePhotoStripsMetadataAndAppliesOrientation(t *testing.T) {
	src := withExifGPS(t, encodeJPEG(t, gradient(320, 200)))
	out, err := ProcessPagePhotoContext(context.Background(), src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for v, b := range out {
		if bytes.Contains(b, []byte("Exif")) || bytes.Contains(b, []byte(gpsMarkerText)) {
			t.Errorf("%s: Exif/GPS metadata survived", v)
		}
		for _, m := range jpegMarkers(t, b) {
			if (m >= 0xE1 && m <= 0xEF) || m == 0xFE {
				t.Errorf("%s: metadata segment 0xFF%X survived", v, m)
			}
		}
	}

	// Orientation 6 (rotate 90° clockwise) turns a 320×200 source upright
	// into 200×320.
	rotated, err := ProcessPagePhotoContext(context.Background(), withExifOrientation(t, encodeJPEG(t, gradient(320, 200)), 6))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := decodeSize(t, rotated[VariantLg]); got != image.Pt(200, 320) {
		t.Errorf("expected the Exif orientation applied (200×320), got %v", got)
	}
}

func TestProcessPagePhotoSharesValidationWithCovers(t *testing.T) {
	cases := map[string]struct {
		src  []byte
		want error
	}{
		"too wide":     {encodePNG(t, gradient(8001, 1)), ErrImageDimensions},
		"gif":          {func() []byte { var b bytes.Buffer; _ = gif.Encode(&b, gradient(4, 4), nil); return b.Bytes() }(), ErrUnsupportedImage},
		"not an image": {[]byte("<svg xmlns=\"http://www.w3.org/2000/svg\"/>"), ErrUnsupportedImage},
		"too large":    {make([]byte, MaxUploadBytes+1), ErrImageTooLarge},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ProcessPagePhotoContext(context.Background(), tc.src); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}
