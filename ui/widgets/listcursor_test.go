package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel/ui"
)

func TestListCursorNavigate(t *testing.T) {
	tests := []struct {
		name        string
		start, n    int
		page        int
		act         ui.Action
		want        int
		wantChanged bool
		wantHandled bool
	}{
		{"down", 0, 5, 3, ui.ActionMoveDown, 1, true, true},
		{"up at top", 0, 5, 3, ui.ActionMoveUp, 0, false, true},
		{"down at bottom", 4, 5, 3, ui.ActionMoveDown, 4, false, true},
		{"page down", 1, 10, 3, ui.ActionPageDown, 4, true, true},
		{"page down clamps", 8, 10, 3, ui.ActionPageDown, 9, true, true},
		{"page up clamps", 2, 10, 3, ui.ActionPageUp, 0, true, true},
		{"zero page moves one", 2, 10, 0, ui.ActionPageDown, 3, true, true},
		{"home", 7, 10, 3, ui.ActionHome, 0, true, true},
		{"end", 2, 10, 3, ui.ActionEnd, 9, true, true},
		{"empty list", 0, 0, 3, ui.ActionMoveDown, 0, false, true},
		{"not a move", 2, 10, 3, ui.ActionActivate, 2, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := listCursor{focused: tt.start}

			changed, handled := c.navigate(tt.act, tt.n, tt.page)
			if c.focused != tt.want || changed != tt.wantChanged || handled != tt.wantHandled {
				t.Errorf("got focused=%d changed=%v handled=%v, want %d %v %v",
					c.focused, changed, handled, tt.want, tt.wantChanged, tt.wantHandled)
			}
		})
	}
}
