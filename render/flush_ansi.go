package render

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/style"
)

type ANSIFlusher struct {
	w           *bufio.Writer
	flushOutput func() error

	curX int
	curY int

	curStyle style.Style
	hasStyle bool

	// relative, when true, causes cursor positioning to use relative moves
	// (CR + CUU/CUD/CUF) from the tracked position instead of absolute
	// positioning (CUP). Used for inline rendering anchored at the cursor
	// position at startup rather than the top of the terminal.
	relative bool

	shapeParam   int // last queued DECSCUSR style; -1 if a flush lost it
	shapePending bool
	shapeReset   int  // terminal-specific DECSCUSR reset parameter
	cursorShapes bool // the terminal takes DECSCUSR; see cursorShapesFromEnv

	// styledUnderline gates SGR 4:x and underlineColor gates SGR 58. A
	// terminal that doesn't parse colon subparameters may read 4:3 as
	// underline and italic.
	styledUnderline bool
	underlineColor  bool
	queryUnderline  bool // ask the terminal with XTGETTCAP in QueryUnderline

	// capability, when set, resolves every color before it's written, so a
	// style that didn't come from a resolved palette can't send RGB to a
	// terminal with 16 colors. Nil writes colors as they are.
	capability *style.Capability
}

// NewANSIFlusher buffers ANSI output to w. If w has a Flush method, Flush
// and PresentCursor also drain that buffer.
func NewANSIFlusher(w io.Writer) *ANSIFlusher {
	f := &ANSIFlusher{
		w:            bufio.NewWriterSize(w, 64*1024),
		shapeReset:   cursorShapeReset(),
		cursorShapes: cursorShapesFromEnv(),
	}
	f.styledUnderline, f.queryUnderline = styledUnderlineFromEnv()
	f.underlineColor = f.styledUnderline
	if output, ok := w.(interface{ Flush() error }); ok {
		f.flushOutput = output.Flush
	}
	return f
}

// cursorShapesFromEnv reports whether to send DECSCUSR. The Linux console
// doesn't know it, and a terminal without TERM or with dumb may print it.
// ROVEL_CURSOR_SHAPE=0|1 overrides the guess.
func cursorShapesFromEnv() bool {
	if v, ok := os.LookupEnv("ROVEL_CURSOR_SHAPE"); ok {
		return v == "1"
	}

	term := os.Getenv("TERM")

	return term != "" && term != "dumb" && !strings.HasPrefix(term, "linux")
}

// CursorShapes reports whether SetCursorShape sends DECSCUSR, so whether the
// terminal shows the shapes asked for.
func (f *ANSIFlusher) CursorShapes() bool {
	return f.cursorShapes
}

func cursorShapeReset() int {
	// XTerm uses 0 for blinking block. Patch 411 added 7 to restore the
	// configured shape and blink. TERM keeps us from sending it to tmux.
	term := os.Getenv("TERM")
	if term == "xterm" || strings.HasPrefix(term, "xterm-") {
		version := os.Getenv("XTERM_VERSION")
		if start := strings.LastIndexByte(version, '('); start >= 0 {
			patch, ok := strings.CutSuffix(version[start+1:], ")")
			if n, err := strconv.Atoi(patch); ok && err == nil && n >= 411 {
				return 7
			}
		}
	}
	return 0 // Best effort: other terminals may treat 0 as blinking block too.
}

// styledUnderlineFromEnv guesses whether the terminal takes SGR 4:x and 58,
// and whether to ask it with XTGETTCAP. ROVEL_STYLED_UNDERLINE=0|1 overrides
// both.
func styledUnderlineFromEnv() (on, query bool) {
	if v, ok := os.LookupEnv("ROVEL_STYLED_UNDERLINE"); ok {
		return v == "1", false
	}

	term := os.Getenv("TERM")
	switch {
	case term == "" || term == "dumb" || term == "linux":
		// The Linux console prints a DCS query as text.
		return false, false
	case os.Getenv("TMUX") != "" || strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"):
		// The outer terminal's variables leak in, but tmux only passes the
		// sequences on when it's set up to. It answers XTGETTCAP itself.
		return false, true
	}

	atLeast := func(name string, min int) bool {
		n, err := strconv.Atoi(os.Getenv(name))
		return err == nil && n >= min
	}

	switch {
	case term == "xterm-kitty", strings.HasPrefix(term, "foot"), term == "wezterm",
		term == "xterm-ghostty", term == "alacritty":
		on = true
	case slices.Contains([]string{"WezTerm", "iTerm.app", "ghostty", "mintty"}, os.Getenv("TERM_PROGRAM")):
		on = true
	case atLeast("VTE_VERSION", 5200), atLeast("KONSOLE_VERSION", 221200):
		on = true
	}

	return on, true
}

// XTGETTCAP queries for Smulx (styled underlines) and Setulc (underline
// color), with the names in hex.
const (
	capSmulx  = "536d756c78"
	capSetulc = "536574756c63"
)

// QueryUnderline asks the terminal whether it supports styled and colored
// underlines. The answers arrive as terminal replies for TerminalReply. Until
// then, or if none comes, the guess from the environment stands.
func (f *ANSIFlusher) QueryUnderline() error {
	if !f.queryUnderline {
		return nil
	}

	_, err := f.w.WriteString("\x1bP+q" + capSmulx + "\x1b\\\x1bP+q" + capSetulc + "\x1b\\")

	return err
}

// SetCapability resolves the colors of every later SGR to c. Call ResetStyle
// as well when changing it after output has started.
func (f *ANSIFlusher) SetCapability(c style.Capability) {
	f.capability = &c
}

// SetStyledUnderline turns SGR 4:x and 58 on or off. Call ResetStyle and
// repaint everything afterwards.
func (f *ANSIFlusher) SetStyledUnderline(shapes, color bool) {
	f.styledUnderline, f.underlineColor = shapes, color
}

// TerminalReply applies an XTGETTCAP answer for Smulx or Setulc. It reports
// whether the output changed, in which case the screen needs a full repaint.
func (f *ANSIFlusher) TerminalReply(seq string) bool {
	payload, ok := strings.CutPrefix(seq, "\x1bP")
	if !ok {
		return false
	}

	payload, ok = strings.CutSuffix(payload, "\x1b\\")
	if !ok || len(payload) < 3 || payload[1:3] != "+r" || (payload[0] != '0' && payload[0] != '1') {
		return false
	}

	found := payload[0] == '1'
	shapes, color := f.styledUnderline, f.underlineColor

	for entry := range strings.SplitSeq(payload[3:], ";") {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToLower(name) {
		case capSmulx:
			shapes = found
		case capSetulc:
			color = found
		}
	}

	if shapes == f.styledUnderline && color == f.underlineColor {
		return false
	}

	f.SetStyledUnderline(shapes, color)
	f.ResetStyle()

	return true
}

// ResetStyle resets the style tracking state.
// Call this when the theme changes to force re-emission of all SGR codes.
func (f *ANSIFlusher) ResetStyle() {
	f.curStyle = style.Style{}
	f.hasStyle = false
}

// ResetCursor resets the tracked cursor position so the next move emits an
// absolute positioning sequence. Call after terminal resize.
func (f *ANSIFlusher) ResetCursor() {
	f.curX = -1
	f.curY = -1
}

// SetRelative switches the flusher between absolute and relative cursor
// positioning. In relative mode, the anchor is the current cursor position
// when the first move is emitted (use SetupInlineRegion to establish it).
func (f *ANSIFlusher) SetRelative(rel bool) {
	f.relative = rel
}

// SetupInlineRegion prepares an inline rendering region of the given height
// below the current cursor position. It emits enough newlines to force a
// scroll if necessary, then moves back up so the cursor sits at the top of
// the region. After this call the flusher's tracked position is (0, 0) and
// relative mode is engaged. h must be >= 1.
func (f *ANSIFlusher) SetupInlineRegion(h int) error {
	if h < 1 {
		h = 1
	}

	// Go to column 0 of the current row; avoid clobbering content to the left.
	if _, err := f.w.WriteString("\r"); err != nil {
		return err
	}

	// Emit (h-1) newlines to create vertical room (may scroll).
	for range h - 1 {
		if _, err := f.w.WriteString("\n"); err != nil {
			return err
		}
	}

	// Move back up to the top of the region.
	if h > 1 {
		if _, err := fmt.Fprintf(f.w, "\x1b[%dA", h-1); err != nil {
			return err
		}
	}

	f.curX = 0
	f.curY = 0
	f.relative = true

	return nil
}

// LeaveInlineRegion parks the cursor just below the inline rendering
// region (row h, col 0 relative to the anchor) so subsequent shell output
// appears beneath the rendered content without disturbing it. Only
// meaningful in relative mode; a no-op otherwise.
func (f *ANSIFlusher) LeaveInlineRegion(h int) error {
	if !f.relative {
		return nil
	}

	if _, err := f.w.WriteString("\r"); err != nil {
		return err
	}

	down := h - f.curY
	for range down {
		if _, err := f.w.WriteString("\n"); err != nil {
			return err
		}
	}

	f.curX = 0
	f.curY = h
	f.relative = false

	return nil
}

// ClearInlineRegion erases the inline rendering region and parks the cursor
// at its top-left (row 0, col 0 relative to the anchor) so the next output
// starts exactly where the rendered content began. Content above the
// region is preserved. Only meaningful in relative mode; a no-op otherwise.
func (f *ANSIFlusher) ClearInlineRegion(_ int) error {
	if !f.relative {
		return nil
	}

	if _, err := f.w.WriteString("\r"); err != nil {
		return err
	}

	if f.curY > 0 {
		if _, err := fmt.Fprintf(f.w, "\x1b[%dA", f.curY); err != nil {
			return err
		}
	}

	if _, err := f.w.WriteString("\x1b[J"); err != nil {
		return err
	}

	f.curX = 0
	f.curY = 0
	f.relative = false

	return nil
}

func (f *ANSIFlusher) FlushRuns(back, front *Buffer, runs []Run) error {
	for _, run := range runs {
		y := run.Y
		x := run.X0

		err := f.moveCursorTo(y, x)
		if err != nil {
			return err
		}

		// Clear displaced wide glyphs before writing overlapping replacements.
		// Terminals may widen a base only when its variation selector arrives;
		// overwriting the old continuation then can erase the new glyph.
		// DiffRuns includes both cells of old and new wide glyphs in the run.
		for col := run.X0; col < run.X1; col++ {
			old, next := front.At(col, y), back.At(col, y)
			if (old.Wide || old.WideCont) && (old.Wide != next.Wide || old.WideCont != next.WideCont) {
				if _, err := fmt.Fprintf(f.w, "\x1b[%dX", run.X1-run.X0); err != nil {
					return err
				}
				break
			}
		}

		for x < run.X1 {
			c := *back.At(x, y)

			if c.WideCont {
				x++
				f.curX++

				continue
			}

			if !f.hasStyle || c.Style != f.curStyle {
				err := f.emitSGR(c.Style)
				if err != nil {
					return err
				}

				f.curStyle = c.Style
				f.hasStyle = true
			}

			_, err := f.w.WriteString(c.Text())
			if err != nil {
				return err
			}

			*front.At(x, y) = c

			if c.Wide {
				if x+1 < back.W {
					*front.At(x+1, y) = *back.At(x+1, y)
				}

				x += 2
				f.curX += 2

				continue
			}

			x++
			f.curX++
		}
	}

	return f.w.Flush()
}

// appendFGColor appends foreground color SGR parameters.
func appendFGColor(params []int, c style.Color) []int {
	switch c.Kind() {
	case style.ColorKindBasic:
		idx, _ := c.BasicIndex()
		if idx <= 7 {
			return append(params, 30+int(idx))
		}

		return append(params, 90+int(idx-8))
	case style.ColorKindIndexed:
		idx, _ := c.Index()

		return append(params, 38, 5, int(idx))
	case style.ColorKindRGB:
		r, g, b, _ := c.RGB()

		return append(params, 38, 2, int(r), int(g), int(b))
	case style.ColorKindDefault:
		return params
	}

	return params
}

// appendBGColor appends background color SGR parameters.
func appendBGColor(params []int, c style.Color) []int {
	switch c.Kind() {
	case style.ColorKindBasic:
		idx, _ := c.BasicIndex()
		if idx <= 7 {
			return append(params, 40+int(idx))
		}

		return append(params, 100+int(idx-8))
	case style.ColorKindIndexed:
		idx, _ := c.Index()

		return append(params, 48, 5, int(idx))
	case style.ColorKindRGB:
		r, g, b, _ := c.RGB()

		return append(params, 48, 2, int(r), int(g), int(b))
	case style.ColorKindDefault:
		return params
	}

	return params
}

// appendULColor appends the SGR 58 underline color as one colon-separated
// parameter, so a terminal that doesn't know 58 skips all of it.
func appendULColor(sub []string, c style.Color) []string {
	switch c.Kind() {
	case style.ColorKindBasic:
		idx, _ := c.BasicIndex()

		return append(sub, fmt.Sprintf("58:5:%d", idx))
	case style.ColorKindIndexed:
		idx, _ := c.Index()

		return append(sub, fmt.Sprintf("58:5:%d", idx))
	case style.ColorKindRGB:
		r, g, b, _ := c.RGB()

		return append(sub, fmt.Sprintf("58:2::%d:%d:%d", r, g, b))
	case style.ColorKindDefault:
		return sub
	}

	return sub
}

// emitSGRParams writes the SGR escape sequence with parameters, then the
// parameters in sub, which have colon subparameters.
func emitSGRParams(w *bufio.Writer, params []int, sub ...string) error {
	if _, err := w.WriteString("\x1b["); err != nil {
		return err
	}

	for i, p := range params {
		if i > 0 {
			if _, err := w.WriteString(";"); err != nil {
				return err
			}
		}

		if _, err := fmt.Fprintf(w, "%d", p); err != nil {
			return err
		}
	}

	for _, p := range sub {
		if _, err := w.WriteString(";" + p); err != nil {
			return err
		}
	}

	_, err := w.WriteString("m")

	return err
}

// ClearScreen emits the ANSI escape sequence to clear the entire screen.
func (f *ANSIFlusher) ClearScreen() error {
	_, err := f.w.WriteString("\x1b[2J")
	if err != nil {
		return err
	}
	// Move cursor to home
	_, err = f.w.WriteString("\x1b[H")
	f.curX = 0
	f.curY = 0

	return err
}

// HideCursor hides the cursor.
func (f *ANSIFlusher) HideCursor() error {
	_, err := f.w.WriteString("\x1b[?25l")

	return err
}

// ShowCursor shows the cursor.
func (f *ANSIFlusher) ShowCursor() error {
	_, err := f.w.WriteString("\x1b[?25h")

	return err
}

// ParkBottom moves the cursor to column 1 of row (1-based) and erases that
// whole line with EL — with SGR reset beforehand, background-color erase
// fills it with the terminal default background. Intended for teardown: the
// next writer (a shell's job-control notice after a suspend, or the app's
// exit message) lands at the start of a clean, predictably-placed line
// instead of wherever the last frame left the cursor. Absolute positioning
// by design, so the flusher's tracked position is irrelevant; tracking is
// reset to match.
func (f *ANSIFlusher) ParkBottom(row int) error {
	if _, err := fmt.Fprintf(f.w, "\x1b[%d;1H\x1b[K", row); err != nil {
		return err
	}

	f.curX = 0
	f.curY = row - 1
	f.relative = false

	return nil
}

// Flush drains both the flusher and any buffered output writer.
func (f *ANSIFlusher) Flush() error {
	err := f.w.Flush()
	if err == nil && f.flushOutput != nil {
		err = f.flushOutput()
	}
	if err != nil && f.shapePending {
		f.shapeParam = -1
	}
	f.shapePending = false
	return err
}

func (f *ANSIFlusher) moveCursorTo(y, x int) error {
	if f.curX == x && f.curY == y {
		return nil
	}

	if f.relative {
		return f.moveCursorRelative(y, x)
	}

	_, err := fmt.Fprintf(f.w, "\x1b[%d;%dH", y+1, x+1)
	if err != nil {
		return err
	}

	f.curX = x
	f.curY = y

	return nil
}

// moveCursorRelative emits relative moves to go from (curX, curY) to (x, y)
// without leaving the inline region. Uses CR + CUU/CUD + CUF from col 0 so
// horizontal position is unambiguous across terminal widths.
func (f *ANSIFlusher) moveCursorRelative(y, x int) error {
	if _, err := f.w.WriteString("\r"); err != nil {
		return err
	}

	dy := y - f.curY
	switch {
	case dy > 0:
		if _, err := fmt.Fprintf(f.w, "\x1b[%dB", dy); err != nil {
			return err
		}
	case dy < 0:
		if _, err := fmt.Fprintf(f.w, "\x1b[%dA", -dy); err != nil {
			return err
		}
	}

	if x > 0 {
		if _, err := fmt.Fprintf(f.w, "\x1b[%dC", x); err != nil {
			return err
		}
	}

	f.curX = x
	f.curY = y

	return nil
}

func (f *ANSIFlusher) emitSGR(s style.Style) error {
	params := []int{0}

	// Special case: if truly empty style, emit reset
	if s == (style.Style{}) {
		return emitSGRParams(f.w, []int{0})
	}

	if f.capability != nil {
		s.FG = s.FG.Resolve(*f.capability)
		s.BG = s.BG.Resolve(*f.capability)
		s.UL = s.UL.Resolve(*f.capability)
	}

	// Foreground color
	if s.FG.IsDefault() {
		params = append(params, 39) // Explicit default foreground color
	} else {
		params = appendFGColor(params, s.FG)
	}

	// Background color
	if s.BG.IsDefault() {
		params = append(params, 49) // Explicit default background color
	} else {
		params = appendBGColor(params, s.BG)
	}

	// Attributes (1=bold, 2=dim, 3=italic, 4=underline, 5=blink, 7=reverse,
	// 9=strikethrough). Underline shapes are 4:2 to 4:5, in UnderlineStyle order.
	if s.Attr&style.AttrBold != 0 {
		params = append(params, 1)
	}

	if s.Attr&style.AttrDim != 0 {
		params = append(params, 2)
	}

	if s.Attr&style.AttrItalic != 0 {
		params = append(params, 3)
	}

	var sub []string

	if s.Attr&style.AttrUnderline != 0 {
		if s.Underline != style.UnderlineSingle && s.Underline <= style.UnderlineDashed && f.styledUnderline {
			sub = append(sub, "4:"+strconv.Itoa(int(s.Underline)+1))
		} else {
			params = append(params, 4)
		}

		if f.underlineColor {
			sub = appendULColor(sub, s.UL)
		}
	}

	if s.Attr&style.AttrBlink != 0 {
		params = append(params, 5)
	}

	if s.Attr&style.AttrReverse != 0 {
		params = append(params, 7)
	}

	if s.Attr&style.AttrStrikethrough != 0 {
		params = append(params, 9)
	}

	return emitSGRParams(f.w, params, sub...)
}

func (f *ANSIFlusher) Raw(y, x int, s string) error {
	if err := f.moveCursorTo(y, x); err != nil {
		return err
	}
	// Raw graphics can move the terminal cursor without updating the flusher.
	// Save and restore it so relative inline positioning keeps its anchor too.
	if _, err := f.w.WriteString("\x1b7" + s + "\x1b8"); err != nil {
		return err
	}
	return f.w.Flush()
}

// decscusr returns the DECSCUSR (CSI Ps SP q) parameter for a shape: odd
// numbers blink, and 0 requests a terminal-specific reset.
func decscusr(shape backend.CursorShape, blink bool) int {
	var n int
	switch shape {
	case backend.CursorBlock:
		n = 2
	case backend.CursorUnderline:
		n = 4
	case backend.CursorBar:
		n = 6
	default:
		return 0
	}
	if blink {
		n--
	}
	return n
}

// SetCursorShape queues DECSCUSR when the shape changes. An app that never
// asks for a shape sends nothing, and neither does a terminal without
// DECSCUSR, which keeps its own cursor.
func (f *ANSIFlusher) SetCursorShape(shape backend.CursorShape, blink bool) error {
	if !f.cursorShapes {
		return nil
	}

	param := decscusr(shape, blink)
	if param == f.shapeParam {
		return nil
	}
	wire := param
	if param == 0 {
		wire = f.shapeReset
	}
	if _, err := fmt.Fprintf(f.w, "\x1b[%d q", wire); err != nil {
		return err
	}
	f.shapeParam = param
	f.shapePending = true
	return nil
}

// ResetCursorShape queues a best-effort reset if the cursor shape was changed.
// Call it before handing the terminal to someone else.
func (f *ANSIFlusher) ResetCursorShape() error {
	return f.SetCursorShape(backend.CursorDefault, false)
}

// PresentCursor restores the insertion point after cell and raw output.
func (f *ANSIFlusher) PresentCursor(cursor backend.Cursor) error {
	if cursor.Visible {
		if err := f.moveCursorTo(cursor.Position.Y, cursor.Position.X); err != nil {
			return err
		}
		if err := f.SetCursorShape(cursor.Shape, cursor.Blink); err != nil {
			return err
		}
		if err := f.ShowCursor(); err != nil {
			return err
		}
	} else if err := f.HideCursor(); err != nil {
		return err
	}
	return f.Flush()
}
