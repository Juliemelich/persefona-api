// Package pdftest generates small, structurally valid one-page PDF files for
// tests and the local development seed. They are not real documents.
package pdftest

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
)

// Options select the structure of a generated PDF.
type Options struct {
	// Lines are printed on the page (ASCII only; standard Helvetica).
	Lines []string
	// XRefStream writes a PDF 1.5 cross-reference stream instead of a
	// classic xref table and trailer.
	XRefStream bool
	// Encrypt adds an /Encrypt entry to the trailer (or cross-reference
	// stream) dictionary. The content itself is not encrypted; it only marks
	// the file the way encrypted PDFs are marked.
	Encrypt bool
	// Size, when positive, pads the file with whitespace before the
	// cross-reference section so it is exactly Size bytes long (if Size is
	// at least the unpadded size).
	Size int

	padding int
}

// PDF returns a generated PDF.
func PDF(opts Options) []byte {
	if opts.Size <= 0 {
		return build(opts)
	}
	opts.padding = 0
	for range 3 {
		diff := opts.Size - len(build(opts))
		if diff == 0 || opts.padding+diff < 0 {
			break
		}
		opts.padding += diff
	}
	return build(opts)
}

func build(opts Options) []byte {
	var buf bytes.Buffer
	version := "1.4"
	if opts.XRefStream {
		version = "1.5"
	}
	fmt.Fprintf(&buf, "%%PDF-%s\n%%\xe2\xe3\xcf\xd3\n", version)

	var content strings.Builder
	content.WriteString("BT /F1 18 Tf 72 770 Td 24 TL\n")
	for _, line := range opts.Lines {
		fmt.Fprintf(&content, "(%s) Tj T*\n", escape(line))
	}
	content.WriteString("ET\n")

	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", content.Len(), content.String()),
	}
	if opts.Encrypt {
		objects = append(objects, "<< /Filter /Standard /V 1 /R 2 /O (0123456789abcdef0123456789abcdef) /U (0123456789abcdef0123456789abcdef) /P -44 >>")
	}

	offsets := make([]int, 0, len(objects)+1)
	for i, obj := range objects {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	buf.Write(bytes.Repeat([]byte{'\n'}, opts.padding))

	encrypt := ""
	if opts.Encrypt {
		encrypt = fmt.Sprintf(" /Encrypt %d 0 R /ID [<00112233445566778899aabbccddeeff> <00112233445566778899aabbccddeeff>]", len(objects))
	}

	xrefOffset := buf.Len()
	if opts.XRefStream {
		// Object number of the stream itself is len(objects)+1. Entries:
		// type (1 byte), offset (4 bytes), generation (2 bytes).
		streamObj := len(objects) + 1
		offsets = append(offsets, xrefOffset)
		var entries bytes.Buffer
		entries.Write([]byte{0, 0, 0, 0, 0, 0xff, 0xff})
		for _, off := range offsets {
			entries.WriteByte(1)
			_ = binary.Write(&entries, binary.BigEndian, uint32(off))
			entries.Write([]byte{0, 0})
		}
		fmt.Fprintf(&buf, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Root 1 0 R%s /Length %d >>\nstream\n",
			streamObj, streamObj+1, encrypt, entries.Len())
		buf.Write(entries.Bytes())
		buf.WriteString("\nendstream\nendobj\n")
	} else {
		fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
		for _, off := range offsets {
			fmt.Fprintf(&buf, "%010d 00000 n \n", off)
		}
		fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R%s >>\n", len(objects)+1, encrypt)
	}
	fmt.Fprintf(&buf, "startxref\n%d\n%%%%EOF\n", xrefOffset)
	return buf.Bytes()
}

func escape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return r.Replace(s)
}
