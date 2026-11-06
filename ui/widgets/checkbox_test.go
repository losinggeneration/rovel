package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel"
)

func TestCheckboxLabelRequestsLayoutOnlyForSizeChange(t *testing.T) {
	c := NewCheckbox("OK")
	layouts := 0
	ctx := &rovel.Ctx{Invalidate: func(rovel.Rect) {}, InvalidateLayout: func() { layouts++ }}
	c.SetLabel(ctx, "Longer")
	c.SetLabel(ctx, "Short!")
	c.SetChecked(ctx, true)
	if layouts != 1 {
		t.Fatalf("layouts=%d, want 1", layouts)
	}
}
