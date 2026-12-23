package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/ui"
)

const combining = "e\u0301" // e + combining acute, one cluster

type wordCase struct {
	name                 string
	text                 string
	cursor, anchor       int // anchor -1 = no selection
	act                  ui.Action
	shift                bool
	wantText             string
	wantCursor, wantAnch int
}

var wordCases = []wordCase{
	{"word left ascii", "foo bar", 5, -1, ui.ActionWordLeft, false, "foo bar", 4, -1},
	{"word left from word start", "foo bar", 4, -1, ui.ActionWordLeft, false, "foo bar", 0, -1},
	{"word right ascii", "foo bar", 1, -1, ui.ActionWordRight, false, "foo bar", 4, -1},
	{"word right to end", "foo bar", 4, -1, ui.ActionWordRight, false, "foo bar", 7, -1},
	{"shift word right selects", "foo bar", 0, -1, ui.ActionWordRight, true, "foo bar", 4, 0},
	{"shift word left extends", "foo bar", 7, 5, ui.ActionWordLeft, true, "foo bar", 4, 5},
	{"word right drops selection", "foo bar", 0, 2, ui.ActionWordRight, false, "foo bar", 4, -1},
	{"word left wide", "日本 語", len("日本 語"), -1, ui.ActionWordLeft, false, "日本 語", len("日本 "), -1},
	{"word right wide", "日本 語", 0, -1, ui.ActionWordRight, false, "日本 語", len("日本 "), -1},
	{"word left combining", "a " + combining + "x", len("a " + combining + "x"), -1, ui.ActionWordLeft, false, "a " + combining + "x", 2, -1},
	{"delete word backward", "foo bar", 7, -1, ui.ActionDeleteWordBackward, false, "foo ", 4, -1},
	{"delete word backward over spaces", "foo  ", 5, -1, ui.ActionDeleteWordBackward, false, "", 0, -1},
	{"delete word forward", "foo bar", 0, -1, ui.ActionDeleteWordForward, false, "bar", 0, -1},
	{"delete word forward wide", "日本 語", 0, -1, ui.ActionDeleteWordForward, false, "語", 0, -1},
	{"delete word backward combining", "x " + combining + combining, len("x " + combining + combining), -1, ui.ActionDeleteWordBackward, false, "x ", 2, -1},
	{"delete word deletes selection", "foo bar baz", 4, 7, ui.ActionDeleteWordBackward, false, "foo  baz", 4, -1},
	{"delete word at start", "foo", 0, -1, ui.ActionDeleteWordBackward, false, "foo", 0, -1},
}

func wordCtx(id rovel.ID, shift bool) *rovel.Ctx {
	ctx := &rovel.Ctx{FocusedID: id, Invalidate: func(rovel.Rect) {}}
	if shift {
		ctx.Mod = rovel.ModShift
	}

	return ctx
}

func TestTextInputWordActions(t *testing.T) {
	for _, tt := range wordCases {
		t.Run(tt.name, func(t *testing.T) {
			in := NewTextInput()
			in.Layout(rovel.Rect{W: 40, H: 1})
			in.SetText(nil, tt.text)
			in.cursor, in.anchor = tt.cursor, tt.anchor

			if !in.HandleAction(tt.act, wordCtx(in.ID(), tt.shift)) {
				t.Fatal("action not handled")
			}
			if in.Text() != tt.wantText || in.cursor != tt.wantCursor || in.anchor != tt.wantAnch {
				t.Fatalf("text=%q cursor=%d anchor=%d, want %q %d %d", in.Text(), in.cursor, in.anchor, tt.wantText, tt.wantCursor, tt.wantAnch)
			}
		})
	}
}

func TestTextAreaWordActions(t *testing.T) {
	for _, tt := range wordCases {
		t.Run(tt.name, func(t *testing.T) {
			ta := NewTextArea()
			ta.Layout(rovel.Rect{W: 40, H: 5})
			ta.SetText(nil, tt.text)
			ta.cursor, ta.anchor = tt.cursor, tt.anchor

			if !ta.HandleAction(tt.act, wordCtx(ta.ID(), tt.shift)) {
				t.Fatal("action not handled")
			}
			if ta.Text() != tt.wantText || ta.cursor != tt.wantCursor || ta.anchor != tt.wantAnch {
				t.Fatalf("text=%q cursor=%d anchor=%d, want %q %d %d", ta.Text(), ta.cursor, ta.anchor, tt.wantText, tt.wantCursor, tt.wantAnch)
			}
		})
	}
}

func TestTextAreaWordActionsCrossLines(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(rovel.Rect{W: 40, H: 5})
	ta.SetText(nil, "one\ntwo")
	ta.cursor = 3
	ctx := wordCtx(ta.ID(), false)
	ta.HandleAction(ui.ActionWordRight, ctx)
	if ta.cursor != 4 || ta.cursorLine() != 1 {
		t.Fatalf("cursor=%d line=%d, want start of line 2", ta.cursor, ta.cursorLine())
	}
	ta.HandleAction(ui.ActionDeleteWordBackward, ctx)
	if ta.Text() != "two" || ta.LineCount() != 1 {
		t.Fatalf("text=%q lines=%d", ta.Text(), ta.LineCount())
	}
}

func TestTextAreaReadOnlyIgnoresWordDelete(t *testing.T) {
	ta := NewTextArea()
	ta.SetText(nil, "foo bar")
	ta.SetReadOnly(true)
	ta.cursor = 7
	if ta.HandleAction(ui.ActionDeleteWordBackward, wordCtx(ta.ID(), false)) || ta.Text() != "foo bar" {
		t.Fatalf("read-only text area deleted a word: %q", ta.Text())
	}
}

func TestTextInputKeysMoveByWords(t *testing.T) {
	tests := []struct {
		name   string
		key    event.Key
		mod    event.ModMask
		cursor int
		want   string
		wantAt int
		sel    bool
	}{
		{"ctrl+left", event.KeyLeft, event.ModCtrl, 7, "foo bar", 4, false},
		{"ctrl+right", event.KeyRight, event.ModCtrl, 0, "foo bar", 4, false},
		{"ctrl+shift+right", event.KeyRight, event.ModCtrl | event.ModShift, 0, "foo bar", 4, true},
		{"ctrl+backspace", event.KeyBackspace, event.ModCtrl, 7, "foo ", 4, false},
		{"ctrl+delete", event.KeyDelete, event.ModCtrl, 0, "bar", 0, false},
		{"plain left still moves one", event.KeyLeft, 0, 7, "foo bar", 6, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := NewTextInput()
			in.Layout(rovel.Rect{W: 40, H: 1})
			in.SetText(nil, "foo bar")
			in.cursor = tt.cursor
			ctx := wordCtx(in.ID(), false)
			if !in.Handle(event.KeyEvent{Key: tt.key, Mod: tt.mod}, ctx) {
				t.Fatal("key not handled")
			}
			if in.Text() != tt.want || in.cursor != tt.wantAt || in.hasSelection() != tt.sel {
				t.Fatalf("text=%q cursor=%d selection=%t", in.Text(), in.cursor, in.hasSelection())
			}
		})
	}
}

func TestTextInputCursorSelectionAccessors(t *testing.T) {
	in := NewTextInput()
	in.Layout(rovel.Rect{W: 40, H: 1})
	ctx := wordCtx(in.ID(), false)
	in.SetText(ctx, "a"+combining+"b")

	in.SetCursor(ctx, 2) // inside the combining cluster
	if in.Cursor() != 1 {
		t.Fatalf("SetCursor mid-cluster: cursor=%d, want 1", in.Cursor())
	}
	if s, e := in.Selection(); s != 1 || e != 1 {
		t.Fatalf("Selection without one = %d,%d", s, e)
	}
	in.SetCursor(ctx, 99)
	if in.Cursor() != len(in.Text()) {
		t.Fatalf("SetCursor past end: %d", in.Cursor())
	}

	ctx.Mod = rovel.ModShift
	in.HandleAction(ui.ActionHome, ctx)
	if s, e := in.Selection(); s != 0 || e != len(in.Text()) {
		t.Fatalf("Selection = %d,%d, want 0,%d", s, e, len(in.Text()))
	}
	in.SetCursor(ctx, 0)
	if s, e := in.Selection(); s != e {
		t.Fatal("SetCursor kept the selection")
	}
}

func TestTextInputScrollX(t *testing.T) {
	long := "0123456789abcdefghij" // 20 cells in a 10-cell field
	tests := []struct {
		name              string
		cursor            int
		hiddenL, hiddenR  bool
		wantScrollAtLeast int
		wantScrollAtMost  int
	}{
		{"start", 0, false, true, 0, 0},
		{"middle", 15, true, true, 6, 6},
		{"end", 20, true, false, 11, 11},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := NewTextInput()
			in.Layout(rovel.Rect{W: 10, H: 1})
			in.SetText(nil, long)
			in.SetCursor(nil, 0) // scroll from the start, as typing Home would
			in.SetCursor(nil, tt.cursor)

			sx := in.ScrollX()
			if sx < tt.wantScrollAtLeast || sx > tt.wantScrollAtMost {
				t.Fatalf("ScrollX=%d, want in [%d,%d]", sx, tt.wantScrollAtLeast, tt.wantScrollAtMost)
			}
			if got := sx > 0; got != tt.hiddenL {
				t.Fatalf("hidden left=%t, want %t", got, tt.hiddenL)
			}
			if got := len(long)-sx > 10; got != tt.hiddenR {
				t.Fatalf("hidden right=%t, want %t (scrollX=%d)", got, tt.hiddenR, sx)
			}
		})
	}
}

func TestTextInputLayoutScrollsToCursor(t *testing.T) {
	in := NewTextInput()
	in.SetText(nil, "0123456789abcdefghij") // laid out after SetText, as dialogs do
	in.Layout(rovel.Rect{W: 10, H: 1})
	if in.ScrollX() != 11 {
		t.Fatalf("ScrollX=%d after first layout, want 11", in.ScrollX())
	}
}

func TestTextAreaSetScrollX(t *testing.T) {
	ta := NewTextArea()
	ta.Layout(rovel.Rect{W: 10, H: 3})
	ta.SetText(nil, "short\n0123456789abcdefghij\nx")
	ta.cursor = 0
	ta.scrollX = 0
	invalidated := 0
	ctx := &rovel.Ctx{FocusedID: ta.ID(), Invalidate: func(rovel.Rect) { invalidated++ }}

	ta.SetScrollX(ctx, 5)
	if ta.ScrollX() != 5 || ta.cursor != 0 || invalidated != 1 {
		t.Fatalf("scrollX=%d cursor=%d invalidated=%d", ta.ScrollX(), ta.cursor, invalidated)
	}
	ta.SetScrollX(ctx, 100)
	if ta.ScrollX() != 10 {
		t.Fatalf("scrollX=%d, want clamped to widest line - width = 10", ta.ScrollX())
	}
	ta.SetScrollX(ctx, -3)
	if ta.ScrollX() != 0 {
		t.Fatalf("scrollX=%d, want 0", ta.ScrollX())
	}
	ta.SetScrollX(ctx, 4)
	ta.HandleAction(ui.ActionMoveRight, ctx) // cursor to column 1
	if ta.ScrollX() != 1 {
		t.Fatalf("scrollX=%d after a cursor move, want 1 to show the cursor", ta.ScrollX())
	}
}
