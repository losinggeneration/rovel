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

func FitPrefix(s string, maxCols int) (endByte int, cols int, clipped bool) {
	if maxCols <= 0 {
		return 0, 0, len(s) > 0
	}

	width := 0

	i := 0
	for i < len(s) {
		next := NextCluster(s, i)
		if next <= i {
			break
		}

		clusterW := WidthBetween(s, i, next)
		if width == 0 && clusterW > maxCols {
			return 0, 0, true
		}

		if width+clusterW > maxCols {
			return i, width, true
		}

		width += clusterW
		i = next
	}

	return i, width, i < len(s)
}

func Truncate(s string, maxCols int, ellipsis bool) string {
	if maxCols <= 0 {
		return ""
	}

	ellipsisWidth := 0
	if ellipsis {
		ellipsisWidth = 1
		if maxCols < ellipsisWidth {
			return ""
		}
	}

	endByte, _, clipped := FitPrefix(s, maxCols-ellipsisWidth)
	if !clipped {
		return s[:endByte]
	}

	if ellipsis {
		return s[:endByte] + "…"
	}

	return s[:endByte]
}
