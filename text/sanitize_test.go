package text

import (
	"strings"
	"testing"
)

func TestSanitizePreservesGraphemes(t *testing.T) {
	for _, s := range []string{"👩‍💻", "♥️", "e\u0301", "a\u0301\u0327", "abc", "日本"} {
		if got := Sanitize(s); got != s {
			t.Errorf("Sanitize(%q)=%q", s, got)
		}
		if Width(s) != ANSIWidth(s) {
			t.Errorf("width mismatch %q: %d != %d", s, Width(s), ANSIWidth(s))
		}
	}
}

func TestSanitizeTerminalControls(t *testing.T) {
	for _, s := range []string{"safe\x1b[31mtext\x1b[0m", "safe\x1b]52;c;cGF5bG9hZA==\a", "safe\x1bPpayload\x1b\\", "safe\x00\x07\x7f\u009b"} {
		got := Sanitize(s)
		if strings.ContainsAny(got, "\x1b\x00\x07\x7f\u009b") || strings.Contains(got, "payload") || strings.Contains(got, "cGF5") {
			t.Fatalf("unsafe text survived: %q", got)
		}
	}
}
