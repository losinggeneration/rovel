package widgets

import (
	"testing"

	"github.com/losinggeneration/rovel"
)

func TestButtonLabelRequestsLayoutOnlyForSizeChange(t *testing.T) {
	b := NewButton("OK")
	layouts := 0
	ctx := &rovel.Ctx{Invalidate: func(rovel.Rect) {}, InvalidateLayout: func() { layouts++ }}
	b.SetLabel(ctx, "Longer")
	b.SetLabel(ctx, "Short!")
	b.SetDisabled(ctx, true)
	if layouts != 1 {
		t.Fatalf("layouts=%d, want 1", layouts)
	}
}
