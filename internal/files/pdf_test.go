package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/files/pdftest"
)

// tempFiles lists the upload temporary files left in dir.
func tempFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func receive(t *testing.T, data []byte) (*TempPDF, string, error) {
	t.Helper()
	dir := t.TempDir()
	pdf, err := ReceivePDF(bytes.NewReader(data), dir)
	return pdf, dir, err
}

func TestReceivePDFAcceptsClassicAndXRefStream(t *testing.T) {
	for name, opts := range map[string]pdftest.Options{
		"classic":     {Lines: []string{"Test"}},
		"xref stream": {Lines: []string{"Test"}, XRefStream: true},
	} {
		t.Run(name, func(t *testing.T) {
			data := pdftest.PDF(opts)
			pdf, dir, err := receive(t, data)
			if err != nil {
				t.Fatalf("expected valid PDF, got %v", err)
			}
			sum := sha256.Sum256(data)
			if pdf.Size() != int64(len(data)) || pdf.SHA256() != hex.EncodeToString(sum[:]) {
				t.Fatalf("unexpected size %d or sha256 %s", pdf.Size(), pdf.SHA256())
			}
			got, err := io.ReadAll(pdf.Reader())
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("reader does not return the file: %v", err)
			}
			info, err := os.Stat(pdf.file.Name())
			if err != nil || info.Mode().Perm() != 0o600 {
				t.Fatalf("temporary file must be 0600, got %v, %v", info, err)
			}
			if err := pdf.Close(); err != nil {
				t.Fatal(err)
			}
			if left := tempFiles(t, dir); len(left) != 0 {
				t.Fatalf("Close must remove the temporary file, left %v", left)
			}
			if err := pdf.Close(); err != nil {
				t.Fatalf("second Close must be a no-op, got %v", err)
			}
		})
	}
}

func TestReceivePDFRejectsEncrypted(t *testing.T) {
	for name, opts := range map[string]pdftest.Options{
		"classic trailer": {Encrypt: true},
		"xref stream":     {Encrypt: true, XRefStream: true},
	} {
		t.Run(name, func(t *testing.T) {
			_, dir, err := receive(t, pdftest.PDF(opts))
			if !errors.Is(err, ErrEncryptedPDF) {
				t.Fatalf("expected ErrEncryptedPDF, got %v", err)
			}
			if left := tempFiles(t, dir); len(left) != 0 {
				t.Fatalf("temporary file left behind: %v", left)
			}
		})
	}
}

func TestReceivePDFFindsEscapedEncryptName(t *testing.T) {
	data := pdftest.PDF(pdftest.Options{Encrypt: true})
	data = bytes.Replace(data, []byte("/Encrypt 6 0 R"), []byte("/Encr#79pt 6 0 R"), 1)
	if _, _, err := receive(t, data); !errors.Is(err, ErrEncryptedPDF) {
		t.Fatalf("expected ErrEncryptedPDF for an escaped name, got %v", err)
	}
}

func TestReceivePDFIgnoresEncryptOutsideTopLevelKeys(t *testing.T) {
	data := pdftest.PDF(pdftest.Options{})
	// /Encrypt inside a nested dictionary, an array and a string is not a
	// trailer key.
	data = bytes.Replace(data, []byte("/Root 1 0 R >>"), []byte("/Root 1 0 R /Info << /Encrypt 1 >> /X [/Encrypt] /S (/Encrypt \\) ) >>"), 1)
	if pdf, _, err := receive(t, data); err != nil {
		t.Fatalf("expected valid PDF, got %v", err)
	} else {
		_ = pdf.Close()
	}
}

func TestReceivePDFRejectsInvalidFiles(t *testing.T) {
	valid := pdftest.PDF(pdftest.Options{})
	cases := map[string][]byte{
		"empty":                   {},
		"shorter than signature":  []byte("%PDF-1"),
		"wrong signature":         append([]byte("%PDX-1.4"), valid[8:]...),
		"png bytes":               append([]byte("\x89PNG\r\n\x1a\n"), valid[8:]...),
		"version 3":               append([]byte("%PDF-3.0"), valid[8:]...),
		"no %%EOF":                bytes.ReplaceAll(valid, []byte("%%EOF"), []byte("%%END")),
		"no startxref":            bytes.ReplaceAll(valid, []byte("startxref"), []byte("startxrex")),
		"startxref not a number":  bytes.Replace(valid, []byte("startxref\n"), []byte("startxref\nx"), 1),
		"startxref past the end":  replaceStartXref(valid, "999999"),
		"startxref to wrong spot": replaceStartXref(valid, "9"),
		"truncated trailer":       bytes.Replace(valid, []byte(" >>\nstartxref"), []byte("\nstartxref"), 1),
		"eof not in the tail":     append(bytes.Clone(valid), bytes.Repeat([]byte(" "), tailLength)...),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			_, dir, err := receive(t, data)
			if !errors.Is(err, ErrInvalidPDF) {
				t.Fatalf("expected ErrInvalidPDF, got %v", err)
			}
			if left := tempFiles(t, dir); len(left) != 0 {
				t.Fatalf("temporary file left behind: %v", left)
			}
		})
	}
}

func replaceStartXref(pdf []byte, offset string) []byte {
	i := bytes.LastIndex(pdf, []byte("startxref\n"))
	return append(append(bytes.Clone(pdf[:i]), "startxref\n"+offset+"\n"...), "%%EOF\n"...)
}

func TestReceivePDFLongXrefTableUsesLastTrailer(t *testing.T) {
	// A second xref subsection of 4000 free entries pushes the trailer past
	// the 64 KiB window read from the startxref offset; startxref still
	// points at "xref", which does not move.
	var extra strings.Builder
	extra.WriteString("100 4000\n")
	for range 4000 {
		extra.WriteString("0000000000 65535 f \n")
	}
	for name, opts := range map[string]pdftest.Options{"plain": {}, "encrypted": {Encrypt: true}} {
		t.Run(name, func(t *testing.T) {
			data := pdftest.PDF(opts)
			i := bytes.Index(data, []byte("trailer"))
			padded := append(append(bytes.Clone(data[:i]), extra.String()...), data[i:]...)
			pdf, _, err := receive(t, padded)
			if opts.Encrypt {
				if !errors.Is(err, ErrEncryptedPDF) {
					t.Fatalf("expected ErrEncryptedPDF, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected valid PDF, got %v", err)
			}
			_ = pdf.Close()
		})
	}
}

// limitedSource fails the test if more than limit bytes are read.
type limitedSource struct {
	t     *testing.T
	read  int64
	limit int64
	chunk []byte
}

func (s *limitedSource) Read(p []byte) (int, error) {
	n := copy(p, s.chunk)
	s.read += int64(n)
	if s.read > s.limit {
		s.t.Fatalf("read %d bytes, more than %d", s.read, s.limit)
	}
	return n, nil
}

func TestReceivePDFStopsAtTheSizeLimit(t *testing.T) {
	// An endless stream that starts like a PDF: copying must stop one byte
	// past the limit, not read on.
	chunk := bytes.Repeat([]byte("%PDF-1.7"), 4096)
	src := &limitedSource{t: t, limit: MaxPDFBytes + 1 + int64(len(chunk)), chunk: chunk}
	dir := t.TempDir()
	if _, err := ReceivePDF(src, dir); !errors.Is(err, ErrPDFTooLarge) {
		t.Fatalf("expected ErrPDFTooLarge, got %v", err)
	}
	if src.read > MaxPDFBytes+1 {
		t.Fatalf("read %d bytes past the limit", src.read-MaxPDFBytes)
	}
	if left := tempFiles(t, dir); len(left) != 0 {
		t.Fatalf("temporary file left behind: %v", left)
	}
}

func TestReceivePDFAcceptsExactlyTheLimit(t *testing.T) {
	data := pdftest.PDF(pdftest.Options{Size: MaxPDFBytes})
	if len(data) != MaxPDFBytes {
		t.Fatalf("test PDF has %d bytes", len(data))
	}
	pdf, _, err := receive(t, data)
	if err != nil {
		t.Fatalf("a PDF of exactly %d bytes must be accepted, got %v", MaxPDFBytes, err)
	}
	defer pdf.Close()
	if pdf.Size() != MaxPDFBytes {
		t.Fatalf("unexpected size %d", pdf.Size())
	}

	over := pdftest.PDF(pdftest.Options{Size: MaxPDFBytes + 1})
	if _, _, err := receive(t, over); !errors.Is(err, ErrPDFTooLarge) {
		t.Fatalf("expected ErrPDFTooLarge one byte over the limit, got %v", err)
	}
}

// failingReader returns data and then an error, like a client that
// disconnects in the middle of the upload.
type failingReader struct {
	data []byte
	err  error
}

func (f *failingReader) Read(p []byte) (int, error) {
	if len(f.data) == 0 {
		return 0, f.err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestReceivePDFInterruptedUploadRemovesTheTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	valid := pdftest.PDF(pdftest.Options{})
	_, err := ReceivePDF(&failingReader{data: valid[:100], err: io.ErrUnexpectedEOF}, dir)
	if !errors.Is(err, ErrUploadRead) {
		t.Fatalf("expected ErrUploadRead, got %v", err)
	}
	if left := tempFiles(t, dir); len(left) != 0 {
		t.Fatalf("temporary file left behind: %v", left)
	}
}

func TestReceivePDFRemovesTheTemporaryFileOnPanic(t *testing.T) {
	dir := t.TempDir()
	func() {
		defer func() { _ = recover() }()
		_, _ = ReceivePDF(&panicReader{header: []byte("%PDF-1.7")}, dir)
	}()
	if left := tempFiles(t, dir); len(left) != 0 {
		t.Fatalf("temporary file left behind after panic: %v", left)
	}
}

type panicReader struct{ header []byte }

func (p *panicReader) Read(b []byte) (int, error) {
	if len(p.header) > 0 {
		n := copy(b, p.header)
		p.header = p.header[n:]
		return n, nil
	}
	panic("boom")
}

func TestReceivePDFSignatureIsCheckedBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	src := &limitedSource{t: t, limit: signatureLength, chunk: []byte("GIF89a..")}
	if _, err := ReceivePDF(src, dir); !errors.Is(err, ErrInvalidPDF) {
		t.Fatalf("expected ErrInvalidPDF, got %v", err)
	}
	if left := tempFiles(t, dir); len(left) != 0 {
		t.Fatalf("no temporary file may be created for a wrong signature: %v", left)
	}
}

func TestReceivePDFTempDirError(t *testing.T) {
	_, err := ReceivePDF(bytes.NewReader(pdftest.PDF(pdftest.Options{})), "/nonexistent/persefona")
	if err == nil || errors.Is(err, ErrInvalidPDF) || errors.Is(err, ErrUploadRead) {
		t.Fatalf("expected a temporary file error, got %v", err)
	}
}
