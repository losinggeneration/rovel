package rovel

import (
	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
)

// View is the interface that all UI components must implement.
type View interface {
	// ID returns the unique identifier for this view.
	ID() ID

	// MinSize returns the minimum size needed for this view.
	MinSize() geom.Size

	// Layout positions the view within the given rect.
	Layout(r geom.Rect)

	// Rect returns the current rect of the view.
	Rect() geom.Rect

	// Paint renders the view using the provided drawer and context.
	// The view should only paint within the clip rect of the drawer.
	Paint(d Drawer, ctx *Ctx)

	// Handle processes an event and returns true if the event was handled.
	Handle(e Event, ctx *Ctx) bool
}

type CompositeView interface {
	View
	Children() []View
}

// PreferredSizer is an optional interface views may implement to expose a
// preferred size hint. The app uses it, when set, to derive a default render
// region in cbreak mode (see AppOpts.RenderSize).
type PreferredSizer interface {
	PreferredSize() geom.Size
}

// Ctx supplies the same mutation contract to Paint, Handle, and App.Post
// callbacks. Mutate mounted views only on the app loop, using the supplied
// context so setters can invalidate paint or layout. Do not retain Ctx after
// the callback: it is reused by subsequent dispatches. A nil setter context is
// for constructing or configuring unmounted views only and requests no repaint
// or layout; it does not make concurrent mutation safe.
type Ctx struct {
	// Theme is the app-wide theme.
	Theme Theme

	// Cap is the terminal color capability.
	Cap style.Capability

	// Invalidation callbacks (exported to match design doc API).
	Invalidate       func(r geom.Rect)
	InvalidateAll    func()
	InvalidateLayout func()

	// Focus callbacks (exported to match design doc API).
	RequestFocus func(id ID)
	FocusedID    ID

	// Quit requests the application to stop.
	Quit func()

	// Suspend suspends the application (restore terminal, stop the process,
	// repaint on resume). Nil if the backend does not support suspension.
	// Useful for binding a suspend key in raw mode, where Ctrl+Z arrives as a
	// key event rather than a signal.
	Suspend func() error

	// Release hands the terminal to another program for the duration of fn
	// (see App.Release). Nil if the backend can't do this.
	Release func(fn func() error) error

	// Mod holds the modifier keys active for the current key event.
	Mod ModMask

	// InputCaps reports which input features the backend supports.
	InputCaps backend.InputCapabilities

	// ClipboardWrite writes text to the system clipboard.
	// Nil if clipboard is not available.
	ClipboardWrite func(string)

	// ClipboardRead sends a clipboard read request. The response arrives
	// asynchronously as a ClipboardResponseEvent. Nil if not available.
	ClipboardRead func()

	// ShowOverlay pushes an overlay. Nil if overlay system not available.
	ShowOverlay func(opts OverlayOpts) *Overlay

	// RaiseOverlay moves an existing overlay to the top of the stack
	// (below any modal overlay), preserving its ID and firing no dismiss
	// side effects. Nil if not available.
	RaiseOverlay func(id ID) *Overlay

	// DismissOverlay removes the topmost overlay. Nil if not available.
	DismissOverlay func() *Overlay

	// DismissOverlayByID removes a specific overlay by ID. Nil if not available.
	DismissOverlayByID func(id ID) *Overlay
}

// MouseInterceptor observes mouse delivery from root toward the hit target
// (including the target), before Handle and implicit capture. Return true to
// consume, false to continue exactly once. Capture drag/release follows the
// same ancestor path even outside bounds. Coordinates are root-relative;
// opaque containers such as ScrollView own subsequent content transforms and
// delegation, so ancestors above them see unscrolled coordinates. Offsets in
// Layout are already root-relative and require no extra transformation.
// Runs on the app loop. Raising overlays and property updates are allowed;
// structural removal cancels delivery if the selected target is unmounted.
// Continuation retains the original target, never re-hit-tests after raising.
// Do not call Handle yourself or retain ctx.
type MouseInterceptor interface {
	BeforeMouse(MouseEvent, *Ctx) bool
}

// ContentMeasurer reports total scrollable rows at a given nonnegative content
// width, excluding scrollbar columns. Unlike MinSize (usable allocation) and
// PreferredSize (natural allocation hint), this is document extent. It must be
// pure, nonnegative, and deterministic for the current content; narrower widths
// must not reduce wrapped height. ScrollView may query it twice per layout.
// Without it, ScrollView uses MinSize().H as unwrapped extent.
// Publish changed content/measurements on the app loop (App.Post for worker
// results), then request InvalidateLayout and invalidate the viewport. Workers,
// cache validity, cancellation and follow-tail policy belong to the application.
// Layout never waits for a worker or schedules repeated measurement passes.
type ContentMeasurer interface {
	ContentHeight(width int) int
}
