package layout

import (
	"slices"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/ui"
)

// InsetRect returns a rect inset by the given amounts.
func InsetRect(r rovel.Rect, l, t, rr, b int) rovel.Rect {
	return rovel.Rect{
		X: r.X + l,
		Y: r.Y + t,
		W: r.W - l - rr,
		H: r.H - t - b,
	}
}

// FindFirstFocusable does a DFS preorder traversal and returns the first
// focusable view found under root. If a view implements ui.FocusScope and
// FocusScope() is true, traversal does not descend into that view's children.
func FindFirstFocusable(root rovel.View) rovel.View {
	composite, ok := root.(ui.Composite)
	if !ok {
		return nil
	}

	visited := make(map[rovel.ID]struct{})
	visited[root.ID()] = struct{}{}

	return findFirstFocusable(composite, visited)
}

func findFirstFocusable(c ui.Composite, visited map[rovel.ID]struct{}) rovel.View {
	for _, child := range c.Children() {
		id := child.ID()
		if _, ok := visited[id]; ok {
			continue
		}

		visited[id] = struct{}{}

		if f, ok := child.(ui.Focusable); ok && f.Focusable() {
			return child
		}

		if fs, ok := child.(ui.FocusScope); ok && fs.FocusScope() {
			continue
		}

		if nested, ok := child.(ui.Composite); ok {
			if v := findFirstFocusable(nested, visited); v != nil {
				return v
			}
		}
	}

	return nil
}

// FindByID does a DFS traversal and returns the first view found with the
// given id under root. This traversal does not treat ui.FocusScope as a
// boundary (it searches the full tree).
func FindByID(root rovel.View, id rovel.ID) rovel.View {
	composite, ok := root.(ui.Composite)
	if !ok {
		return nil
	}

	visited := make(map[rovel.ID]struct{})
	visited[root.ID()] = struct{}{}

	return findByID(composite, id, visited)
}

func findByID(c ui.Composite, id rovel.ID, visited map[rovel.ID]struct{}) rovel.View {
	for _, child := range c.Children() {
		if child.ID() == id {
			return child
		}
	}

	for _, child := range c.Children() {
		cid := child.ID()
		if _, ok := visited[cid]; ok {
			continue
		}

		visited[cid] = struct{}{}

		if nested, ok := child.(ui.Composite); ok {
			if v := findByID(nested, id, visited); v != nil {
				return v
			}
		}
	}

	return nil
}

// CollectFocusable does a DFS preorder traversal and returns all focusable
// views under root. If a view implements ui.FocusScope and FocusScope() is
// true, traversal does not descend into that view's children.
func CollectFocusable(root rovel.View) []rovel.View {
	composite, ok := root.(ui.Composite)
	if !ok {
		return nil
	}

	visited := make(map[rovel.ID]struct{})
	visited[root.ID()] = struct{}{}

	var out []rovel.View

	collectFocusable(composite, visited, &out)

	return out
}

func collectFocusable(c ui.Composite, visited map[rovel.ID]struct{}, out *[]rovel.View) {
	for _, child := range c.Children() {
		id := child.ID()
		if _, ok := visited[id]; ok {
			continue
		}

		visited[id] = struct{}{}

		if f, ok := child.(ui.Focusable); ok && f.Focusable() {
			*out = append(*out, child)
		}

		if fs, ok := child.(ui.FocusScope); ok && fs.FocusScope() {
			continue
		}

		if nested, ok := child.(ui.Composite); ok {
			collectFocusable(nested, visited, out)
		}
	}
}

// handleStackKey gives a key to the focused descendant of s first, then
// resolves it for s itself.
func handleStackKey(s interface {
	rovel.View
	ui.ActionHandler
}, e rovel.Event, ctx *rovel.Ctx) bool {
	ke, ok := e.(event.KeyEvent)
	if !ok {
		return false
	}

	if focused := FindByID(s, ctx.FocusedID); focused != nil && focused.Handle(ke, ctx) {
		return true
	}

	return ui.HandleKey(s, ke, ctx)
}

// stepFocusAction moves focus to the next or previous focusable view inside
// root. When focus is outside root, FocusNext picks the first one and
// FocusPrev the last. It returns false at either end so an enclosing
// container can move focus on.
func stepFocusAction(root rovel.View, act ui.Action, ctx *rovel.Ctx) bool {
	var delta int

	switch act {
	case ui.ActionFocusNext:
		delta = 1
	case ui.ActionFocusPrev:
		delta = -1
	default:
		return false
	}

	focusables := CollectFocusable(root)
	if len(focusables) == 0 {
		return false
	}

	i := slices.IndexFunc(focusables, func(v rovel.View) bool { return v.ID() == ctx.FocusedID })

	switch {
	case i < 0 && delta > 0:
		i = 0
	case i < 0:
		i = len(focusables) - 1
	default:
		i += delta
	}

	if i < 0 || i >= len(focusables) {
		return false
	}

	ctx.RequestFocus(focusables[i].ID())
	ctx.Invalidate(root.Rect())

	return true
}
