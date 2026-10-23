package widgets

import "github.com/losinggeneration/rovel/ui"

// listCursor is the keyboard-focused row in a list of n items.
type listCursor struct {
	focused int
}

// moveTo focuses row i, clamped to the list, and reports whether the row
// changed.
func (c *listCursor) moveTo(i, n int) bool {
	if n <= 0 {
		return false
	}

	i = min(max(i, 0), n-1)
	if i == c.focused {
		return false
	}

	c.focused = i

	return true
}

// navigate applies a movement action. handled is false for actions that
// don't move the cursor. page is the number of rows PageUp/PageDown move.
func (c *listCursor) navigate(act ui.Action, n, page int) (changed, handled bool) {
	page = max(page, 1)

	switch act {
	case ui.ActionMoveUp:
		return c.moveTo(c.focused-1, n), true
	case ui.ActionMoveDown:
		return c.moveTo(c.focused+1, n), true
	case ui.ActionPageUp:
		return c.moveTo(c.focused-page, n), true
	case ui.ActionPageDown:
		return c.moveTo(c.focused+page, n), true
	case ui.ActionHome:
		return c.moveTo(0, n), true
	case ui.ActionEnd:
		return c.moveTo(n-1, n), true
	default:
		return false, false
	}
}
