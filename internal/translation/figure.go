package translation

import "strings"

// EnglishFigure rewrites a figure from Czech to English number format:
// "2 859" becomes "2,859", "4,5" becomes "4.5" and "95 %" becomes "95%". A
// space (plain or non-breaking) is a thousands separator only between a digit
// and exactly three digits; everything else stays as written.
func EnglishFigure(value string) string {
	in := []rune(value)
	var out strings.Builder
	for i, r := range in {
		afterDigit := i > 0 && isDigit(in[i-1])
		switch {
		case isSpace(r) && afterDigit && digitsFrom(in, i+1) == 3:
			out.WriteRune(',')
		case isSpace(r) && afterDigit && i+1 < len(in) && in[i+1] == '%':
		case r == ',' && afterDigit && digitsFrom(in, i+1) > 0:
			out.WriteRune('.')
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func digitsFrom(s []rune, start int) int {
	n := 0
	for start+n < len(s) && isDigit(s[start+n]) {
		n++
	}
	return n
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isSpace(r rune) bool { return r == ' ' || r == '\u00a0' }
