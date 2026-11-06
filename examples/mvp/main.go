// Package main demonstrates the tui toolkit with a 3-pane MVP app.
//
// The app features:
// - Left pane: Form with name/email fields and submit button
// - Center pane: Editor-like canvas with text editing
// - Right pane: VirtualList with 100k items
// - Top: Status bar showing app feedback
// - Tab focus traversal between panes
// - Esc or Ctrl+C to quit
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
	"github.com/losinggeneration/rovel/ui"
	"github.com/losinggeneration/rovel/ui/layout"
	"github.com/losinggeneration/rovel/ui/virtual"
	"github.com/losinggeneration/rovel/ui/widgets"
	cellwidgets "github.com/losinggeneration/rovel/ui/widgets/cell"
)

const (
	ActionQuit ui.Action = iota + 100
	ActionPerfToggle
)

type appKeymap struct{}

func (appKeymap) Resolve(ctx ui.KeyContext, k ui.Keystroke) (ui.Action, bool) {
	if ctx == ui.KeyCtxTextInput {
		switch k.Key {
		case event.KeyEsc, event.KeyCtrlC:
			return ActionQuit, true
		default:
		}

		return ui.ActionNone, false
	}

	switch k.Key {
	case event.KeyEsc, event.KeyCtrlC:
		return ActionQuit, true
	default:
	}

	if k.Key == event.KeyRune && (k.Rune == 'P' || k.Rune == 'p') {
		return ActionPerfToggle, true
	}

	return ui.ActionNone, false
}

// Root embeds the main layout and handles app-level actions.
type Root struct {
	*layout.VStack

	state *appState
	app   *rovel.App
}

func (r *Root) HandleAction(act ui.Action, ctx *rovel.Ctx) bool {
	switch act {
	case ActionQuit:
		r.app.Quit()

		return true
	case ActionPerfToggle:
		if r.state.perfEnabled && r.state.perfMonitor != nil {
			r.state.status = r.state.perfMonitor.Summary()

			if ctx != nil && ctx.InvalidateAll != nil {
				ctx.InvalidateAll()
			}

			return true
		}
	default:
	}

	return false
}

type appState struct {
	status string

	// Form state
	name  string
	email string

	// Editor state
	lines      []string
	cursorByte int // byte offset at a grapheme boundary
	cursorY    int

	// Performance monitoring
	perfEnabled bool
	perfMonitor *PerfMonitor
}

func newAppState(perfEnabled bool) *appState {
	st := &appState{
		status: "Tab to move focus. Esc or Ctrl+C to quit.",
		name:   "",
		email:  "",
		lines: []string{
			"This is a simple editor-like canvas.",
			"You can type text and move the cursor.",
			"",
			"Try typing here:",
		},
		cursorByte:  0,
		cursorY:     3,
		perfEnabled: perfEnabled,
	}

	if perfEnabled {
		st.perfMonitor = NewPerfMonitor(1*time.Millisecond, 500*time.Microsecond)
		st.status += " Press 'P' for performance report."
	}

	return st
}

func main() {
	perfFlag := flag.Bool("perf", false, "Enable performance monitoring")
	flag.Parse()

	st := newAppState(*perfFlag)

	app, err := rovel.New(rovel.AppOpts{
		Theme: rovel.Theme{
			Base: style.Style{
				FG:   style.ColorDefault,
				BG:   style.ColorDefault,
				Attr: 0,
			},
			Palette: rovel.Palette{
				Focus: style.Style{
					FG:   style.ColorBlack,
					BG:   style.ColorWhite,
					Attr: 0,
				},
			},
		},
		ResolveAction: ui.NewResolver(appKeymap{}),
	})
	if err != nil {
		panic(err)
	}

	// Create editor canvas
	var editor *cellwidgets.Canvas

	editor = cellwidgets.NewCanvasOpts(cellwidgets.CanvasOpts{
		Focusable: true,
		MinSize:   geom.Size{W: 20, H: 10},
		Paint: func(d rovel.CellDrawer, rect geom.Rect, ctx *rovel.Ctx) {
			paintEditor(st, d, rect, ctx)
		},
		Handle: func(e rovel.Event, ctx *rovel.Ctx) bool {
			return handleEditor(st, editorRef{canvas: editor}, e, ctx)
		},
	})

	// Create virtual list
	baseHistory := virtual.NewVirtualList(virtual.VirtualListOpts{
		RowHeight: 1,
		Count: func() int {
			return 100000
		},
		RenderRow: func(
			i int,
			selected bool,
			focused bool,
			d rovel.Drawer,
			r geom.Rect,
		) {
			if r.W <= 0 {
				return
			}

			row := fmt.Sprintf("Item %d", i)

			switch {
			case selected && focused:
				// Selected + focused: reverse video
				d.FillRect(r, rovel.Style{Attr: style.AttrReverse})

				truncated := truncate(row, r.W-1)
				if r.W > 1 {
					d.DrawText(rovel.Point{X: r.X, Y: r.Y}, ">"+truncated, rovel.Style{Attr: style.AttrReverse})
				}

			case selected:
				// Selected but unfocused: lighter treatment
				d.FillRect(r, rovel.Style{FG: style.ColorWhite, BG: style.ColorBlue})

				truncated := truncate(row, r.W-1)
				if r.W > 1 {
					d.DrawText(rovel.Point{X: r.X, Y: r.Y}, ">"+truncated, rovel.Style{FG: style.ColorWhite, BG: style.ColorBlue})
				}

			default:
				// Normal row
				truncated := truncate(row, r.W)
				d.DrawText(rovel.Point{X: r.X, Y: r.Y}, truncated, rovel.Style{})
			}
		},
		OnActivate: func(i int, ctx *rovel.Ctx) {
			st.status = fmt.Sprintf("Activated item %d", i)

			if ctx != nil && ctx.InvalidateAll != nil {
				ctx.InvalidateAll()
			}
		},
	})

	var history rovel.View = baseHistory
	if st.perfEnabled && st.perfMonitor != nil {
		history = NewInstrumentedVirtualList("history", baseHistory, st.perfMonitor)
	}

	// Create form pane
	formPane := buildFormPane(st)

	// Create status bar
	statusBar := buildStatusBar(st)

	// Build root layout with app reference for quit handling
	root := buildRoot(st, app, statusBar, formPane, editor, history)

	app.SetRoot(root)

	if err := app.Enable(); err != nil {
		panic(err)
	}

	defer func() {
		err := app.Restore()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to restore terminal: %v\n", err)
		}
	}()

	if err := app.Run(); err != nil {
		panic(err)
	}
}

type editorRef struct {
	canvas *cellwidgets.Canvas
}

// paintEditor renders the editor canvas.
func paintEditor(st *appState, d rovel.CellDrawer, rect geom.Rect, ctx *rovel.Ctx) {
	if rect.W <= 0 || rect.H <= 0 {
		return
	}

	// Draw visible lines
	for i := 0; i < len(st.lines) && i < rect.H; i++ {
		lineY := rect.Y + i
		line := truncate(st.lines[i], rect.W)
		padded := padRight(line, rect.W)
		d.DrawText(rovel.Point{X: rect.X, Y: lineY}, padded, rovel.Style{})
	}

	// Draw cursor
	if st.cursorY >= 0 && st.cursorY < len(st.lines) && st.cursorY < rect.H {
		line := st.lines[st.cursorY]
		cursor := text.ClampCluster(line, st.cursorByte)
		cursorDisplayX := text.ColumnOf(line, cursor)

		cx := rect.X + cursorDisplayX

		cy := rect.Y + st.cursorY

		if cx >= rect.X && cx < rect.X+rect.W {
			ch := " "
			if cursor < len(line) {
				ch = line[cursor:text.NextCluster(line, cursor)]
			}
			if cx+text.Width(ch) > rect.X+rect.W {
				return
			}

			d.DrawText(rovel.Point{X: cx, Y: cy}, ch, rovel.Style{Attr: style.AttrReverse})
		}
	}
}

// handleEditor processes keyboard events for the editor.
func handleEditor(
	st *appState,
	ref editorRef,
	e rovel.Event,
	ctx *rovel.Ctx,
) bool {
	ke, ok := e.(rovel.KeyEvent)
	if !ok {
		return false
	}

	oldY := st.cursorY

	switch ke.Key {
	case rovel.KeyRune:
		if r, ok := ke.TextRune(); ok {
			insertRune(st, r)
		}
		ref.canvas.InvalidateRow(ctx, st.cursorY)

		return true

	case rovel.KeyLeft:
		moveLeft(st)
		invalidateCursorMove(ref.canvas, ctx, oldY, st.cursorY)

		return true

	case rovel.KeyRight:
		moveRight(st)
		invalidateCursorMove(ref.canvas, ctx, oldY, st.cursorY)

		return true

	case rovel.KeyUp:
		moveUp(st)
		invalidateCursorMove(ref.canvas, ctx, oldY, st.cursorY)

		return true

	case rovel.KeyDown:
		moveDown(st)
		invalidateCursorMove(ref.canvas, ctx, oldY, st.cursorY)

		return true

	case rovel.KeyEnter:
		splitLine(st)
		ref.canvas.Invalidate(ctx)

		return true

	case rovel.KeyBackspace:
		backspace(st)
		ref.canvas.Invalidate(ctx)

		return true

	case rovel.KeyEsc:
		// Don't handle - let quitWrapper handle it
		return false

	default:
		return false
	}
}

// invalidateCursorMove invalidates rows affected by cursor movement.
func invalidateCursorMove(
	c *cellwidgets.Canvas,
	ctx *rovel.Ctx,
	oldRow int,
	newRow int,
) {
	if oldRow == newRow {
		c.InvalidateRow(ctx, oldRow)

		return
	}

	c.InvalidateRow(ctx, oldRow)
	c.InvalidateRow(ctx, newRow)
}

// insertRune inserts a rune at the cursor position.
func insertRune(st *appState, r rune) {
	ensureCursor(st)

	insert := text.Sanitize(string(r))
	if insert == "" {
		return
	}
	line := st.lines[st.cursorY]
	st.lines[st.cursorY] = line[:st.cursorByte] + insert + line[st.cursorByte:]
	st.cursorByte = text.CeilCluster(st.lines[st.cursorY], st.cursorByte+len(insert))
}

// moveLeft moves the cursor left.
func moveLeft(st *appState) {
	ensureCursor(st)

	if st.cursorByte > 0 {
		st.cursorByte = text.PrevCluster(st.lines[st.cursorY], st.cursorByte)

		return
	}

	if st.cursorY > 0 {
		st.cursorY--
		st.cursorByte = len(st.lines[st.cursorY])
	}
}

// moveRight moves the cursor right.
func moveRight(st *appState) {
	ensureCursor(st)

	lineLen := len(st.lines[st.cursorY])
	if st.cursorByte < lineLen {
		st.cursorByte = text.NextCluster(st.lines[st.cursorY], st.cursorByte)

		return
	}

	if st.cursorY+1 < len(st.lines) {
		st.cursorY++
		st.cursorByte = 0
	}
}

// moveUp moves the cursor up.
func moveUp(st *appState) {
	ensureCursor(st)

	if st.cursorY > 0 {
		col := text.ColumnOf(st.lines[st.cursorY], st.cursorByte)
		st.cursorY--
		st.cursorByte = text.OffsetAtColumn(st.lines[st.cursorY], col)
	}
}

// moveDown moves the cursor down.
func moveDown(st *appState) {
	ensureCursor(st)

	if st.cursorY+1 < len(st.lines) {
		col := text.ColumnOf(st.lines[st.cursorY], st.cursorByte)
		st.cursorY++
		st.cursorByte = text.OffsetAtColumn(st.lines[st.cursorY], col)
	}
}

// splitLine splits the current line at the cursor position.
func splitLine(st *appState) {
	ensureCursor(st)

	line := st.lines[st.cursorY]
	left, right := line[:st.cursorByte], line[st.cursorByte:]

	st.lines[st.cursorY] = left
	insertAt := st.cursorY + 1

	st.lines = append(st.lines, "")
	copy(st.lines[insertAt+1:], st.lines[insertAt:])
	st.lines[insertAt] = right

	st.cursorY++
	st.cursorByte = 0
}

// backspace deletes the character before the cursor.
func backspace(st *appState) {
	ensureCursor(st)

	if st.cursorByte > 0 {
		st.lines[st.cursorY], st.cursorByte = text.DeletePrevCluster(st.lines[st.cursorY], st.cursorByte)

		return
	}

	if st.cursorY == 0 {
		return
	}

	prev := st.lines[st.cursorY-1]
	curr := st.lines[st.cursorY]
	prevLen := len(prev)

	st.lines[st.cursorY-1] = prev + curr
	st.lines = append(st.lines[:st.cursorY], st.lines[st.cursorY+1:]...)

	st.cursorY--
	st.cursorByte = text.CeilCluster(st.lines[st.cursorY], prevLen)
}

// ensureCursor ensures the cursor position is valid.
func ensureCursor(st *appState) {
	if len(st.lines) == 0 {
		st.lines = []string{""}
	}

	if st.cursorY < 0 {
		st.cursorY = 0
	}

	if st.cursorY >= len(st.lines) {
		st.cursorY = len(st.lines) - 1
	}

	clampCursorByte(st)
}

// clampCursorByte ensures cursorByte is within the current line bounds.
func clampCursorByte(st *appState) {
	st.cursorByte = text.ClampCluster(st.lines[st.cursorY], st.cursorByte)
}

// truncate returns a string truncated to max display width.
func truncate(s string, w int) string {
	return text.Truncate(s, w, false)
}

// padRight pads a string with spaces to the given display width.
func padRight(s string, w int) string {
	s = truncate(s, w)
	return s + strings.Repeat(" ", max(0, w-text.Width(s)))
}

// buildFormPane creates the form pane with name/email fields and submit button.
func buildFormPane(st *appState) rovel.View {
	// Create a VStack for the form layout
	form := layout.NewVStack()

	// Name label
	nameLabel := widgets.NewLabel("Name:")
	form.Add(nameLabel)

	// Name input
	nameInput := widgets.NewTextInput()
	nameInput.SetText(nil, st.name)
	form.Add(nameInput)

	// Email label
	emailLabel := widgets.NewLabel("Email:")
	form.Add(emailLabel)

	// Email input
	emailInput := widgets.NewTextInput()
	emailInput.SetText(nil, st.email)
	form.Add(emailInput)

	// Submit button
	submitBtn := widgets.NewButton("Submit")
	submitBtn.SetOnPress(func(ctx *rovel.Ctx) {
		st.name = nameInput.Text()
		st.email = emailInput.Text()
		st.status = fmt.Sprintf("Submitted: name=%q email=%q", st.name, st.email)

		if ctx != nil && ctx.InvalidateAll != nil {
			ctx.InvalidateAll()
		}
	})

	split := layout.NewHStack()
	split.Add(submitBtn)
	split.Add(widgets.NewLabel(""))
	form.Add(split)
	form.Add(widgets.NewLabel(""))

	// Wrap in a border for visual separation
	border := layout.NewBorder(form)
	border.SetTitle(nil, " Form ")

	return border
}

// buildStatusBar creates the status bar at the top.
func buildStatusBar(st *appState) rovel.View {
	statusCanvas := cellwidgets.NewCanvasOpts(cellwidgets.CanvasOpts{
		MinSize: geom.Size{W: 1, H: 1},
		Paint: func(d rovel.CellDrawer, rect geom.Rect, ctx *rovel.Ctx) {
			if rect.W <= 0 || rect.H <= 0 {
				return
			}
			// Draw status text with background
			status := truncate(st.status, rect.W)
			sty := rovel.Style{FG: style.ColorBlack, BG: style.ColorCyan}
			d.FillRect(rect, sty)
			d.DrawText(rovel.Point{X: rect.X, Y: rect.Y}, status, sty)
		},
		Handle: func(e rovel.Event, ctx *rovel.Ctx) bool {
			// Let events bubble up to quitWrapper
			return false
		},
	})

	return statusCanvas
}

// buildRoot creates the root layout with status bar and 3-pane main area.
func buildRoot(st *appState, app *rovel.App, status rovel.View, form rovel.View, editor rovel.View, history rovel.View) *Root {
	root := layout.NewVStack()

	// Add status bar
	root.Add(status)

	// Create horizontal container for the 3 panes
	hpanes := layout.NewSplit(layout.Horizontal)

	// Left: Form (with border already)
	hpanes.SetFirst(nil, form)

	// Center: Editor (with border)
	editorBorder := layout.NewBorder(editor)
	editorBorder.SetTitle(nil, " Editor ")
	hpanes.SetSecond(nil, editorBorder)

	// Right: History list (with border)
	historyBorder := layout.NewBorder(history)
	historyBorder.SetTitle(nil, " History (100k) ")

	root.Add(hpanes)
	root.Add(historyBorder)

	return &Root{VStack: root, state: st, app: app}
}
