package cellsurface

import (
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
)

func cursorFrame(c backend.Cursor) backend.CellFrame {
	red := style.Style{FG: style.ColorRGB(200, 0, 0), BG: style.ColorRGB(0, 0, 50)}
	return backend.CellFrame{
		W: 3, H: 1, Cursor: c,
		Cells: []backend.FrameCell{
			{R: 'a', Style: red},
			{R: '日', Wide: true, Style: red},
			{WideCont: true, Style: red},
		},
	}
}

func TestBlockCursorReversesTheCursorCell(t *testing.T) {
	defFG, defBG := style.RGBA{R: 1, A: 255}, style.RGBA{B: 1, A: 255}
	plain := cursorFrame(backend.Cursor{})

	tests := []struct {
		name   string
		cursor backend.Cursor
		cell   int // -1 = no cell changes
	}{
		{"default shape is a block", backend.Cursor{Visible: true}, 0},
		{"block", backend.Cursor{Visible: true, Shape: backend.CursorBlock}, 0},
		{"wide continuation moves to the lead cell", backend.Cursor{Visible: true, Position: geom.Point{X: 2}, Shape: backend.CursorBlock}, 1},
		{"hidden", backend.Cursor{Shape: backend.CursorBlock}, -1},
		{"bar is drawn by CursorRect", backend.Cursor{Visible: true, Shape: backend.CursorBar}, -1},
		{"outside the frame", backend.Cursor{Visible: true, Position: geom.Point{X: 9}}, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := cursorFrame(tt.cursor)
			out := BlockCursor(in)
			for i := range out.Cells {
				fg, bg := out.Cells[i].Style.DisplayRGBA(style.Style{}, defFG, defBG)
				pfg, pbg := plain.Cells[i].Style.DisplayRGBA(style.Style{}, defFG, defBG)
				changed := fg != pfg || bg != pbg
				if changed != (i == tt.cell) {
					t.Fatalf("cell %d changed=%t, want %t", i, changed, i == tt.cell)
				}
				if changed && (fg != pbg || bg != pfg) {
					t.Fatalf("cell %d not reversed: fg=%v bg=%v", i, fg, bg)
				}
			}
			if in.Cells[0] != plain.Cells[0] || in.Cells[1] != plain.Cells[1] {
				t.Fatal("BlockCursor changed the caller's cells")
			}
		})
	}
}

func TestCursorRect(t *testing.T) {
	m := Metrics{CellWidth: 8, CellHeight: 16}
	defFG, defBG := style.RGBA{R: 1, A: 255}, style.RGBA{B: 1, A: 255}
	red := style.RGBA{R: 200, A: 255}

	tests := []struct {
		name   string
		cursor backend.Cursor
		want   PixelRect
		ok     bool
	}{
		{"bar", backend.Cursor{Visible: true, Shape: backend.CursorBar}, PixelRect{X: 0, Y: 0, W: 1, H: 16}, true},
		{"underline", backend.Cursor{Visible: true, Shape: backend.CursorUnderline, Position: geom.Point{X: 1}}, PixelRect{X: 8, Y: 14, W: 8, H: 2}, true},
		{"underline on continuation", backend.Cursor{Visible: true, Shape: backend.CursorUnderline, Position: geom.Point{X: 2}}, PixelRect{X: 8, Y: 14, W: 8, H: 2}, true},
		{"block has no rect", backend.Cursor{Visible: true, Shape: backend.CursorBlock}, PixelRect{}, false},
		{"hidden", backend.Cursor{Shape: backend.CursorBar}, PixelRect{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, c, ok := m.CursorRect(cursorFrame(tt.cursor), defFG, defBG)
			if ok != tt.ok || r != tt.want {
				t.Fatalf("CursorRect = %+v %t, want %+v %t", r, ok, tt.want, tt.ok)
			}
			if ok && c != red {
				t.Fatalf("color = %v, want the cell's foreground %v", c, red)
			}
		})
	}
}
