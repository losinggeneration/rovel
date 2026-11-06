package text

import (
	"strings"
	"unicode"
)

// Sanitize preserves Unicode graphemes without normalization. It removes
// terminal escape sequences and control characters except newline and tab.
// Single-line callers remove newline and tab separately.
func Sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, StripANSI(s))
}
