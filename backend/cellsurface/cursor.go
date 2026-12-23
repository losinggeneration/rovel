package cellsurface

import (
	"slices"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/style"
)

// cursorCell returns the index of the cell under the visible cursor, moved to
// the lead cell of a wide character, or -1.
func cursorCell(frame backend.CellFrame) int {
	c := frame.Cursor
	x, y := c.Position.X, c.Position.Y
	if !c.Visible || x < 0 || x >= frame.W || y < 0 || y >= frame.H || len(frame.Cells) < frame.W*frame.H {
		return -1
	}

	i := y*frame.W + x
	if frame.Cells[i].WideCont && x > 0 {
		i--
	}

	return i
}

// BlockCursor returns frame with a block cursor drawn as reverse video on the
// cursor's cell, as terminals draw it, so the glyph stays readable. The
// default shape is a block. Other shapes and a hidden cursor return frame as
// it is; draw those with CursorRect. The cells are copied, never changed.
func BlockCursor(frame backend.CellFrame) backend.CellFrame {
	shape := frame.Cursor.Shape
	i := cursorCell(frame)
	if i < 0 || (shape != backend.CursorDefault && shape != backend.CursorBlock) {
		return frame
	}

	frame.Cells = slices.Clone(frame.Cells)
	frame.Cells[i].Style.Attr ^= style.AttrReverse

	return frame
}

// CursorRect returns the rect of an underline or bar cursor and the
// foreground color of its cell to fill it with, after the cell is drawn. It
// returns false for a block cursor, which BlockCursor draws, and for a hidden
// one.
func (m Metrics) CursorRect(frame backend.CellFrame, defaultFG, defaultBG style.RGBA) (PixelRect, style.RGBA, bool) {
	shape := frame.Cursor.Shape
	i := cursorCell(frame)
	if i < 0 || (shape != backend.CursorUnderline && shape != backend.CursorBar) {
		return PixelRect{}, style.RGBA{}, false
	}

	fg, _ := frame.Cells[i].Style.DisplayRGBA(style.Style{}, defaultFG, defaultBG)
	r := m.CellRect(i%frame.W, i/frame.W)

	if shape == backend.CursorBar {
		r.W = max(1, m.CellWidth/8)
	} else {
		h := max(1, m.CellHeight/8)
		r.Y += r.H - h
		r.H = h
	}

	return r, fg, true
}
