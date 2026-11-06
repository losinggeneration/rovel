package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
	"github.com/losinggeneration/rovel/ui/layout"

	"github.com/losinggeneration/rovel"
)

func TestTextInputInsertsProducedShiftedCharacter(t *testing.T) {
	input := NewTextInput()
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
	if !input.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: '=', ShiftedRune: '+', Mod: rovel.ModShift}, ctx) {
		t.Fatal("shifted symbol not handled")
	}
	if input.Text() != "+" {
		t.Fatalf("text=%q", input.Text())
	}
	if input.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: '=', ShiftedRune: '+', Mod: rovel.ModShift | rovel.ModCtrl}, ctx) {
		t.Fatal("shortcut inserted as text")
	}
	if input.Text() != "+" {
		t.Fatalf("text=%q", input.Text())
	}
}

type textInputCursorDrawer struct {
	rovel.CellDrawer
	pos     geom.Point
	visible bool
}

func (d *textInputCursorDrawer) SetCursor(pos geom.Point) { d.pos = pos; d.visible = true }

func TestTextInputPaint_DrawerAdapterCursorAndFill(t *testing.T) {
	input := NewTextInput()
	input.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 1})
	input.SetText(nil, "hi")

	base := style.Style{}
	buf := render.NewBuffer(4, 1)
	buf.Clear(render.Cell{R: ' ', Style: base})
	rp := render.NewPainter(buf, geom.Rect{X: 0, Y: 0, W: 4, H: 1}, base)
	p := rovel.NewPainter(rp, base)
	ctx := &rovel.Ctx{
		Theme:     rovel.DefaultTheme(),
		FocusedID: input.ID(),
	}

	d := &textInputCursorDrawer{CellDrawer: rovel.NewDrawer(p).(rovel.CellDrawer)}
	input.Paint(d, ctx)
	if !d.visible || d.pos != (geom.Point{X: text.ColumnOf(input.text, input.cursor)}) {
		t.Fatalf("cursor=%+v visible=%t", d.pos, d.visible)
	}

	if got := buf.At(0, 0).R; got != 'h' {
		t.Fatalf("cell (0,0) = %q, want %q", got, 'h')
	}

	if got := buf.At(1, 0).R; got != 'i' {
		t.Fatalf("cell (1,0) = %q, want %q", got, 'i')
	}

	if got := buf.At(2, 0).R; got != ' ' {
		t.Fatalf("cursor cell = %q, want blank cursor cell", got)
	}

	if got := buf.At(2, 0).Style; got != base {
		t.Fatalf("cursor style = %+v, want %+v", got, base)
	}

	if got := buf.At(3, 0).R; got != ' ' {
		t.Fatalf("tail fill cell = %q, want %q", got, ' ')
	}
}

func TestTextInputPaint_DrawerAdapterSelectionStyle(t *testing.T) {
	input := NewTextInput()
	input.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 1})
	input.SetText(nil, "ab")
	input.cursor = 1
	input.anchor = 0

	base := style.Style{}
	buf := render.NewBuffer(4, 1)
	buf.Clear(render.Cell{R: ' ', Style: base})
	rp := render.NewPainter(buf, geom.Rect{X: 0, Y: 0, W: 4, H: 1}, base)
	p := rovel.NewPainter(rp, base)
	ctx := &rovel.Ctx{
		Theme:     rovel.DefaultTheme(),
		FocusedID: input.ID(),
	}

	d := &textInputCursorDrawer{CellDrawer: rovel.NewDrawer(p).(rovel.CellDrawer)}
	input.Paint(d, ctx)
	if !d.visible || d.pos != (geom.Point{X: text.ColumnOf(input.text, input.cursor)}) {
		t.Fatalf("cursor=%+v visible=%t", d.pos, d.visible)
	}

	selectionSt := rovel.DefaultTheme().Palette.Selection
	if got := buf.At(0, 0).Style; got != selectionSt {
		t.Fatalf("selected cell style = %+v, want %+v", got, selectionSt)
	}

	if got := buf.At(1, 0).R; got != 'b' {
		t.Fatalf("cell (1,0) = %q, want %q", got, 'b')
	}
}

func TestLabelRelayoutPreservesInputState(t *testing.T) {
	label := NewLabel("one")
	input := NewTextInput()
	input.SetText(nil, "a long line of text to scroll")
	input.cursor, input.anchor, input.scrollX = 20, 18, 12
	stack := layout.NewVStackWithChildren([]layout.Child{layout.NewChild(label), layout.NewChild(input)})
	bounds := rovel.Rect{W: 10, H: 6}
	stack.Layout(bounds)
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}, InvalidateLayout: func() { stack.Layout(bounds) }}
	for _, value := range []string{"one\ntwo", "one"} {
		label.SetText(ctx, value)
		if input.cursor != 20 || input.anchor != 18 || input.scrollX != 12 || ctx.FocusedID != input.ID() || stack.Children()[1] != input {
			t.Fatal("label relayout changed the input instance or interaction state")
		}
	}
}
