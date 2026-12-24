package widgets

import (
	"strings"
	"testing"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/ui"
)

func mkTextAreaCtx(ta *TextArea) *rovel.Ctx {
	return &rovel.Ctx{
		FocusedID:        ta.ID(),
		Invalidate:       func(r geom.Rect) {},
		InvalidateAll:    func() {},
		InvalidateLayout: func() {},
		RequestFocus:     func(id rovel.ID) {},
		Quit:             func() {},
	}
}

func TestTextArea_LineIndex_Empty(t *testing.T) {
	ta := NewTextArea()
	if len(ta.lines) != 1 {
		t.Fatalf("empty text: want 1 line, got %d", len(ta.lines))
	}

	ln := ta.lines[0]
	if ln.startByte != 0 || ln.endByte != 0 {
		t.Errorf("empty line: got start=%d end=%d, want 0,0", ln.startByte, ln.endByte)
	}
}

func TestTextArea_LineIndex_SingleLine(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "hello")

	if len(ta.lines) != 1 {
		t.Fatalf("single line: want 1, got %d", len(ta.lines))
	}

	if ta.lines[0].startByte != 0 || ta.lines[0].endByte != 5 {
		t.Errorf("got start=%d end=%d", ta.lines[0].startByte, ta.lines[0].endByte)
	}
}

func TestTextArea_LineIndex_MultiLine(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef\nghi")

	if len(ta.lines) != 3 {
		t.Fatalf("want 3 lines, got %d", len(ta.lines))
	}

	want := []lineEntry{
		{0, 3},
		{4, 7},
		{8, 11},
	}
	for i, w := range want {
		got := ta.lines[i]
		if got.startByte != w.startByte || got.endByte != w.endByte {
			t.Errorf("line %d: got {%d,%d} want {%d,%d}", i, got.startByte, got.endByte, w.startByte, w.endByte)
		}
	}
}

func TestTextArea_LineIndex_TrailingNewline(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\n")

	if len(ta.lines) != 2 {
		t.Fatalf("want 2 lines, got %d", len(ta.lines))
	}

	if ta.lines[1].startByte != 4 || ta.lines[1].endByte != 4 {
		t.Errorf("trailing empty line: got {%d,%d}", ta.lines[1].startByte, ta.lines[1].endByte)
	}
}

func TestTextArea_LineIndex_ConsecutiveNewlines(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "a\n\nb")

	if len(ta.lines) != 3 {
		t.Fatalf("want 3 lines, got %d", len(ta.lines))
	}
	// Line 1 is empty
	if ta.lines[1].startByte != 2 || ta.lines[1].endByte != 2 {
		t.Errorf("empty middle line: got {%d,%d}", ta.lines[1].startByte, ta.lines[1].endByte)
	}
}

func TestTextArea_HorizontalScroll(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 10, H: 3})
	ta.SetText(ctx, "0123456789ABCDEFGHIJ") // 20 columns, one line

	// Moving to the end of a line wider than the view scrolls right so the
	// cursor stays visible: column 20 in a width-10 view => scrollX 11.
	ta.HandleAction(ui.ActionEnd, ctx)

	if col := ta.cursorCol(); col != 20 {
		t.Fatalf("cursorCol after End = %d, want 20", col)
	}

	if got := ta.ScrollX(); got != 11 {
		t.Fatalf("ScrollX after End = %d, want 11", got)
	}

	// Home scrolls back to the start of the line.
	ta.HandleAction(ui.ActionHome, ctx)

	if got := ta.ScrollX(); got != 0 {
		t.Fatalf("ScrollX after Home = %d, want 0", got)
	}
}

func TestTextArea_ClickWithHorizontalScroll(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 1})
	ta.SetText(nil, "0123456789")
	ta.scrollX = 3 // view shows columns 3..6

	// A click at screen column 1 maps to logical column 3+1 = 4 ('4' at byte 4).
	ta.positionCursorFromClick(ta.rect.X+1, ta.rect.Y)

	if ta.cursor != 4 {
		t.Fatalf("cursor after click = %d, want 4", ta.cursor)
	}
}

func TestTextArea_UpDown_Basic(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef\nghi")

	// Cursor at end (line 2, col 3)
	// Move to start of line 0
	ta.cursor = 1 // 'b' on line 0
	ta.desiredCol = -1

	// Move down to line 1
	ta.HandleAction(ui.ActionMoveDown, ctx)

	if ta.cursorLine() != 1 {
		t.Errorf("after down: want line 1, got %d", ta.cursorLine())
	}

	if ta.cursor != 5 { // 'e' on line 1
		t.Errorf("after down: want cursor 5, got %d", ta.cursor)
	}

	// Move down to line 2
	ta.HandleAction(ui.ActionMoveDown, ctx)

	if ta.cursorLine() != 2 {
		t.Errorf("after 2nd down: want line 2, got %d", ta.cursorLine())
	}

	// Move up back to line 1
	ta.HandleAction(ui.ActionMoveUp, ctx)

	if ta.cursorLine() != 1 {
		t.Errorf("after up: want line 1, got %d", ta.cursorLine())
	}
}

func TestTextArea_DesiredCol_Stickiness(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abcde\nab\nabcde")

	// Start at col 4 on line 0 (byte 4)
	ta.cursor = 4
	ta.desiredCol = -1

	// Move down to short line — should clamp to end (col 2)
	ta.HandleAction(ui.ActionMoveDown, ctx)

	if ta.cursorLine() != 1 {
		t.Fatalf("want line 1, got %d", ta.cursorLine())
	}
	// Cursor should be at end of short line
	if ta.cursor != ta.lines[1].endByte {
		t.Errorf("want cursor at end of short line (%d), got %d", ta.lines[1].endByte, ta.cursor)
	}

	// Move down again to long line — should restore col 4
	ta.HandleAction(ui.ActionMoveDown, ctx)

	if ta.cursorLine() != 2 {
		t.Fatalf("want line 2, got %d", ta.cursorLine())
	}

	wantCol := 4

	gotCol := ta.cursorCol()
	if gotCol != wantCol {
		t.Errorf("desiredCol stickiness: want col %d, got %d (cursor=%d)", wantCol, gotCol, ta.cursor)
	}
}

func TestTextArea_Insert_And_LineIndex(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "ab")

	ta.cursor = 1
	ta.insertText("X")

	if ta.text != "aXb" {
		t.Errorf("after insert: got %q, want %q", ta.text, "aXb")
	}

	if ta.cursor != 2 {
		t.Errorf("cursor after insert: got %d, want 2", ta.cursor)
	}

	if len(ta.lines) != 1 {
		t.Errorf("still 1 line, got %d", len(ta.lines))
	}
}

func TestTextArea_Delete_And_LineIndex(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef")

	// Delete \n to join lines: cursor at byte 3 (the \n)
	ta.cursor = 3
	ta.HandleAction(ui.ActionDeleteForward, ctx)

	if ta.text != "abcdef" {
		t.Errorf("after delete: got %q, want %q", ta.text, "abcdef")
	}

	if len(ta.lines) != 1 {
		t.Errorf("after joining: want 1 line, got %d", len(ta.lines))
	}
}

func TestTextArea_Home_End(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef")

	// Cursor in middle of line 1
	ta.cursor = 5 // 'e'

	ta.HandleAction(ui.ActionHome, ctx)

	if ta.cursor != 4 { // start of "def"
		t.Errorf("Home: want cursor 4, got %d", ta.cursor)
	}

	ta.HandleAction(ui.ActionEnd, ctx)

	if ta.cursor != 7 { // end of "def"
		t.Errorf("End: want cursor 7, got %d", ta.cursor)
	}
}

func TestTextArea_ScrollToCursor(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 3}
	ta.SetText(ctx, "line0\nline1\nline2\nline3\nline4")

	// Cursor on line 4 — should scroll
	ta.cursor = ta.lines[4].startByte
	ta.scrollToCursor()

	if ta.scrollY > 4 || ta.scrollY+ta.rect.H <= 4 {
		t.Errorf("scrollY=%d doesn't show line 4 with H=3", ta.scrollY)
	}
}

func TestTextArea_Enter_SplitsLine(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abcd")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Insert newline at position 2
	ta.cursor = 2
	ta.HandleAction(ui.ActionSubmit, ctx)

	if ta.text != "ab\ncd" {
		t.Errorf("after Enter: got %q, want %q", ta.text, "ab\ncd")
	}

	if len(ta.lines) != 2 {
		t.Errorf("after Enter: want 2 lines, got %d", len(ta.lines))
	}

	if ta.cursor != 3 { // after the \n
		t.Errorf("cursor after Enter: want 3, got %d", ta.cursor)
	}
}

func TestTextArea_ShiftRight_CreatesSelection(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "hello")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	ta.cursor = 0
	ta.anchor = -1

	// Simulate shift+right
	ctx.Mod = rovel.ModShift
	ta.HandleAction(ui.ActionMoveRight, ctx)

	if !ta.hasSelection() {
		t.Fatal("expected selection after shift+right")
	}

	if ta.anchor != 0 {
		t.Errorf("anchor: want 0, got %d", ta.anchor)
	}

	if ta.cursor <= 0 {
		t.Error("cursor should have advanced")
	}
}

func TestTextArea_TypeWithSelection_Replaces(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "hello")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Select "hel"
	ta.cursor = 3
	ta.anchor = 0

	// Type 'X' — should replace selection
	ke := rovel.KeyEvent{Key: rovel.KeyRune, Rune: 'X'}
	ta.Handle(ke, ctx)

	if ta.text != "Xlo" {
		t.Errorf("after typing with selection: got %q, want %q", ta.text, "Xlo")
	}
}

func TestTextArea_EnterWithSelection_ReplacesSelection(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "hello")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Select "hel".
	ta.cursor = 3
	ta.anchor = 0

	// Enter should replace the selection with a newline, just like typing a
	// rune replaces it.
	ta.HandleAction(ui.ActionSubmit, ctx)

	if ta.text != "\nlo" {
		t.Errorf("after Enter with selection: got %q, want %q", ta.text, "\nlo")
	}

	if ta.hasSelection() {
		t.Error("selection should be cleared after Enter")
	}
}

func TestTextArea_BackspaceWithSelection_DeletesRange(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "hello world")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Select "lo wo"
	ta.anchor = 3
	ta.cursor = 8

	ta.HandleAction(ui.ActionDeleteBackward, ctx)

	if ta.text != "helrld" {
		t.Errorf("after backspace with selection: got %q, want %q", ta.text, "helrld")
	}
}

func TestTextArea_CrossLineSelection(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef\nghi")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Select from middle of line 0 to middle of line 1
	ta.anchor = 1 // 'b'
	ta.cursor = 5 // 'e'

	sel := ta.selectedText()

	want := "bc\nd"
	if sel != want {
		t.Errorf("cross-line selection: got %q, want %q", sel, want)
	}
}

func TestTextArea_SelectAll(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc\ndef")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	ta.HandleAction(ui.ActionSelectAll, ctx)

	if ta.anchor != 0 || ta.cursor != len(ta.text) {
		t.Errorf("select all: anchor=%d cursor=%d, want 0 and %d", ta.anchor, ta.cursor, len(ta.text))
	}

	if ta.selectedText() != "abc\ndef" {
		t.Errorf("select all text: got %q", ta.selectedText())
	}
}

func TestTextArea_Backspace_JoinsLines(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "ab\ncd")
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	// Cursor at start of line 1 (byte 3, first char of "cd")
	ta.cursor = 3
	ta.HandleAction(ui.ActionDeleteBackward, ctx)

	if ta.text != "abcd" {
		t.Errorf("after backspace: got %q, want %q", ta.text, "abcd")
	}

	if len(ta.lines) != 1 {
		t.Errorf("after backspace: want 1 line, got %d", len(ta.lines))
	}
}

// textAreaCallbackLog records OnChange/OnCursorMove invocations in fire order
// so the OnCursorMove contract can be asserted precisely.
type textAreaCallbackLog struct {
	cursorMoves []int
	reasons     []CursorMoveReason
	changes     []string
	order       []string // "change" or "cursor", in the order fired
}

// newLoggedTextArea builds a focused TextArea with the initial text applied
// BEFORE the callbacks are registered, so setup does not pollute the log.
func newLoggedTextArea(t *testing.T, initial string) (*TextArea, *rovel.Ctx, *textAreaCallbackLog) {
	t.Helper()

	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, initial)
	ta.rect = rovel.Rect{X: 0, Y: 0, W: 20, H: 5}

	log := &textAreaCallbackLog{}
	ta.SetOnChange(func(s string, _ *rovel.Ctx) {
		log.changes = append(log.changes, s)
		log.order = append(log.order, "change")
	})
	ta.SetOnCursorMove(func(ev CursorMoveEvent, _ *rovel.Ctx) {
		log.cursorMoves = append(log.cursorMoves, ev.Cursor)
		log.reasons = append(log.reasons, ev.Reason)
		log.order = append(log.order, "cursor")
	})

	return ta, ctx, log
}

func TestTextArea_OnCursorMove_NavigationFires(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "hello")
	ta.cursor = 0

	ta.HandleAction(ui.ActionMoveRight, ctx)

	if len(log.cursorMoves) != 1 || log.cursorMoves[0] != 1 {
		t.Fatalf("MoveRight: cursorMoves = %v, want [1]", log.cursorMoves)
	}

	if len(log.changes) != 0 {
		t.Errorf("navigation must not fire OnChange, got %v", log.changes)
	}
}

func TestTextArea_OnCursorMove_NoSpuriousFireAtBoundary(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "hi")

	ta.cursor = 0
	ta.HandleAction(ui.ActionMoveLeft, ctx)

	ta.cursor = len(ta.text)
	ta.HandleAction(ui.ActionMoveRight, ctx)

	if len(log.cursorMoves) != 0 {
		t.Fatalf("no-op moves must not fire OnCursorMove, got %v", log.cursorMoves)
	}
}

func TestTextArea_OnCursorMove_ClickFires(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "hello\nworld")
	ta.cursor = 0

	press := rovel.MouseEvent{Button: rovel.MouseButtonLeft, Action: rovel.MousePress, X: 3, Y: 0}
	ta.Handle(press, ctx)

	if len(log.cursorMoves) != 1 || log.cursorMoves[0] != 3 {
		t.Fatalf("click: cursorMoves = %v, want [3]", log.cursorMoves)
	}

	// Clicking the same position must not re-fire.
	ta.Handle(press, ctx)

	if len(log.cursorMoves) != 1 {
		t.Fatalf("click at same position re-fired: %v", log.cursorMoves)
	}
}

func TestTextArea_OnCursorMove_DragFires(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "hello\nworld")
	ta.cursor = 0

	drag := rovel.MouseEvent{Action: rovel.MouseDrag, X: 2, Y: 1}
	ta.Handle(drag, ctx)

	// Line 1 ("world") starts at byte 6; column 2 -> byte 8.
	if len(log.cursorMoves) != 1 || log.cursorMoves[0] != 8 {
		t.Fatalf("drag: cursorMoves = %v, want [8]", log.cursorMoves)
	}
}

func TestTextArea_OnCursorMove_SelectAllFires(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "hello")
	ta.cursor = 0

	ta.HandleAction(ui.ActionSelectAll, ctx)

	if len(log.cursorMoves) != 1 || log.cursorMoves[0] != len(ta.text) {
		t.Fatalf("select-all: cursorMoves = %v, want [%d]", log.cursorMoves, len(ta.text))
	}

	if len(log.changes) != 0 {
		t.Errorf("select-all must not fire OnChange, got %v", log.changes)
	}
}

func TestTextArea_OnCursorMove_EditFiresAfterChange(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "")
	ta.cursor = 0

	ta.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: 'a'}, ctx)

	if len(log.changes) != 1 || log.changes[0] != "a" {
		t.Fatalf("typing: changes = %v, want [a]", log.changes)
	}

	if len(log.cursorMoves) != 1 || log.cursorMoves[0] != 1 {
		t.Fatalf("typing: cursorMoves = %v, want [1]", log.cursorMoves)
	}

	// Contract: OnChange fires before OnCursorMove for a cursor-moving edit.
	want := []string{"change", "cursor"}
	if len(log.order) != 2 || log.order[0] != want[0] || log.order[1] != want[1] {
		t.Fatalf("fire order = %v, want %v", log.order, want)
	}
}

func TestTextArea_OnCursorMove_ForwardDeleteChangesWithoutCursorMove(t *testing.T) {
	ta, ctx, log := newLoggedTextArea(t, "ab")
	ta.cursor = 0

	// Forward-delete removes the char at the cursor; the cursor offset is unchanged.
	ta.HandleAction(ui.ActionDeleteForward, ctx)

	if len(log.changes) != 1 || log.changes[0] != "b" {
		t.Fatalf("forward-delete: changes = %v, want [b]", log.changes)
	}

	if len(log.cursorMoves) != 0 {
		t.Fatalf("forward-delete at cursor must not fire OnCursorMove, got %v", log.cursorMoves)
	}
}

func TestTextArea_OnCursorMove_Reason(t *testing.T) {
	lastReason := func(t *testing.T, log *textAreaCallbackLog) CursorMoveReason {
		t.Helper()

		if len(log.reasons) == 0 {
			t.Fatal("expected an OnCursorMove notification, got none")
		}

		return log.reasons[len(log.reasons)-1]
	}

	t.Run("navigation", func(t *testing.T) {
		ta, ctx, log := newLoggedTextArea(t, "hello")
		ta.cursor = 0
		ta.HandleAction(ui.ActionMoveRight, ctx)

		if got := lastReason(t, log); got != CursorMoveNavigate {
			t.Fatalf("MoveRight reason = %d, want CursorMoveNavigate", got)
		}
	})

	t.Run("edit typing", func(t *testing.T) {
		ta, ctx, log := newLoggedTextArea(t, "")
		ta.cursor = 0
		ta.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: 'a'}, ctx)

		if got := lastReason(t, log); got != CursorMoveEdit {
			t.Fatalf("typing reason = %d, want CursorMoveEdit", got)
		}
	})

	t.Run("edit newline", func(t *testing.T) {
		ta, ctx, log := newLoggedTextArea(t, "ab")
		ta.cursor = 1
		ta.HandleAction(ui.ActionSubmit, ctx)

		if got := lastReason(t, log); got != CursorMoveEdit {
			t.Fatalf("newline reason = %d, want CursorMoveEdit", got)
		}
	})

	t.Run("paste", func(t *testing.T) {
		ta, ctx, log := newLoggedTextArea(t, "")
		ta.cursor = 0
		ta.Handle(event.PasteEvent{Text: "xyz"}, ctx)

		if got := lastReason(t, log); got != CursorMovePaste {
			t.Fatalf("paste reason = %d, want CursorMovePaste", got)
		}
	})

	t.Run("set text", func(t *testing.T) {
		ta, ctx, log := newLoggedTextArea(t, "")
		ta.SetText(ctx, "replacement")

		if got := lastReason(t, log); got != CursorMoveSetText {
			t.Fatalf("SetText reason = %d, want CursorMoveSetText", got)
		}
	})
}

func TestTextArea_DoubleClickSelectsWord(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 20, H: 3})
	ta.SetText(ctx, "hello world")

	press := rovel.MouseEvent{Button: rovel.MouseButtonLeft, Action: rovel.MousePress, X: 2, Y: 0, ClickCount: 2}
	if !ta.Handle(press, ctx) {
		t.Fatal("double-click was not handled")
	}

	if got := ta.selectedText(); got != "hello" {
		t.Fatalf("double-click selection = %q, want %q", got, "hello")
	}
}

func TestTextArea_TripleClickSelectsLine(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 20, H: 3})
	ta.SetText(ctx, "hello world\nsecond line")

	press := rovel.MouseEvent{Button: rovel.MouseButtonLeft, Action: rovel.MousePress, X: 5, Y: 0, ClickCount: 3}
	if !ta.Handle(press, ctx) {
		t.Fatal("triple-click was not handled")
	}

	if got := ta.selectedText(); got != "hello world" {
		t.Fatalf("triple-click selection = %q, want %q", got, "hello world")
	}
}

func TestTextAreaPaint_DrawerAdapterScrollAndCursor(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 2})
	ta.SetText(nil, "a\nbc\ndef")
	ta.scrollY = 1
	ta.cursor = ta.lines[2].endByte

	base := style.Style{}
	buf := render.NewBuffer(4, 2)
	buf.Clear(render.Cell{R: ' ', Style: base})
	rp := render.NewPainter(buf, geom.Rect{X: 0, Y: 0, W: 4, H: 2}, base)
	p := rovel.NewPainter(rp, base)
	ctx := &rovel.Ctx{
		Theme:     rovel.DefaultTheme(),
		FocusedID: ta.ID(),
	}

	ta.Paint(rovel.NewDrawer(p), ctx)

	if got := buf.At(0, 0).R; got != 'b' {
		t.Fatalf("row 0 col 0 = %q, want %q", got, 'b')
	}

	if got := buf.At(1, 0).R; got != 'c' {
		t.Fatalf("row 0 col 1 = %q, want %q", got, 'c')
	}

	if got := buf.At(0, 1).R; got != 'd' {
		t.Fatalf("row 1 col 0 = %q, want %q", got, 'd')
	}

	if got := buf.At(2, 1).R; got != 'f' {
		t.Fatalf("row 1 col 2 = %q, want %q", got, 'f')
	}

	focusSt := rovel.DefaultTheme().Palette.Focus
	if got := buf.At(3, 1).Style; got != focusSt {
		t.Fatalf("cursor style = %+v, want %+v", got, focusSt)
	}
}

func TestTextAreaPaint_HorizontalScroll(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 1})
	ta.SetText(nil, "0123456789")
	ta.scrollX = 3 // view shows columns 3..6
	ta.cursor = 0  // off-screen; no cursor cell expected in the view

	base := style.Style{}
	buf := render.NewBuffer(4, 1)
	buf.Clear(render.Cell{R: ' ', Style: base})
	rp := render.NewPainter(buf, geom.Rect{X: 0, Y: 0, W: 4, H: 1}, base)
	p := rovel.NewPainter(rp, base)
	ctx := &rovel.Ctx{
		Theme:     rovel.DefaultTheme(),
		FocusedID: ta.ID(),
	}

	ta.Paint(rovel.NewDrawer(p), ctx)

	for i, w := range []rune{'3', '4', '5', '6'} {
		if got := buf.At(i, 0).R; got != w {
			t.Fatalf("col %d = %q, want %q", i, got, w)
		}
	}
}

func TestTextAreaPaint_DrawerAdapterSelectionStyle(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(geom.Rect{X: 0, Y: 0, W: 4, H: 2})
	ta.SetText(nil, "ab\ncd")
	ta.anchor = 0
	ta.cursor = 1

	base := style.Style{}
	buf := render.NewBuffer(4, 2)
	buf.Clear(render.Cell{R: ' ', Style: base})
	rp := render.NewPainter(buf, geom.Rect{X: 0, Y: 0, W: 4, H: 2}, base)
	p := rovel.NewPainter(rp, base)
	ctx := &rovel.Ctx{
		Theme:     rovel.DefaultTheme(),
		FocusedID: ta.ID(),
	}

	ta.Paint(rovel.NewDrawer(p), ctx)

	selectionSt := rovel.DefaultTheme().Palette.Selection
	if got := buf.At(0, 0).Style; got != selectionSt {
		t.Fatalf("selected cell style = %+v, want %+v", got, selectionSt)
	}

	if got := buf.At(1, 0).R; got != 'b' {
		t.Fatalf("cell (1,0) = %q, want %q", got, 'b')
	}
}

func TestTextAreaResolvedWheelLines(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, strings.Repeat("row\n", 100))
	ta.Layout(geom.Rect{W: 10, H: 5})
	ta.SetScrollY(ctx, 0)
	ta.Handle(rovel.MouseEvent{Button: rovel.MouseButtonWheelDown, WheelDelta: 2, WheelLines: 10}, ctx)
	if ta.ScrollY() != 10 {
		t.Fatalf("scroll=%d want 10", ta.ScrollY())
	}
}

// Without a resolver the app only calls Handle, so editing keys must still
// reach HandleAction through ui.HandleKey.
func TestTextArea_RawKeys(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.SetText(ctx, "abc")

	press := func(ke event.KeyEvent) { ta.Handle(ke, ctx) }

	press(event.KeyEvent{Key: event.KeyLeft})
	press(event.KeyEvent{Key: event.KeyBackspace})
	if got := ta.Text(); got != "ac" {
		t.Fatalf("after Left+Backspace: got %q, want %q", got, "ac")
	}

	press(event.KeyEvent{Key: event.KeyEnter})
	if got := ta.Text(); got != "a\nc" {
		t.Fatalf("after Enter: got %q, want %q", got, "a\nc")
	}

	press(event.KeyEvent{Key: event.KeyRune, Rune: 'a', Mod: event.ModCtrl})
	if got := ta.Text(); got != "a\nc" {
		t.Fatalf("Ctrl+A inserted text: got %q", got)
	}

	if !ta.hasSelection() {
		t.Fatal("Ctrl+A: want select-all")
	}
}

func TestTextAreaGraphemeEditing(t *testing.T) {
	for _, s := range []string{"👩‍💻", "♥️", "a\u0301\u0327", "x", "日"} {
		input := NewTextArea()
		input.Layout(rovel.Rect{W: 20, H: 3})
		ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
		input.SetText(ctx, "first\n"+s+"!")
		if input.Text() != "first\n"+s+"!" {
			t.Fatalf("set lost %q", s)
		}
		input.HandleAction(ui.ActionMoveLeft, ctx)
		if input.cursor != 6+len(s) {
			t.Fatal("left split grapheme")
		}
		input.HandleAction(ui.ActionDeleteBackward, ctx)
		if input.Text() != "first\n!" {
			t.Fatalf("delete split grapheme: %q", input.Text())
		}
		input.Handle(event.PasteEvent{Text: s}, ctx)
		if input.Text() != "first\n"+s+"!" {
			t.Fatalf("paste lost grapheme: %q", input.Text())
		}
		buf := render.NewBuffer(20, 3)
		input.Paint(rovel.NewDrawer(rovel.NewPainter(render.NewPainter(buf, rovel.Rect{W: 20, H: 3}, style.Style{}), style.Style{})), ctx)
		if buf.At(0, 1).Text() != s {
			t.Fatalf("paint lost %q: %+v", s, buf.At(0, 1))
		}
	}
}

func TestTextAreaTypesJoinedEmoji(t *testing.T) {
	input := NewTextArea()
	input.Layout(rovel.Rect{W: 20, H: 3})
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

func TestTextAreaPasteReplacesSelection(t *testing.T) {
	tests := []struct {
		name           string
		text           string
		anchor, cursor int
		paste          string
		want           string
		wantCursor     int
		wantLines      int
	}{
		{name: "word", text: "foo bar", anchor: 0, cursor: 3, paste: "X", want: "X bar", wantCursor: 1, wantLines: 1},
		{name: "backwards", text: "foo bar", anchor: 3, cursor: 0, paste: "X", want: "X bar", wantCursor: 1, wantLines: 1},
		{name: "across lines", text: "one\ntwo\nthree", anchor: 2, cursor: 9, paste: "A\nB", want: "onA\nBhree", wantCursor: 5, wantLines: 2},
		{name: "no selection", text: "foo bar", anchor: -1, cursor: 3, paste: "X", want: "fooX bar", wantCursor: 4, wantLines: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ta := NewTextArea()
			ctx := mkTextAreaCtx(ta)
			ta.Layout(rovel.Rect{W: 20, H: 5})
			ta.SetText(ctx, tt.text)
			ta.anchor, ta.cursor = tt.anchor, tt.cursor
			ta.Handle(event.PasteEvent{Text: tt.paste}, ctx)
			if ta.Text() != tt.want || ta.cursor != tt.wantCursor || ta.hasSelection() || len(ta.lines) != tt.wantLines {
				t.Fatalf("text=%q cursor=%d anchor=%d lines=%d, want %q cursor %d, no selection, %d lines",
					ta.Text(), ta.cursor, ta.anchor, len(ta.lines), tt.want, tt.wantCursor, tt.wantLines)
			}
		})
	}
}

// A paste replaces the selection with its text, even when nothing is left of
// it after sanitizing. Without a selection, an empty paste changes nothing.
func TestEmptyPasteDeletesSelection(t *testing.T) {
	for _, sel := range []bool{true, false} {
		ta := NewTextArea()
		taCtx := mkTextAreaCtx(ta)
		ta.Layout(rovel.Rect{W: 20, H: 5})
		ta.SetText(taCtx, "foo bar")
		changes := 0
		ta.SetOnChange(func(string, *rovel.Ctx) { changes++ })

		in := NewTextInput()
		inCtx := &rovel.Ctx{FocusedID: in.ID(), Invalidate: func(rovel.Rect) {}}
		in.Layout(rovel.Rect{W: 20, H: 1})
		in.SetText(inCtx, "foo bar")

		ta.cursor, in.cursor = 3, 3
		want, wantChanges := "foo bar", 0
		if sel {
			ta.anchor, in.anchor = 0, 0
			want, wantChanges = " bar", 1
		}
		for _, paste := range []string{"", "\x07"} {
			ta.Handle(event.PasteEvent{Text: paste}, taCtx)
			in.Handle(event.PasteEvent{Text: paste}, inCtx)
		}
		if ta.Text() != want || ta.hasSelection() || changes != wantChanges {
			t.Errorf("selection=%t: TextArea %q, selection %t, %d changes; want %q, %d", sel, ta.Text(), ta.hasSelection(), changes, want, wantChanges)
		}
		if in.Text() != want || in.hasSelection() {
			t.Errorf("selection=%t: TextInput %q, selection %t; want %q", sel, in.Text(), in.hasSelection(), want)
		}
	}
}

func TestTextAreaCursorAndSelectionGetters(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.Layout(rovel.Rect{W: 20, H: 5})

	check := func(step string, cursor, start, end, line, col int) {
		t.Helper()
		s, e := ta.Selection()
		l, c := ta.CursorLineCol()
		if ta.Cursor() != cursor || s != start || e != end || l != line || c != col {
			t.Fatalf("%s: cursor %d selection [%d,%d) at %d:%d, want %d [%d,%d) at %d:%d",
				step, ta.Cursor(), s, e, l, c, cursor, start, end, line, col)
		}
	}

	ta.SetText(ctx, "ab\n日x")
	check("SetText", 7, 7, 7, 1, 3)

	ta.HandleAction(ui.ActionHome, ctx)
	ctx.Mod = rovel.ModShift
	ta.HandleAction(ui.ActionMoveRight, ctx)
	ctx.Mod = 0
	check("Shift+Right over a wide character", 6, 3, 6, 1, 2)

	ta.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: 'z'}, ctx)
	check("typing over the selection", 4, 4, 4, 1, 1)

	ctx.Mod = rovel.ModShift
	ta.HandleAction(ui.ActionMoveUp, ctx)
	ctx.Mod = 0
	check("Shift+Up across lines", 1, 1, 4, 0, 1)

	ta.Handle(event.PasteEvent{Text: "q"}, ctx)
	check("paste over the selection", 2, 2, 2, 0, 2)
	if ta.Text() != "aqx" {
		t.Fatalf("text %q", ta.Text())
	}
}

// A read-only text area resolves keys in the global context, where Ctrl+arrows
// are plain moves. It still moves by words with them, and doesn't delete.
func TestTextAreaReadOnlyWordMoves(t *testing.T) {
	ta := NewTextArea()
	ctx := mkTextAreaCtx(ta)
	ta.Layout(rovel.Rect{W: 20, H: 5})
	ta.SetText(ctx, "foo bar baz")
	ta.SetReadOnly(true)
	ta.cursor = 0

	ta.Handle(rovel.KeyEvent{Key: rovel.KeyRight, Mod: rovel.ModCtrl}, ctx)
	if ta.Cursor() != 4 {
		t.Fatalf("Ctrl+Right: cursor %d, want 4", ta.Cursor())
	}
	ta.Handle(rovel.KeyEvent{Key: rovel.KeyRight, Mod: rovel.ModCtrl | rovel.ModShift}, ctx)
	if s, e := ta.Selection(); s != 4 || e != 8 {
		t.Fatalf("Ctrl+Shift+Right: selection [%d,%d), want [4,8)", s, e)
	}
	ta.Handle(rovel.KeyEvent{Key: rovel.KeyLeft, Mod: rovel.ModCtrl}, ctx)
	if ta.Cursor() != 4 || ta.hasSelection() {
		t.Fatalf("Ctrl+Left: cursor %d selection %t, want 4 and none", ta.Cursor(), ta.hasSelection())
	}
	ta.Handle(rovel.KeyEvent{Key: rovel.KeyBackspace, Mod: rovel.ModCtrl}, ctx)
	ta.HandleAction(ui.ActionDeleteWordBackward, ctx)
	if ta.Text() != "foo bar baz" {
		t.Fatalf("read-only text changed: %q", ta.Text())
	}
	ta.Handle(rovel.KeyEvent{Key: rovel.KeyRight}, ctx)
	if ta.Cursor() != 5 {
		t.Fatalf("plain Right: cursor %d, want 5", ta.Cursor())
	}
}
