package ui

import (
	"testing"

	"github.com/losinggeneration/rovel/event"
)

func TestKeystrokeOfRetainsProducedCharacter(t *testing.T) {
	e := event.KeyEvent{Key: event.KeyRune, Rune: '=', ShiftedRune: '+', Mod: event.ModCtrl | event.ModShift}
	got := KeystrokeOf(e)
	if got.Key != e.Key || got.Rune != e.Rune || got.ShiftedRune != e.ShiftedRune || got.Mod != e.Mod {
		t.Fatalf("KeystrokeOf(%+v)=%+v", e, got)
	}
}
