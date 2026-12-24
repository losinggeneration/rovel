package widgets

import (
	"strings"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
	"github.com/losinggeneration/rovel/ui"
)

// TextInputOpts holds options for creating a TextInput.
type TextInputOpts struct {
	ID rovel.ID

	// Optional style overrides. When non-nil, the style replaces the
	// palette-derived style for that state completely (no merging).
	StyleNormal    *style.Style
	StyleFocused   *style.Style
	StyleSelection *style.Style
}

// TextInput is a single-line text input widget with cursor navigation.
// A paste replaces the selection, even when nothing is left of the pasted
// text after newlines, tabs and terminal controls are removed.
type TextInput struct {
	id      rovel.ID
	text    string
	cursor  int // UTF-8 byte offset in [0..len(text)], always at a cluster boundary
	scrollX int // horizontal scroll in cells
	rect    rovel.Rect
	anchor  int // selection anchor; -1 = no selection

	stNormal    *style.Style
	stFocused   *style.Style
	stSelection *style.Style
}

func NewTextInput() *TextInput {
	return NewTextInputOpts(TextInputOpts{})
}

func NewTextInputOpts(opts TextInputOpts) *TextInput {
	id := opts.ID
	if id == 0 {
		id = rovel.NewID()
	}

	return &TextInput{
		id:          id,
		anchor:      -1,
		stNormal:    opts.StyleNormal,
		stFocused:   opts.StyleFocused,
		stSelection: opts.StyleSelection,
	}
}

// SetText preserves graphemes, removes terminal controls, moves the cursor to
// the end and drops the selection. Editing and deletion operate on extended
// grapheme boundaries.
func (t *TextInput) SetText(ctx *rovel.Ctx, s string) {
	t.text = sanitizeSingleLine(s)
	t.cursor = len(t.text)
	t.anchor = -1
	t.updateScroll()

	if ctx != nil {
		ctx.Invalidate(t.rect)
	}
}

func (t *TextInput) Text() string {
	return t.text
}

func (t *TextInput) ID() rovel.ID {
	return t.id
}

func (t *TextInput) Rect() rovel.Rect {
	return t.rect
}

// Layout keeps the cursor visible in the new width.
func (t *TextInput) Layout(r rovel.Rect) {
	t.rect = r
	t.updateScroll()
}

// Cursor returns the cursor as a byte offset into Text.
func (t *TextInput) Cursor() int {
	return t.cursor
}

// SetCursor moves the cursor to the cluster boundary at or before offset,
// clamped to the text, drops the selection and scrolls the cursor into view.
func (t *TextInput) SetCursor(ctx *rovel.Ctx, offset int) {
	t.cursor = text.ClampCluster(t.text, max(0, min(offset, len(t.text))))
	t.anchor = -1
	t.updateScroll()

	if ctx != nil {
		ctx.Invalidate(t.rect)
	}
}

// Selection returns the selected byte range of Text, start <= end. Without a
// selection both are the cursor.
func (t *TextInput) Selection() (start, end int) {
	if !t.hasSelection() {
		return t.cursor, t.cursor
	}

	r := t.selectionRange()

	return r.Start, r.End
}

// ScrollX returns the number of cells hidden on the left. Text is hidden on
// the right when its width minus ScrollX is more than the field's width.
func (t *TextInput) ScrollX() int {
	return t.scrollX
}

func (t *TextInput) MinSize() geom.Size {
	return geom.Size{W: 10, H: 1}
}

func (t *TextInput) PreferredSize() geom.Size {
	w := text.Width(t.text)
	if w < 10 {
		w = 10
	}

	return geom.Size{W: w, H: 1}
}

// Paint renders the text input.
func (t *TextInput) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	if t.rect.W <= 0 {
		return
	}

	cd, ok := rovel.CellDrawerOf(d)
	if !ok {
		return
	}

	focused := ctx.FocusedID == t.id
	x := t.rect.X
	y := t.rect.Y

	// Calculate visible window
	visibleW := t.rect.W
	availableW := visibleW

	startLeft := text.OffsetAtColumnBias(t.text, t.scrollX, text.BiasLeft)
	startRight := text.OffsetAtColumnBias(t.text, t.scrollX, text.BiasRight)

	startByte := startLeft

	if startRight != startLeft {
		// We're in the middle of a wide cluster; leave a blank cell.
		cd.SetCell(x, y, ' ', resolveStyle(t.stNormal, ctx.Theme.Base))

		x++
		availableW--
		startByte = startRight
	}

	// Draw visible runes
	byteOff := startByte
	for byteOff < len(t.text) && availableW > 0 {
		next := text.NextCluster(t.text, byteOff)
		if next <= byteOff {
			break
		}

		// Check if this is the cursor position or in selection
		hasSel := t.hasSelection()
		inSelection := focused && hasSel && byteOff >= t.selectionRange().Start && byteOff < t.selectionRange().End

		var st style.Style

		switch {
		case inSelection:
			st = resolveStyle(t.stSelection, ctx.Theme.Palette.Selection)
		default:
			st = resolveStyle(t.stNormal, ctx.Theme.Base)
		}

		cluster := t.text[byteOff:next]
		w := text.Width(cluster)
		if w > availableW {
			break
		}
		d.DrawText(rovel.Point{X: x, Y: y}, cluster, st)
		x += w
		availableW -= w

		byteOff = next
	}

	// Fill remaining space with base style
	normalSt := resolveStyle(t.stNormal, ctx.Theme.Base)
	for availableW > 0 {
		cd.SetCell(x, y, ' ', normalSt)

		x++
		availableW--
	}
	if focused {
		if cursor, ok := d.(rovel.CursorDrawer); ok {
			cursor.SetCursor(geom.Point{X: t.rect.X + text.ColumnOf(t.text, t.cursor) - t.scrollX, Y: t.rect.Y})
		}
	}
}

// Handle processes keyboard, mouse, and paste events.
func (t *TextInput) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	// Mouse click positions the cursor
	if me, ok := e.(rovel.MouseEvent); ok {
		if me.Button == rovel.MouseButtonLeft && me.Action == rovel.MousePress {
			if ctx != nil && ctx.RequestFocus != nil {
				ctx.RequestFocus(t.id)
			}
			// A click places the cursor; Shift+click selects up to it.
			if me.Mod&rovel.ModShift == 0 {
				t.anchor = -1
			} else if t.anchor < 0 {
				t.anchor = t.cursor
			}

			// Convert click X to cursor position
			col := me.X - t.rect.X + t.scrollX
			t.cursor = text.OffsetAtColumnBias(t.text, col, text.BiasLeft)
			t.cursor = text.ClampCluster(t.text, t.cursor)
			t.updateScroll()
			ctx.Invalidate(t.rect)

			return true
		}

		return false
	}

	// Handle paste events
	if pe, ok := e.(event.PasteEvent); ok {
		return t.handlePaste(pe, ctx)
	}

	ke, ok := e.(rovel.KeyEvent)
	if !ok {
		return false
	}

	if ctx.FocusedID != t.id {
		return false
	}

	if r, printable := ke.TextRune(); printable {
		// Insert character at cursor (replacing selection if any).
		insert := text.Sanitize(string(r))
		if insert == "" {
			return true
		}

		if t.hasSelection() {
			t.deleteSelection()
		}

		t.cursor = text.ClampCluster(t.text, t.cursor)
		t.text = t.text[:t.cursor] + insert + t.text[t.cursor:]
		t.cursor += len(insert)
		t.cursor = text.CeilCluster(t.text, t.cursor)
		t.anchor = -1
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	}

	return ui.HandleKey(t, ke, ctx)
}

// HandleAction handles semantic actions.
func (t *TextInput) HandleAction(act ui.Action, ctx *rovel.Ctx) bool {
	if ctx.FocusedID != t.id {
		return false
	}

	// Handle shift+move for selection extension.
	isShift := ctx.Mod&rovel.ModShift != 0

	switch act {
	case ui.ActionMoveLeft:
		if isShift {
			if t.anchor < 0 {
				t.anchor = t.cursor
			}
		} else {
			t.anchor = -1
		}

		t.cursor = text.PrevCluster(t.text, t.cursor)
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionMoveRight:
		if isShift {
			if t.anchor < 0 {
				t.anchor = t.cursor
			}
		} else {
			t.anchor = -1
		}

		t.cursor = text.NextCluster(t.text, t.cursor)
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionDeleteBackward:
		if t.hasSelection() {
			t.deleteSelection()
		} else {
			t.text, t.cursor = text.DeletePrevCluster(t.text, t.cursor)
		}

		t.anchor = -1
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionDeleteForward:
		if t.hasSelection() {
			t.deleteSelection()
		} else {
			t.text, t.cursor = text.DeleteNextCluster(t.text, t.cursor)
		}

		t.anchor = -1
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionHome:
		if isShift {
			if t.anchor < 0 {
				t.anchor = t.cursor
			}
		} else {
			t.anchor = -1
		}

		t.cursor = 0
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionEnd:
		if isShift {
			if t.anchor < 0 {
				t.anchor = t.cursor
			}
		} else {
			t.anchor = -1
		}

		t.cursor = len(t.text)
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionWordLeft, ui.ActionWordRight:
		if isShift {
			if t.anchor < 0 {
				t.anchor = t.cursor
			}
		} else {
			t.anchor = -1
		}

		if act == ui.ActionWordLeft {
			t.cursor = text.PrevWord(t.text, t.cursor)
		} else {
			t.cursor = text.NextWord(t.text, t.cursor)
		}

		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionDeleteWordBackward, ui.ActionDeleteWordForward:
		if t.hasSelection() {
			t.deleteSelection()
		} else {
			r := text.Range{Start: t.cursor, End: text.NextWord(t.text, t.cursor)}
			if act == ui.ActionDeleteWordBackward {
				r = text.Range{Start: text.PrevWord(t.text, t.cursor), End: t.cursor}
			}

			t.text, _ = text.DeleteRange(t.text, r)
			t.cursor = r.Start
		}

		t.anchor = -1
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionSelectAll:
		t.anchor = 0
		t.cursor = len(t.text)
		t.updateScroll()
		ctx.Invalidate(t.rect)

		return true
	case ui.ActionCopy:
		if t.hasSelection() && ctx.ClipboardWrite != nil {
			ctx.ClipboardWrite(t.selectedText())
		}

		return true
	case ui.ActionCut:
		if t.hasSelection() {
			if ctx.ClipboardWrite != nil {
				ctx.ClipboardWrite(t.selectedText())
			}

			t.deleteSelection()
			t.updateScroll()
			ctx.Invalidate(t.rect)
		}

		return true
	default:
	}

	return false
}

// IsTextInputMode returns true, indicating the keymap should use text input context.
func (t *TextInput) IsTextInputMode() bool {
	return true
}

func (t *TextInput) Focusable() bool {
	return true
}

func (t *TextInput) handlePaste(e event.PasteEvent, ctx *rovel.Ctx) bool {
	if ctx.FocusedID != t.id {
		return false
	}

	insert := sanitizeSingleLine(e.Text)
	if insert == "" && !t.hasSelection() {
		return true
	}

	t.deleteSelection()
	t.cursor = text.ClampCluster(t.text, t.cursor)
	t.text = t.text[:t.cursor] + insert + t.text[t.cursor:]
	t.cursor += len(insert)
	t.cursor = text.CeilCluster(t.text, t.cursor)
	t.anchor = -1
	t.updateScroll()
	ctx.Invalidate(t.rect)

	return true
}

func (t *TextInput) hasSelection() bool {
	return t.anchor >= 0 && t.anchor != t.cursor
}

func (t *TextInput) selectionRange() text.Range {
	if t.anchor < 0 {
		return text.Range{Start: t.cursor, End: t.cursor}
	}

	return text.Range{Start: t.anchor, End: t.cursor}.Normalized()
}

func (t *TextInput) selectedText() string {
	if !t.hasSelection() {
		return ""
	}

	r := t.selectionRange()

	return t.text[r.Start:r.End]
}

func (t *TextInput) deleteSelection() {
	if !t.hasSelection() {
		return
	}

	r := t.selectionRange()
	t.text, _ = text.DeleteRange(t.text, r)
	t.cursor = r.Start
	t.anchor = -1
}

// updateScroll adjusts scrollX to keep cursor visible.
func (t *TextInput) updateScroll() {
	if t.rect.W <= 0 {
		t.scrollX = 0

		return
	}

	// Calculate cursor position in cells
	t.cursor = text.ClampCluster(t.text, t.cursor)
	cursorX := text.ColumnOf(t.text, t.cursor)

	// Keep cursor within visible bounds
	if cursorX < t.scrollX {
		t.scrollX = cursorX
	}

	if cursorX >= t.scrollX+t.rect.W {
		t.scrollX = cursorX - t.rect.W + 1
	}

	// Ensure scrollX is non-negative
	if t.scrollX < 0 {
		t.scrollX = 0
	}
}

func sanitizeSingleLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return -1
		}
		return r
	}, text.Sanitize(s))
}
