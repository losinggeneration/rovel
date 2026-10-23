package cellsurface

import (
	"strings"
	"testing"
)

// raster paints r's shapes into a w×h grid of '#' and '.'.
func raster(t *testing.T, r rune, w, h int) []string {
	t.Helper()

	cell := PixelRect{X: 3 * w, Y: 2 * h, W: w, H: h} // offset to catch absolute-coordinate bugs
	shapes, ok := CellShapes(r, cell)
	if !ok {
		t.Fatalf("%q: no shapes", r)
	}

	grid := make([][]byte, h)
	for y := range grid {
		grid[y] = []byte(strings.Repeat(".", w))
	}

	for _, s := range shapes {
		if s.W < 0 || s.H < 0 || s.X < cell.X || s.Y < cell.Y || s.X+s.W > cell.X+w || s.Y+s.H > cell.Y+h {
			t.Fatalf("%q %dx%d: rect %+v outside cell %+v", r, w, h, s.PixelRect, cell)
		}

		for y := s.Y - cell.Y; y < s.Y-cell.Y+s.H; y++ {
			for x := s.X - cell.X; x < s.X-cell.X+s.W; x++ {
				grid[y][x] = '#'
			}
		}
	}

	out := make([]string, h)
	for y, row := range grid {
		out[y] = string(row)
	}

	return out
}

func TestCellShapesStayInsideCell(t *testing.T) {
	for _, size := range [][2]int{{8, 17}, {9, 19}, {16, 32}, {3, 5}} {
		for r := range boxRunes {
			raster(t, r, size[0], size[1])
		}

		for r := '▀'; r <= '▟'; r++ {
			raster(t, r, size[0], size[1])
		}
	}
}

func TestCellShapes(t *testing.T) {
	cases := []struct {
		r    rune
		want []string
	}{
		{'█', []string{"########", "########", "########", "########", "########", "########", "########", "########"}},
		{'▀', []string{"########", "########", "########", "########", "........", "........", "........", "........"}},
		{'▗', []string{"........", "........", "........", "........", "....####", "....####", "....####", "....####"}},
		{'─', []string{"........", "........", "........", "........", "########", "........", "........", "........"}},
		{'┐', []string{"........", "........", "........", "........", "#####...", "....#...", "....#...", "....#..."}},
		{'═', []string{"........", "........", "........", "########", "........", "########", "........", "........"}},
		{'╗', []string{"........", "........", "........", "######..", ".....#..", "####.#..", "...#.#..", "...#.#.."}},
		{'╚', []string{"...#.#..", "...#.#..", "...#.#..", "...#.###", "...#....", "...#####", "........", "........"}},
		{'╬', []string{"...#.#..", "...#.#..", "...#.#..", "####.###", "........", "####.###", "...#.#..", "...#.#.."}},
	}

	for _, tc := range cases {
		got := raster(t, tc.r, 8, 8)
		if strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
			t.Errorf("%q:\ngot\n%s\nwant\n%s", tc.r, strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
		}
	}

	if _, ok := CellShapes('a', PixelRect{W: 8, H: 8}); ok {
		t.Error("'a' should fall back to the font")
	}
}
