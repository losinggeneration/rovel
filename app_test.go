package rovel

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/losinggeneration/rovel/action"
	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/headless"
	"github.com/losinggeneration/rovel/backend/memory"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
)

func TestPost_ErrClosed(t *testing.T) {
	app, _ := New(AppOpts{})
	app.setClosed()

	err := app.Post(func(ctx *Ctx) {})
	if !errors.Is(err, ErrClosed) {
		t.Errorf("Post after closed: got %v, want ErrClosed", err)
	}
}

// TestPost_CloseCheckAndEnqueueAreAtomic pins the fix for the
// accepted-then-dropped race: Post must hold the close lock across both the
// closed check and the enqueue, so a concurrent setClosed cannot slip in
// between them and strand a callback that Post reported as accepted (nil).
//
// It freezes a Post at the enqueue step (by holding postMu) while it holds the
// close read-lock, then asserts a concurrent setClosed blocks until the enqueue
// completes. In the buggy version Post released the close lock before enqueuing,
// so setClosed would complete immediately.
func TestPost_CloseCheckAndEnqueueAreAtomic(t *testing.T) {
	app, _ := New(AppOpts{})

	// Hold postMu so the Post below parks at the enqueue step while still
	// holding closeMu as a reader.
	app.postMu.Lock()

	res := make(chan error, 1)
	go func() {
		res <- app.Post(func(*Ctx) {})
	}()

	// Spin until Post is holding closeMu as a reader (a write TryLock fails).
	// A successful TryLock means no reader yet, so release and retry until the
	// deadline (a buggy build never holds closeMu across the enqueue).
	deadline := time.Now().Add(time.Second)
	for app.closeMu.TryLock() {
		app.closeMu.Unlock()

		if time.Now().After(deadline) {
			break // buggy build: Post never persistently holds closeMu
		}

		runtime.Gosched()
	}

	closedDone := make(chan struct{})
	go func() {
		app.setClosed()
		close(closedDone)
	}()

	select {
	case <-closedDone:
		app.postMu.Unlock()
		t.Fatal("setClosed completed while a Post was mid-enqueue: close check and enqueue are not atomic")
	case <-time.After(100 * time.Millisecond):
		// Expected: setClosed is blocked behind the parked Post.
	}

	app.postMu.Unlock()

	if err := <-res; err != nil {
		t.Fatalf("Post that passed the closed check should return nil, got %v", err)
	}

	<-closedDone

	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 1 {
		t.Fatalf("accepted post not enqueued: queue length = %d, want 1", queued)
	}
}

func TestPost_FromGoroutine(t *testing.T) {
	app, _ := New(AppOpts{})

	var (
		wg     sync.WaitGroup
		posted atomic.Bool
	)

	wg.Add(1)

	go func() {
		defer wg.Done()

		err := app.Post(func(ctx *Ctx) {
			posted.Store(true)
		})
		if err != nil {
			t.Errorf("Post failed: %v", err)
		}
	}()

	wg.Wait()

	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 1 {
		t.Errorf("Expected 1 queued post, got %d", queued)
	}
}

func TestPost_OrderingFIFO(t *testing.T) {
	app, _ := New(AppOpts{})

	var (
		order []int
		mu    sync.Mutex
	)

	for i := range 5 {
		if err := app.Post(func(ctx *Ctx) {
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
		}); err != nil {
			t.Fatalf("Post failed: %v", err)
		}
	}

	ctx := app.mkCtx()
	app.postMu.Lock()

	for _, fn := range app.postQueue {
		fn(ctx)
	}

	app.postQueue = nil
	app.postMu.Unlock()

	mu.Lock()
	defer mu.Unlock()

	for i, v := range order {
		if v != i {
			t.Errorf("Order mismatch at %d: got %d, want %d", i, v, i)
		}
	}
}

func TestPost_NeverInline(t *testing.T) {
	app, _ := New(AppOpts{})

	var innerExecuted atomic.Bool

	if err := app.Post(func(ctx *Ctx) {
		if err := app.Post(func(ctx *Ctx) {
			innerExecuted.Store(true)
		}); err != nil {
			t.Errorf("inner Post failed: %v", err)
		}

		if innerExecuted.Load() {
			t.Error("Inner Post executed inline, should be deferred")
		}
	}); err != nil {
		t.Fatalf("outer Post failed: %v", err)
	}

	ctx := app.mkCtx()
	app.postMu.Lock()

	if len(app.postQueue) > 0 {
		fn := app.postQueue[0]
		app.postQueue = app.postQueue[1:]
		app.postMu.Unlock()
		fn(ctx)
	} else {
		app.postMu.Unlock()
	}

	app.postMu.Lock()

	if len(app.postQueue) != 1 {
		t.Errorf("Expected 1 queued inner post, got %d", len(app.postQueue))
	}

	app.postMu.Unlock()
}

func TestPost_NilFunc(t *testing.T) {
	app, _ := New(AppOpts{})

	err := app.Post(nil)
	if err != nil {
		t.Errorf("Post(nil) should return nil, got %v", err)
	}

	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 0 {
		t.Errorf("Post(nil) should not enqueue, got %d queued", queued)
	}
}

func TestCtx_Quit(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)

	ctx := app.mkCtx()

	if ctx.Quit == nil {
		t.Fatal("Ctx.Quit is nil")
	}

	ctx.Quit()

	if app.running.Load() {
		t.Error("Quit did not set running to false")
	}
}

func TestQuit_Idempotent(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)

	app.Quit()
	app.Quit()
	app.Quit()

	if app.running.Load() {
		t.Error("Quit should be idempotent")
	}
}

func TestQuit_FromClosedApp(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)
	app.setClosed()

	app.Quit()

	app.closeMu.RLock()
	closed := app.closed
	app.closeMu.RUnlock()

	if !closed {
		t.Error("Quit should preserve closed state")
	}
}

func TestCtx_Invalidate(t *testing.T) {
	app, _ := New(AppOpts{})

	ctx := app.mkCtx()

	ctx.Invalidate(geom.Rect{X: 0, Y: 0, W: 10, H: 10})

	if len(app.invalidRects) != 1 {
		t.Errorf("Expected 1 invalid rect, got %d", len(app.invalidRects))
	}
}

func TestCtx_InvalidateAll(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 80, H: 24}

	ctx := app.mkCtx()

	ctx.InvalidateAll()

	if len(app.invalidRects) != 1 {
		t.Errorf("Expected 1 invalid rect, got %d", len(app.invalidRects))
	}

	expected := geom.Rect{X: 0, Y: 0, W: 80, H: 24}
	if app.invalidRects[0] != expected {
		t.Errorf("Expected %v, got %v", expected, app.invalidRects[0])
	}
}

func TestCtx_InvalidateLayout(t *testing.T) {
	app, _ := New(AppOpts{})

	ctx := app.mkCtx()

	ctx.InvalidateLayout()

	if !app.layoutDirty {
		t.Error("InvalidateLayout did not set layoutDirty")
	}
}

func TestCtx_RequestFocus(t *testing.T) {
	app, _ := New(AppOpts{})
	app.nodes[ID(1)] = &nodeEntry{id: ID(1), rect: geom.Rect{X: 0, Y: 0, W: 10, H: 1}}
	app.nodes[ID(2)] = &nodeEntry{id: ID(2), rect: geom.Rect{X: 0, Y: 1, W: 10, H: 1}}
	app.focusedID = ID(1)

	ctx := app.mkCtx()

	ctx.RequestFocus(ID(2))

	if app.focusedID != ID(2) {
		t.Errorf("Expected focusedID=2, got %d", app.focusedID)
	}
	if ctx.FocusedID != ID(2) {
		t.Errorf("ctx.FocusedID=%d after RequestFocus in the same event, want 2", ctx.FocusedID)
	}
}

func TestFocus(t *testing.T) {
	app, _ := New(AppOpts{})
	app.nodes[ID(1)] = &nodeEntry{id: ID(1), rect: geom.Rect{X: 0, Y: 0, W: 10, H: 1}}
	app.nodes[ID(2)] = &nodeEntry{id: ID(2), rect: geom.Rect{X: 0, Y: 1, W: 10, H: 1}}
	app.focusedID = ID(1)

	app.Focus(ID(2))

	if app.focusedID != ID(2) {
		t.Errorf("Expected focusedID=2, got %d", app.focusedID)
	}
}

func TestPost_BoundedBatch(t *testing.T) {
	app, _ := New(AppOpts{})

	var executedCount int32

	for range 100 {
		if err := app.Post(func(ctx *Ctx) {
			atomic.AddInt32(&executedCount, 1)
		}); err != nil {
			t.Fatalf("Post failed: %v", err)
		}
	}

	ctx := app.mkCtx()

	app.postMu.Lock()

	count := 0
	for len(app.postQueue) > 0 && count < 64 {
		fn := app.postQueue[0]
		app.postQueue = app.postQueue[1:]
		count++

		app.postMu.Unlock()
		fn(ctx)
		app.postMu.Lock()
	}

	app.postMu.Unlock()

	if atomic.LoadInt32(&executedCount) != 64 {
		t.Errorf("Expected 64 posts executed in first batch, got %d", executedCount)
	}

	app.postMu.Lock()
	remaining := len(app.postQueue)
	app.postMu.Unlock()

	if remaining != 36 {
		t.Errorf("Expected 36 posts remaining, got %d", remaining)
	}
}

type testView struct {
	id        ID
	rect      geom.Rect
	focusable bool
	children  []View
}

type testPlacement struct {
	rect geom.Rect
}

func (p testPlacement) Resolve(root View, screenSize geom.Size) geom.Rect {
	return p.rect
}

func newTestView(focusable bool) *testView {
	return &testView{id: NewID(), focusable: focusable}
}

func (v *testView) ID() ID                   { return v.id }
func (v *testView) MinSize() geom.Size       { return geom.Size{W: 1, H: 1} }
func (v *testView) Layout(r geom.Rect)       { v.rect = r }
func (v *testView) Rect() geom.Rect          { return v.rect }
func (v *testView) Paint(d Drawer, ctx *Ctx) {}
func (v *testView) Handle(e Event, ctx *Ctx) bool {
	return false
}
func (v *testView) Focusable() bool  { return v.focusable }
func (v *testView) Children() []View { return v.children }

type testRoot struct {
	id       ID
	rect     geom.Rect
	children []View

	layoutFirstChildRect geom.Rect
}

func newTestRoot(children ...View) *testRoot {
	return &testRoot{id: NewID(), children: children}
}

func (r *testRoot) ID() ID             { return r.id }
func (r *testRoot) MinSize() geom.Size { return geom.Size{W: 1, H: 1} }
func (r *testRoot) Layout(gr geom.Rect) {
	r.rect = gr
	if len(r.children) > 0 {
		r.children[0].Layout(r.layoutFirstChildRect)
	}
}
func (r *testRoot) Rect() geom.Rect               { return r.rect }
func (r *testRoot) Paint(d Drawer, ctx *Ctx)      {}
func (r *testRoot) Handle(e Event, ctx *Ctx) bool { return false }
func (r *testRoot) Children() []View              { return r.children }

func containsRect(rects []geom.Rect, want geom.Rect) bool {
	for _, r := range rects {
		if r == want {
			return true
		}
	}

	return false
}

func TestLayout_InvalidatesOldAndNewRectsOnMove(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 10}

	child := newTestView(true)
	root := newTestRoot(child)
	root.layoutFirstChildRect = geom.Rect{X: 0, Y: 0, W: 5, H: 1}

	app.SetRoot(root)
	app.layout()
	app.invalidRects = nil

	oldRect := root.layoutFirstChildRect
	root.layoutFirstChildRect = geom.Rect{X: 0, Y: 1, W: 5, H: 1}
	newRect := root.layoutFirstChildRect

	app.layoutDirty = true
	app.layout()

	if !containsRect(app.invalidRects, oldRect) {
		t.Errorf("expected old rect to be invalidated: %v", oldRect)
	}

	if !containsRect(app.invalidRects, newRect) {
		t.Errorf("expected new rect to be invalidated: %v", newRect)
	}
}

func TestLayout_FocusRepair_WhenFocusedViewRemoved(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 10}

	a := newTestView(true)
	b := newTestView(true)
	root := newTestRoot(a, b)
	root.layoutFirstChildRect = geom.Rect{X: 0, Y: 0, W: 5, H: 1}

	app.SetRoot(root)
	app.layout()
	app.invalidRects = nil

	// Focus the first child, then remove it from the mounted tree.
	app.focusedID = a.ID()
	root.children = []View{b}

	app.layoutDirty = true
	app.layout()

	if app.focusedID != b.ID() {
		t.Fatalf("expected focus repaired to remaining focusable view, got %v want %v", app.focusedID, b.ID())
	}
}

func TestSetRequestFocus_ClearFocusDoesNotInvalidateAll(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 10}

	oldID := ID(1)
	oldRect := geom.Rect{X: 1, Y: 2, W: 3, H: 1}
	app.nodes[oldID] = &nodeEntry{id: oldID, rect: oldRect}
	app.focusedID = oldID

	app.setRequestFocus(0)

	if len(app.invalidRects) != 1 {
		t.Fatalf("expected 1 invalid rect, got %d", len(app.invalidRects))
	}

	if app.invalidRects[0] != oldRect {
		t.Fatalf("expected invalid rect %v, got %v", oldRect, app.invalidRects[0])
	}
}

func TestEnrichMouseEvent_WheelDoesNotPoison(t *testing.T) {
	app, _ := New(AppOpts{})

	// Simulate a wheel-up press (no corresponding release ever arrives).
	wheel := MouseEvent{
		Button: MouseButtonWheelUp,
		Action: event.MousePress,
		X:      5, Y: 5,
	}
	app.enrichMouseEvent(&wheel)

	// pressButton must remain None — wheel events should not set it.
	if app.mouse.pressButton != event.MouseButtonNone {
		t.Fatalf("pressButton = %v after wheel press, want MouseButtonNone",
			app.mouse.pressButton)
	}

	// A subsequent mouse move must stay a move, not be promoted to drag.
	move := MouseEvent{Action: event.MouseMove, X: 10, Y: 10}
	app.enrichMouseEvent(&move)

	if move.Action != event.MouseMove {
		t.Fatalf("move.Action = %v after wheel press, want MouseMove", move.Action)
	}

	if move.Button != event.MouseButtonNone {
		t.Fatalf("move.Button = %v after wheel press, want MouseButtonNone", move.Button)
	}
}

func TestCompactEventBatch_NetsQueuedWheelBacklog(t *testing.T) {
	app, _ := New(AppOpts{})

	batch := []Event{
		MouseEvent{Button: MouseButtonWheelDown, Action: event.MousePress, WheelDelta: 100},
		MouseEvent{Button: MouseButtonWheelUp, Action: event.MousePress, WheelDelta: 50},
		MouseEvent{Button: MouseButtonWheelDown, Action: event.MousePress, WheelDelta: 25},
		KeyEvent{Key: event.KeyTab},
	}

	got := app.compactEventBatch(batch)
	if len(got) != 2 {
		t.Fatalf("len(compacted) = %d, want 2", len(got))
	}

	me, ok := got[0].(MouseEvent)
	if !ok {
		t.Fatalf("got[0] = %T, want MouseEvent", got[0])
	}

	if me.Button != MouseButtonWheelDown || me.WheelDelta != 75 {
		t.Fatalf("compacted wheel = (%v,%d), want (%v,75)", me.Button, me.WheelDelta, MouseButtonWheelDown)
	}

	ke, ok := got[1].(KeyEvent)
	if !ok || ke.Key != event.KeyTab {
		t.Fatalf("got[1] = %#v, want KeyTab", got[1])
	}
}

func TestCtx_OverlayOperations(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)

	ctx := app.mkCtx()

	// Test that overlay operations are wired up
	if ctx.ShowOverlay == nil {
		t.Fatal("Ctx.ShowOverlay is nil")
	}

	if ctx.DismissOverlay == nil {
		t.Fatal("Ctx.DismissOverlay is nil")
	}

	if ctx.DismissOverlayByID == nil {
		t.Fatal("Ctx.DismissOverlayByID is nil")
	}
}

func TestCtx_ShowOverlayViaPost(t *testing.T) {
	app, _ := New(AppOpts{})

	var overlayShown bool
	var overlayID ID

	err := app.Post(func(ctx *Ctx) {
		o := ctx.ShowOverlay(OverlayOpts{
			Root:  &testView{id: NewID(), focusable: true},
			Modal: true,
			Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
		})
		if o != nil {
			overlayShown = true
			overlayID = o.ID()
		}
	})
	if err != nil {
		t.Fatalf("Post failed: %v", err)
	}

	// Execute the posted callback
	app.postMu.Lock()
	for _, fn := range app.postQueue {
		fn(app.mkCtx())
	}
	app.postQueue = nil
	app.postMu.Unlock()

	if !overlayShown {
		t.Error("overlay was not shown via Ctx.ShowOverlay")
	}

	if overlayID == 0 {
		t.Error("overlay ID should not be zero")
	}

	// Verify overlay is on stack
	if app.overlays.OverlayCount() != 1 {
		t.Errorf("overlay count = %d, want 1", app.overlays.OverlayCount())
	}
}

func TestCtx_DismissOverlayViaPost(t *testing.T) {
	app, _ := New(AppOpts{})

	// First show an overlay via app directly
	o := app.ShowOverlay(OverlayOpts{
		Root:  &testView{id: NewID(), focusable: true},
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})
	overlayID := o.ID()

	if app.overlays.OverlayCount() != 1 {
		t.Fatalf("setup: expected 1 overlay, got %d", app.overlays.OverlayCount())
	}

	// Dismiss via Ctx
	var dismissed bool
	err := app.Post(func(ctx *Ctx) {
		ctx.DismissOverlay()
		dismissed = true
	})
	if err != nil {
		t.Fatalf("Post failed: %v", err)
	}

	// Execute the posted callback
	app.postMu.Lock()
	for _, fn := range app.postQueue {
		fn(app.mkCtx())
	}
	app.postQueue = nil
	app.postMu.Unlock()

	if !dismissed {
		t.Error("overlay was not dismissed via Ctx.DismissOverlay")
	}

	if app.overlays.OverlayCount() != 0 {
		t.Errorf("overlay count = %d, want 0", app.overlays.OverlayCount())
	}

	_ = overlayID // suppress unused warning
}

func TestCtx_DismissOverlayByIDViaPost(t *testing.T) {
	app, _ := New(AppOpts{})

	// Show two overlays
	o1 := app.ShowOverlay(OverlayOpts{
		Root:  &testView{id: NewID(), focusable: true},
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})
	o2 := app.ShowOverlay(OverlayOpts{
		Root:  &testView{id: NewID(), focusable: true},
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	if app.overlays.OverlayCount() != 2 {
		t.Fatalf("setup: expected 2 overlays, got %d", app.overlays.OverlayCount())
	}

	// Dismiss bottom overlay by ID via Ctx
	var dismissed bool
	targetID := o1.ID()
	err := app.Post(func(ctx *Ctx) {
		ctx.DismissOverlayByID(targetID)
		dismissed = true
	})
	if err != nil {
		t.Fatalf("Post failed: %v", err)
	}

	// Execute the posted callback
	app.postMu.Lock()
	for _, fn := range app.postQueue {
		fn(app.mkCtx())
	}
	app.postQueue = nil
	app.postMu.Unlock()

	if !dismissed {
		t.Error("overlay was not dismissed via Ctx.DismissOverlayByID")
	}

	// Should have one overlay remaining (the top one)
	if app.overlays.OverlayCount() != 1 {
		t.Errorf("overlay count = %d, want 1", app.overlays.OverlayCount())
	}

	// The remaining overlay should be o2
	remaining := app.overlays.TopOverlay()
	if remaining == nil || remaining.ID() != o2.ID() {
		t.Error("wrong overlay remaining after dismiss by ID")
	}
}

func TestDismissOverlayByID_NonTopPreservesFocus(t *testing.T) {
	app, _ := New(AppOpts{})

	// Show two overlays
	overlay1Focus := &testView{id: NewID(), focusable: true}
	o1 := app.ShowOverlay(OverlayOpts{
		Root:  overlay1Focus,
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})
	overlay2Focus := &testView{id: NewID(), focusable: true}
	o2 := app.ShowOverlay(OverlayOpts{
		Root:  overlay2Focus,
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	if app.focusedID != overlay2Focus.ID() {
		t.Fatalf("focusedID after showing top overlay = %v, want %v", app.focusedID, overlay2Focus.ID())
	}

	// Dismiss bottom overlay by ID
	// Focus should NOT be restored since o2 is still on top
	targetID := o1.ID()
	dismissed := app.DismissOverlayByID(targetID)

	if dismissed == nil {
		t.Fatal("expected non-nil dismissed overlay")
	}

	// Should have one overlay remaining (the top one)
	if app.overlays.OverlayCount() != 1 {
		t.Errorf("overlay count = %d, want 1", app.overlays.OverlayCount())
	}

	// The remaining overlay should be o2
	remaining := app.overlays.TopOverlay()
	if remaining == nil || remaining.ID() != o2.ID() {
		t.Error("wrong overlay remaining after dismiss by ID")
	}

	if app.focusedID != overlay2Focus.ID() {
		t.Fatalf("focusedID after dismissing non-top overlay = %v, want %v", app.focusedID, overlay2Focus.ID())
	}

	if app.focusedID == overlay1Focus.ID() {
		t.Fatal("dismissing a lower overlay restored focus to the wrong overlay")
	}
}

func TestDismissOverlayByID_TopRestoresFocus(t *testing.T) {
	app, _ := New(AppOpts{})

	baseFocus := NewID()
	app.focusedID = baseFocus

	overlayFocus := &testView{id: NewID(), focusable: true}
	o := app.ShowOverlay(OverlayOpts{
		Root:  overlayFocus,
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	if app.focusedID != overlayFocus.ID() {
		t.Fatalf("focusedID after showing modal overlay = %v, want %v", app.focusedID, overlayFocus.ID())
	}

	dismissed := app.DismissOverlayByID(o.ID())
	if dismissed == nil {
		t.Fatal("expected non-nil dismissed overlay")
	}

	if app.focusedID != baseFocus {
		t.Fatalf("focusedID after dismissing top overlay by ID = %v, want %v", app.focusedID, baseFocus)
	}
}

func TestDismissOverlayByID_CleansUpScopeMemory(t *testing.T) {
	app, _ := New(AppOpts{})

	// Show an overlay
	o := app.ShowOverlay(OverlayOpts{
		Root:  &testView{id: NewID(), focusable: true},
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	overlayID := o.ID()

	// Dismiss by ID
	dismissed := app.DismissOverlayByID(overlayID)

	if dismissed == nil {
		t.Fatal("expected non-nil dismissed overlay")
	}

	// Scope memory should be cleaned up
	if _, exists := app.scopeMemory[overlayID]; exists {
		t.Error("scope memory not cleaned up after DismissOverlayByID")
	}
}

func TestDismissOverlayByID_UnknownIDIsHarmless(t *testing.T) {
	app, _ := New(AppOpts{})

	// Show an overlay
	app.ShowOverlay(OverlayOpts{
		Root:  &testView{id: NewID(), focusable: true},
		Modal: true,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	// Try to dismiss unknown ID
	dismissed := app.DismissOverlayByID(ID(999999))

	if dismissed != nil {
		t.Error("expected nil for unknown ID")
	}

	// Existing overlay should still be there
	if app.overlays.OverlayCount() != 1 {
		t.Errorf("overlay count = %d, want 1", app.overlays.OverlayCount())
	}
}

func TestQuit_WakesEventLoop(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)

	// Quit should wake the loop (test by checking it sends to wakeCh)
	select {
	case app.wakeCh <- struct{}{}:
		// Already has pending wakeup, that's fine
	default:
	}

	// Drain the channel
	select {
	case <-app.wakeCh:
	default:
	}

	// Quit should wake
	app.Quit()

	select {
	case <-app.wakeCh:
		// Good: Quit woke the loop
	default:
		t.Error("Quit did not wake the event loop")
	}
}

func TestShowOverlay_NonModalDoesNotStealFocus(t *testing.T) {
	app, _ := New(AppOpts{})
	baseFocus := NewID()
	app.focusedID = baseFocus

	overlayFocus := &testView{id: NewID(), focusable: true}
	app.ShowOverlay(OverlayOpts{
		Root:  overlayFocus,
		Modal: false,
		Place: testPlacement{rect: geom.Rect{X: 0, Y: 0, W: 10, H: 5}},
	})

	if app.focusedID != baseFocus {
		t.Fatalf("focusedID after showing non-modal overlay = %v, want %v", app.focusedID, baseFocus)
	}
}

func TestQuit_UnblocksIdleRun(t *testing.T) {
	be := headless.New(geom.Size{W: 80, H: 24})
	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app.SetRoot(&testRoot{id: NewID()})
	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	time.Sleep(20 * time.Millisecond)
	app.Quit()
	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after Quit while idle")
	}
}

func TestQuit_RepeatedCallsAreIdempotent(t *testing.T) {
	app, _ := New(AppOpts{})
	app.running.Store(true)

	// Drain channel
	select {
	case <-app.wakeCh:
	default:
	}

	// Multiple Quit calls should all work
	app.Quit()
	app.Quit()
	app.Quit()

	// All should have sent to wakeCh (but only one survives due to buffer)
	// This test just verifies no panic or deadlock
	if app.running.Load() {
		t.Error("running should be false after Quit")
	}
}

func TestQuit_RacesWithQueuedPosts(t *testing.T) {
	be := headless.New(geom.Size{W: 80, H: 24})
	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app.SetRoot(&testRoot{id: NewID()})
	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	var ran atomic.Int32
	postErr := make(chan error, 1)
	go func() {
		postErr <- app.Post(func(ctx *Ctx) {
			ran.Add(1)
			ctx.InvalidateAll()
		})
		app.Quit()
	}()

	select {
	case err := <-postErr:
		if err != nil {
			t.Fatalf("Post failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for post result")
	}

	be.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after Quit racing with queued posts")
	}

	if ran.Load() > 1 {
		t.Fatalf("queued post ran %d times, want at most 1", ran.Load())
	}
}

func TestPostInvalidate_SchedulesRepaint(t *testing.T) {
	app, _ := New(AppOpts{})

	err := app.PostInvalidate(geom.Rect{X: 0, Y: 0, W: 10, H: 10})
	if err != nil {
		t.Fatalf("PostInvalidate failed: %v", err)
	}

	// Verify it was queued
	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 1 {
		t.Errorf("expected 1 queued post, got %d", queued)
	}

	// Execute and verify invalidation
	app.postMu.Lock()
	for _, fn := range app.postQueue {
		fn(app.mkCtx())
	}
	app.postQueue = nil
	app.postMu.Unlock()

	// Check that the rect was invalidated
	found := false
	for _, r := range app.invalidRects {
		if r == (geom.Rect{X: 0, Y: 0, W: 10, H: 10}) {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected rect to be invalidated")
	}
}

func TestPostInvalidateAll_SchedulesFullRepaint(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 80, H: 24}

	err := app.PostInvalidateAll()
	if err != nil {
		t.Fatalf("PostInvalidateAll failed: %v", err)
	}

	// Verify it was queued
	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 1 {
		t.Errorf("expected 1 queued post, got %d", queued)
	}

	// Execute and verify invalidation
	app.postMu.Lock()
	for _, fn := range app.postQueue {
		fn(app.mkCtx())
	}
	app.postQueue = nil
	app.postMu.Unlock()

	// Check that entire screen was invalidated
	found := false
	for _, r := range app.invalidRects {
		if r == (geom.Rect{X: 0, Y: 0, W: 80, H: 24}) {
			found = true
			break
		}
	}

	if !found {
		t.Error("expected full screen to be invalidated")
	}
}

func TestPostInvalidateFromGoroutine(t *testing.T) {
	app, _ := New(AppOpts{})

	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()

		err := app.PostInvalidate(geom.Rect{X: 5, Y: 5, W: 20, H: 10})
		if err != nil {
			t.Errorf("PostInvalidate from goroutine failed: %v", err)
		}
	}()

	wg.Wait()

	// Should have been queued
	app.postMu.Lock()
	queued := len(app.postQueue)
	app.postMu.Unlock()

	if queued != 1 {
		t.Errorf("expected 1 queued post, got %d", queued)
	}
}

// floodBackend is a backend.Backend whose ReadEvent never blocks: it returns an
// endless stream of key events. This lets a test force App.readEvents to fill
// eventCh and park on a send.
type floodBackend struct{}

func (floodBackend) Enable() (geom.Size, error) { return geom.Size{W: 80, H: 24}, nil }
func (floodBackend) Restore() error             { return nil }
func (floodBackend) ReadEvent() event.Event     { return event.KeyEvent{Key: event.KeyRune, Rune: 'x'} }
func (floodBackend) Size() geom.Size            { return geom.Size{W: 80, H: 24} }

// After the app loop exits, App.readEvents must not park forever on a send into
// an eventCh that no one drains. With an endless input stream the forwarder
// fills eventCh and blocks on a send; setClosed must then unblock it so the
// goroutine (and eventCh) can't leak.
func TestReadEvents_ForwarderExitsAfterClose(t *testing.T) {
	app, _ := New(AppOpts{Backend: floodBackend{}})
	app.host = newAppHost(floodBackend{})
	app.running.Store(true)

	go app.readEvents()

	// Wait until the forwarder has filled eventCh and is blocked on a send.
	deadline := time.Now().Add(2 * time.Second)
	for len(app.eventCh) < cap(app.eventCh) {
		if time.Now().After(deadline) {
			t.Fatal("forwarder never filled eventCh")
		}

		runtime.Gosched()
	}

	// Simulate the app loop exiting; this must release the blocked send.
	app.setClosed()

	closed := make(chan struct{})
	go func() {
		for range app.eventCh { //nolint:revive // drain until closed
		}

		close(closed)
	}()

	select {
	case <-closed:
		// Forwarder exited and closed eventCh: no leak.
	case <-time.After(2 * time.Second):
		t.Fatal("readEvents leaked: eventCh not closed after setClosed")
	}
}

func TestPost_DrainsBacklogLargerThanBatchWithoutEvents(t *testing.T) {
	be := headless.New(geom.Size{W: 80, H: 24})
	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app.SetRoot(&testRoot{id: NewID()})
	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	done := make(chan error, 1)
	go func() { done <- app.Run() }()

	// Hold the loop inside the post-drain phase so a backlog larger than one
	// drain batch accumulates while only a single wake signal is buffered.
	started := make(chan struct{})
	release := make(chan struct{})

	if err := app.Post(func(ctx *Ctx) {
		close(started)
		<-release
	}); err != nil {
		t.Fatalf("Post: %v", err)
	}

	<-started

	var ran atomic.Int32

	const n = 3 * 64 // several drain batches worth
	for range n {
		if err := app.Post(func(ctx *Ctx) {
			ran.Add(1)
		}); err != nil {
			t.Fatalf("Post: %v", err)
		}
	}

	close(release)

	// Every queued post must run without any external event arriving.
	deadline := time.After(2 * time.Second)
	for ran.Load() < n {
		select {
		case <-deadline:
			t.Fatalf("post backlog stalled: %d of %d ran without an external event", ran.Load(), n)
		case <-time.After(time.Millisecond):
		}
	}

	app.Quit()
	be.Close()
	<-done
}

func TestRestore_BeforeEnableIsSafe(t *testing.T) {
	app, err := New(AppOpts{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// The documented pattern is `defer app.Restore()`; if Enable never ran
	// (or failed), Restore must be a safe no-op, not a panic.
	if err := app.Restore(); err != nil {
		t.Fatalf("Restore before Enable: %v", err)
	}
}

// failingFeaturesBackend wraps the headless backend with a SetInputFeatures
// that always fails, to exercise Enable's post-raw-mode error paths.
type failingFeaturesBackend struct {
	*headless.Backend
}

var errFeaturesUnavailable = errors.New("input features unavailable")

func (b *failingFeaturesBackend) SetInputFeatures(backend.InputFeatures) error {
	return errFeaturesUnavailable
}

func TestEnable_FailureAfterBackendEnableRestoresBackend(t *testing.T) {
	be := &failingFeaturesBackend{Backend: headless.New(geom.Size{W: 80, H: 24})}

	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app.SetRoot(&testRoot{id: NewID()})

	err = app.Enable()
	if !errors.Is(err, errFeaturesUnavailable) {
		t.Fatalf("Enable: got %v, want errFeaturesUnavailable", err)
	}

	// The backend was enabled (raw mode on a real terminal); a failed Enable
	// must not leave it that way.
	if !be.Restored() {
		t.Fatal("Enable failed after backend Enable but did not restore the backend")
	}

	// And the user's deferred Restore must still be safe.
	if err := app.Restore(); err != nil {
		t.Fatalf("Restore after failed Enable: %v", err)
	}
}

func collectFocusChanges(app *App) *[]FocusChange {
	changes := &[]FocusChange{}
	app.SetFocusObserver(func(change FocusChange) {
		*changes = append(*changes, change)
	})
	return changes
}

func TestFocusObserver_ReportsExplicitFocusTransitions(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 80, H: 24}
	changes := collectFocusChanges(app)

	first := newMockNode(true)
	second := newMockNode(true)
	app.root = newMockContainer(first, second)
	app.rebuildTree()

	app.Focus(first.ID())
	if len(*changes) != 1 || (*changes)[0] != (FocusChange{From: 0, To: first.ID()}) {
		t.Fatalf("changes = %v, want one transition from 0 to first", *changes)
	}

	app.Focus(second.ID())
	if len(*changes) != 2 || (*changes)[1] != (FocusChange{From: first.ID(), To: second.ID()}) {
		t.Fatalf("changes = %v, want second transition first->second", *changes)
	}

	app.Focus(second.ID())
	if len(*changes) != 2 {
		t.Fatalf("no-op focus request reported a transition: %v", *changes)
	}
}

func TestFocusObserver_ReportsStartupAutoFocus(t *testing.T) {
	app, err := New(AppOpts{Backend: memory.New(geom.Size{W: 40, H: 10})})
	if err != nil {
		t.Fatal(err)
	}
	changes := collectFocusChanges(app)
	first := newMockNode(true)
	second := newMockNode(true)
	app.SetRoot(newMockContainer(first, second))

	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Restore() })

	if len(*changes) != 1 {
		t.Fatalf("changes = %v, want exactly the startup auto-focus transition", *changes)
	}
	if got := (*changes)[0]; got.From != 0 || got.To != first.ID() {
		t.Fatalf("auto-focus transition = %v, want 0 -> first focusable", got)
	}
}

func TestFocusObserver_ReportsRepairAfterRemoval(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 80, H: 24}
	changes := collectFocusChanges(app)

	removed := newMockNode(true)
	app.root = newMockContainer(removed)
	app.rebuildTree()
	app.Focus(removed.ID())
	if len(*changes) != 1 {
		t.Fatalf("changes = %v, want initial focus transition", *changes)
	}

	replacement := newMockNode(true)
	app.root = newMockContainer(replacement)
	app.rebuildTree()
	app.ensureValidFocus()

	if len(*changes) != 2 {
		t.Fatalf("changes = %v, want a repair transition after removal", *changes)
	}
	if got := (*changes)[1]; got.From != removed.ID() || got.To == removed.ID() {
		t.Fatalf("repair transition = %v, want from removed view to a different target", got)
	}
}

func TestFocusObserver_ReportsFocusClear(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 80, H: 24}
	changes := collectFocusChanges(app)

	only := newMockNode(true)
	app.root = newMockContainer(only)
	app.rebuildTree()
	app.Focus(only.ID())

	app.root = newMockContainer(newMockNode(false))
	app.rebuildTree()
	app.ensureValidFocus()

	if len(*changes) != 2 {
		t.Fatalf("changes = %v, want a clear-focus transition", *changes)
	}
	if got := (*changes)[1]; got.From != only.ID() || got.To != 0 {
		t.Fatalf("clear transition = %v, want from focused view to 0", got)
	}
}

// clipboardErrBackend is a headless backend that also implements
// backend.ClipboardBackend, returning a fixed error from ClipboardWrite.
type clipboardErrBackend struct {
	*headless.Backend

	err error
}

func (b *clipboardErrBackend) ClipboardWrite(string) error    { return b.err }
func (b *clipboardErrBackend) ClipboardRead() (string, error) { return "", nil }

// A clipboard write failure must be routed into the error buffer instead of
// being silently swallowed.
func TestClipboardWriteError_RoutedToErrbuf(t *testing.T) {
	wantErr := errors.New("clipboard boom")
	be := &clipboardErrBackend{Backend: headless.New(geom.Size{W: 80, H: 24}), err: wantErr}

	app := enableSignalApp(t, be, newCountingRoot())
	defer be.Close()

	ctx := app.mkCtx()
	if ctx.ClipboardWrite == nil {
		t.Fatal("ClipboardWrite closure should be wired")
	}

	ctx.ClipboardWrite("hello")

	if !containsErr(app.Errors(), wantErr) {
		t.Fatalf("clipboard error not routed to errbuf: %v", app.Errors())
	}
}

// A successful clipboard write records nothing.
func TestClipboardWriteSuccess_NoError(t *testing.T) {
	be := &clipboardErrBackend{Backend: headless.New(geom.Size{W: 80, H: 24}), err: nil}

	app := enableSignalApp(t, be, newCountingRoot())
	defer be.Close()

	app.mkCtx().ClipboardWrite("hello")

	if len(app.Errors()) != 0 {
		t.Fatalf("successful clipboard write recorded errors: %v", app.Errors())
	}
}

// TerminalSize reports the physical terminal size while Size reports the
// (possibly smaller) render region.
func TestTerminalSizeVsRenderSize(t *testing.T) {
	be := headless.New(geom.Size{W: 80, H: 24})

	app, err := New(AppOpts{Backend: be, RenderSize: geom.Size{W: 40, H: 10}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	app.SetRoot(newCountingRoot())

	if err := app.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	defer be.Close()

	if got := app.Size(); got != (geom.Size{W: 40, H: 10}) {
		t.Errorf("Size() = %v, want render region 40x10", got)
	}

	if got := app.TerminalSize(); got != (geom.Size{W: 80, H: 24}) {
		t.Errorf("TerminalSize() = %v, want terminal 80x24", got)
	}
}

func containsErr(errs []error, target error) bool {
	for _, e := range errs {
		if errors.Is(e, target) {
			return true
		}
	}

	return false
}

func TestTerminalReplyBypassesFocusedInputDispatch(t *testing.T) {
	var got event.TerminalReplyEvent
	app, err := New(AppOpts{OnTerminalReply: func(reply event.TerminalReplyEvent) { got = reply }})
	if err != nil {
		t.Fatal(err)
	}
	want := event.TerminalReplyEvent{Sequence: "\x1b]11;rgb:00/11/22\x1b\\"}
	app.handleEvent(want)
	if got != want {
		t.Fatalf("reply = %#v, want %#v", got, want)
	}
}

func TestSuspendLifecycleHooks(t *testing.T) {
	for _, path := range []string{"direct", "signal"} {
		t.Run(path, func(t *testing.T) {
			be := newSignalBackend(geom.Size{W: 80, H: 24})
			root := newCountingRoot()
			var order []string
			var paintsBefore int32
			app, err := New(AppOpts{
				Backend: be,
				OnSuspend: func() error {
					if be.suspendCalls.Load() != 0 {
						t.Error("suspend hook ran after backend suspension")
					}
					order = append(order, "suspend")
					return nil
				},
				OnResume: func() error {
					if be.suspendCalls.Load() != 1 {
						t.Error("resume hook ran before backend resumed")
					}
					if root.paints.Load() != paintsBefore {
						t.Error("resume hook ran after repaint")
					}
					order = append(order, "resume")
					return nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			app.SetRoot(root)
			if err := app.Enable(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Restore(); err != nil {
					t.Error(err)
				}
			}()
			paintsBefore = root.paints.Load()
			if path == "direct" {
				if err := app.Suspend(); err != nil {
					t.Fatal(err)
				}
			} else {
				app.opts.OnResume = func() error {
					if be.suspendCalls.Load() != 1 {
						t.Error("resume hook ran before backend resumed")
					}
					order = append(order, "resume")
					app.Quit()
					return nil
				}
				be.sigCh <- backend.SignalSuspend
				if err := app.Run(); err != nil {
					t.Fatal(err)
				}
				be.Close()
			}
			if len(order) != 2 || order[0] != "suspend" || order[1] != "resume" {
				t.Fatalf("hook order = %v", order)
			}
		})
	}
}

func TestSuspendLifecycleHookErrors(t *testing.T) {
	want := errors.New("lifecycle failure")
	for _, phase := range []string{"suspend", "backend", "resume", "unsupported"} {
		t.Run(phase, func(t *testing.T) {
			be := newSignalBackend(geom.Size{W: 20, H: 4})
			var hooks []string
			opts := AppOpts{
				Backend: be,
				OnSuspend: func() error {
					hooks = append(hooks, "suspend")
					if phase == "suspend" {
						return want
					}
					return nil
				},
				OnResume: func() error {
					hooks = append(hooks, "resume")
					if phase == "resume" {
						return want
					}
					return nil
				},
			}
			if phase == "backend" {
				be.suspendErr = want
			}
			if phase == "unsupported" {
				opts.Backend = headless.New(geom.Size{W: 20, H: 4})
			}
			app, err := New(opts)
			if err != nil {
				t.Fatal(err)
			}
			app.SetRoot(newCountingRoot())
			if err := app.Enable(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := app.Restore(); err != nil {
					t.Error(err)
				}
			}()
			err = app.Suspend()
			if phase == "unsupported" {
				if !errors.Is(err, ErrSuspendUnsupported) || len(hooks) != 0 {
					t.Fatalf("unsupported = %v, hooks %v", err, hooks)
				}
				return
			}
			if !errors.Is(err, want) {
				t.Fatalf("Suspend = %v", err)
			}
			if phase == "suspend" && be.suspendCalls.Load() != 0 {
				t.Fatal("backend suspended after failing hook")
			}
			if phase != "resume" && len(hooks) != 1 {
				t.Fatalf("resume ran after failure: %v", hooks)
			}
		})
	}
}

func TestClipboardWriteOverrideReachesSharedContext(t *testing.T) {
	be := &clipboardErrBackend{Backend: headless.New(geom.Size{W: 20, H: 4}), err: errors.New("backend should not run")}
	app := enableSignalApp(t, be, newCountingRoot())
	defer be.Close()
	want := errors.New("writer failed")
	var copied string
	app.opts.ClipboardWrite = func(s string) error { copied = s; return want }
	app.ctx = nil
	app.mkCtx().ClipboardWrite("hello")
	if copied != "hello" || !containsErr(app.Errors(), want) {
		t.Fatalf("copy=%q errors=%v", copied, app.Errors())
	}
}

func TestResetMouseStateDropsClicksAndGrab(t *testing.T) {
	app, err := New(AppOpts{})
	if err != nil {
		t.Fatal(err)
	}
	press := MouseEvent{Button: MouseButtonLeft, Action: event.MousePress, X: 2, Y: 1}
	release := press
	release.Action = event.MouseRelease
	app.enrichMouseEvent(&press)
	app.enrichMouseEvent(&release)
	app.enrichMouseEvent(&press)
	if press.ClickCount != 2 {
		t.Fatalf("count before reset = %d", press.ClickCount)
	}
	app.mouse.grab = newCountingRoot()
	app.ResetMouseState()
	if app.mouse != (mouseState{}) {
		t.Fatalf("mouse after reset = %+v", app.mouse)
	}
	move := MouseEvent{Action: event.MouseMove, X: 3, Y: 1}
	app.enrichMouseEvent(&move)
	if move.Action != event.MouseMove {
		t.Fatal("stale press promoted motion to drag")
	}
	app.enrichMouseEvent(&press)
	if press.ClickCount != 1 {
		t.Fatalf("count after reset = %d", press.ClickCount)
	}
}

type wheelRoutingView struct {
	*testView
	events  []Event
	consume bool
}

func (v *wheelRoutingView) Handle(e Event, ctx *Ctx) bool {
	v.events = append(v.events, e)
	return v.consume
}

func TestUnhandledOverlayWheelReachesRoot(t *testing.T) {
	for _, mode := range []string{"ignored", "handled", "outside", "nonmodal", "click", "release"} {
		t.Run(mode, func(t *testing.T) {
			root := &wheelRoutingView{testView: newTestView(true), consume: true}
			overlay := &wheelRoutingView{testView: newTestView(true), consume: mode == "handled"}
			app, err := New(AppOpts{})
			if err != nil {
				t.Fatal(err)
			}
			app.size = geom.Size{W: 20, H: 8}
			app.SetRoot(root)
			root.Layout(geom.Rect{W: 20, H: 8})
			app.ShowOverlay(OverlayOpts{Root: overlay, Modal: mode != "nonmodal", Place: testPlacement{rect: geom.Rect{W: 8, H: 3}}})
			focused := app.focusedID
			e := MouseEvent{Button: event.MouseButtonWheelUp, Action: event.MousePress, X: 1, Y: 1, WheelDelta: 2, Mod: event.ModAlt}
			if mode == "outside" {
				e.X = 15
			}
			if mode == "click" {
				e.Button = event.MouseButtonLeft
			}
			if mode == "release" {
				e.Action = event.MouseRelease
			}
			app.handleMouseEvent(e)
			wantRoot := mode == "ignored" || mode == "outside" || mode == "nonmodal"
			wantCount := 0
			if wantRoot {
				wantCount = 1
			}
			if got := len(root.events); got != wantCount {
				t.Fatalf("root events=%v want delivery=%t", root.events, wantRoot)
			}
			if wantRoot && root.events[0] != e {
				t.Fatalf("root event=%v want %v", root.events[0], e)
			}
			wantOverlay := mode != "outside"
			wantCount = 0
			if wantOverlay {
				wantCount = 1
			}
			if len(overlay.events) != wantCount {
				t.Fatalf("overlay events=%v", overlay.events)
			}
			if app.focusedID != focused {
				t.Fatal("wheel changed overlay focus")
			}
			if isWheelMouseEvent(e) && app.mouse.grab != nil {
				t.Fatal("wheel acquired mouse grab")
			}
		})
	}
}

func TestWheelPolicyAppliedOnceBeforeOverlayFallback(t *testing.T) {
	app, err := New(AppOpts{WheelScrollLines: new(3)})
	if err != nil {
		t.Fatal(err)
	}
	root := &wheelRoutingView{testView: newTestView(true), consume: true}
	overlay := &wheelRoutingView{testView: newTestView(true)}
	app.SetRoot(root)
	root.Layout(geom.Rect{W: 20, H: 10})
	app.ShowOverlay(OverlayOpts{Root: overlay, Modal: true, Place: testPlacement{rect: geom.Rect{W: 10, H: 5}}})
	e := MouseEvent{Button: MouseButtonWheelUp, Action: event.MousePress, X: 1, Y: 1, WheelDelta: 2, Mod: event.ModAlt}
	app.handleMouseEvent(e)
	if len(root.events) != 1 || len(overlay.events) != 1 {
		t.Fatalf("root=%v overlay=%v", root.events, overlay.events)
	}
	for _, events := range [][]Event{root.events, overlay.events} {
		if events[0].(MouseEvent).ScrollLines() != 30 {
			t.Fatalf("event=%+v", events[0])
		}
	}
	app.SetWheelScrollLines(2)
	root.events = nil
	app.handleMouseEvent(e)
	if root.events[0].(MouseEvent).ScrollLines() != 20 {
		t.Fatalf("reloaded=%+v", root.events[0])
	}
	batch := app.compactEventBatch([]Event{e, e})
	if len(batch) != 2 {
		t.Fatal("configured wheel events compacted before acceleration")
	}
}

func TestLayoutPreservesMountedGrab(t *testing.T) {
	app, _ := New(AppOpts{})
	root := newCountingRoot()
	app.SetRoot(root)
	app.layout()
	app.mouse.grab = root
	for range 2 {
		app.InvalidateLayout()
		app.layout()
		if app.mouse.grab != root {
			t.Fatal("relayout canceled mounted grab")
		}
	}
}

func TestStructuralLayoutRepairsRemovedCaptureAndFocus(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 5}
	a, b := newTestView(true), newTestView(true)
	root := newTestRoot(a, b)
	app.SetRoot(root)
	app.layout()
	app.setRequestFocus(a.ID())
	app.mouse.grab = b
	root.children = []View{b, a, newTestView(false)}
	app.InvalidateLayout()
	app.layout()
	if app.focusedID != a.ID() || app.mouse.grab != b {
		t.Fatal("reorder lost focus/capture")
	}
	root.children = []View{b}
	app.InvalidateLayout()
	app.layout()
	if app.focusedID != b.ID() || app.mouse.grab != b {
		t.Fatal("focus removal not repaired")
	}
	root.children = nil
	app.InvalidateLayout()
	app.layout()
	if app.focusedID != 0 || app.mouse.grab != nil {
		t.Fatal("removed focus/capture remains")
	}
}

func TestOverlaySetRootPreservesIdentityAndModalFocus(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 5}
	main := newTestView(true)
	app.SetRoot(main)
	app.layout()
	app.setRequestFocus(main.ID())
	old, next := newTestView(true), newTestView(true)
	dismissed := 0
	o := app.ShowOverlay(OverlayOpts{Root: old, Modal: true, Place: testPlacement{geom.Rect{X: 2, Y: 1, W: 10, H: 3}}, OnDismiss: func() { dismissed++ }})
	id, rect, saved := o.ID(), o.Rect(), o.SavedFocus()
	app.mouse.grab = old
	o.SetRoot(app.mkCtx(), next)
	if !app.layoutDirty {
		t.Fatal("root mutation did not request layout")
	}
	app.layout()
	if o.ID() != id || o.Rect() != rect || o.SavedFocus() != saved || app.overlays.TopOverlay() != o || dismissed != 0 {
		t.Fatal("overlay identity/placement/dismissal changed")
	}
	if app.focusedID != next.ID() || app.mouse.grab != nil {
		t.Fatal("modal focus/capture not repaired")
	}
	if _, mounted := app.nodes[old.ID()]; mounted {
		t.Fatal("old root still mounted")
	}
	if app.hitTest(next, 3, 2) != next {
		t.Fatal("new content cannot be hit tested")
	}
}

type interceptView struct {
	*testView
	before   func(MouseEvent, *Ctx) bool
	received []MouseEvent
}

func (v *interceptView) BeforeMouse(e MouseEvent, ctx *Ctx) bool {
	if v.before != nil {
		return v.before(e, ctx)
	}
	return false
}
func (v *interceptView) Handle(e Event, ctx *Ctx) bool {
	if me, ok := e.(MouseEvent); ok {
		v.received = append(v.received, me)
	}
	return true
}
func TestMouseInterceptionRaiseConsumeAndCapture(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 30, H: 10}
	app.SetRoot(newTestView(false))
	app.layout()
	child := &interceptView{testView: newTestView(true)}
	parent := &interceptView{testView: newTestView(false)}
	parent.children = []View{child}
	o := app.ShowOverlay(OverlayOpts{Root: parent, Place: testPlacement{geom.Rect{W: 15, H: 5}}})
	app.ShowOverlay(OverlayOpts{Root: newTestView(false), Place: testPlacement{geom.Rect{X: 20, W: 5, H: 5}}})
	child.Layout(parent.Rect())
	app.updateBounds()
	calls := 0
	consume := false
	parent.before = func(e MouseEvent, ctx *Ctx) bool {
		calls++
		if e.Action == event.MousePress {
			app.RaiseOverlay(o.ID())
		}
		return consume
	}
	press := MouseEvent{X: 2, Y: 2, Action: event.MousePress, Button: event.MouseButtonLeft}
	app.handleEvent(press)
	if calls != 1 || len(child.received) != 1 || app.mouse.grab != child || app.overlays.TopOverlay() != o {
		t.Fatal("raise/continue did not deliver once to descendant")
	}
	app.handleEvent(MouseEvent{X: 29, Y: 9, Action: event.MouseDrag, Button: event.MouseButtonLeft})
	app.handleEvent(MouseEvent{X: 29, Y: 9, Action: event.MouseRelease, Button: event.MouseButtonLeft})
	if calls != 3 || len(child.received) != 3 || app.mouse.grab != nil {
		t.Fatal("capture path lost outside original bounds")
	}
	consume = true
	app.handleEvent(press)
	if calls != 4 || len(child.received) != 3 || app.mouse.grab != nil {
		t.Fatal("consumed press reached child or captured it")
	}
	consume = false
	parent.before = func(e MouseEvent, ctx *Ctx) bool { parent.children = nil; ctx.InvalidateLayout(); return false }
	app.handleEvent(press)
	if len(child.received) != 3 || app.mouse.grab != nil {
		t.Fatal("dispatch reached removed child")
	}
}

func TestBeforeEventPreemptsOverlaySemanticActions(t *testing.T) {
	filters, resolves := 0, 0
	app, _ := New(AppOpts{BeforeEvent: func(e Event, ctx *Ctx) bool { filters++; return true }, ResolveAction: func(e KeyEvent, v View) (action.Action, bool) { resolves++; return action.Cancel, true }})
	app.size = geom.Size{W: 20, H: 5}
	app.SetRoot(newTestView(true))
	app.layout()
	o := app.ShowOverlay(OverlayOpts{Root: newTestView(true), Modal: true, Place: testPlacement{geom.Rect{W: 10, H: 5}}})
	app.handleEvent(KeyEvent{Key: event.KeyEsc})
	if filters != 1 || resolves != 0 || app.overlays.TopOverlay() != o {
		t.Fatal("filter did not preempt resolver/modal dispatch")
	}
}

func TestInterceptionRespectsOverlappingAndModalWindows(t *testing.T) {
	app, _ := New(AppOpts{})
	app.size = geom.Size{W: 20, H: 10}
	main := &interceptView{testView: newTestView(false)}
	app.SetRoot(main)
	app.layout()
	lower := &interceptView{testView: newTestView(false)}
	upper := &interceptView{testView: newTestView(false)}
	app.ShowOverlay(OverlayOpts{Root: lower, Place: testPlacement{geom.Rect{W: 10, H: 5}}})
	app.ShowOverlay(OverlayOpts{Root: upper, Modal: true, Place: testPlacement{geom.Rect{X: 2, Y: 1, W: 10, H: 5}}})
	app.handleEvent(MouseEvent{X: 3, Y: 2, Action: event.MousePress, Button: event.MouseButtonLeft})
	app.handleEvent(MouseEvent{X: 3, Y: 2, Action: event.MouseRelease, Button: event.MouseButtonLeft})
	app.handleEvent(MouseEvent{X: 0, Y: 0, Action: event.MousePress, Button: event.MouseButtonLeft})
	if len(upper.received) != 2 || len(lower.received) != 0 || len(main.received) != 0 {
		t.Fatal("modal isolation changed")
	}
}

func TestBeforeEventConsumedReleaseEndsCaptureKeepsClicks(t *testing.T) {
	app, _ := New(AppOpts{BeforeEvent: func(e Event, _ *Ctx) bool {
		me, ok := e.(MouseEvent)
		return ok && me.Action == event.MouseRelease
	}})
	root := newCountingRoot()
	app.SetRoot(root)
	app.layout()
	press := MouseEvent{Button: MouseButtonLeft, Action: event.MousePress, X: 0, Y: 0}
	app.handleEvent(press)
	app.mouse.lastClickTime, app.mouse.lastClickButton = time.Now(), MouseButtonLeft
	app.handleEvent(MouseEvent{Button: MouseButtonLeft, Action: event.MouseRelease})
	if app.mouse.grab != nil || app.mouse.pressButton != event.MouseButtonNone || app.mouse.dragging {
		t.Fatalf("capture survived consumed release: %+v", app.mouse)
	}
	if app.mouse.lastClickTime.IsZero() || app.mouse.clickCount == 0 {
		t.Fatal("consumed release erased click history")
	}
}
