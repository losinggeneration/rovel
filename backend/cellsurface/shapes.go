package cellsurface

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/losinggeneration/rovel/style"
)

// ShapeRect is one filled rect of a cell glyph drawn without the font. Shade
// is the foreground coverage out of 255.
type ShapeRect struct {
	PixelRect
	Shade uint8
}

// Color blends fg over bg by the rect's shade.
func (s ShapeRect) Color(fg, bg style.RGBA) style.RGBA {
	mix := func(f, b uint8) uint8 { return uint8((int(f)*int(s.Shade) + int(b)*(255-int(s.Shade))) / 255) }

	return style.RGBA{R: mix(fg.R, bg.R), G: mix(fg.G, bg.G), B: mix(fg.B, bg.B), A: mix(fg.A, bg.A)}
}

// CellShapes returns rects that draw block elements and box drawing runes so
// they fill the cell exactly. Font glyphs for these rarely span the full line
// height, which leaves gaps between rows. ok is false for any other rune.
// Every rect stays inside cell, so a neighbour's background fill can't clip it.
func CellShapes(r rune, cell PixelRect) ([]ShapeRect, bool) {
	if s, ok := blockShapes(r, cell); ok {
		return s, true
	}

	if a, ok := boxRunes[r]; ok {
		return boxShapes(a, cell), true
	}

	return nil, false
}

func blockShapes(r rune, c PixelRect) ([]ShapeRect, bool) {
	rect := func(x0, y0, x1, y1 int) ShapeRect {
		return ShapeRect{PixelRect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}, 255}
	}
	ex := func(eighths int) int { return c.X + c.W*eighths/8 }
	ey := func(eighths int) int { return c.Y + c.H*eighths/8 }
	right, bottom := c.X+c.W, c.Y+c.H

	switch {
	case r == '▀':
		return []ShapeRect{rect(c.X, c.Y, right, ey(4))}, true
	case r >= '▁' && r <= '█': // lower 1/8 through full
		return []ShapeRect{rect(c.X, ey(8-int(r-'▀')), right, bottom)}, true
	case r >= '▉' && r <= '▏': // left 7/8 through 1/8
		return []ShapeRect{rect(c.X, c.Y, ex(8-int(r-'█')), bottom)}, true
	case r == '▐':
		return []ShapeRect{rect(ex(4), c.Y, right, bottom)}, true
	case r >= '░' && r <= '▓':
		s := rect(c.X, c.Y, right, bottom)
		s.Shade = [...]uint8{64, 128, 191}[r-'░']

		return []ShapeRect{s}, true
	case r == '▔':
		return []ShapeRect{rect(c.X, c.Y, right, ey(1))}, true
	case r == '▕':
		return []ShapeRect{rect(ex(7), c.Y, right, bottom)}, true
	case r >= '▖' && r <= '▟':
		// Quadrant bits: 1 upper left, 2 upper right, 4 lower left, 8 lower right.
		q := [...]uint8{4, 8, 1, 13, 9, 7, 11, 2, 6, 14}[r-'▖']
		mx, my := ex(4), ey(4)

		var out []ShapeRect
		for i, quad := range [4]ShapeRect{
			rect(c.X, c.Y, mx, my), rect(mx, c.Y, right, my),
			rect(c.X, my, mx, bottom), rect(mx, my, right, bottom),
		} {
			if q&(1<<i) != 0 {
				out = append(out, quad)
			}
		}

		return out, true
	}

	return nil, false
}

// Box arm weights.
const (
	none uint8 = iota
	light
	heavy
	double
)

// boxArms holds the up, right, down, and left arm weights of a box rune.
type boxArms [4]uint8

// ponytail: dashed lines draw solid, and mixed light/heavy tees, crosses, and
// diagonals fall back to the font. Add them here if they show up in practice.
var boxRunes = map[rune]boxArms{
	'─': {0, 1, 0, 1}, '━': {0, 2, 0, 2}, '│': {1, 0, 1, 0}, '┃': {2, 0, 2, 0},
	'┄': {0, 1, 0, 1}, '┈': {0, 1, 0, 1}, '╌': {0, 1, 0, 1},
	'┅': {0, 2, 0, 2}, '┉': {0, 2, 0, 2}, '╍': {0, 2, 0, 2},
	'┆': {1, 0, 1, 0}, '┊': {1, 0, 1, 0}, '╎': {1, 0, 1, 0},
	'┇': {2, 0, 2, 0}, '┋': {2, 0, 2, 0}, '╏': {2, 0, 2, 0},
	'┌': {0, 1, 1, 0}, '┍': {0, 2, 1, 0}, '┎': {0, 1, 2, 0}, '┏': {0, 2, 2, 0},
	'┐': {0, 0, 1, 1}, '┑': {0, 0, 1, 2}, '┒': {0, 0, 2, 1}, '┓': {0, 0, 2, 2},
	'└': {1, 1, 0, 0}, '┕': {1, 2, 0, 0}, '┖': {2, 1, 0, 0}, '┗': {2, 2, 0, 0},
	'┘': {1, 0, 0, 1}, '┙': {1, 0, 0, 2}, '┚': {2, 0, 0, 1}, '┛': {2, 0, 0, 2},
	'├': {1, 1, 1, 0}, '┣': {2, 2, 2, 0}, '┤': {1, 0, 1, 1}, '┫': {2, 0, 2, 2},
	'┬': {0, 1, 1, 1}, '┳': {0, 2, 2, 2}, '┴': {1, 1, 0, 1}, '┻': {2, 2, 0, 2},
	'┼': {1, 1, 1, 1}, '╋': {2, 2, 2, 2},
	'═': {0, 3, 0, 3}, '║': {3, 0, 3, 0},
	'╒': {0, 3, 1, 0}, '╓': {0, 1, 3, 0}, '╔': {0, 3, 3, 0},
	'╕': {0, 0, 1, 3}, '╖': {0, 0, 3, 1}, '╗': {0, 0, 3, 3},
	'╘': {1, 3, 0, 0}, '╙': {3, 1, 0, 0}, '╚': {3, 3, 0, 0},
	'╛': {1, 0, 0, 3}, '╜': {3, 0, 0, 1}, '╝': {3, 0, 0, 3},
	'╞': {1, 3, 1, 0}, '╟': {3, 1, 3, 0}, '╠': {3, 3, 3, 0},
	'╡': {1, 0, 1, 3}, '╢': {3, 0, 3, 1}, '╣': {3, 0, 3, 3},
	'╤': {0, 3, 1, 3}, '╥': {0, 1, 3, 1}, '╦': {0, 3, 3, 3},
	'╧': {1, 3, 0, 3}, '╨': {3, 1, 0, 1}, '╩': {3, 3, 0, 3},
	'╪': {1, 3, 1, 3}, '╫': {3, 1, 3, 1}, '╬': {3, 3, 3, 3},
	'╭': {0, 1, 1, 0}, '╮': {0, 0, 1, 1}, '╯': {1, 0, 0, 1}, '╰': {1, 1, 0, 0},
	'╴': {0, 0, 0, 1}, '╵': {1, 0, 0, 0}, '╶': {0, 1, 0, 0}, '╷': {0, 0, 1, 0},
	'╸': {0, 0, 0, 2}, '╹': {2, 0, 0, 0}, '╺': {0, 2, 0, 0}, '╻': {0, 0, 2, 0},
	'╼': {0, 2, 0, 1}, '╽': {1, 0, 2, 0}, '╾': {0, 1, 0, 2}, '╿': {2, 0, 1, 0},
}

func boxShapes(a boxArms, c PixelRect) []ShapeRect {
	t := max(1, min(c.W, c.H)/8) // light line width; double lines sit t either side of center
	cx, cy := c.X+c.W/2, c.Y+c.H/2
	right, bottom := c.X+c.W, c.Y+c.H
	up, rt, down, left := a[0], a[1], a[2], a[3]

	width := func(k uint8) int {
		if k == heavy {
			return 2 * t
		}

		return t
	}
	// span is the [lo, hi) extent of an arm across its own axis, relative to center.
	span := func(k uint8) (int, int) {
		switch k {
		case none:
			return 0, 0
		case double:
			return -t - t/2, 2*t - t/2
		}

		w := width(k)

		return -w / 2, w - w/2
	}
	// stop returns where one line of a double arm meets the center: lo for an
	// arm that starts there, hi for one that ends there. own is the
	// perpendicular arm on that line's side and opposite is the other one.
	// With no arm on its side the line wraps the outside of the corner.
	stop := func(own, opposite uint8) (int, int) {
		switch own {
		case none:
			return span(opposite)
		case double:
			return t - t/2, -t / 2
		}

		return span(own)
	}

	var out []ShapeRect

	h := func(x0, x1, y, w int) {
		out = append(out, ShapeRect{PixelRect{X: x0, Y: y - w/2, W: x1 - x0, H: w}, 255})
	}
	v := func(y0, y1, x, w int) {
		out = append(out, ShapeRect{PixelRect{X: x - w/2, Y: y0, W: w, H: y1 - y0}, 255})
	}

	upLo, upHi := span(up)
	downLo, downHi := span(down)
	leftLo, leftHi := span(left)
	rtLo, rtHi := span(rt)

	switch left {
	case none:
	case double:
		_, top := stop(up, down)
		_, bot := stop(down, up)
		h(c.X, cx+top, cy-t, t)
		h(c.X, cx+bot, cy+t, t)
	default:
		h(c.X, cx+max(upHi, downHi), cy, width(left))
	}

	switch rt {
	case none:
	case double:
		top, _ := stop(up, down)
		bot, _ := stop(down, up)
		h(cx+top, right, cy-t, t)
		h(cx+bot, right, cy+t, t)
	default:
		h(cx+min(upLo, downLo), right, cy, width(rt))
	}

	switch up {
	case none:
	case double:
		_, l := stop(left, rt)
		_, r := stop(rt, left)
		v(c.Y, cy+l, cx-t, t)
		v(c.Y, cy+r, cx+t, t)
	default:
		v(c.Y, cy+max(leftHi, rtHi), cx, width(up))
	}

	switch down {
	case none:
	case double:
		l, _ := stop(left, rt)
		r, _ := stop(rt, left)
		v(cy+l, bottom, cx-t, t)
		v(cy+r, bottom, cx+t, t)
	default:
		v(cy+min(leftLo, rtLo), bottom, cx, width(down))
	}

	return out
}

// BoldFontPath guesses the bold face next to a regular font file, such as
// Hack-Bold.ttf for Hack-Regular.ttf or DejaVuSansMono-Bold.ttf for
// DejaVuSansMono.ttf. It returns "" when no such file exists, in which case
// the caller should fall back to synthesized bold.
func BoldFontPath(path string) string {
	ext := filepath.Ext(path)
	stem := strings.TrimSuffix(path, ext)

	if i := strings.LastIndex(stem, "Regular"); i >= 0 {
		stem = stem[:i] + "Bold" + stem[i+len("Regular"):]
	} else {
		stem += "-Bold"
	}

	if _, err := os.Stat(stem + ext); err != nil {
		return ""
	}

	return stem + ext
}
