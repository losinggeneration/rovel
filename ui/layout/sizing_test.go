package layout

import (
	"testing"

	"github.com/losinggeneration/rovel"
)

type preferredView struct{ *simpleView }

func (v *preferredView) PreferredSize() rovel.Size { return rovel.Size{W: 100, H: 100} }

func TestStackAllocationContract(t *testing.T) {
	cases := []struct {
		name            string
		minima, weights []int
		available, gap  int
		want            []int
	}{
		{"overflow", []int{8, 8}, []int{0, 0}, 10, 0, []int{8, 2}},
		{"exhausted with gaps", []int{8, 8, 8}, []int{0, 0, 0}, 3, 2, []int{3, 0, 0}},
		{"zero", []int{8, 8}, []int{1, 2}, 0, 1, []int{0, 0}},
		{"fixed then fill", []int{3, 2}, []int{0, 1}, 12, 1, []int{3, 8}},
		{"equal extra unequal minima", []int{2, 6}, []int{1, 1}, 16, 0, []int{6, 10}},
		{"different weights", []int{2, 2}, []int{1, 3}, 12, 0, []int{4, 8}},
		{"rounding", []int{1, 1}, []int{1, 1}, 5, 0, []int{3, 2}},
		{"no growth", []int{2, 2}, []int{0, 0}, 12, 0, []int{2, 2}},
		{"lone fills", []int{2}, []int{0}, 12, 0, []int{12}},
	}
	for _, vertical := range []bool{false, true} {
		axis := "horizontal"
		if vertical {
			axis = "vertical"
		}
		for _, tt := range cases {
			t.Run(axis+"/"+tt.name, func(t *testing.T) {
				children := make([]Child, len(tt.minima))
				for i, m := range tt.minima {
					v := &preferredView{newSimpleView(m, m, false)}
					children[i] = Child{View: v, Opts: SizePolicy{GrowX: tt.weights[i] > 0, GrowY: tt.weights[i] > 0, StretchX: tt.weights[i], StretchY: tt.weights[i]}}
				}
				var s rovel.View = NewHStackWithGap(children, tt.gap)
				bounds := rovel.Rect{X: 3, Y: 4, W: tt.available, H: 20}
				if vertical {
					s = NewVStackWithGap(children, tt.gap)
					bounds.W, bounds.H = 20, tt.available
				}
				s.Layout(bounds)
				for i, c := range children {
					r := c.View.Rect()
					got := r.W
					if vertical {
						got = r.H
					}
					if got != tt.want[i] {
						t.Errorf("child %d = %d, want %d", i, got, tt.want[i])
					}
					if r.X < bounds.X || r.Y < bounds.Y || r.X+r.W > bounds.X+bounds.W || r.Y+r.H > bounds.Y+bounds.H || r.W < 0 || r.H < 0 {
						t.Errorf("child %d outside bounds: %v in %v", i, r, bounds)
					}
				}
			})
		}
	}
}
