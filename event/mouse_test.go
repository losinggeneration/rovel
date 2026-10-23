package event

import "testing"

func TestMouseScrollLines(t *testing.T) {
	for _, tc := range []struct {
		e    MouseEvent
		want int
	}{
		{MouseEvent{}, 3},
		{MouseEvent{WheelDelta: 2}, 6},
		{MouseEvent{WheelDelta: -1}, 3},
		{MouseEvent{WheelDelta: 2, WheelLines: 10}, 10},
		{MouseEvent{WheelDelta: int(^uint(0) >> 1)}, int(^uint(0)>>1) / 3 * 3},
	} {
		if got := tc.e.ScrollLines(); got != tc.want {
			t.Fatalf("%+v got %d want %d", tc.e, got, tc.want)
		}
	}
}
