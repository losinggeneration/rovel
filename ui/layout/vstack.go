package layout

import (
	"slices"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/ui"
)

type VStack struct {
	id       rovel.ID
	children []Child
	rect     rovel.Rect
	gap      int
}

func NewVStack() *VStack {
	return &VStack{
		id: rovel.NewID(),
	}
}

func NewVStackWithChildren(children []Child) *VStack {
	s := NewVStack()
	s.children = slices.Clone(children)

	return s
}

func NewVStackWithGap(children []Child, gap int) *VStack {
	s := NewVStackWithChildren(children)
	s.gap = max(0, gap)

	return s
}

// SetChildren replaces the ordered child list, copying the slice but retaining
// view instances. On the app loop, pass its Ctx to request layout before the
// next dispatch or paint. Removed focus and capture targets are repaired then.
// A nil context is for unmounted construction only. Children must be non-nil
// with unique IDs in the mounted tree.
func (s *VStack) SetChildren(ctx *rovel.Ctx, children []Child) {
	s.children = slices.Clone(children)
	if ctx != nil {
		ctx.InvalidateLayout()
	}
}

// Add appends a child during unmounted construction. Use SetChildren on mounted stacks.
func (s *VStack) Add(v rovel.View) {
	s.children = append(s.children, NewChild(v))
}

// AddChild appends a child during unmounted construction. Use SetChildren on mounted stacks.
func (s *VStack) AddChild(c Child) {
	s.children = append(s.children, c)
}

// SetGap sets the cells between children, clamped to zero, and requests
// layout when it changes. A nil context configures an unmounted stack without
// invalidation.
func (s *VStack) SetGap(ctx *rovel.Ctx, gap int) {
	gap = max(0, gap)
	if s.gap == gap {
		return
	}
	s.gap = gap
	if ctx != nil {
		ctx.InvalidateLayout()
	}
}

func (s *VStack) ID() rovel.ID {
	return s.id
}

func (s *VStack) Rect() rovel.Rect {
	return s.rect
}

func (s *VStack) Layout(r rovel.Rect) {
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
		minH      int
		allocated int
	}

	infos := make([]childInfo, n)
	totalMinH := 0
	maxW := 0
	totalStretch := 0

	for i, c := range s.children {
		info := &infos[i]
		info.view = c.View
		info.opts = c.Opts

		minSz := c.View.MinSize()

		info.minH = max(0, minSz.H)

		if minSz.W > maxW {
			maxW = minSz.W
		}

		totalMinH += info.minH

		if c.Opts.GrowY && c.Opts.StretchY > 0 {
			totalStretch += c.Opts.StretchY
		}
	}

	availableH := r.H - totalGap
	if availableH < 0 {
		availableH = 0
	}

	for i := range infos {
		infos[i].allocated = infos[i].minH
	}

	remaining := availableH - totalMinH
	if remaining > 0 && totalStretch > 0 {
		handed := 0
		for i := range infos {
			if infos[i].opts.GrowY && infos[i].opts.StretchY > 0 {
				extra := (remaining * infos[i].opts.StretchY) / totalStretch
				infos[i].allocated += extra
				handed += extra
			}
		}
		// Integer division drops the remainder; hand the dropped rows to
		// the earliest growing children so the stack fills its rect exactly.
		// A dropped row used to leave a blank strip at the bottom.
		for i := 0; handed < remaining && i < n; i++ {
			if infos[i].opts.GrowY && infos[i].opts.StretchY > 0 {
				infos[i].allocated++
				handed++
			}
		}
	} else if remaining > 0 && totalStretch == 0 && n == 1 {
		// A lone child with no grow still fills its stack; among siblings
		// nobody absorbs — the old last-child stretch vertically centered
		// stretched widgets away from their row.
		infos[n-1].allocated += remaining
	}

	y := r.Y

	for i := range infos {
		y = min(y, r.Y+max(0, r.H))
		childH := infos[i].allocated
		if childH < 0 {
			childH = 0
		}

		if y+childH > r.Y+r.H {
			childH = r.Y + r.H - y
		}

		if childH < 0 {
			childH = 0
		}

		childW := r.W

		alignX := infos[i].opts.AlignX
		if alignX == AlignStretch || childW <= maxW {
			alignX = AlignStretch
		}

		childX := r.X
		if alignX == AlignCenter && childW > maxW {
			childX = r.X + (childW-maxW)/2
			childW = maxW
		} else if alignX == AlignEnd && childW > maxW {
			childX = r.X + childW - maxW
			childW = maxW
		}

		childRect := rovel.Rect{
			X: childX,
			Y: y,
			W: childW,
			H: childH,
		}
		infos[i].view.Layout(childRect)

		y += childH + s.gap
	}
}

func (s *VStack) MinSize() rovel.Size {
	maxW := 0
	totalH := 0

	n := len(s.children)

	for _, c := range s.children {
		sz := c.View.MinSize()
		if sz.W > maxW {
			maxW = sz.W
		}

		totalH += sz.H
	}

	if n > 1 {
		totalH += s.gap * (n - 1)
	}

	return rovel.Size{W: maxW, H: totalH}
}

func (s *VStack) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	d.WithClip(s.rect, func(d rovel.Drawer) {
		for _, c := range s.children {
			d.WithClip(c.View.Rect(), func(d rovel.Drawer) {
				c.View.Paint(d, ctx)
			})
		}
	})
}

// HandleAction handles semantic actions for focus navigation.
func (s *VStack) HandleAction(act ui.Action, ctx *rovel.Ctx) bool {
	return stepFocusAction(s, act, ctx)
}

func (s *VStack) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	return handleStackKey(s, e, ctx)
}

func (s *VStack) Focusable() bool {
	return false
}

func (s *VStack) Children() []rovel.View {
	views := make([]rovel.View, len(s.children))
	for i, c := range s.children {
		views[i] = c.View
	}

	return views
}
