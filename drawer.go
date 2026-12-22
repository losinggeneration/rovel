package rovel

import (
	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
)

// Drawer is a backend-neutral drawing surface for widget paint code.
//
// The current implementation adapts the existing cell-oriented Painter. It is
// a compatibility layer used to pressure-test the v0.2 draw abstraction before
// changing the public View contract.
//
// DrawText is a single-line primitive: it writes text starting at pos and
// advances horizontally by grapheme width (text.Width). Controls are sanitized. It does not interpret '\n' as a line
// break; callers that need multiline layout must split lines themselves.
type Drawer interface {
	FillRect(r geom.Rect, st style.Style)
	DrawText(pos geom.Point, text string, st style.Style)
	DrawBorder(r geom.Rect, bs BoxStyle)

	ClipRect() geom.Rect
	WithClip(r geom.Rect, fn func(Drawer))
	WithOffset(x, y int, fn func(Drawer))
}

// CellDrawer is the preferred escape hatch for widgets that need precise cell
// control on the current cell renderer path without depending on Painter.
type CellDrawer interface {
	Drawer
	SetCell(x, y int, r rune, s style.Style)
}

// CursorDrawer reports a physical cursor in the same coordinates as DrawText.
// Requests outside the current clip are ignored.
type CursorDrawer interface {
	SetCursor(pos geom.Point)
}

// CursorShape is the shape of the cursor. CursorDefault requests no override;
// returning to it after an override is best-effort.
type CursorShape = backend.CursorShape

// Cursor shapes re-exported for convenience.
const (
	CursorDefault   = backend.CursorDefault
	CursorBlock     = backend.CursorBlock
	CursorUnderline = backend.CursorUnderline
	CursorBar       = backend.CursorBar
)

// CursorStyleDrawer is a CursorDrawer that can also ask for the shape of the
// cursor and whether it blinks. SetCursor is SetCursorStyle with
// CursorDefault.
type CursorStyleDrawer interface {
	CursorDrawer
	SetCursorStyle(pos geom.Point, shape CursorShape, blink bool)
}

type rawDraw struct {
	pos  geom.Point
	text string
}

type RawDrawer interface {
	DrawRaw(pos geom.Point, text string)
}

type painterDrawer struct {
	p      *Painter
	raw    *[]rawDraw
	cursor *backend.Cursor
}

// NewDrawer adapts a Painter to the Drawer interface.
func NewDrawer(p *Painter) Drawer {
	return &painterDrawer{p: p}
}

// CellDrawerOf returns a cell-specific drawer when the current Drawer supports
// exact cell writes. This is the preferred path for grid-oriented widgets that
// need rune-by-rune painting while remaining on the Drawer abstraction.
func CellDrawerOf(d Drawer) (CellDrawer, bool) {
	cd, ok := d.(CellDrawer)

	return cd, ok
}

func (d *painterDrawer) SetCursor(pos geom.Point) {
	d.SetCursorStyle(pos, CursorDefault, false)
}

func (d *painterDrawer) SetCursorStyle(pos geom.Point, shape CursorShape, blink bool) {
	if d.cursor == nil {
		return
	}
	x, y := d.p.paint.Offset()
	pos.X += x
	pos.Y += y
	if d.p.ClipRect().Contains(pos) {
		*d.cursor = backend.Cursor{Position: pos, Visible: true, Shape: shape, Blink: blink && shape != CursorDefault}
	}
}

func (d *painterDrawer) FillRect(r geom.Rect, st style.Style) {
	x, y := d.p.paint.Offset()
	screen := r
	screen.X += x
	screen.Y += y
	if d.cursor != nil && d.cursor.Visible && screen.Intersect(d.ClipRect()).Contains(d.cursor.Position) {
		d.cursor.Visible = false
	}
	d.p.Fill(r, ' ', st)
}

func (d *painterDrawer) DrawText(pos geom.Point, text string, st style.Style) {
	d.p.Text(pos.X, pos.Y, text, st)
}

func (d *painterDrawer) DrawRaw(pos geom.Point, text string) {
	if d.raw == nil || text == "" {
		return
	}
	*d.raw = append(*d.raw, rawDraw{pos: pos, text: text})
}

func (d *painterDrawer) DrawBorder(r geom.Rect, bs BoxStyle) {
	d.p.BoxStyled(r, bs)
}

func (d *painterDrawer) SetCell(x, y int, r rune, s style.Style) {
	d.p.SetCell(x, y, r, s)
}

func (d *painterDrawer) ClipRect() geom.Rect {
	return d.p.ClipRect()
}

func (d *painterDrawer) WithClip(r geom.Rect, fn func(Drawer)) {
	d.p.WithClip(r, func(p *Painter) {
		fn(&painterDrawer{p: p, raw: d.raw, cursor: d.cursor})
	})
}

func (d *painterDrawer) WithOffset(x, y int, fn func(Drawer)) {
	d.p.WithOffset(x, y, func(p *Painter) {
		fn(&painterDrawer{p: p, raw: d.raw, cursor: d.cursor})
	})
}

// DrawRichText draws a single styled line using normal Drawer clipping and
// offsets. Coordinates are the same as DrawText; each complete grapheme is
// submitted once with its native style. It executes no terminal commands and
// leaves subsequent draws' styles unchanged. Use RichText.Truncate for a
// styled prefix constrained to a row's available cell width.
func DrawRichText(d Drawer, pos geom.Point, rich text.RichText) {
	for cluster := range rich.Clusters() {
		d.DrawText(pos, cluster.Text, cluster.Style)
		pos.X += text.Width(cluster.Text)
	}
}
