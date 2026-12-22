package render

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"

	"github.com/losinggeneration/rovel/style"
)

func TestANSIFlusher_New(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	if f.w == nil {
		t.Error("NewANSIFlusher() w is nil")
	}

	if f.curX != 0 || f.curY != 0 {
		t.Errorf("NewANSIFlusher() cursor = (%d,%d), want (0,0)", f.curX, f.curY)
	}

	if f.hasStyle {
		t.Error("NewANSIFlusher() hasStyle should be false")
	}
}

func TestANSIFlusher_moveCursorTo_NoOp(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)
	f.curX = 5
	f.curY = 3

	err := f.moveCursorTo(3, 5)
	if err != nil {
		t.Errorf("moveCursorTo() unexpected error: %v", err)
	}

	if buf.Len() != 0 {
		t.Errorf("moveCursorTo() with same position wrote %d bytes, want 0", buf.Len())
	}

	if f.curX != 5 || f.curY != 3 {
		t.Errorf("moveCursorTo() unchanged cursor = (%d,%d), want (5,3)", f.curX, f.curY)
	}
}

func TestANSIFlusher_moveCursorTo_Moves(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	err := f.moveCursorTo(2, 5)
	if err != nil {
		t.Errorf("moveCursorTo() unexpected error: %v", err)
	}

	if err := f.w.Flush(); err != nil {
		t.Errorf("Flush() unexpected error: %v", err)
	}

	expected := "\x1b[3;6H" // ANSI: row 3, col 6 (1-indexed)
	if got := buf.String(); got != expected {
		t.Errorf("moveCursorTo() = %q, want %q", got, expected)
	}

	if f.curX != 5 || f.curY != 2 {
		t.Errorf("moveCursorTo() cursor = (%d,%d), want (5,2)", f.curX, f.curY)
	}
}

func TestANSIFlusher_emitSGR_Default(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	err := f.emitSGR(style.Style{})
	if err != nil {
		t.Errorf("emitSGR() unexpected error: %v", err)
	}

	if err := f.w.Flush(); err != nil {
		t.Errorf("Flush() unexpected error: %v", err)
	}
	// Default style only emits reset
	expected := "\x1b[0m"
	if got := buf.String(); got != expected {
		t.Errorf("emitSGR() default = %q, want %q", got, expected)
	}
}

func TestANSIFlusher_emitSGR_BasicColors(t *testing.T) {
	tests := []struct {
		name     string
		fg       style.Color
		bg       style.Color
		expected string
	}{
		{
			name:     "red foreground",
			fg:       style.ColorRed,
			expected: "\x1b[0;31;49m",
		},
		{
			name:     "blue foreground",
			fg:       style.ColorBlue,
			expected: "\x1b[0;34;49m",
		},
		{
			name:     "green background",
			bg:       style.ColorGreen,
			expected: "\x1b[0;39;42m",
		},
		{
			name:     "red on blue",
			fg:       style.ColorRed,
			bg:       style.ColorBlue,
			expected: "\x1b[0;31;44m",
		},
		{
			name:     "white fg yellow bg",
			fg:       style.ColorWhite,
			bg:       style.ColorYellow,
			expected: "\x1b[0;37;43m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			f := NewANSIFlusher(&buf)

			err := f.emitSGR(style.Style{FG: tt.fg, BG: tt.bg})
			if err != nil {
				t.Errorf("emitSGR() unexpected error: %v", err)
			}

			if err := f.w.Flush(); err != nil {
				t.Errorf("Flush() unexpected error: %v", err)
			}

			if got := buf.String(); got != tt.expected {
				t.Errorf("emitSGR() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestANSIFlusher_emitSGR_BrightColors(t *testing.T) {
	tests := []struct {
		name     string
		fg       style.Color
		bg       style.Color
		expected string
	}{
		{
			name:     "bright red foreground",
			fg:       style.ColorBrightRed,
			expected: "\x1b[0;91;49m",
		},
		{
			name:     "bright blue foreground",
			fg:       style.ColorBrightBlue,
			expected: "\x1b[0;94;49m",
		},
		{
			name:     "bright green background",
			bg:       style.ColorBrightGreen,
			expected: "\x1b[0;39;102m",
		},
		{
			name:     "bright red on bright blue",
			fg:       style.ColorBrightRed,
			bg:       style.ColorBrightBlue,
			expected: "\x1b[0;91;104m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			f := NewANSIFlusher(&buf)

			err := f.emitSGR(style.Style{FG: tt.fg, BG: tt.bg})
			if err != nil {
				t.Errorf("emitSGR() unexpected error: %v", err)
			}

			if err := f.w.Flush(); err != nil {
				t.Errorf("Flush() unexpected error: %v", err)
			}

			if got := buf.String(); got != tt.expected {
				t.Errorf("emitSGR() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestANSIFlusher_emitSGR_IndexedColor(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	// ColorIndex(232) (first grayscale in 256-color range)
	err := f.emitSGR(style.Style{FG: style.ColorIndex(232)})
	if err != nil {
		t.Errorf("emitSGR() unexpected error: %v", err)
	}

	if err := f.w.Flush(); err != nil {
		t.Errorf("Flush() unexpected error: %v", err)
	}

	expected := "\x1b[0;38;5;232;49m"
	if got := buf.String(); got != expected {
		t.Errorf("emitSGR() 256-color = %q, want %q", got, expected)
	}
}

func TestANSIFlusher_emitSGR_Attributes(t *testing.T) {
	tests := []struct {
		name     string
		attr     style.AttrMask
		expected string
	}{
		{
			name:     "bold",
			attr:     style.AttrBold,
			expected: "\x1b[0;39;49;1m",
		},
		{
			name:     "dim",
			attr:     style.AttrDim,
			expected: "\x1b[0;39;49;2m",
		},
		{
			name:     "italic",
			attr:     style.AttrItalic,
			expected: "\x1b[0;39;49;3m",
		},
		{
			name:     "underline",
			attr:     style.AttrUnderline,
			expected: "\x1b[0;39;49;4m",
		},
		{
			name:     "blink",
			attr:     style.AttrBlink,
			expected: "\x1b[0;39;49;5m",
		},
		{
			name:     "reverse",
			attr:     style.AttrReverse,
			expected: "\x1b[0;39;49;7m",
		},
		{
			name:     "bold underline",
			attr:     style.AttrBold | style.AttrUnderline,
			expected: "\x1b[0;39;49;1;4m",
		},
		{
			name:     "all attributes",
			attr:     style.AttrBold | style.AttrDim | style.AttrItalic | style.AttrUnderline | style.AttrBlink | style.AttrReverse,
			expected: "\x1b[0;39;49;1;2;3;4;5;7m",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			f := NewANSIFlusher(&buf)

			err := f.emitSGR(style.Style{Attr: tt.attr})
			if err != nil {
				t.Errorf("emitSGR() unexpected error: %v", err)
			}

			if err := f.w.Flush(); err != nil {
				t.Errorf("Flush() unexpected error: %v", err)
			}

			if got := buf.String(); got != tt.expected {
				t.Errorf("emitSGR() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestANSIFlusher_emitSGR_TrueColor(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	// RGB(1, 2, 3) - distinct RGB values
	err := f.emitSGR(style.Style{FG: style.ColorRGB(1, 2, 3)})
	if err != nil {
		t.Errorf("emitSGR() unexpected error: %v", err)
	}

	if err := f.w.Flush(); err != nil {
		t.Errorf("Flush() unexpected error: %v", err)
	}

	expected := "\x1b[0;38;2;1;2;3;49m"
	if got := buf.String(); got != expected {
		t.Errorf("emitSGR() truecolor = %q, want %q", got, expected)
	}
}

func TestANSIFlusher_emitSGR_Complete(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	style := style.Style{
		FG:   style.ColorRed,
		BG:   style.ColorBlue,
		Attr: style.AttrBold | style.AttrUnderline,
	}

	err := f.emitSGR(style)
	if err != nil {
		t.Errorf("emitSGR() unexpected error: %v", err)
	}

	if err := f.w.Flush(); err != nil {
		t.Errorf("Flush() unexpected error: %v", err)
	}
	// Note: order is FG, BG, then attributes
	expected := "\x1b[0;31;44;1;4m"
	if got := buf.String(); got != expected {
		t.Errorf("emitSGR() = %q, want %q", got, expected)
	}
}

func TestANSIFlusher_FlushRuns_Simple(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	back := NewBuffer(10, 5)
	front := NewBuffer(10, 5)

	*back.At(2, 1) = Cell{R: 'X', Style: style.Style{FG: style.ColorRed}}
	*front.At(2, 1) = Cell{R: 'A'} // different

	runs := []Run{{Y: 1, X0: 2, X1: 3}}

	err := f.FlushRuns(back, front, runs)
	if err != nil {
		t.Errorf("FlushRuns() unexpected error: %v", err)
	}
	// Should have cursor movement + SGR + rune
	output := buf.String()
	if len(output) == 0 {
		t.Error("FlushRuns() produced no output")
	}
}

func TestANSIFlusher_FlushRuns_StyleChanges(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	back := NewBuffer(10, 5)
	front := NewBuffer(10, 5)

	*back.At(2, 1) = Cell{R: 'A', Style: style.Style{FG: style.ColorRed}}
	*back.At(3, 1) = Cell{R: 'B', Style: style.Style{FG: style.ColorBlue}}
	*front.At(2, 1) = Cell{R: 'X'}
	*front.At(3, 1) = Cell{R: 'Y'}

	runs := []Run{{Y: 1, X0: 2, X1: 4}}

	err := f.FlushRuns(back, front, runs)
	if err != nil {
		t.Errorf("FlushRuns() unexpected error: %v", err)
	}

	output := buf.String()
	// Should contain two different SGR sequences for red and blue
	if len(output) == 0 {
		t.Error("FlushRuns() produced no output")
	}
}

func TestANSIFlusher_FlushRuns_WideChar(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	back := NewBuffer(10, 5)
	front := NewBuffer(10, 5)

	// Wide character at position 2
	*back.At(2, 1) = Cell{R: '日', Wide: true, Style: style.Style{FG: style.ColorRed}}
	*back.At(3, 1) = Cell{R: 0, WideCont: true, Style: style.Style{FG: style.ColorRed}}
	*front.At(2, 1) = Cell{R: 'A'}
	*front.At(3, 1) = Cell{R: ' '}

	runs := []Run{{Y: 1, X0: 2, X1: 4}}

	err := f.FlushRuns(back, front, runs)
	if err != nil {
		t.Errorf("FlushRuns() unexpected error: %v", err)
	}
	// Cursor should advance by 2 after wide char
	if f.curX != 4 {
		t.Errorf("FlushRuns() cursor X = %d, want 4", f.curX)
	}
}

func TestANSIFlusher_FlushRuns_UpdatesFront(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)

	back := NewBuffer(10, 5)
	front := NewBuffer(10, 5)

	style := style.Style{FG: style.ColorRed, BG: style.ColorBlue}
	*back.At(2, 1) = Cell{R: 'X', Style: style, Wide: false, WideCont: false}
	*front.At(2, 1) = Cell{R: 'A'}

	runs := []Run{{Y: 1, X0: 2, X1: 3}}

	err := f.FlushRuns(back, front, runs)
	if err != nil {
		t.Errorf("FlushRuns() unexpected error: %v", err)
	}
	// Front buffer should now match back
	frontCell := *front.At(2, 1)
	if frontCell.R != 'X' || frontCell.Style != style {
		t.Errorf("FlushRuns() front buffer not updated, got %+v", frontCell)
	}
}

func TestAppendFGColor(t *testing.T) {
	tests := []struct {
		name     string
		color    style.Color
		expected []int
	}{
		{"default", style.ColorDefault, []int{}},
		{"black", style.ColorBlack, []int{30}},
		{"red", style.ColorRed, []int{31}},
		{"green", style.ColorGreen, []int{32}},
		{"yellow", style.ColorYellow, []int{33}},
		{"blue", style.ColorBlue, []int{34}},
		{"magenta", style.ColorMagenta, []int{35}},
		{"cyan", style.ColorCyan, []int{36}},
		{"white", style.ColorWhite, []int{37}},
		{"bright black", style.ColorBrightBlack, []int{90}},
		{"bright red", style.ColorBrightRed, []int{91}},
		{"bright white", style.ColorBrightWhite, []int{97}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := []int{}

			result := appendFGColor(params, tt.color)
			if len(result) != len(tt.expected) {
				t.Errorf("appendFGColor() = %v, want %v", result, tt.expected)
			} else {
				for i := range result {
					if result[i] != tt.expected[i] {
						t.Errorf("appendFGColor()[%d] = %d, want %d", i, result[i], tt.expected[i])
					}
				}
			}
		})
	}
}

func TestAppendBGColor(t *testing.T) {
	tests := []struct {
		name     string
		color    style.Color
		expected []int
	}{
		{"default", style.ColorDefault, []int{}},
		{"black", style.ColorBlack, []int{40}},
		{"red", style.ColorRed, []int{41}},
		{"green", style.ColorGreen, []int{42}},
		{"yellow", style.ColorYellow, []int{43}},
		{"blue", style.ColorBlue, []int{44}},
		{"magenta", style.ColorMagenta, []int{45}},
		{"cyan", style.ColorCyan, []int{46}},
		{"white", style.ColorWhite, []int{47}},
		{"bright black", style.ColorBrightBlack, []int{100}},
		{"bright red", style.ColorBrightRed, []int{101}},
		{"bright white", style.ColorBrightWhite, []int{107}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := []int{}

			result := appendBGColor(params, tt.color)
			if len(result) != len(tt.expected) {
				t.Errorf("appendBGColor() = %v, want %v", result, tt.expected)
			} else {
				for i := range result {
					if result[i] != tt.expected[i] {
						t.Errorf("appendBGColor()[%d] = %d, want %d", i, result[i], tt.expected[i])
					}
				}
			}
		})
	}
}

func TestEmitSGRParams(t *testing.T) {
	tests := []struct {
		name     string
		params   []int
		expected string
	}{
		{"single", []int{31}, "\x1b[31m"},
		{"two", []int{31, 44}, "\x1b[31;44m"},
		{"multiple", []int{1, 31, 44}, "\x1b[1;31;44m"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			w := bufio.NewWriter(&buf)

			err := emitSGRParams(w, tt.params)
			if err := w.Flush(); err != nil {
				t.Errorf("Flush() unexpected error: %v", err)
			}

			if err != nil {
				t.Errorf("emitSGRParams() unexpected error: %v", err)
			}

			if got := buf.String(); got != tt.expected {
				t.Errorf("emitSGRParams() = %q, want %q", got, tt.expected)
			}
		})
	}
}

// ParkBottom erases a full row to the terminal default background and parks
// the cursor at its first column, for teardown. The erase must be a plain
// EL (background color erase), which uses the default background only when
// SGR has been reset first — callers own that ordering.
func TestANSIFlusher_ParkBottom(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)
	f.curX = 7
	f.curY = 2
	f.relative = true

	if err := f.ParkBottom(24); err != nil {
		t.Fatalf("ParkBottom() error: %v", err)
	}

	if err := f.Flush(); err != nil {
		t.Fatalf("Flush() error: %v", err)
	}

	want := "\x1b[24;1H\x1b[K"
	if buf.String() != want {
		t.Errorf("ParkBottom(24) wrote %q, want %q", buf.String(), want)
	}

	if f.curX != 0 || f.curY != 23 || f.relative {
		t.Errorf("ParkBottom() tracking = (%d,%d) relative=%v, want (0,23) relative=false", f.curX, f.curY, f.relative)
	}
}

func TestRawPreservesTrackedCursorForInlineAndAbsoluteFrames(t *testing.T) {
	for _, relative := range []bool{false, true} {
		var buf bytes.Buffer
		f := NewANSIFlusher(&buf)
		f.SetRelative(relative)
		if err := f.Raw(1, 3, "raw\x1b[2B"); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(buf.Bytes(), []byte("\x1b7raw\x1b[2B\x1b8")) {
			t.Fatalf("raw output=%q", buf.String())
		}
		if f.curX != 3 || f.curY != 1 {
			t.Fatalf("tracked cursor=(%d,%d)", f.curX, f.curY)
		}
		if err := f.PresentCursor(backend.Cursor{Position: geom.Point{X: 3, Y: 1}, Visible: true}); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(buf.Bytes(), []byte("\x1b8\x1b[?25h")) {
			t.Fatalf("cursor moved after restored raw output: %q", buf.String())
		}
	}
}

func TestGraphemeDiffAndANSIOutput(t *testing.T) {
	back, front := NewBuffer(6, 1), NewBuffer(6, 1)
	back.Clear(Cell{R: ' '})
	front.Clear(Cell{R: ' '})
	p := NewPainter(back, geom.Rect{W: 6, H: 1}, style.Style{})
	dmg := NewDamage(6, 1)
	dmg.AddRect(geom.Rect{W: 6, H: 1})
	var output bytes.Buffer
	f := NewANSIFlusher(&output)
	for _, s := range []string{"👩‍💻", "👩‍🔬", "♥️", "a\u0301\u0327", "日", "x"} {
		p.Fill(geom.Rect{W: 6, H: 1}, ' ', style.Style{})
		p.Text(0, 0, s, style.Style{})
		runs := DiffRuns(back, front, dmg)
		if len(runs) == 0 {
			t.Fatalf("no diff for %q", s)
		}
		output.Reset()
		if err := f.FlushRuns(back, front, runs); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(output.Bytes(), []byte(s)) {
			t.Fatalf("output lost grapheme %q: %q", s, output.String())
		}
		if len(DiffRuns(back, front, dmg)) != 0 {
			t.Fatalf("unchanged %q still differs", s)
		}
		p.Text(0, 0, s, style.Style{})
		if len(DiffRuns(back, front, dmg)) != 0 {
			t.Fatalf("repainting %q changed cells", s)
		}
		for x := range back.W {
			if *back.At(x, 0) != *front.At(x, 0) {
				t.Fatalf("stale cell %d", x)
			}
		}
	}
	if back.At(1, 0).WideCont || back.At(1, 0).Text() != " " {
		t.Fatal("stale continuation after narrow replacement")
	}
}

// TestANSIFlusher_ShiftedGraphemesTerminal exercises terminal state across
// frames; checking emitted bytes alone cannot catch wide-cell overlap erasure.
func TestANSIFlusher_ShiftedGraphemesTerminal(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	socket := filepath.Join(t.TempDir(), "tmux.sock")
	tmux := func(args ...string) []byte {
		t.Helper()
		output, err := exec.Command("tmux", append([]string{"-f", "/dev/null", "-S", socket}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("tmux %v: %v: %s", args, err, output)
		}
		return output
	}
	tmux("new-session", "-d", "-s", "render", "-x", "60", "-y", "5", "sleep 300")
	t.Cleanup(func() {
		if output, err := exec.Command("tmux", "-S", socket, "kill-server").CombinedOutput(); err != nil {
			t.Errorf("stop tmux: %v: %s", err, output)
		}
	})
	tty := strings.TrimSpace(string(tmux("display-message", "-p", "-t", "render", "#{pane_tty}")))
	terminal, err := os.OpenFile(tty, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = terminal.Close() }()
	back, front := NewBuffer(40, 1), NewBuffer(40, 1)
	front.Clear(Cell{R: ' '})
	painter := NewPainter(back, geom.Rect{W: 40, H: 1}, style.Style{})
	damage := NewDamage(40, 1)
	damage.AddRect(geom.Rect{W: 40, H: 1})
	var output bytes.Buffer
	flusher := NewANSIFlusher(&output)
	for step, line := range []string{"ASCII 日 👩‍💻 ♥️ á", "nASCII 日 👩‍💻 ♥️ á", "ASCII 日 👩‍💻 ♥️ á"} {
		back.Clear(Cell{R: ' '})
		painter.Text(0, 0, line, style.Style{})
		output.Reset()
		if err := flusher.FlushRuns(back, front, DiffRuns(back, front, damage)); err != nil {
			t.Fatal(err)
		}
		// Save/restore the terminal cursor around the marker so the next frame sees
		// exactly the cursor position left by FlushRuns, not by test instrumentation.
		marker := fmt.Sprintf("STEP %d", step)
		if _, err := terminal.Write(append(output.Bytes(), []byte("\x1b7\x1b[3;1H"+marker+"\x1b8")...)); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			capture := string(tmux("capture-pane", "-p", "-t", "render"))
			if strings.Contains(capture, marker) {
				row := strings.Split(capture, "\n")[0]
				if row != line {
					t.Fatalf("step %d: terminal row=%q want=%q; ANSI=%q", step, row, line, output.String())
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("terminal did not process step %d", step)
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestANSIFlusher_EraseOnlyDisplacedWideCells(t *testing.T) {
	for _, tc := range []struct {
		old, next string
		erase     bool
	}{{"plain", "other", false}, {"♥️", "👩‍💻", false}, {"♥️!", " ♥️", true}, {" ♥️", "♥️!", true}, {"日", "x", true}} {
		back, front := NewBuffer(8, 1), NewBuffer(8, 1)
		back.Clear(Cell{R: ' '})
		front.Clear(Cell{R: ' '})
		NewPainter(front, geom.Rect{W: 8, H: 1}, style.Style{}).Text(0, 0, tc.old, style.Style{})
		NewPainter(back, geom.Rect{W: 8, H: 1}, style.Style{}).Text(0, 0, tc.next, style.Style{})
		damage := NewDamage(8, 1)
		damage.AddRect(geom.Rect{W: 8, H: 1})
		var out bytes.Buffer
		if err := NewANSIFlusher(&out).FlushRuns(back, front, DiffRuns(back, front, damage)); err != nil {
			t.Fatal(err)
		}
		if erased := strings.Contains(out.String(), "X"); erased != tc.erase {
			t.Errorf("%q -> %q: erase=%v output=%q", tc.old, tc.next, erased, out.String())
		}
		for x := range back.W {
			if *back.At(x, 0) != *front.At(x, 0) {
				t.Fatalf("front mismatch at %d", x)
			}
		}
	}
}

func TestDecscusr(t *testing.T) {
	tests := []struct {
		name  string
		shape backend.CursorShape
		blink bool
		want  int
	}{
		{name: "terminal default", shape: backend.CursorDefault, want: 0},
		{name: "default ignores blink", shape: backend.CursorDefault, blink: true, want: 0},
		{name: "blinking block", shape: backend.CursorBlock, blink: true, want: 1},
		{name: "steady block", shape: backend.CursorBlock, want: 2},
		{name: "blinking underline", shape: backend.CursorUnderline, blink: true, want: 3},
		{name: "steady underline", shape: backend.CursorUnderline, want: 4},
		{name: "blinking bar", shape: backend.CursorBar, blink: true, want: 5},
		{name: "steady bar", shape: backend.CursorBar, want: 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := decscusr(tt.shape, tt.blink); got != tt.want {
				t.Errorf("decscusr(%d, %v) = %d, want %d", tt.shape, tt.blink, got, tt.want)
			}
		})
	}
}

var decscusrPattern = regexp.MustCompile(`\x1b\[\d q`)

// PresentCursor sends DECSCUSR only when the shape changes, and never for an
// app that keeps the terminal's own shape.
func TestPresentCursorShape(t *testing.T) {
	t.Setenv("XTERM_VERSION", "")
	at := geom.Point{X: 1, Y: 1}
	tests := []struct {
		name    string
		cursors []backend.Cursor
		want    []string // what each PresentCursor sends with DECSCUSR, or ""
	}{
		{
			name:    "terminal default sends nothing",
			cursors: []backend.Cursor{{Position: at, Visible: true}, {Position: at, Visible: true, Blink: true}},
			want:    []string{"", ""},
		},
		{
			name: "a shape is sent once",
			cursors: []backend.Cursor{
				{Position: at, Visible: true, Shape: backend.CursorBar},
				{Position: at, Visible: true, Shape: backend.CursorBar},
				{Position: at, Visible: true, Shape: backend.CursorBar, Blink: true},
			},
			want: []string{"\x1b[6 q", "", "\x1b[5 q"},
		},
		{
			name: "back to the terminal default",
			cursors: []backend.Cursor{
				{Position: at, Visible: true, Shape: backend.CursorBlock},
				{Position: at, Visible: true},
			},
			want: []string{"\x1b[2 q", "\x1b[0 q"},
		},
		{
			name: "a hidden cursor keeps the shape",
			cursors: []backend.Cursor{
				{Position: at, Visible: true, Shape: backend.CursorUnderline},
				{},
				{Position: at, Visible: true, Shape: backend.CursorUnderline},
			},
			want: []string{"\x1b[4 q", "", ""},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			f := NewANSIFlusher(&buf)
			for i, c := range tt.cursors {
				buf.Reset()
				if err := f.PresentCursor(c); err != nil {
					t.Fatal(err)
				}
				if err := f.Flush(); err != nil {
					t.Fatal(err)
				}
				got := decscusrPattern.FindString(buf.String())
				if got != tt.want[i] {
					t.Errorf("cursor %d sent %q, want %q (all: %q)", i, got, tt.want[i], buf.String())
				}
			}
		})
	}
}

func TestResetCursorShape(t *testing.T) {
	t.Setenv("XTERM_VERSION", "")
	var buf bytes.Buffer
	f := NewANSIFlusher(&buf)
	if err := f.ResetCursorShape(); err != nil {
		t.Fatal(err)
	}
	if err := f.Flush(); err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("reset without a shape sent %q", buf.String())
	}
	if err := f.SetCursorShape(backend.CursorBar, false); err != nil {
		t.Fatal(err)
	}
	if err := f.ResetCursorShape(); err != nil {
		t.Fatal(err)
	}
	if err := f.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "\x1b[6 q\x1b[0 q" {
		t.Fatalf("sent %q", got)
	}
	// After the reset, the shape is sent again, as after a resume.
	buf.Reset()
	if err := f.SetCursorShape(backend.CursorBar, false); err != nil {
		t.Fatal(err)
	}
	if err := f.Flush(); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "\x1b[6 q" {
		t.Fatalf("after the reset sent %q", got)
	}
}
