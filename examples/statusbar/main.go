// Example statusbar demonstrates a status bar pinned to the bottom of the
// terminal while ordinary output scrolls above it — using the terminal's own
// scrollback, not an in-app scroll view. Scroll up with the mouse wheel and
// the log history is really there, in the terminal's buffer.
//
// # The mechanism
//
// This is not a property of cbreak vs. raw mode. Those are input (termios)
// disciplines; what makes a fixed bar possible is DECSTBM, the "set top and
// bottom margins" sequence:
//
//	ESC [ 1 ; H-barH r
//
// It confines line-feed scrolling to the given rows. Text printed inside the
// region scrolls normally; the rows below the bottom margin are outside the
// region and are never touched by a scroll, so a bar painted there stays put.
//
// Two constraints shape the design:
//
//   - The bar must be at the BOTTOM. xterm-derived terminals only push lines
//     scrolled off the top into the scrollback buffer when the top margin is
//     row 1. A fixed bar at the top (margins 2..H) works visually but
//     silently costs you scrollback, which is the whole point here.
//   - "Fixed" means fixed in the live viewport. When the user scrolls back
//     into history, the bar scrolls out of view along with everything else;
//     no terminal pins a row during scrollback review.
//
// cbreak is used for input because it suits this shape of program: text stays
// selectable, and Ctrl+C arrives as a KeyCtrlC event so the terminal can be
// restored on the way out. Raw mode would work equally well.
//
// # Status
//
// This is a prototype. It drives backend/ansi directly rather than going
// through rovel.App, because App's presenter owns the screen: raw mode clears
// it, and cbreak mode carves out a fixed inline region anchored at the startup
// cursor. Neither can leave a scrolling region for other output to flow
// through. The bar itself is still painted with the library's render pipeline
// (Painter, Damage, DiffRuns, ANSIFlusher) to check that those primitives
// compose with hand-managed margins.
package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/ansi"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/internal/errbuf"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
)

// barH is the number of rows reserved below the scrolling region: a rule and
// a status line. The bar is written in terms of this, so a one-row or
// three-row bar is a constant change.
const barH = 2

// Terminal control sequences. DECSC/DECRC (ESC 7 / ESC 8) save and restore the
// cursor position along with the current attributes, which is what lets the
// bar paint itself without disturbing where the scrolling text will resume.
const (
	decSaveCursor    = "\x1b7"
	decRestoreCursor = "\x1b8"
	resetMargins     = "\x1b[r"
	eraseToEnd       = "\x1b[J"
	sgrReset         = "\x1b[0m"
	hideCursor       = "\x1b[?25l"
	showCursor       = "\x1b[?25h"
)

func setMargins(top, bottom int) string {
	return fmt.Sprintf("\x1b[%d;%dr", top, bottom)
}

func moveTo(row, col int) string {
	return fmt.Sprintf("\x1b[%d;%dH", row, col)
}

func cursorUp(n int) string {
	return fmt.Sprintf("\x1b[%dA", n)
}

// statusBar owns the scrolling region and the rows below it. All terminal
// writes — the bar's own painting and the caller's log lines — go through it,
// so cursor and style tracking stay consistent.
type statusBar struct {
	term *ansi.Backend

	flusher *render.ANSIFlusher
	back    *render.Buffer
	front   *render.Buffer
	damage  *render.Damage

	size geom.Size

	lines  int
	paused bool

	// wrote is set once a log line is on screen. Each later line starts with
	// the newline that ends the previous one, so the region's last row holds
	// text instead of an empty cursor row.
	wrote bool
}

func newStatusBar(term *ansi.Backend, size geom.Size) *statusBar {
	return &statusBar{
		term:    term,
		flusher: render.NewANSIFlusher(term),
		back:    render.NewBuffer(size.W, size.H),
		front:   render.NewBuffer(size.W, size.H),
		damage:  render.NewDamage(size.W, size.H),
		size:    size,
	}
}

// emit writes raw control sequences, stopping at the first error.
func (s *statusBar) emit(seqs ...string) error {
	for _, seq := range seqs {
		if _, err := s.term.Write([]byte(seq)); err != nil {
			return err
		}
	}

	return nil
}

// regionBottom is the last row inside the scrolling region, 1-indexed. It is
// floored at 1 so a terminal too short for the bar still has somewhere to
// scroll rather than producing an inverted margin range.
func (s *statusBar) regionBottom() int {
	if bottom := s.size.H - barH; bottom >= 1 {
		return bottom
	}

	return 1
}

// enter establishes the scrolling region below the current cursor position.
func (s *statusBar) enter() error {
	// Emit barH newlines first so the shell's last lines scroll up into
	// scrollback instead of being overwritten by the bar. This is the same
	// dance apt(8) does for its progress bar.
	if err := s.emit(strings.Repeat("\n", barH)); err != nil {
		return err
	}

	// DECSTBM homes the cursor as a side effect, so bracket it with
	// DECSC/DECRC. Then step back up over the newlines just emitted: the
	// cursor must end up INSIDE the region, or output written to it would
	// land on the bar rows and never scroll.
	if err := s.emit(
		decSaveCursor,
		setMargins(1, s.regionBottom()),
		decRestoreCursor,
		cursorUp(barH),
		hideCursor,
	); err != nil {
		return err
	}

	return s.term.Flush()
}

// leave tears down the region and parks the cursor where the shell prompt
// should resume. If the log never filled the region this leaves a gap of blank
// rows above the prompt — cosmetic, and the price of not tracking how far down
// the region the text has actually reached.
func (s *statusBar) leave() error {
	if err := s.emit(
		resetMargins,                  // also homes the cursor
		moveTo(s.regionBottom()+1, 1), // first row below the region
		eraseToEnd,                    // wipe the bar
		sgrReset,
		showCursor,
	); err != nil {
		return err
	}

	return s.term.Flush()
}

// writeLine prints one line of ordinary output inside the scrolling region.
func (s *statusBar) writeLine(text string) error {
	// Reset SGR first: the bar's colors were left active by the last paint,
	// and not every terminal restores attributes through DECRC.
	//
	// A bare "\n" suffices because cbreak leaves OPOST on, so the terminal
	// translates it to CR LF. Raw mode would need an explicit "\r\n".
	newline := ""
	if s.wrote {
		newline = "\n"
	}
	s.wrote = true

	// No flusher reset needed: paint re-anchors the cursor before every flush
	// and forgets the style after DECRC.
	if err := s.emit(sgrReset, newline, text); err != nil {
		return err
	}

	return s.term.Flush()
}

// paint redraws the bar rows. Content that has not changed since the last
// paint produces no output, courtesy of the front-buffer diff.
func (s *statusBar) paint() error {
	top := s.size.H - barH // 0-indexed first bar row
	if top < 0 || s.size.W <= 0 {
		return nil // terminal too short for a bar
	}

	barRect := geom.Rect{X: 0, Y: top, W: s.size.W, H: barH}

	base := style.Style{FG: style.ColorDefault, BG: style.ColorDefault}
	barStyle := style.Style{FG: style.ColorBlack, BG: style.ColorGreen}
	state := "running"
	if s.paused {
		barStyle.BG = style.ColorYellow
		state = "paused"
	}

	p := render.NewPainter(s.back, barRect, base)
	p.HLine(0, top, s.size.W, '─', barStyle)
	p.Fill(geom.Rect{X: 0, Y: top + 1, W: s.size.W, H: 1}, ' ', barStyle)

	left := " rovel · fixed bar, real scrollback"

	right := fmt.Sprintf("%d lines · %s · space pause · q quit ", s.lines, state)

	// The right-hand status carries the live state, so it is placed first and
	// the label yields to it on a narrow terminal. Painter.Text clips at the
	// buffer edge, so an over-wide status simply truncates.
	rightX := max(s.size.W-utf8.RuneCountInString(right), 0)
	p.Text(rightX, top+1, right, barStyle)

	if rightX > utf8.RuneCountInString(left) {
		p.Text(0, top+1, left, barStyle)
	}

	s.damage.Clear()
	s.damage.AddRect(barRect)

	runs := render.DiffRuns(s.back, s.front, s.damage)
	if len(runs) == 0 {
		return nil
	}

	// Re-anchor the flusher: log writes move the real cursor without it
	// knowing, so force the next move to be absolute.
	s.flusher.ResetCursor()

	if err := s.emit(decSaveCursor); err != nil {
		return err
	}

	if err := s.flusher.FlushRuns(s.back, s.front, runs); err != nil {
		return err
	}

	if err := s.emit(decRestoreCursor); err != nil {
		return err
	}

	// DECRC also restored the attributes saved by DECSC, so the flusher's idea
	// of the current style is wrong. Without this, the next paint skips the
	// bar's SGR and draws changed cells in the default colors.
	s.flusher.ResetStyle()

	return s.term.Flush()
}

// resize re-establishes the region and the buffers after SIGWINCH. Margins are
// in absolute rows, and terminals disagree about whether they survive a
// resize, so they are always re-emitted.
func (s *statusBar) resize(size geom.Size) error {
	s.size = size

	s.back.Resize(size.W, size.H)
	s.front.Resize(size.W, size.H)
	s.damage.Reset(size.W, size.H)
	s.front.Clear(render.Cell{}) // force a full repaint of the bar

	if err := s.emit(
		resetMargins,
		setMargins(1, s.regionBottom()),
		moveTo(s.regionBottom()+1, 1), // clear whatever the old bar left behind
		eraseToEnd,
		moveTo(s.regionBottom(), 1), // the next log line's leading newline scrolls it clear
	); err != nil {
		return err
	}

	return s.paint()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

func run() error {
	errs := errbuf.New(16)

	term, err := ansi.New(errs, ansi.Options{Mode: backend.ModeCBreak})
	if err != nil {
		return err
	}

	size, err := term.Enable()
	if err != nil {
		return err
	}

	bar := newStatusBar(term, size)

	// Restore is registered first so it runs last: the region must be torn
	// down while the terminal is still in cbreak mode.
	defer func() {
		if err := term.Restore(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to restore terminal: %v\n", err)
		}
	}()

	defer func() {
		if err := bar.leave(); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to leave scrolling region: %v\n", err)
		}
	}()

	if err := bar.enter(); err != nil {
		return err
	}

	// ReadEvent blocks, so pump it into a channel to select against the tick
	// that produces log output. This goroutine ends when Restore closes the
	// backend's event stream.
	events := make(chan event.Event, 8)

	go func() {
		defer close(events)

		for {
			ev := term.ReadEvent()
			if ev == nil {
				return
			}

			events <- ev
		}
	}()

	if err := bar.paint(); err != nil {
		return err
	}

	for _, line := range []string{
		"Scroll up with the mouse wheel — the history above is the terminal's own",
		"scrollback, not a widget. Text is selectable. The bar below stays put.",
		"",
	} {
		if err := bar.writeLine(line); err != nil {
			return err
		}
	}

	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return nil
			}

			ke, isKey := ev.(event.KeyEvent)
			if re, isResize := ev.(event.ResizeEvent); isResize {
				if err := bar.resize(re.Size()); err != nil {
					return err
				}

				continue
			}

			if !isKey {
				continue
			}

			switch {
			case ke.Key == event.KeyCtrlC, ke.Rune == 'q':
				return nil
			case ke.Rune == ' ':
				bar.paused = !bar.paused

				if err := bar.paint(); err != nil {
					return err
				}
			}

		case now := <-ticker.C:
			if bar.paused {
				continue
			}

			bar.lines++

			line := fmt.Sprintf("%s  %-5s %s",
				now.Format("15:04:05.000"),
				logLevel(bar.lines),
				logMessage(bar.lines),
			)

			if err := bar.writeLine(line); err != nil {
				return err
			}

			if err := bar.paint(); err != nil {
				return err
			}
		}
	}
}

func logLevel(n int) string {
	switch {
	case n%17 == 0:
		return "WARN"
	case n%5 == 0:
		return "DEBUG"
	default:
		return "INFO"
	}
}

func logMessage(n int) string {
	messages := []string{
		"fetched manifest for region us-east-1",
		"reconciled 3 pods, 0 drifted",
		"cache warm: 812 entries, 41 MiB",
		"heartbeat ack from scheduler",
		"compacted segment 42, reclaimed 6 MiB",
		"lease renewed, expires in 30s",
	}

	return messages[n%len(messages)]
}
