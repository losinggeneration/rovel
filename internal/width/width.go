package width

import "github.com/rivo/uniseg"

// RuneWidth returns the terminal column width of a rune (0, 1, or 2).
//
// It uses the same uniseg tables as text.Width so single-rune cell writes and
// grapheme measurement agree. Unlike go-runewidth, the result does not depend
// on the process locale. Controls have width 0.
//
// This is a shared implementation detail used by multiple public packages to
// avoid import cycles. Public text-measurement semantics are documented in
// package text.
func RuneWidth(r rune) int {
	if r < 0x20 || (r >= 0x7f && r < 0xa0) {
		return 0
	}

	return min(2, uniseg.StringWidth(string(r)))
}
