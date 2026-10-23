package rovel

import (
	"testing"
	"time"

	"github.com/losinggeneration/rovel/event"
)

func TestWheelAccelerationMatchesUpstream(t *testing.T) {
	for _, tc := range []struct {
		name   string
		lines  int
		native bool
		times  []int
		want   []int
	}{
		{"fixed", 3, false, []int{0, 10, 20, 1000}, []int{3, 3, 3, 3}},
		{"native", 0, true, []int{0, 10, 20, 30}, []int{1, 1, 1, 1}},
		{"slow", 0, false, []int{0, 150, 300, 450}, []int{1, 1, 1, 1}},
		{"fast", 0, false, []int{0, 50, 100, 150}, []int{1, 2, 2, 2}},
		{"faster", 0, false, []int{0, 20, 40, 60}, []int{1, 5, 5, 5}},
		{"cap", 0, false, []int{0, 10, 20, 30}, []int{1, 6, 6, 6}},
		{"burst", 0, false, []int{0, 3, 6, 9}, []int{1, 1, 1, 1}},
		{"carry", 0, false, []int{0, 40, 80, 120, 160}, []int{1, 2, 3, 2, 3}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := wheelScroll{lines: tc.lines, native: tc.native}
			for i, ms := range tc.times {
				if got := w.next(1, time.Unix(0, 0).Add(time.Duration(ms)*time.Millisecond)); got != tc.want[i] {
					t.Fatalf("at %d got %d want %d", ms, got, tc.want[i])
				}
			}
		})
	}
	w := wheelScroll{}
	start := time.Unix(0, 0)
	for i, dir := range []event.MouseButton{event.MouseButtonWheelDown, event.MouseButtonWheelDown, event.MouseButtonWheelUp, event.MouseButtonWheelUp} {
		want := []int{1, 5, 1, 1}[i]
		now := []int{0, 20, 40, 500}[i]
		if got := w.next(dir, start.Add(time.Duration(now)*time.Millisecond)); got != want {
			t.Fatalf("direction/pause got %d want %d", got, want)
		}
	}
}

func TestWheelSettingsBoundsAndReset(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	app, err := New(AppOpts{WheelScrollLines: new(999)})
	if err != nil {
		t.Fatal(err)
	}
	if app.wheel.lines != 100 {
		t.Fatalf("lines=%d", app.wheel.lines)
	}
	app.SetWheelScrollLines(-1)
	if app.wheel.lines != 1 {
		t.Fatalf("negative lines=%d", app.wheel.lines)
	}
	app.SetWheelScrollLines(0)
	if app.wheel.native {
		t.Fatal("SSH must not inherit native macOS acceleration")
	}
	start := time.Unix(0, 0)
	app.wheel.next(1, start)
	if app.wheel.next(1, start.Add(20*time.Millisecond)) != 5 {
		t.Fatal("not accelerating")
	}
	app.SetWheelScrollLines(0)
	if app.wheel.next(1, start.Add(40*time.Millisecond)) != 1 {
		t.Fatal("setting change retained gesture")
	}
}
