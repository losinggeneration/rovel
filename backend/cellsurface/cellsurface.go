// Package cellsurface provides presentation helpers for windowed or embedded
// cell-grid backends.
//
// It consumes logical cell frames and resolves them into metrics and styled
// glyph runs that can be mapped onto a pixel surface.
//
// This package is under active development and its API is not yet stable.
//
// # Unstable API
//
// Before v0.1.0, the API may change without notice. Use with caution.
package cellsurface

import (
	"math"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/style"
)

// Metrics describes a logical-cell to pixel mapping.
type Metrics struct {
	CellWidth  int
	CellHeight int

	// UnderlineY is the top of the underline from the top of the cell, one
	// pixel below the baseline. Zero puts it in the cell's bottom rows.
	UnderlineY int
}

// PixelSize is a concrete surface size in pixels.
type PixelSize struct {
	W int
	H int
}

// PixelRect is a concrete surface rect in pixels.
type PixelRect struct {
	X int
	Y int
	W int
	H int
}

// ResolvedGlyphRun is a surface-ready glyph run.
type ResolvedGlyphRun struct {
	X    int
	Y    int
	Text string
	FG   style.RGBA
	BG   style.RGBA
	Attr style.AttrMask

	Underline style.UnderlineStyle
	UL        style.RGBA // FG when the style has no underline color
}

// FramePixelSize returns the pixel size required to display a frame.
func (m Metrics) FramePixelSize(frame backend.CellFrame) PixelSize {
	return PixelSize{
		W: frame.W * m.CellWidth,
		H: frame.H * m.CellHeight,
	}
}

// CellRect maps a logical cell position to a pixel rect.
func (m Metrics) CellRect(x, y int) PixelRect {
	return PixelRect{
		X: x * m.CellWidth,
		Y: y * m.CellHeight,
		W: m.CellWidth,
		H: m.CellHeight,
	}
}

// PixelToCell maps a pixel coordinate to a logical cell coordinate.
func (m Metrics) PixelToCell(x, y int) (cx, cy int) {
	if m.CellWidth > 0 {
		cx = x / m.CellWidth
	}

	if m.CellHeight > 0 {
		cy = y / m.CellHeight
	}

	return cx, cy
}

// ResolveGlyphRuns resolves a frame row into styled runs ready for surface
// presentation, including default-color resolution and reverse handling.
func ResolveGlyphRuns(frame backend.CellFrame, y int, base style.Style, defaultFG, defaultBG style.RGBA) []ResolvedGlyphRun {
	rawRuns := frame.GlyphRuns(y)
	out := make([]ResolvedGlyphRun, 0, len(rawRuns))

	for _, run := range rawRuns {
		fg, bg := run.Style.DisplayRGBA(base, defaultFG, defaultBG)
		resolved := style.Merge(base, run.Style)

		out = append(out, ResolvedGlyphRun{
			X:    run.X,
			Y:    y,
			Text: run.Text,
			FG:   fg,
			BG:   bg,
			Attr: resolved.Attr,

			Underline: resolved.Underline,
			UL:        resolved.UL.DisplayRGBA(fg),
		})
	}

	return out
}

// UnderlineRects returns the rects that draw an underline of shape u under
// cell. Dotted, dashed and curly lines take their phase from the absolute x
// pixel, so they join up across runs and wide characters. The lines stay
// inside the cell so the next row doesn't draw over them.
func (m Metrics) UnderlineRects(u style.UnderlineStyle, cell PixelRect) []PixelRect {
	t := max(1, m.CellHeight/14)

	height := t
	if u == style.UnderlineDouble || u == style.UnderlineCurly {
		height = 3 * t
	}

	y := cell.Y + cell.H
	if m.UnderlineY > 0 {
		y = cell.Y + m.UnderlineY
	}

	y = max(cell.Y, min(y, cell.Y+cell.H-height))

	switch u {
	case style.UnderlineDouble:
		return []PixelRect{{X: cell.X, Y: y, W: cell.W, H: t}, {X: cell.X, Y: y + 2*t, W: cell.W, H: t}}
	case style.UnderlineDotted, style.UnderlineDashed, style.UnderlineCurly:
	default:
		return []PixelRect{{X: cell.X, Y: y, W: cell.W, H: t}}
	}

	period := float64(max(1, m.CellWidth))

	var out []PixelRect

	for x := cell.X; x < cell.X+cell.W; x++ {
		dy := 0

		switch u {
		case style.UnderlineDotted:
			if (x/t)%2 != 0 {
				continue
			}
		case style.UnderlineDashed:
			if x%(5*t) >= 3*t {
				continue
			}
		default: // curly: one wave per cell, 0 to 2t below y
			dy = int(math.Round(float64(t) * (1 - math.Cos(2*math.Pi*float64(x)/period))))
		}

		if n := len(out); n > 0 && out[n-1].X+out[n-1].W == x && out[n-1].Y == y+dy {
			out[n-1].W++

			continue
		}

		out = append(out, PixelRect{X: x, Y: y + dy, W: 1, H: t})
	}

	return out
}
