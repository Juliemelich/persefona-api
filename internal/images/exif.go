package images

import (
	"encoding/binary"
	"image"
	"image/color"
)

// jpegExifOrientation reads the TIFF Orientation tag in a JPEG Exif APP1
// segment. Malformed or absent metadata safely defaults to the untransformed
// orientation.
func jpegExifOrientation(src []byte) int {
	if len(src) < 2 || src[0] != 0xff || src[1] != 0xd8 {
		return 1
	}
	for offset := 2; offset+4 <= len(src); {
		if src[offset] != 0xff {
			return 1
		}
		for offset < len(src) && src[offset] == 0xff {
			offset++
		}
		if offset >= len(src) {
			return 1
		}
		marker := src[offset]
		offset++
		if marker == 0xda || marker == 0xd9 {
			return 1
		}
		if marker == 0x01 || marker >= 0xd0 && marker <= 0xd7 {
			continue
		}
		if offset+2 > len(src) {
			return 1
		}
		segmentLength := int(binary.BigEndian.Uint16(src[offset : offset+2]))
		if segmentLength < 2 || offset+segmentLength > len(src) {
			return 1
		}
		segment := src[offset+2 : offset+segmentLength]
		offset += segmentLength
		if marker == 0xe1 && len(segment) >= 6 && string(segment[:6]) == "Exif\x00\x00" {
			if orientation := tiffOrientation(segment[6:]); orientation != 0 {
				return orientation
			}
		}
	}
	return 1
}

// tiffOrientation returns zero for invalid TIFF metadata and values 1–8 for
// valid orientation tags.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(tiff[2:4]) != 42 {
		return 0
	}
	ifdOffset := uint64(order.Uint32(tiff[4:8]))
	if ifdOffset+2 > uint64(len(tiff)) {
		return 0
	}
	count := uint64(order.Uint16(tiff[ifdOffset : ifdOffset+2]))
	entriesStart := ifdOffset + 2
	if entriesStart+count*12 > uint64(len(tiff)) {
		return 0
	}
	for i := uint64(0); i < count; i++ {
		entry := tiff[entriesStart+i*12 : entriesStart+(i+1)*12]
		if order.Uint16(entry[:2]) != 0x0112 || order.Uint16(entry[2:4]) != 3 || order.Uint32(entry[4:8]) < 1 {
			continue
		}
		value := int(order.Uint16(entry[8:10]))
		if value >= 1 && value <= 8 {
			return value
		}
	}
	return 0
}

// orientImage returns a zero-allocation image view with the Exif orientation
// applied. Crop and scaling therefore operate on the correctly oriented image.
func orientImage(src image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if orientation >= 5 {
		width, height = height, width
	}
	return orientedImage{src: src, orientation: orientation, width: width, height: height}
}

type orientedImage struct {
	src         image.Image
	orientation int
	width       int
	height      int
}

func (img orientedImage) ColorModel() color.Model { return img.src.ColorModel() }

func (img orientedImage) Bounds() image.Rectangle {
	return image.Rect(0, 0, img.width, img.height)
}

func (img orientedImage) At(x, y int) color.Color {
	b := img.src.Bounds()
	w, h := b.Dx(), b.Dy()
	var sx, sy int
	switch img.orientation {
	case 2: // mirror horizontal
		sx, sy = w-1-x, y
	case 3: // rotate 180 degrees
		sx, sy = w-1-x, h-1-y
	case 4: // mirror vertical
		sx, sy = x, h-1-y
	case 5: // transpose across the top-left/bottom-right diagonal
		sx, sy = y, x
	case 6: // rotate 90 degrees clockwise
		sx, sy = y, h-1-x
	case 7: // transverse across the top-right/bottom-left diagonal
		sx, sy = w-1-y, h-1-x
	case 8: // rotate 90 degrees counterclockwise
		sx, sy = w-1-y, x
	default:
		sx, sy = x, y
	}
	return img.src.At(b.Min.X+sx, b.Min.Y+sy)
}
