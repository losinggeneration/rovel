// Package text provides shared text primitives for measurement, truncation,
// wrapping, and grapheme-aware navigation.
//
// This package establishes a single source of truth for display-width
// measurement and text navigation across all widgets.
//
// The toolkit uses these primitives to ensure consistent behavior between:
//   - Widget sizing and layout
//   - Text input cursor movement
//   - Text truncation and wrapping
//   - Content alignment
//
// All functions operate on UTF-8 encoded strings using extended grapheme
// clusters and Unicode terminal-cell width tables.
package text

import (
	cellwidth "github.com/losinggeneration/rovel/internal/width"
	"github.com/rivo/uniseg"
)

// Width measures extended grapheme clusters in terminal cells using uniseg's
// Unicode width tables, capping each grapheme at the two cells a Cell can
// occupy. Joined emoji and variation selectors stay with their base. Actual
// glyph appearance and ambiguous widths can differ by terminal.
func Width(s string) int {
	width, state := 0, -1
	for len(s) > 0 {
		var w int
		_, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		width += min(2, w)
	}
	return width
}

func WidthRune(r rune) int {
	return cellwidth.RuneWidth(r)
}

// FitPrefix returns the byte offset and cell width of the prefix that fits in
// maxCols cells, and whether any text was clipped.
func FitPrefix(s string, maxCols int) (endByte int, cols int, clipped bool) {
	endByte, cols, _ = fitPrefix(s, maxCols)
	return endByte, cols, endByte < len(s)
}

func fitPrefix(s string, maxCols int) (end, cols, ellipsisEnd int) {
	if maxCols <= 0 {
		return 0, 0, 0
	}

	for end < len(s) {
		next := NextCluster(s, end)
		if next <= end {
			break
		}

		w := WidthBetween(s, end, next)
		if cols+w > maxCols {
			if cols == 0 {
				return 0, 0, 0
			}
			break
		}

		end, cols = next, cols+w
		// Keep the last prefix with room for an ellipsis. As with FitPrefix,
		// don't keep a zero-width prefix if the first visible cluster won't fit.
		if cols > 0 && cols < maxCols {
			ellipsisEnd = end
		}
	}

	return end, cols, ellipsisEnd
}

// Truncate returns a prefix that fits in maxCols cells. It adds an ellipsis
// only when the text was clipped and there is room for at least one cell.
func Truncate(s string, maxCols int, ellipsis bool) string {
	end, _, ellipsisEnd := fitPrefix(s, maxCols)
	if ellipsis && maxCols > 0 && end < len(s) {
		return s[:ellipsisEnd] + "…"
	}

	return s[:end]
}
