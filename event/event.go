// Package event provides shared event types for the tui library.
//
// This package is unstable before v0.1.0.
package event

import (
	"unicode"

	"github.com/losinggeneration/rovel/geom"
)

// Event is the interface for all events.
type Event interface {
	isEvent()
}

// Key represents a key press.
type Key int

const (
	KeyNone Key = iota

	// KeyRune is a special key for printable characters.
	// The actual rune is in KeyEvent.Rune.
	KeyRune

	// KeyEnter is the enter key.
	KeyEnter
	KeyEsc
	KeyTab
	KeyBackspace
	KeyCtrlC // Ctrl+C for quit

	// KeyUp is the up arrow key.
	KeyUp
	KeyDown
	KeyLeft
	KeyRight

	// KeyF1 is the F1 function key (SS3 P sequence).
	KeyF1
	KeyF2
	KeyF3
	KeyF4

	// KeyHome is the Home key (CSI tilde and CSI/SS3 letter sequences).
	KeyHome
	KeyEnd
	KeyInsert
	KeyDelete
	KeyPageUp
	KeyPageDown

	// KeyF5 is the F5 function key (CSI 15~ sequence).
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12

	// KeyShiftTab is defined here for completeness; but is not implemented yet
	KeyShiftTab
)

// ModMask represents keyboard modifiers.
type ModMask uint8

const (
	ModShift ModMask = 1 << iota
	ModAlt
	ModCtrl
)

// KeyEvent represents a key press event.
type KeyEvent struct {
	Key  Key
	Rune rune
	Mod  ModMask
	// ShiftedRune is the terminal-reported character produced with Shift.
	// Rune retains the primary key identity for physical shortcut matching.
	ShiftedRune rune
}

// TextRune returns text produced by an unmodified or Shift-only key, including
// joiners needed inside graphemes. Control and Alt combinations are shortcuts.
func (e KeyEvent) TextRune() (rune, bool) {
	if e.Key != KeyRune || e.Mod&^ModShift != 0 {
		return 0, false
	}
	r := e.Rune
	if e.Mod&ModShift != 0 && e.ShiftedRune != 0 {
		r = e.ShiftedRune
	}
	return r, unicode.IsPrint(r) || r == 0x200c || r == 0x200d
}

func (KeyEvent) isEvent() {}

// ResizeEvent represents a terminal resize event.
type ResizeEvent struct {
	W int
	H int
}

// Size returns the size as a geom.Size.
func (e ResizeEvent) Size() geom.Size {
	return geom.Size{W: e.W, H: e.H}
}

func (ResizeEvent) isEvent() {}
