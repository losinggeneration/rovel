package layout

import (
	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/ui"
)

type HStack struct {
	id       rovel.ID
	children []Child
	rect     rovel.Rect
	gap      int
}

func NewHStack() *HStack {
	return &HStack{
		id: rovel.NewID(),
	}
}

func NewHStackWithChildren(children []Child) *HStack {
	s := NewHStack()
	s.children = children

	return s
}

func NewHStackWithGap(children []Child, gap int) *HStack {
	s := NewHStackWithChildren(children)
	s.gap = gap

	return s
}

func (s *HStack) Add(v rovel.View) {
	s.children = append(s.children, NewChild(v))
}

func (s *HStack) AddChild(c Child) {
	s.children = append(s.children, c)
}

// SetGap sets the cells between children and requests layout when it changes.
// A nil context configures an unmounted stack without invalidation.
func (s *HStack) SetGap(ctx *rovel.Ctx, gap int) {
	if s.gap == gap {
		return
	}
	s.gap = gap
	if ctx != nil {
		ctx.InvalidateLayout()
	}
}

func (s *HStack) ID() rovel.ID {
	return s.id
}

func (s *HStack) Rect() rovel.Rect {
	return s.rect
}

func (s *HStack) Layout(r rovel.Rect) {
	s.rect = r

	if len(s.children) == 0 {
		return
	}

	n := len(s.children)

	totalGap := s.gap * (n - 1)
	if totalGap < 0 {
		totalGap = 0
	}

	type childInfo struct {
		view      rovel.View
		opts      SizePolicy
		minW      int
		prefW     int
		allocated int
	}

	infos := make([]childInfo, n)
	totalMinW := 0
	totalPrefW := 0
	maxH := 0
	totalStretch := 0

	for i, c := range s.children {
		info := &infos[i]
		info.view = c.View
		info.opts = c.Opts

		minSz := c.View.MinSize()

		info.minW = minSz.W

		if minSz.H > maxH {
			maxH = minSz.H
		}

		if ps, ok := c.View.(ui.PreferredSizer); ok {
			info.prefW = ps.PreferredSize().W
		} else {
			info.prefW = minSz.W
		}

		totalMinW += info.minW
		totalPrefW += info.prefW

		if c.Opts.GrowX && c.Opts.StretchX > 0 {
			totalStretch += c.Opts.StretchX
		}
	}

	availableW := r.W - totalGap
	if availableW < 0 {
		availableW = 0
	}

	for i := range infos {
		infos[i].allocated = infos[i].minW
	}

	remaining := availableW - totalMinW
	if remaining > 0 && totalStretch > 0 {
		handed := 0
		for i := range infos {
			if infos[i].opts.GrowX && infos[i].opts.StretchX > 0 {
				extra := (remaining * infos[i].opts.StretchX) / totalStretch
				infos[i].allocated += extra
				handed += extra
			}
		}
		// Integer division drops the remainder; hand the dropped columns
		// to the earliest growing children so the stack fills its rect
		// exactly. A dropped column used to leave a blank strip at the right.
		for i := 0; handed < remaining && i < n; i++ {
			if infos[i].opts.GrowX && infos[i].opts.StretchX > 0 {
				infos[i].allocated++
				handed++
			}
		}
	} else if remaining > 0 && totalStretch == 0 && n == 1 {
		// A lone child with no grow still fills its stack; among siblings
		// nobody absorbs — the old last-child stretch pushed the trailing
		// widget wide of its row.
		infos[n-1].allocated += remaining
	}

	x := r.X

	for i := range infos {
		childW := infos[i].allocated
		if childW < 0 {
			childW = 0
		}

		if x+childW > r.X+r.W {
			childW = r.X + r.W - x
		}

		if childW < 0 {
			childW = 0
		}

		childH := r.H

		alignY := infos[i].opts.AlignY
		if alignY == AlignStretch || childH <= maxH {
			alignY = AlignStretch
		}

		childY := r.Y
		if alignY == AlignCenter && childH > maxH {
			childY = r.Y + (childH-maxH)/2
			childH = maxH
		} else if alignY == AlignEnd && childH > maxH {
			childY = r.Y + childH - maxH
			childH = maxH
		}

		childRect := rovel.Rect{
			X: x,
			Y: childY,
			W: childW,
			H: childH,
		}
		infos[i].view.Layout(childRect)

		x += childW + s.gap
	}
}

func (s *HStack) MinSize() rovel.Size {
	totalW := 0
	maxH := 0

	n := len(s.children)

	for _, c := range s.children {
		sz := c.View.MinSize()

		totalW += sz.W

		if sz.H > maxH {
			maxH = sz.H
		}
	}

	if n > 1 {
		totalW += s.gap * (n - 1)
	}

	return rovel.Size{W: totalW, H: maxH}
}

func (s *HStack) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	d.WithClip(s.rect, func(d rovel.Drawer) {
		for _, c := range s.children {
			d.WithClip(c.View.Rect(), func(d rovel.Drawer) {
				c.View.Paint(d, ctx)
			})
		}
	})
}

// HandleAction handles semantic actions for focus navigation.
func (s *HStack) HandleAction(act ui.Action, ctx *rovel.Ctx) bool {
	return stepFocusAction(s, act, ctx)
}

func (s *HStack) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	return handleStackKey(s, e, ctx)
}

func (s *HStack) Focusable() bool {
	return false
}

func (s *HStack) Children() []rovel.View {
	views := make([]rovel.View, len(s.children))
	for i, c := range s.children {
		views[i] = c.View
	}

	return views
}
