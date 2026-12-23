package cellsurface

import (
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/style"
)

func TestMetricsMapping(t *testing.T) {
	m := Metrics{CellWidth: 8, CellHeight: 16}
	frame := backend.CellFrame{W: 10, H: 4}

	if got := m.FramePixelSize(frame); got != (PixelSize{W: 80, H: 64}) {
		t.Fatalf("FramePixelSize = %+v, want {80 64}", got)
	}

	if got := m.CellRect(2, 3); got != (PixelRect{X: 16, Y: 48, W: 8, H: 16}) {
		t.Fatalf("CellRect = %+v, want {16 48 8 16}", got)
	}

	cx, cy := m.PixelToCell(23, 35)
	if cx != 2 || cy != 2 {
		t.Fatalf("PixelToCell = %d,%d, want 2,2", cx, cy)
	}
}

func TestResolveGlyphRuns(t *testing.T) {
	base := style.Style{
		FG: style.ColorWhite,
		BG: style.ColorBlue,
	}
	defaultFG := style.RGBA{R: 1, G: 1, B: 1, A: 0xFF}
	defaultBG := style.RGBA{R: 2, G: 2, B: 2, A: 0xFF}

	frame := backend.CellFrame{
		W: 4,
		H: 1,
		Cells: []backend.FrameCell{
			{R: 'A', Style: style.Style{FG: style.ColorRed}},
			{R: 'B', Style: style.Style{FG: style.ColorRed}},
			{R: 'C', Style: style.Style{Attr: style.AttrReverse}},
			{R: 'D', Style: style.Style{FG: style.ColorGreen}},
		},
	}

	runs := ResolveGlyphRuns(frame, 0, base, defaultFG, defaultBG)
	if len(runs) != 3 {
		t.Fatalf("ResolveGlyphRuns len = %d, want 3", len(runs))
	}

	if runs[0].X != 0 || runs[0].Text != "AB" {
		t.Fatalf("run[0] = %+v, want X=0 Text=AB", runs[0])
	}

	if runs[1].X != 2 || runs[1].Text != "C" {
		t.Fatalf("run[1] = %+v, want X=2 Text=C", runs[1])
	}

	wantFG := base.BG.DisplayRGBA(defaultFG)

	wantBG := base.FG.DisplayRGBA(defaultBG)
	if runs[1].FG != wantFG || runs[1].BG != wantBG {
		t.Fatalf("reversed run colors = %+v/%+v, want %+v/%+v", runs[1].FG, runs[1].BG, wantFG, wantBG)
	}

	if runs[2].X != 3 || runs[2].Text != "D" {
		t.Fatalf("run[2] = %+v, want X=3 Text=D", runs[2])
	}
}

func TestResolveGlyphRunsUnderline(t *testing.T) {
	defaultFG := style.RGBA{R: 1, A: 0xFF}
	defaultBG := style.RGBA{R: 2, A: 0xFF}
	curly := style.Style{FG: style.ColorGreen}.WithUnderline(style.UnderlineCurly)
	frame := backend.CellFrame{W: 3, H: 1, Cells: []backend.FrameCell{
		{R: 'A', Style: curly},
		{R: 'B', Style: curly.WithUnderlineColor(style.ColorRed)},
		{R: 'C', Style: curly.WithUnderlineColor(style.ColorRed).WithAttr(style.AttrReverse)},
	}}

	runs := ResolveGlyphRuns(frame, 0, style.Style{}, defaultFG, defaultBG)
	if len(runs) != 3 {
		t.Fatalf("ResolveGlyphRuns len = %d, want 3", len(runs))
	}

	red := style.ColorRed.DisplayRGBA(defaultFG)

	tests := []struct {
		name string
		run  ResolvedGlyphRun
		ul   style.RGBA
	}{
		{"default color follows fg", runs[0], runs[0].FG},
		{"own color", runs[1], red},
		{"reverse keeps the underline color", runs[2], red},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.run.Underline != style.UnderlineCurly || tt.run.UL != tt.ul {
				t.Errorf("run = %+v, want curly in %+v", tt.run, tt.ul)
			}
		})
	}
}

func TestMetricsUnderlineRects(t *testing.T) {
	m := Metrics{CellWidth: 9, CellHeight: 28, UnderlineY: 23} // thickness 2
	shapes := []struct {
		name  string
		u     style.UnderlineStyle
		rows  int // rows the line covers
		holes bool
	}{
		{"single", style.UnderlineSingle, 2, false},
		{"double", style.UnderlineDouble, 6, false},
		{"curly", style.UnderlineCurly, 6, false},
		{"dotted", style.UnderlineDotted, 2, true},
		{"dashed", style.UnderlineDashed, 2, true},
	}

	pixels := func(rects []PixelRect) map[[2]int]bool {
		out := map[[2]int]bool{}
		for _, r := range rects {
			for x := r.X; x < r.X+r.W; x++ {
				for y := r.Y; y < r.Y+r.H; y++ {
					out[[2]int{x, y}] = true
				}
			}
		}

		return out
	}

	for _, tt := range shapes {
		t.Run(tt.name, func(t *testing.T) {
			wide := m.CellRect(1, 2)
			wide.W *= 2

			got := pixels(m.UnderlineRects(tt.u, wide))
			minY, maxY, cols := wide.Y+wide.H, wide.Y, map[int]bool{}

			for p := range got {
				if p[0] < wide.X || p[0] >= wide.X+wide.W || p[1] < wide.Y || p[1] >= wide.Y+wide.H {
					t.Fatalf("pixel %v outside cell %+v", p, wide)
				}

				minY, maxY, cols[p[0]] = min(minY, p[1]), max(maxY, p[1]), true
			}

			if rows := maxY - minY + 1; rows != tt.rows {
				t.Errorf("line covers %d rows, want %d", rows, tt.rows)
			}

			if holes := len(cols) < wide.W; holes != tt.holes {
				t.Errorf("columns with gaps = %v, want %v", holes, tt.holes)
			}

			// Two cells side by side draw what one wide cell draws.
			left, right := m.CellRect(1, 2), m.CellRect(2, 2)
			split := pixels(append(m.UnderlineRects(tt.u, left), m.UnderlineRects(tt.u, right)...))

			if len(split) != len(got) {
				t.Fatalf("split cells draw %d pixels, wide cell %d", len(split), len(got))
			}

			for p := range got {
				if !split[p] {
					t.Fatalf("pixel %v missing at the seam", p)
				}
			}
		})
	}

	// Without a font position, and in a short cell, the line still fits.
	short := Metrics{CellWidth: 8, CellHeight: 10}
	for _, r := range short.UnderlineRects(style.UnderlineCurly, short.CellRect(0, 0)) {
		if r.Y < 0 || r.Y+r.H > 10 {
			t.Errorf("curly rect %+v outside a 10px cell", r)
		}
	}
}
