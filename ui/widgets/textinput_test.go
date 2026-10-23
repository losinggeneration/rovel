package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel"
)

func TestTextInputInsertsProducedShiftedCharacter(t *testing.T) {
	input := NewTextInput()
	ctx := &rovel.Ctx{FocusedID: input.ID(), Invalidate: func(rovel.Rect) {}}
	if !input.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: '=', ShiftedRune: '+', Mod: rovel.ModShift}, ctx) {
		t.Fatal("shifted symbol not handled")
	}
	if input.Text() != "+" {
		t.Fatalf("text=%q", input.Text())
	}
	if input.Handle(rovel.KeyEvent{Key: rovel.KeyRune, Rune: '=', ShiftedRune: '+', Mod: rovel.ModShift | rovel.ModCtrl}, ctx) {
		t.Fatal("shortcut inserted as text")
	}
	if input.Text() != "+" {
		t.Fatalf("text=%q", input.Text())
	}
}
