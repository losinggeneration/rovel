package layout

import (
	"github.com/losinggeneration/rovel"
)

type Align int

const (
	AlignStart Align = iota
	AlignCenter
	AlignEnd
	AlignStretch
)

// SizePolicy controls stack allocation. Along its main axis a stack starts
// each child at MinSize, then shares positive leftover space among children
// with Grow enabled and a positive Stretch weight. Equal weights share extra
// space equally, not final sizes. A lone child fills even without Grow.
// When minima exceed the available space, children are clipped in order;
// later children can receive zero space. PreferredSize does not affect stacks.
// Align controls cross-axis placement; the default fills the cross axis.
type SizePolicy struct {
	GrowX    bool
	GrowY    bool
	StretchX int
	StretchY int
	AlignX   Align
	AlignY   Align
}

type Child struct {
	View rovel.View
	Opts SizePolicy
}

func NewChild(v rovel.View) Child {
	return Child{View: v}
}

func GrowChild(v rovel.View, sx, sy int) Child {
	return Child{
		View: v,
		Opts: SizePolicy{
			GrowX:    true,
			GrowY:    true,
			StretchX: sx,
			StretchY: sy,
		},
	}
}

func GrowXChild(v rovel.View, stretch int) Child {
	return Child{
		View: v,
		Opts: SizePolicy{
			GrowX:    true,
			StretchX: stretch,
		},
	}
}

func GrowYChild(v rovel.View, stretch int) Child {
	return Child{
		View: v,
		Opts: SizePolicy{
			GrowY:    true,
			StretchY: stretch,
		},
	}
}

func AlignChild(v rovel.View, ax, ay Align) Child {
	return Child{
		View: v,
		Opts: SizePolicy{
			AlignX: ax,
			AlignY: ay,
		},
	}
}

var DefaultSizePolicy = SizePolicy{}
