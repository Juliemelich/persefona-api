package images

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"testing"
)

const (
	xmpMarkerText  = "PERSEFONA-SYNTHETIC-XMP"
	iptcMarkerText = "PERSEFONA-SYNTHETIC-IPTC"
	commentMarker  = "PERSEFONA-SYNTHETIC-COMMENT"
)

// withSegment inserts a JPEG segment right after SOI.
func withSegment(jpg []byte, marker byte, payload string) []byte {
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xFF, marker)
	out = binary.BigEndian.AppendUint16(out, uint16(len(payload)+2))
	out = append(out, payload...)
	return append(out, jpg[2:]...)
}

// withPNGChunk inserts a chunk after IHDR (8 bytes of signature and 25 of the
// chunk).
func withPNGChunk(src []byte, kind, payload string) []byte {
	const afterHeader = 8 + 25
	body := append([]byte(kind), payload...)
	out := append([]byte{}, src[:afterHeader]...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(payload)))
	out = append(out, body...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
	return append(out, src[afterHeader:]...)
}

// withWebPMetadata wraps a simple WebP in the extended format with an EXIF and
// an XMP chunk.
func withWebPMetadata(src []byte, w, h int, exif, xmp string) []byte {
	chunk := func(kind, payload string) []byte {
		out := append([]byte(kind), binary.LittleEndian.AppendUint32(nil, uint32(len(payload)))...)
		out = append(out, payload...)
		if len(payload)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	const exifAndXMP = 0x08 | 0x04
	header := []byte{exifAndXMP, 0, 0, 0,
		byte(w - 1), byte((w - 1) >> 8), byte((w - 1) >> 16),
		byte(h - 1), byte((h - 1) >> 8), byte((h - 1) >> 16)}
	body := append([]byte("WEBP"), chunk("VP8X", string(header))...)
	body = append(body, src[12:]...)
	body = append(body, chunk("EXIF", exif)...)
	body = append(body, chunk("XMP ", xmp)...)
	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

// Every accepted format with every kind of metadata: the stored photo must
// say nothing about where, when, how and by whom it was taken.
func TestProcessPagePhotoStripsMetadataOfEveryFormat(t *testing.T) {
	gpsJPEG := withExifGPS(t, encodeJPEG(t, gradient(320, 200)))
	jpg := withSegment(gpsJPEG, 0xE1, "http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta>"+xmpMarkerText+"</x:xmpmeta>")
	jpg = withSegment(jpg, 0xED, "Photoshop 3.0\x008BIM"+iptcMarkerText)
	jpg = withSegment(jpg, 0xFE, commentMarker)

	pngSrc := withPNGChunk(encodePNG(t, gradient(320, 200)), "eXIf", "II*\x00"+gpsMarkerText)
	pngSrc = withPNGChunk(pngSrc, "iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+xmpMarkerText)

	webp := withWebPMetadata(solidWebP(320, 200, color.NRGBA{R: 40, G: 90, B: 60, A: 255}), 320, 200, "II*\x00"+gpsMarkerText, xmpMarkerText)

	for name, tc := range map[string]struct {
		src     []byte
		markers []string
	}{
		"jpeg": {jpg, []string{gpsMarkerText, xmpMarkerText, iptcMarkerText, commentMarker}},
		"png":  {pngSrc, []string{gpsMarkerText, xmpMarkerText}},
		"webp": {webp, []string{gpsMarkerText, xmpMarkerText}},
	} {
		t.Run(name, func(t *testing.T) {
			for _, marker := range tc.markers {
				if !bytes.Contains(tc.src, []byte(marker)) {
					t.Fatalf("the fixture must contain %s", marker)
				}
			}
			out, err := ProcessPagePhotoContext(context.Background(), tc.src)
			if err != nil {
				t.Fatalf("the fixture must stay a valid image: %v", err)
			}
			for v, b := range out {
				if got := decodeSize(t, b); got != image.Pt(320, 200) {
					t.Errorf("%s: got size %v", v, got)
				}
				for _, marker := range tc.markers {
					if bytes.Contains(b, []byte(marker)) {
						t.Errorf("%s: %s survived", v, marker)
					}
				}
				for _, m := range jpegMarkers(t, b) {
					if (m >= 0xE1 && m <= 0xEF) || m == 0xFE {
						t.Errorf("%s: metadata segment 0xFF%X survived", v, m)
					}
				}
			}
		})
	}
}
