package render

import "github.com/losinggeneration/rovel/style"

// zeroCell is the canonical empty cell.
var zeroCell = Cell{
	R:     ' ',
	Style: style.Style{},
	Wide:  false,
}

// Cell represents a single cell in the terminal buffer.
type Cell struct {
	Suffix   string      // Remaining code points of the lead cell grapheme; empty on continuations.
	R        rune        // The rune (0 for continuation cells)
	Style    style.Style // FG, BG, attributes
	Wide     bool        // True if this is the lead cell of a wide character
	WideCont bool        // True if this is a continuation cell
}

// IsZero returns true if the cell is the zero value.
func (c *Cell) IsZero() bool {
	return c.R == ' ' && c.Suffix == "" && c.Style == style.Style{} && !c.Wide && !c.WideCont
}

// Text returns the complete grapheme stored in a lead cell, or empty for a
// continuation. R is the first code point; Suffix holds the rest unchanged.
func (c Cell) Text() string {
	if c.WideCont {
		return ""
	}
	if c.R == 0 {
		return " "
	}
	return string(c.R) + c.Suffix
}
