package ui

import (
	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
)

// NewResolver creates a ResolveAction closure that detects KeyContext from
// the focused view and resolves keystrokes via the given keymap.
// The returned closure is suitable for AppOpts.ResolveAction.
func NewResolver(keymap Keymap) func(event.KeyEvent, rovel.View) (Action, bool) {
	return func(e event.KeyEvent, focused rovel.View) (Action, bool) {
		act, ok := keymap.Resolve(keyContextOf(focused), KeystrokeOf(e))
		if !ok {
			return ActionNone, false
		}

		return act, true
	}
}

func keyContextOf(v any) KeyContext {
	if tim, ok := v.(TextInputMode); ok && tim.IsTextInputMode() {
		return KeyCtxTextInput
	}

	return KeyCtxGlobal
}

// HandleKey resolves ke through DefaultKeymap and passes the action to
// h.HandleAction. Widgets call it from Handle so raw keys and resolved actions
// go through one code path. The text-input context applies when h implements
// TextInputMode and reports true.
func HandleKey(h ActionHandler, ke event.KeyEvent, ctx *rovel.Ctx) bool {
	if ctx != nil {
		ctx.Mod = ke.Mod
	}

	act, ok := DefaultKeymap{}.Resolve(keyContextOf(h), KeystrokeOf(ke))

	return ok && h.HandleAction(act, ctx)
}

// DefaultAppResolver returns a ResolveAction closure using the DefaultKeymap.
func DefaultAppResolver() func(event.KeyEvent, rovel.View) (Action, bool) {
	return NewResolver(DefaultKeymap{})
}
