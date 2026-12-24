package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
	"github.com/losinggeneration/rovel/ui"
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

func TestTextInputGraphemeEditing(t *testing.T) {
	for _, s := range []string{"👩‍💻", "♥️", "a\u0301\u0327", "x", "日"} {
		input := NewTextInput()
		input.Layout(rovel.Rect{W: 20, H: 1})
		ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
		input.SetText(ctx, s+"!")
		if input.Text() != s+"!" {
			t.Fatalf("set lost %q", s)
		}
		input.HandleAction(ui.ActionMoveLeft, ctx)
		if input.cursor != len(s) {
			t.Fatal("left split grapheme")
		}
		input.HandleAction(ui.ActionMoveLeft, ctx)
		if input.cursor != 0 {
			t.Fatal("left did not reach start")
		}
		input.HandleAction(ui.ActionMoveRight, ctx)
		input.HandleAction(ui.ActionDeleteBackward, ctx)
		if input.Text() != "!" {
			t.Fatalf("delete split grapheme: %q", input.Text())
		}
		input.Handle(event.PasteEvent{Text: s}, ctx)
		if input.Text() != s+"!" || input.cursor != len(s) {
			t.Fatalf("paste lost grapheme: %q", input.Text())
		}
		buf := render.NewBuffer(20, 1)
		input.Paint(rovel.NewDrawer(rovel.NewPainter(render.NewPainter(buf, rovel.Rect{W: 20, H: 1}, style.Style{}), style.Style{})), ctx)
		if buf.At(0, 0).Text() != s {
			t.Fatalf("paint lost %q: %+v", s, buf.At(0, 0))
		}
	}
}

func TestTextInputTypesJoinedEmoji(t *testing.T) {
	input := NewTextInput()
	input.Layout(rovel.Rect{W: 20, H: 1})
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
	for _, r := range "👩‍💻" {
		if !input.Handle(event.KeyEvent{Key: event.KeyRune, Rune: r}, ctx) {
			t.Fatalf("rune %U rejected", r)
		}
	}
	if input.Text() != "👩‍💻" || input.cursor != len(input.Text()) {
		t.Fatalf("text=%q cursor=%d", input.Text(), input.cursor)
	}
}

func TestSetChildrenPreservesInputState(t *testing.T) {
	input := NewTextInput()
	input.SetText(nil, "long line to scroll and select")
	input.cursor, input.anchor, input.scrollX = 20, 18, 12
	a, b := NewLabel("a"), NewLabel("b")
	s := layout.NewVStackWithChildren([]layout.Child{layout.NewChild(a), layout.NewChild(input)})
	bounds := rovel.Rect{W: 10, H: 6}
	s.Layout(bounds)
	ctx := &rovel.Ctx{FocusedID: input.ID(), InvalidateLayout: func() { s.Layout(bounds) }}
	for _, children := range [][]layout.Child{{layout.NewChild(b), layout.NewChild(input), layout.NewChild(a)}, {layout.NewChild(input)}} {
		s.SetChildren(ctx, children)
		if input.cursor != 20 || input.anchor != 18 || input.scrollX != 12 || ctx.FocusedID != input.ID() {
			t.Fatal("structural mutation reset input")
		}
	}
}

func TestTextInputSetTextDropsSelection(t *testing.T) {
	input := NewTextInput()
	input.Layout(rovel.Rect{W: 40, H: 1})
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}, Mod: rovel.ModShift}
	input.SetText(ctx, "a long text with a selection")
	input.HandleAction(ui.ActionHome, ctx)
	input.HandleAction(ui.ActionMoveRight, ctx)
	input.HandleAction(ui.ActionMoveRight, ctx)
	if !input.hasSelection() {
		t.Fatal("setup: no selection")
	}

	input.SetText(ctx, "ab")
	if input.hasSelection() {
		t.Fatalf("selection kept after SetText: anchor=%d cursor=%d", input.anchor, input.cursor)
	}
	ctx.Mod = 0
	input.HandleAction(ui.ActionDeleteForward, ctx)
	if input.Text() != "ab" {
		t.Fatalf("Delete at end changed text to %q", input.Text())
	}
}

func TestTextInputPasteReplacesSelection(t *testing.T) {
	input := NewTextInput()
	input.Layout(rovel.Rect{W: 40, H: 1})
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
	input.SetText(ctx, "one two three")
	input.anchor, input.cursor = 4, 7 // "two"

	input.Handle(event.PasteEvent{Text: "2"}, ctx)
	if input.Text() != "one 2 three" {
		t.Fatalf("text=%q", input.Text())
	}
	if input.cursor != 5 || input.hasSelection() {
		t.Fatalf("cursor=%d anchor=%d, want cursor after paste and no selection", input.cursor, input.anchor)
	}
}

func TestTextInputClickSelection(t *testing.T) {
	tests := []struct {
		name           string
		anchor, cursor int
		mod            rovel.ModMask
		wantStart      int
		wantEnd        int
	}{
		{name: "click drops a selection", anchor: 0, cursor: 11, wantStart: 3, wantEnd: 3},
		{name: "shift+click from the cursor", anchor: -1, cursor: 2, mod: rovel.ModShift, wantStart: 2, wantEnd: 3},
		{name: "shift+click keeps the anchor", anchor: 8, cursor: 11, mod: rovel.ModShift, wantStart: 3, wantEnd: 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := NewTextInput()
			input.Layout(rovel.Rect{X: 1, W: 20, H: 1})
			ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
			input.SetText(ctx, "hello world")
			input.anchor, input.cursor = tt.anchor, tt.cursor
			input.Handle(rovel.MouseEvent{X: 4, Button: rovel.MouseButtonLeft, Action: rovel.MousePress, Mod: tt.mod}, ctx)
			start, end := input.Selection()
			if start != tt.wantStart || end != tt.wantEnd || input.Cursor() != 3 {
				t.Fatalf("selection [%d,%d) cursor %d, want [%d,%d) cursor 3", start, end, input.Cursor(), tt.wantStart, tt.wantEnd)
			}
		})
	}
}
