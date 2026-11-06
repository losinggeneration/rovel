package rovel_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/losinggeneration/rovel/text"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/backend/headless"
	"github.com/losinggeneration/rovel/backend/memory"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/ui"
	"github.com/losinggeneration/rovel/ui/layout"
	"github.com/losinggeneration/rovel/ui/widgets"
)

type fixedPlacement struct {
	rect geom.Rect
}

func (p fixedPlacement) Resolve(root rovel.View, screenSize geom.Size) geom.Rect {
	return p.rect
}

// integrationView is a test view that tracks paint calls and handles focus/input.
type integrationView struct {
	id          rovel.ID
	rect        geom.Rect
	paintCount  atomic.Int32
	handleCount atomic.Int32
	focusable   bool
	children    []rovel.View
}

func newIntView(focusable bool) *integrationView {
	return &integrationView{id: rovel.NewID(), focusable: focusable}
}

func (v *integrationView) ID() rovel.ID           { return v.id }
func (v *integrationView) MinSize() geom.Size     { return geom.Size{W: 1, H: 1} }
func (v *integrationView) Layout(r geom.Rect)     { v.rect = r }
func (v *integrationView) Rect() geom.Rect        { return v.rect }
func (v *integrationView) Focusable() bool        { return v.focusable }
func (v *integrationView) Children() []rovel.View { return v.children }

func (v *integrationView) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	v.paintCount.Add(1)
}

func (v *integrationView) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	v.handleCount.Add(1)

	return false
}

// integrationRoot wraps children and handles layout distribution.
type integrationRoot struct {
	id         rovel.ID
	rect       geom.Rect
	children   []rovel.View
	paintCount atomic.Int32
}

func newIntRoot(children ...rovel.View) *integrationRoot {
	return &integrationRoot{id: rovel.NewID(), children: children}
}

func (r *integrationRoot) ID() rovel.ID           { return r.id }
func (r *integrationRoot) MinSize() geom.Size     { return geom.Size{W: 1, H: 1} }
func (r *integrationRoot) Rect() geom.Rect        { return r.rect }
func (r *integrationRoot) Children() []rovel.View { return r.children }

func (r *integrationRoot) Layout(gr geom.Rect) {
	r.rect = gr
	for i, c := range r.children {
		c.Layout(geom.Rect{X: 0, Y: i, W: gr.W, H: 1})
	}
}

func (r *integrationRoot) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	r.paintCount.Add(1)

	for _, c := range r.children {
		c.Paint(d, ctx)
	}
}

func (r *integrationRoot) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	for _, c := range r.children {
		if c.Handle(e, ctx) {
			return true
		}
	}

	return false
}

type asyncInvalidateView struct {
	id    rovel.ID
	rect  geom.Rect
	value atomic.Int32
}

func newAsyncInvalidateView(initial int32) *asyncInvalidateView {
	v := &asyncInvalidateView{id: rovel.NewID()}
	v.value.Store(initial)

	return v
}

func (v *asyncInvalidateView) ID() rovel.ID       { return v.id }
func (v *asyncInvalidateView) MinSize() geom.Size { return geom.Size{W: 1, H: 1} }
func (v *asyncInvalidateView) Rect() geom.Rect    { return v.rect }
func (v *asyncInvalidateView) Layout(r geom.Rect) { v.rect = r }
func (v *asyncInvalidateView) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	d.FillRect(v.rect, rovel.Style{})
	d.DrawText(
		rovel.Point{X: v.rect.X, Y: v.rect.Y},
		string(rune('0'+v.value.Load())),
		rovel.Style{},
	)
}
func (v *asyncInvalidateView) Handle(e rovel.Event, ctx *rovel.Ctx) bool { return false }

func TestIntegration_FullLifecycle(t *testing.T) {
	be := headless.New(geom.Size{W: 80, H: 24})
	c := style.Capability{HasBasic: true}
	opts := rovel.AppOpts{
		Backend:       be,
		Capability:    &c,
		Theme:         rovel.DefaultTheme(),
		ResolveAction: ui.DefaultAppResolver(),
	}

	app, err := rovel.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	child1 := newIntView(true)
	child2 := newIntView(true)
	root := newIntRoot(child1, child2)

	app.SetRoot(root)

	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	// Run the app in a goroutine.
	done := make(chan error, 1)

	go func() { done <- app.Run() }()

	// Helper to wait for an atomic condition with timeout.
	waitFor := func(name string, check func() bool) {
		t.Helper()

		deadline := time.After(2 * time.Second)

		for {
			if check() {
				return
			}

			select {
			case <-deadline:
				t.Fatalf("timeout waiting for %s", name)
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
	}

	// 1. Initial paint should have happened.
	waitFor("initial paint", func() bool { return root.paintCount.Load() > 0 })

	// 2. Send a key event and wait for it to be handled.
	be.SendEvent(event.KeyEvent{Key: event.KeyRune, Rune: 'a'})
	waitFor("key event", func() bool {
		return child1.handleCount.Load() > 0 || child2.handleCount.Load() > 0
	})

	// 3. Send a resize event.
	paintsBefore := root.paintCount.Load()

	be.SendResize(100, 30)
	waitFor("resize repaint", func() bool { return root.paintCount.Load() > paintsBefore })

	// Verify size via Post to avoid racing with the app loop.
	sizeCh := make(chan geom.Size, 1)
	_ = app.Post(func(ctx *rovel.Ctx) {
		sizeCh <- app.Size()
	})

	select {
	case sz := <-sizeCh:
		if sz.W != 100 || sz.H != 30 {
			t.Errorf("size after resize: got %v, want {100 30}", sz)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout getting size")
	}

	// 4. Test Post from background goroutine.
	var postRan atomic.Bool

	err = app.Post(func(ctx *rovel.Ctx) {
		postRan.Store(true)
		ctx.InvalidateAll()
	})
	if err != nil {
		t.Fatalf("Post: %v", err)
	}

	waitFor("post callback", postRan.Load)

	// 5. Shut down.
	app.Quit()
	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Run to return")
	}

	// 6. Verify restore was called.
	if err := app.Restore(); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if !be.Restored() {
		t.Error("backend Restore was not called")
	}

	// 7. Post after shutdown should return ErrClosed.
	err = app.Post(func(ctx *rovel.Ctx) {})
	if !errors.Is(err, rovel.ErrClosed) {
		t.Errorf("Post after shutdown: got %v, want ErrClosed", err)
	}
}

func TestIntegration_PostInvalidate_RepaintsThroughRunLoop(t *testing.T) {
	be := memory.New(geom.Size{W: 12, H: 3})
	opts := rovel.AppOpts{Backend: be}

	app, err := rovel.New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	view := newAsyncInvalidateView(1)
	app.SetRoot(view)

	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	waitFor := func(name string, check func() bool) {
		t.Helper()

		deadline := time.After(2 * time.Second)
		for {
			if check() {
				return
			}

			select {
			case <-deadline:
				t.Fatalf("timeout waiting for %s", name)
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
	}

	frame, ok := be.LastFrame()
	if !ok {
		t.Fatal("expected initial frame")
	}
	if got := string(frame.RowRunes(0)[:1]); got != "1" {
		t.Fatalf("initial top-left rune = %q, want %q", got, "1")
	}

	framesBefore := be.FrameCount()
	go func() {
		view.value.Store(2)
		_ = app.PostInvalidate(view.Rect())
	}()

	waitFor("post invalidate repaint", func() bool {
		return be.FrameCount() > framesBefore
	})

	frame, ok = be.LastFrame()
	if !ok {
		t.Fatal("expected frame after PostInvalidate")
	}
	if got := string(frame.RowRunes(0)[:1]); got != "2" {
		t.Fatalf("updated top-left rune = %q, want %q", got, "2")
	}

	app.Quit()
	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Run to return")
	}
}

func TestIntegration_MemoryBackendCapturesLogicalFrames(t *testing.T) {
	be := memory.New(geom.Size{W: 12, H: 4})
	c := style.Capability{HasBasic: true}

	app, err := rovel.New(rovel.AppOpts{
		Backend:    be,
		Capability: &c,
		Theme:      rovel.DefaultTheme(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	label := widgets.NewLabel("hello")
	app.SetRoot(label)

	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	frame, ok := be.LastFrame()
	if !ok {
		t.Fatal("expected an initial logical frame")
	}

	if frame.W != 12 || frame.H != 4 {
		t.Fatalf("frame size = %dx%d, want 12x4", frame.W, frame.H)
	}

	got := make([]rune, 5)
	for i := range got {
		got[i] = frame.Cells[i].R
	}

	if string(got) != "hello" {
		t.Fatalf("top row prefix = %q, want %q", string(got), "hello")
	}

	done := make(chan error, 1)

	go func() { done <- app.Run() }()

	waitFor := func(name string, check func() bool) {
		t.Helper()

		deadline := time.After(2 * time.Second)

		for {
			if check() {
				return
			}

			select {
			case <-deadline:
				t.Fatalf("timeout waiting for %s", name)
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
	}

	initialFrames := be.FrameCount()
	be.SendResize(14, 5)
	waitFor("memory resize frame", func() bool {
		return be.FrameCount() > initialFrames
	})

	frame, ok = be.LastFrame()
	if !ok {
		t.Fatal("expected frame after resize")
	}

	if frame.W != 14 || frame.H != 5 {
		t.Fatalf("resized frame size = %dx%d, want 14x5", frame.W, frame.H)
	}

	app.Quit()
	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Run to return")
	}
}

func TestIntegration_MemoryBackendCapturesPostedUpdatesAndOverlays(t *testing.T) {
	be := memory.New(geom.Size{W: 16, H: 6})
	c := style.Capability{HasBasic: true}

	app, err := rovel.New(rovel.AppOpts{
		Backend:    be,
		Capability: &c,
		Theme:      rovel.DefaultTheme(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	label := widgets.NewLabel("base")
	app.SetRoot(label)

	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	done := make(chan error, 1)

	go func() { done <- app.Run() }()

	waitFor := func(name string, check func() bool) {
		t.Helper()

		deadline := time.After(2 * time.Second)

		for {
			if check() {
				return
			}

			select {
			case <-deadline:
				t.Fatalf("timeout waiting for %s", name)
			default:
				time.Sleep(5 * time.Millisecond)
			}
		}
	}

	initialFrames := be.FrameCount()

	err = app.Post(func(ctx *rovel.Ctx) {
		label.SetText(ctx, "updated")
	})
	if err != nil {
		t.Fatalf("Post update: %v", err)
	}

	waitFor("posted update frame", func() bool {
		return be.FrameCount() > initialFrames
	})

	frame, ok := be.LastFrame()
	if !ok {
		t.Fatal("expected frame after posted update")
	}

	if got := string(frame.RowRunes(0)[:7]); got != "updated" {
		t.Fatalf("updated top row prefix = %q, want %q", got, "updated")
	}

	framesBeforeOverlay := be.FrameCount()

	err = app.Post(func(ctx *rovel.Ctx) {
		o := ctx.ShowOverlay(rovel.OverlayOpts{
			Root:  widgets.NewLabel("OVR"),
			Modal: false,
			Place: fixedPlacement{rect: geom.Rect{X: 2, Y: 2, W: 3, H: 1}},
		})
		if o != nil {
			ctx.Invalidate(o.Rect())
		}
	})
	if err != nil {
		t.Fatalf("Post overlay: %v", err)
	}

	waitFor("overlay frame", func() bool {
		return be.FrameCount() > framesBeforeOverlay
	})

	frame, ok = be.LastFrame()
	if !ok {
		t.Fatal("expected frame after overlay")
	}

	if got := string(frame.RowRunes(2)[2:5]); got != "OVR" {
		t.Fatalf("overlay row segment = %q, want %q", got, "OVR")
	}

	if got := string(frame.RowRunes(0)[:7]); got != "updated" {
		t.Fatalf("base content after overlay = %q, want %q", got, "updated")
	}

	app.Quit()
	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Run to return")
	}
}

func TestIntegration_PostLabelSetter(t *testing.T) {
	be := memory.New(geom.Size{W: 12, H: 3})
	app, err := rovel.New(rovel.AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	label := widgets.NewLabel("initial")
	app.SetRoot(label)
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	started := false
	t.Cleanup(func() {
		app.Quit()
		be.Close()
		if started {
			select {
			case err := <-done:
				if err != nil {
					t.Error(err)
				}
			case <-time.After(3 * time.Second):
				t.Error("Run did not stop")
			}
		}
		if err := app.Restore(); err != nil {
			t.Error(err)
		}
	})
	post := func(value string) {
		t.Helper()
		if err := app.Post(func(ctx *rovel.Ctx) { label.SetText(ctx, value) }); err != nil {
			t.Fatal(err)
		}
	}
	post("before")
	started = true
	go func() { done <- app.Run() }()
	for _, value := range []string{"before", "during"} {
		if value == "during" {
			post(value)
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			frame, ok := be.LastFrame()
			if ok && string(frame.RowRunes(0)[:len(value)]) == value {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("posted label %q was not rendered", value)
			}
			time.Sleep(time.Millisecond)
		}
	}
}

func TestIntegration_LabelMutationRelayout(t *testing.T) {
	be := memory.New(geom.Size{W: 20, H: 6})
	app, err := rovel.New(rovel.AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	label := widgets.NewLabel("one")
	sibling := widgets.NewLabel("sibling")
	stack := layout.NewVStackWithChildren([]layout.Child{layout.NewChild(label), layout.NewChild(sibling)})
	app.SetRoot(&layoutEventRoot{View: stack, handle: func(e rovel.Event, ctx *rovel.Ctx) bool {
		if k, ok := e.(event.KeyEvent); ok && k.Rune == 'u' {
			label.SetText(ctx, "one\ntwo")
			return true
		}
		return stack.Handle(e, ctx)
	}})
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Run() }()
	t.Cleanup(func() {
		app.Quit()
		be.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("Run did not stop")
		}
		if err := app.Restore(); err != nil {
			t.Error(err)
		}
	})
	for _, value := range []string{"one\ntwo", "one"} {
		if value == "one\ntwo" {
			be.SendEvent(event.KeyEvent{Key: event.KeyRune, Rune: 'u'})
		} else {
			if err := app.Post(func(ctx *rovel.Ctx) { label.SetText(ctx, value) }); err != nil {
				t.Fatal(err)
			}
		}
		wantY := 1
		if value == "one\ntwo" {
			wantY = 2
		}
		deadline := time.Now().Add(2 * time.Second)
		for {
			frame, ok := be.LastFrame()
			if ok && string(frame.RowRunes(wantY)[:7]) == "sibling" {
				if wantY == 2 && string(frame.RowRunes(1)[:3]) != "two" {
					t.Fatal("second line missing")
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("sibling did not move to row %d", wantY)
			}
			time.Sleep(time.Millisecond)
		}
		checked := make(chan bool, 1)
		if err := app.Post(func(*rovel.Ctx) { checked <- label.Rect().H == wantY && sibling.Rect().Y == wantY }); err != nil {
			t.Fatal(err)
		}
		select {
		case ok := <-checked:
			if !ok {
				t.Fatal("allocated geometry incorrect")
			}
		case <-time.After(time.Second):
			t.Fatal("geometry check timed out")
		}
	}
}

type layoutEventRoot struct {
	rovel.View
	handle func(rovel.Event, *rovel.Ctx) bool
}

func (v *layoutEventRoot) Children() []rovel.View                    { return v.View.(rovel.CompositeView).Children() }
func (v *layoutEventRoot) Handle(e rovel.Event, ctx *rovel.Ctx) bool { return v.handle(e, ctx) }

func TestIntegration_GraphemeFramesAndTerminal(t *testing.T) {
	for _, s := range []string{"👩‍💻", "♥️", "a\u0301\u0327", "x", "日"} {
		t.Run(s, func(t *testing.T) {
			be := memory.New(geom.Size{W: 12, H: 2})
			app, err := rovel.New(rovel.AppOpts{Backend: be})
			if err != nil {
				t.Fatal(err)
			}
			app.SetRoot(widgets.NewLabel(s + "!"))
			if err := app.Enable(); err != nil {
				t.Fatal(err)
			}
			frame, ok := be.LastFrame()
			if !ok {
				t.Fatal("missing frame")
			}
			if frame.At(0, 0).Text() != s || frame.At(text.Width(s), 0).Text() != "!" {
				t.Fatalf("frame lost grapheme: %+v", frame)
			}
			if err := app.Restore(); err != nil {
				t.Fatal(err)
			}
			terminal := headless.New(geom.Size{W: 12, H: 2})
			app, err = rovel.New(rovel.AppOpts{Backend: terminal})
			if err != nil {
				t.Fatal(err)
			}
			app.SetRoot(widgets.NewLabel(s + "!"))
			if err := app.Enable(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(terminal.Output()), s+"!") {
				t.Fatalf("terminal lost grapheme: %q", terminal.Output())
			}
			if err := app.Restore(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type coordinateView struct {
	*integrationView
	events chan event.MouseEvent
}

func (v *coordinateView) MinSize() geom.Size { return geom.Size{W: 1, H: 30} }
func (v *coordinateView) Handle(e rovel.Event, ctx *rovel.Ctx) bool {
	if me, ok := e.(event.MouseEvent); ok {
		v.events <- me
		return true
	}
	return false
}

type observingRoot struct {
	rovel.View
	seen chan event.MouseEvent
}

func (v *observingRoot) Children() []rovel.View { return []rovel.View{v.View} }
func (v *observingRoot) ID() rovel.ID           { return 987654321 }
func (v *observingRoot) BeforeMouse(e event.MouseEvent, ctx *rovel.Ctx) bool {
	v.seen <- e
	return false
}
func TestIntegration_AppLoopFilterAndScrolledCoordinates(t *testing.T) {
	be := memory.New(geom.Size{W: 20, H: 8})
	phase := 0
	filtered := make(chan int, 1)
	app, err := rovel.New(rovel.AppOpts{Backend: be, BeforeEvent: func(e rovel.Event, ctx *rovel.Ctx) bool {
		if _, ok := e.(event.KeyEvent); ok {
			filtered <- phase
			return true
		}
		return false
	}})
	if err != nil {
		t.Fatal(err)
	}
	leaf := &coordinateView{integrationView: newIntView(false), events: make(chan event.MouseEvent, 3)}
	scroll := widgets.NewScrollView(widgets.ScrollViewOpts{Child: leaf, Scrollbar: widgets.ScrollbarHidden})
	scroll.ScrollTo(nil, 5)
	padding := layout.NewPadding(scroll)
	padding.SetInsets(nil, 2, 1, 2, 1)
	root := &observingRoot{View: padding, seen: make(chan event.MouseEvent, 3)}
	app.SetRoot(root)
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Restore() }()
	if err := app.Post(func(ctx *rovel.Ctx) { phase = 7 }); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Run() }()
	defer func() {
		app.Quit()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	be.SendEvent(event.KeyEvent{Key: event.KeyRune, Rune: 'q'})
	select {
	case got := <-filtered:
		if got != 7 {
			t.Fatal("filter ran before post")
		}
	case <-time.After(time.Second):
		t.Fatal("filter not called")
	}
	for _, me := range []event.MouseEvent{{X: 3, Y: 2, Action: event.MousePress, Button: event.MouseButtonLeft}, {X: 25, Y: 12, Action: event.MouseDrag, Button: event.MouseButtonLeft}, {X: 25, Y: 12, Action: event.MouseRelease, Button: event.MouseButtonLeft}} {
		be.SendEvent(me)
		select {
		case got := <-root.seen:
			if got.X != me.X || got.Y != me.Y {
				t.Fatal("ancestor coordinates transformed")
			}
		case <-time.After(time.Second):
			t.Fatal("ancestor not called")
		}
		select {
		case got := <-leaf.events:
			if got.X != me.X || got.Y != me.Y+5 {
				t.Fatalf("content transform: %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("leaf not called")
		}
	}
}

type richView struct {
	*integrationView
	rich text.RichText
}

func (v *richView) Paint(d rovel.Drawer, ctx *rovel.Ctx) {
	rovel.DrawRichText(d, geom.Point{X: v.rect.X, Y: v.rect.Y}, v.rich)
}
func TestIntegration_RichTextLogicalFrame(t *testing.T) {
	base := style.Style{FG: style.ColorGreen}
	rich := text.ParseANSI("\x1b[1;31ma\u0301👩‍💻\x1b[0m日\x1b]52;c;AAAA\a!", base)
	be := memory.New(geom.Size{W: 10, H: 1})
	app, err := rovel.New(rovel.AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	app.SetRoot(&richView{integrationView: newIntView(false), rich: rich})
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Restore() }()
	frame, ok := be.LastFrame()
	if !ok {
		t.Fatal("no frame")
	}
	if frame.At(0, 0).Text() != "a\u0301" || frame.At(1, 0).Text() != "👩‍💻" || frame.At(3, 0).Text() != "日" || frame.At(5, 0).Text() != "!" {
		t.Fatalf("frame lost rich text: %+v", frame)
	}
	if frame.At(0, 0).Style.FG != style.ColorRed || frame.At(0, 0).Style.Attr != style.AttrBold || frame.At(3, 0).Style.FG != base.FG || frame.At(3, 0).Style.Attr != base.Attr {
		t.Fatal("native styles/reset lost in frame")
	}
}

func TestIntegration_PostUnicodeRelayoutComposition(t *testing.T) {
	be := memory.New(geom.Size{W: 12, H: 4})
	app, err := rovel.New(rovel.AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	label, sibling := widgets.NewLabel("initial"), widgets.NewLabel("sibling")
	stack := layout.NewVStackWithChildren([]layout.Child{layout.NewChild(label), layout.NewChild(sibling)})
	app.SetRoot(stack)
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	// Accepted asynchronously before Run, with the ordinary setter context.
	if err := app.Post(func(ctx *rovel.Ctx) { label.SetText(ctx, "👩‍💻\na\u0301") }); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- app.Run() }()
	t.Cleanup(func() {
		app.Quit()
		be.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("Run did not stop")
		}
		if err := app.Restore(); err != nil {
			t.Error(err)
		}
	})
	for _, tc := range []struct {
		text string
		rows int
	}{{"👩‍💻\na\u0301", 2}, {"♥️", 1}, {"日\n👩‍💻\na\u0301", 3}} {
		if tc.text != "👩‍💻\na\u0301" {
			if err := app.Post(func(ctx *rovel.Ctx) { label.SetText(ctx, tc.text) }); err != nil {
				t.Fatal(err)
			}
		}
		deadline := time.Now().Add(2 * time.Second)
		lines := strings.Split(tc.text, "\n")
		for {
			frame, ok := be.LastFrame()
			matches := ok && frame.At(0, tc.rows).Text() == "s"
			if matches {
				for row, line := range lines {
					if frame.At(0, row).Text() != line {
						matches = false
					}
				}
			}
			if matches {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("posted Unicode layout not presented: %q", tc.text)
			}
			time.Sleep(time.Millisecond)
		}
		geometry := make(chan bool, 1)
		if err := app.Post(func(ctx *rovel.Ctx) {
			geometry <- label.Rect().H == tc.rows && sibling.Rect().Y == tc.rows && stack.Children()[0] == label
		}); err != nil {
			t.Fatal(err)
		}
		select {
		case good := <-geometry:
			if !good {
				t.Fatal("allocation/identity mismatch")
			}
		case <-time.After(time.Second):
			t.Fatal("geometry check stalled")
		}
	}
}
