package files

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

const (
	// MaxPDFBytes is the largest accepted PDF (30 MiB).
	MaxPDFBytes = 30 << 20

	// copyBufferSize is the buffer of the streaming copy to the temporary
	// file; the upload is never held in memory as a whole.
	copyBufferSize = 32 << 10
	// signatureLength is the number of leading bytes read before anything is
	// written to disk: "%PDF-1." or "%PDF-2." and the minor version digit.
	signatureLength = 8
	// tailLength is how much of the end of the file is searched for %%EOF
	// and startxref.
	tailLength = 1024
	// maxTrailerBytes bounds the uncompressed trailer or cross-reference
	// stream dictionary that is read from the startxref offset.
	maxTrailerBytes = 64 << 10
)

var (
	ErrPDFTooLarge  = errors.New("PDF is too large")
	ErrInvalidPDF   = errors.New("file is not a valid PDF")
	ErrEncryptedPDF = errors.New("PDF is encrypted")
	// ErrUploadRead wraps errors of reading the upload itself, for example a
	// client that disconnects in the middle of the body.
	ErrUploadRead = errors.New("reading the upload failed")
)

// TempPDF is a checked PDF stored in a temporary file. Close closes and
// removes the file; it must always be called.
type TempPDF struct {
	file   *os.File
	size   int64
	sha256 string
}

// Size is the file size in bytes.
func (t *TempPDF) Size() int64 { return t.size }

// SHA256 is the lowercase hex SHA-256 of the whole file.
func (t *TempPDF) SHA256() string { return t.sha256 }

// Reader returns a new reader of the whole file. It is also an io.ReaderAt,
// so object storage can read it part by part.
func (t *TempPDF) Reader() io.Reader { return io.NewSectionReader(t.file, 0, t.size) }

// Close closes and removes the temporary file. It is safe to call twice.
func (t *TempPDF) Close() error {
	if t == nil || t.file == nil {
		return nil
	}
	name := t.file.Name()
	closeErr := t.file.Close()
	t.file = nil
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return closeErr
}

// ReceivePDF streams src into a new temporary file in dir (os.TempDir() when
// empty) and checks it as a PDF without holding it in memory:
//
//   - the first bytes must be the signature %PDF-1.x or %PDF-2.x; they are
//     checked before anything is written to disk;
//   - at most MaxPDFBytes are accepted: copying stops right after the limit
//     and the rest of src is not read (ErrPDFTooLarge);
//   - the SHA-256 and size are computed while copying;
//   - the last 1024 bytes must contain %%EOF and a valid startxref, and the
//     trailer or cross-reference stream dictionary it points to must not
//     contain /Encrypt (ErrEncryptedPDF).
//
// Errors reading src are wrapped in ErrUploadRead. On any error the
// temporary file is removed (also on panic); on success the caller owns the
// returned TempPDF and must Close it.
func ReceivePDF(src io.Reader, dir string) (*TempPDF, error) {
	header := make([]byte, signatureLength)
	if _, err := io.ReadFull(src, header); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrInvalidPDF
		}
		return nil, fmt.Errorf("%w: %w", ErrUploadRead, err)
	}
	if !hasPDFSignature(header) {
		return nil, ErrInvalidPDF
	}

	f, err := os.CreateTemp(dir, "persefona-pdf-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary file: %w", err)
	}
	tmp := &TempPDF{file: f}
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
		}
	}()

	hash := sha256.New()
	dst := io.MultiWriter(f, hash)
	if _, err := dst.Write(header); err != nil {
		return nil, fmt.Errorf("write temporary file: %w", err)
	}
	copied, err := io.CopyBuffer(dst, &readErrorMarker{r: io.LimitReader(src, MaxPDFBytes+1-signatureLength)}, make([]byte, copyBufferSize))
	if err != nil {
		var readErr *uploadReadError
		if errors.As(err, &readErr) {
			return nil, fmt.Errorf("%w: %w", ErrUploadRead, readErr.err)
		}
		return nil, fmt.Errorf("write temporary file: %w", err)
	}
	size := signatureLength + copied
	if size > MaxPDFBytes {
		return nil, ErrPDFTooLarge
	}

	if err := checkPDFStructure(f, size); err != nil {
		return nil, err
	}

	tmp.size = size
	tmp.sha256 = hex.EncodeToString(hash.Sum(nil))
	ok = true
	return tmp, nil
}

// readErrorMarker tells read errors of the upload apart from write errors of
// the temporary file in io.CopyBuffer.
type readErrorMarker struct{ r io.Reader }

type uploadReadError struct{ err error }

func (e *uploadReadError) Error() string { return e.err.Error() }

func (m *readErrorMarker) Read(p []byte) (int, error) {
	n, err := m.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, &uploadReadError{err: err}
	}
	return n, err
}

func hasPDFSignature(header []byte) bool {
	return len(header) >= signatureLength &&
		(bytes.HasPrefix(header, []byte("%PDF-1.")) || bytes.HasPrefix(header, []byte("%PDF-2."))) &&
		header[7] >= '0' && header[7] <= '9'
}

// checkPDFStructure checks the end of a PDF of size bytes read through r:
// %%EOF and startxref in the last tailLength bytes, and no /Encrypt in the
// last trailer or cross-reference stream dictionary. An encrypted PDF has
// /Encrypt in every trailer, so the last one is enough.
func checkPDFStructure(r io.ReaderAt, size int64) error {
	tailStart := max(size-tailLength, 0)
	tail, err := readAt(r, tailStart, size-tailStart)
	if err != nil {
		return err
	}

	eof := bytes.LastIndex(tail, []byte("%%EOF"))
	if eof < 0 {
		return ErrInvalidPDF
	}
	sx := bytes.LastIndex(tail[:eof], []byte("startxref"))
	if sx < 0 {
		return ErrInvalidPDF
	}
	offset, ok := parseStartXref(tail[sx+len("startxref") : eof])
	startxrefPos := tailStart + int64(sx)
	if !ok || offset >= startxrefPos {
		return ErrInvalidPDF
	}

	dict, err := lastTrailerDictionary(r, offset, startxrefPos)
	if err != nil {
		return err
	}
	encrypted, err := dictionaryHasKey(dict, "Encrypt")
	if err != nil {
		return err
	}
	if encrypted {
		return ErrEncryptedPDF
	}
	return nil
}

// parseStartXref reads the byte offset between "startxref" and "%%EOF":
// whitespace, decimal digits, whitespace.
func parseStartXref(b []byte) (int64, bool) {
	digits := bytes.TrimFunc(b, func(r rune) bool { return r < 0x80 && isWhitespace(byte(r)) })
	if len(digits) == 0 || len(digits) > 18 || len(digits) == len(b) {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(string(digits), 10, 64)
	return n, err == nil
}

// lastTrailerDictionary returns the bytes that start with the trailer
// dictionary of the cross-reference section at offset: the dictionary after
// "trailer" for a classic table, or the dictionary of a cross-reference
// stream object ("N G obj <<…>>").
func lastTrailerDictionary(r io.ReaderAt, offset, startxrefPos int64) ([]byte, error) {
	section, err := readAt(r, offset, min(maxTrailerBytes, startxrefPos-offset))
	if err != nil {
		return nil, err
	}
	rest := skipWhitespace(section)

	if after, ok := bytes.CutPrefix(rest, []byte("xref")); ok && len(after) > 0 && isWhitespace(after[0]) {
		if i := bytes.Index(after, []byte("trailer")); i >= 0 {
			return skipWhitespace(after[i+len("trailer"):]), nil
		}
		// The table is longer than the window: its trailer is the last one
		// before startxref.
		windowStart := max(offset, startxrefPos-maxTrailerBytes)
		window, err := readAt(r, windowStart, startxrefPos-windowStart)
		if err != nil {
			return nil, err
		}
		i := bytes.LastIndex(window, []byte("trailer"))
		if i < 0 {
			return nil, ErrInvalidPDF
		}
		return skipWhitespace(window[i+len("trailer"):]), nil
	}

	// Cross-reference stream: object number, generation, "obj".
	for range 2 {
		n := 0
		for n < len(rest) && rest[n] >= '0' && rest[n] <= '9' {
			n++
		}
		if n == 0 || n == len(rest) || !isWhitespace(rest[n]) {
			return nil, ErrInvalidPDF
		}
		rest = skipWhitespace(rest[n:])
	}
	after, ok := bytes.CutPrefix(rest, []byte("obj"))
	if !ok {
		return nil, ErrInvalidPDF
	}
	return skipWhitespace(after), nil
}

// dictionaryHasKey scans the dictionary at the start of b and reports whether
// key is one of its top-level keys. Nested dictionaries, arrays, strings,
// hex strings and comments are skipped, and #xx escapes in names are
// decoded. A dictionary that does not end within b is invalid.
func dictionaryHasKey(b []byte, key string) (bool, error) {
	if !bytes.HasPrefix(b, []byte("<<")) {
		return false, ErrInvalidPDF
	}
	found := false
	depth, arrays := 0, 0
	for i := 0; i < len(b); {
		c := b[i]
		switch {
		case c == '<' && i+1 < len(b) && b[i+1] == '<':
			depth++
			i += 2
		case c == '>' && i+1 < len(b) && b[i+1] == '>':
			depth--
			i += 2
			if depth == 0 {
				return found, nil
			}
		case c == '<':
			end := bytes.IndexByte(b[i+1:], '>')
			if end < 0 {
				return false, ErrInvalidPDF
			}
			i += end + 2
		case c == '(':
			end, ok := skipLiteralString(b, i)
			if !ok {
				return false, ErrInvalidPDF
			}
			i = end
		case c == '%':
			for i < len(b) && b[i] != '\r' && b[i] != '\n' {
				i++
			}
		case c == '[':
			arrays++
			i++
		case c == ']':
			arrays--
			i++
		case c == '/':
			end := i + 1
			for end < len(b) && !isWhitespace(b[end]) && !isDelimiter(b[end]) {
				end++
			}
			if depth == 1 && arrays == 0 && decodeName(b[i+1:end]) == key {
				found = true
			}
			i = end
		default:
			i++
		}
	}
	return false, ErrInvalidPDF
}

// skipLiteralString returns the index after the literal string that starts
// at b[start] == '(' (balanced parentheses, backslash escapes).
func skipLiteralString(b []byte, start int) (int, bool) {
	depth := 0
	for i := start; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}

// decodeName decodes #xx escapes of a PDF name (without the leading slash).
func decodeName(raw []byte) string {
	if bytes.IndexByte(raw, '#') < 0 {
		return string(raw)
	}
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '#' && i+2 < len(raw) {
			if v, err := strconv.ParseUint(string(raw[i+1:i+3]), 16, 8); err == nil {
				out = append(out, byte(v))
				i += 2
				continue
			}
		}
		out = append(out, raw[i])
	}
	return string(out)
}

func readAt(r io.ReaderAt, offset, length int64) ([]byte, error) {
	if length <= 0 {
		return nil, ErrInvalidPDF
	}
	buf := make([]byte, length)
	n, err := r.ReadAt(buf, offset)
	if n == len(buf) {
		return buf, nil
	}
	if err == nil || errors.Is(err, io.EOF) {
		return nil, ErrInvalidPDF
	}
	return nil, fmt.Errorf("read temporary file: %w", err)
}

func skipWhitespace(b []byte) []byte {
	i := 0
	for i < len(b) && isWhitespace(b[i]) {
		i++
	}
	return b[i:]
}

// isWhitespace reports PDF white-space characters (ISO 32000-1, 7.2.2).
func isWhitespace(c byte) bool {
	switch c {
	case 0, '\t', '\n', '\f', '\r', ' ':
		return true
	}
	return false
}

func isDelimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}
