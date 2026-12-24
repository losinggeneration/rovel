package render

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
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

// tmuxPane starts a private tmux server and returns a writer for its pane's
// tty and a function that runs tmux commands against it.
func tmuxPane(t *testing.T) (*os.File, func(args ...string) []byte) {
	t.Helper()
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
	t.Cleanup(func() { _ = terminal.Close() })
	return terminal, tmux
}

// TestANSIFlusher_UnderlineTerminal checks that a terminal parses the styles
// as sent. capture-pane -e writes back the SGR state tmux holds per cell.
func TestANSIFlusher_UnderlineTerminal(t *testing.T) {
	terminal, tmux := tmuxPane(t)
	green := style.Style{FG: style.ColorGreen}
	red := style.ColorRGB(255, 0, 0)

	tests := []struct {
		name   string
		styled bool
		s      style.Style
		want   string // tmux's SGR for the cell, after the reset
	}{
		{"strikethrough", false, green.WithAttr(style.AttrStrikethrough), "\x1b[9m\x1b[32m"},
		{"curly red", true, green.WithUnderline(style.UnderlineCurly).WithUnderlineColor(red), "\x1b[4:3m\x1b[32m\x1b[58;2;255;0;0m"},
		{"double", true, green.WithUnderline(style.UnderlineDouble), "\x1b[4:2m\x1b[32m"},
		{"dotted", true, green.WithUnderline(style.UnderlineDotted), "\x1b[4:4m\x1b[32m"},
		{"dashed 256", true, green.WithUnderline(style.UnderlineDashed).WithUnderlineColor(style.ColorIndex(196)), "\x1b[4:5m\x1b[32m\x1b[58;5;196m"},
		{"fallback", false, green.WithUnderline(style.UnderlineCurly).WithUnderlineColor(red), "\x1b[4m\x1b[32m"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			flusher := NewANSIFlusher(&output)
			flusher.SetStyledUnderline(tt.styled, tt.styled)
			back, front := NewBuffer(1, 1), NewBuffer(1, 1)
			*back.At(0, 0) = Cell{R: 'x', Style: tt.s}
			damage := NewDamage(1, 1)
			damage.AddRect(geom.Rect{W: 1, H: 1})
			if err := flusher.FlushRuns(back, front, DiffRuns(back, front, damage)); err != nil {
				t.Fatal(err)
			}
			if _, err := terminal.Write(append([]byte("\x1b[H\x1b[2J"), append(output.Bytes(), "\x1b[0m"+tt.name...)...)); err != nil {
				t.Fatal(err)
			}

			deadline := time.Now().Add(2 * time.Second)
			for {
				row := strings.Split(string(tmux("capture-pane", "-p", "-e", "-t", "render")), "\n")[0]
				if strings.HasSuffix(row, tt.name) {
					if want := tt.want + "x\x1b[0m" + tt.name; row != want {
						t.Fatalf("terminal row = %q, want %q; ANSI=%q", row, want, output.String())
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("terminal did not show %q", tt.name)
				}
				time.Sleep(time.Millisecond)
			}
		})
	}
}

// TestANSIFlusher_ShiftedGraphemesTerminal exercises terminal state across
// frames; checking emitted bytes alone cannot catch wide-cell overlap erasure.
func TestANSIFlusher_ShiftedGraphemesTerminal(t *testing.T) {
	terminal, tmux := tmuxPane(t)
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
	t.Setenv("ROVEL_CURSOR_SHAPE", "1")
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
	t.Setenv("ROVEL_CURSOR_SHAPE", "1")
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

func TestANSIFlusher_emitSGR_Underline(t *testing.T) {
	green := style.Style{FG: style.ColorGreen}
	red := style.ColorRGB(255, 0, 0)

	tests := []struct {
		name   string
		styled bool
		s      style.Style
		want   string
	}{
		{"strikethrough", false, style.Style{Attr: style.AttrStrikethrough}, "\x1b[0;39;49;9m"},
		{"single styled", true, green.WithUnderline(style.UnderlineSingle), "\x1b[0;32;49;4m"},
		{"double", true, green.WithUnderline(style.UnderlineDouble), "\x1b[0;32;49;4:2m"},
		{"curly", true, green.WithUnderline(style.UnderlineCurly), "\x1b[0;32;49;4:3m"},
		{"dotted", true, green.WithUnderline(style.UnderlineDotted), "\x1b[0;32;49;4:4m"},
		{"dashed", true, green.WithUnderline(style.UnderlineDashed), "\x1b[0;32;49;4:5m"},
		{"unknown shape is single", true, green.WithUnderline(style.UnderlineDashed + 1), "\x1b[0;32;49;4m"},
		{"curly red rgb", true, green.WithUnderline(style.UnderlineCurly).WithUnderlineColor(red), "\x1b[0;32;49;4:3;58:2::255:0:0m"},
		{"color 256", true, green.WithUnderline(style.UnderlineSingle).WithUnderlineColor(style.ColorIndex(196)), "\x1b[0;32;49;4;58:5:196m"},
		{"color 16", true, green.WithUnderline(style.UnderlineSingle).WithUnderlineColor(style.ColorBrightRed), "\x1b[0;32;49;4;58:5:9m"},
		{"color without underline", true, green.WithUnderlineColor(red), "\x1b[0;32;49m"},
		{"curly falls back to single", false, green.WithUnderline(style.UnderlineCurly).WithUnderlineColor(red), "\x1b[0;32;49;4m"},
		{"double falls back to single", false, green.WithUnderline(style.UnderlineDouble), "\x1b[0;32;49;4m"},
		{"strikethrough with curly", true, green.WithUnderline(style.UnderlineCurly).WithAttr(style.AttrStrikethrough), "\x1b[0;32;49;9;4:3m"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer

			f := NewANSIFlusher(&buf)
			f.SetStyledUnderline(tt.styled, tt.styled)

			if err := f.emitSGR(tt.s); err != nil {
				t.Fatalf("emitSGR() unexpected error: %v", err)
			}

			if err := f.w.Flush(); err != nil {
				t.Fatalf("Flush() unexpected error: %v", err)
			}

			if got := buf.String(); got != tt.want {
				t.Errorf("emitSGR() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStyledUnderlineFromEnv(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		wantOn    bool
		wantQuery bool
	}{
		{"override on", map[string]string{"ROVEL_STYLED_UNDERLINE": "1", "TERM": "linux"}, true, false},
		{"override off", map[string]string{"ROVEL_STYLED_UNDERLINE": "0", "TERM": "xterm-kitty"}, false, false},
		{"kitty", map[string]string{"TERM": "xterm-kitty"}, true, true},
		{"foot", map[string]string{"TERM": "foot-extra"}, true, true},
		{"wezterm program", map[string]string{"TERM": "xterm-256color", "TERM_PROGRAM": "WezTerm"}, true, true},
		{"vte new", map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "7600"}, true, true},
		{"vte old", map[string]string{"TERM": "xterm-256color", "VTE_VERSION": "5000"}, false, true},
		{"xterm", map[string]string{"TERM": "xterm-256color"}, false, true},
		{"tmux hides outer vte", map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/x,1,0", "VTE_VERSION": "7600"}, false, true},
		{"screen", map[string]string{"TERM": "screen-256color", "VTE_VERSION": "7600"}, false, true},
		{"linux console", map[string]string{"TERM": "linux"}, false, false},
		{"dumb", map[string]string{"TERM": "dumb"}, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, name := range []string{"ROVEL_STYLED_UNDERLINE", "TERM", "TERM_PROGRAM", "TMUX", "VTE_VERSION", "KONSOLE_VERSION"} {
				t.Setenv(name, tt.env[name])
				if _, ok := tt.env[name]; !ok {
					os.Unsetenv(name)
				}
			}

			on, query := styledUnderlineFromEnv()
			if on != tt.wantOn || query != tt.wantQuery {
				t.Errorf("styledUnderlineFromEnv() = %v, %v, want %v, %v", on, query, tt.wantOn, tt.wantQuery)
			}
		})
	}
}

func TestANSIFlusher_QueryUnderline(t *testing.T) {
	var buf bytes.Buffer

	f := NewANSIFlusher(&buf)
	f.queryUnderline = true

	if err := f.QueryUnderline(); err != nil {
		t.Fatalf("QueryUnderline() unexpected error: %v", err)
	}

	if err := f.Flush(); err != nil {
		t.Fatalf("Flush() unexpected error: %v", err)
	}

	if got, want := buf.String(), "\x1bP+q536d756c78\x1b\\\x1bP+q536574756c63\x1b\\"; got != want {
		t.Errorf("QueryUnderline() wrote %q, want %q", got, want)
	}
}

func TestANSIFlusher_TerminalReply(t *testing.T) {
	tests := []struct {
		name        string
		shapes      bool
		reply       string
		wantChanged bool
		wantShapes  bool
		wantColor   bool
	}{
		{"smulx found", false, "\x1bP1+r536d756c78=1b5b343a25703125646d\x1b\\", true, true, false},
		{"setulc found", false, "\x1bP1+r536574756C63=1b5b35383a323a3a\x1b\\", true, false, true},
		{"smulx missing", true, "\x1bP0+r536d756c78\x1b\\", true, false, true},
		{"both in one reply", false, "\x1bP1+r536d756c78=31;536574756c63=32\x1b\\", true, true, true},
		{"already known", true, "\x1bP1+r536d756c78=31\x1b\\", false, true, true},
		{"negative without a name", true, "\x1bP0+r\x1b\\", false, true, true},
		{"other capability", false, "\x1bP1+r524742=383a383a38\x1b\\", false, false, false},
		{"xtversion", false, "\x1bP>|kitty(0.40)\x1b\\", false, false, false},
		{"not dcs", false, "\x1b[?62;22c", false, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := NewANSIFlusher(io.Discard)
			f.SetStyledUnderline(tt.shapes, tt.shapes)
			f.hasStyle = true

			if got := f.TerminalReply(tt.reply); got != tt.wantChanged {
				t.Errorf("TerminalReply() = %v, want %v", got, tt.wantChanged)
			}

			if f.styledUnderline != tt.wantShapes || f.underlineColor != tt.wantColor {
				t.Errorf("shapes, color = %v, %v, want %v, %v", f.styledUnderline, f.underlineColor, tt.wantShapes, tt.wantColor)
			}

			if tt.wantChanged && f.hasStyle {
				t.Error("TerminalReply() changed the output but kept the tracked style")
			}
		})
	}
}

func TestANSIFlusher_ResolvesColorsToCapability(t *testing.T) {
	rgb := style.ColorRGB(200, 30, 40)
	in := style.Style{FG: rgb, BG: style.ColorIndex(200), UL: rgb, Attr: style.AttrUnderline}

	sgr := func(set bool, c style.Capability, s style.Style) string {
		var buf bytes.Buffer
		f := NewANSIFlusher(&buf)
		f.underlineColor = true
		if set {
			f.SetCapability(c)
		}
		if err := f.emitSGR(s); err != nil {
			t.Fatal(err)
		}
		if err := f.w.Flush(); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	resolved := func(c style.Capability) style.Style {
		s := in
		s.FG, s.BG, s.UL = s.FG.Resolve(c), s.BG.Resolve(c), s.UL.Resolve(c)
		return s
	}

	basic := style.Capability{HasBasic: true}
	tests := []struct {
		name string
		cap  style.Capability
		want style.Style
	}{
		{"16 colors", basic, resolved(basic)},
		{"256 colors", style.Capability{HasBasic: true, Has256Color: true}, resolved(style.Capability{HasBasic: true, Has256Color: true})},
		{"true color", style.Capability{HasBasic: true, Has256Color: true, HasTrueColor: true}, in},
		{"no color", style.Capability{}, style.Style{Attr: style.AttrUnderline}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, want := sgr(true, tt.cap, in), sgr(false, style.Capability{}, tt.want)
			if got != want {
				t.Fatalf("SGR = %q, want %q", got, want)
			}
		})
	}

	if got := sgr(true, basic, in); strings.Contains(got, "38;2") || strings.Contains(got, ";5;") {
		t.Fatalf("16-color SGR has extended colors: %q", got)
	}
	if got := sgr(false, style.Capability{}, in); !strings.Contains(got, "38;2;200;30;40") {
		t.Fatalf("flusher without a capability changed colors: %q", got)
	}
}

func TestCursorShapesFromEnv(t *testing.T) {
	tests := []struct {
		name, term, override string
		want                 bool
	}{
		{name: "no TERM", term: ""},
		{name: "dumb", term: "dumb"},
		{name: "Linux console", term: "linux"},
		{name: "Linux console with 16 colors", term: "linux-16color"},
		{name: "xterm", term: "xterm-256color", want: true},
		{name: "tmux", term: "tmux-256color", want: true},
		{name: "forced on", term: "linux", override: "1", want: true},
		{name: "forced off", term: "xterm-256color", override: "0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TERM", tt.term)
			t.Setenv("XTERM_VERSION", "")
			if tt.override != "" {
				t.Setenv("ROVEL_CURSOR_SHAPE", tt.override)
			} else {
				t.Setenv("ROVEL_CURSOR_SHAPE", "")
				os.Unsetenv("ROVEL_CURSOR_SHAPE")
			}

			var buf bytes.Buffer
			f := NewANSIFlusher(&buf)
			err := f.PresentCursor(backend.Cursor{Visible: true, Shape: backend.CursorBar})
			if err != nil {
				t.Fatal(err)
			}
			if got := decscusrPattern.MatchString(buf.String()); got != tt.want {
				t.Fatalf("DECSCUSR written=%t, want %t: %q", got, tt.want, buf.String())
			}
			if f.CursorShapes() != tt.want {
				t.Fatalf("CursorShapes()=%t, want %t", f.CursorShapes(), tt.want)
			}
			if !strings.Contains(buf.String(), "\x1b[?25h") {
				t.Fatalf("cursor not shown: %q", buf.String())
			}
		})
	}
}
