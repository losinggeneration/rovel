package rovel

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/memory"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
)

// fakeANSITransport models the real backend's buffering: writes land in a
// userspace buffer and only reach the terminal (visible) when Flush pushes
// them out.
type fakeANSITransport struct {
	pending []byte
	visible []byte
	flushes int

	nextFlushErr error
}

func (f *fakeANSITransport) Write(p []byte) (int, error) {
	f.pending = append(f.pending, p...)

	return len(p), nil
}

func (f *fakeANSITransport) Flush() error {
	f.flushes++
	if f.nextFlushErr != nil {
		err := f.nextFlushErr
		f.nextFlushErr = nil
		f.pending = nil
		return err
	}
	f.visible = append(f.visible, f.pending...)
	f.pending = nil

	return nil
}

func TestPresentFrameFlushesRawDrawsFromPaintedFrame(t *testing.T) {
	ft := &fakeANSITransport{}
	p := newANSIPresenter(ft, backend.ModeRaw, false)
	f := newCellRenderer(geom.Size{W: 4, H: 2}).Frame(geom.Size{W: 4, H: 2}, style.Style{})

	rd, ok := f.Drawer().(RawDrawer)
	if !ok {
		t.Fatal("frame drawer does not support raw draws")
	}
	rd.DrawRaw(geom.Point{X: 1, Y: 1}, "\x1b_Gtest\x1b\\")

	if err := p.PresentFrame(f); err != nil {
		t.Fatalf("PresentFrame: %v", err)
	}
	if !bytes.Contains(ft.visible, []byte("\x1b_Gtest\x1b\\")) {
		t.Fatalf("raw draw was not flushed: visible=%q", ft.visible)
	}
}

// into the backend's buffered writer. The suspend path depends on this: the
// process stops immediately after RestoreScreen returns, so teardown bytes
// still buffered in userspace are invisible until resume — the terminal keeps
// showing the app's frozen UI and the suspend looks like it never happened.
func TestRestoreScreenPushesTeardownToTerminal(t *testing.T) {
	ft := &fakeANSITransport{}
	p := newANSIPresenter(ft, backend.ModeRaw, false)

	if err := p.InitScreen(geom.Size{W: 4, H: 2}); err != nil {
		t.Fatalf("InitScreen: %v", err)
	}

	if err := p.RestoreScreen(); err != nil {
		t.Fatalf("RestoreScreen: %v", err)
	}

	if len(ft.pending) != 0 {
		t.Errorf("%d teardown bytes still buffered in the transport; they would not reach the screen until some later Flush", len(ft.pending))
	}

	if !bytes.Contains(ft.visible, []byte("\x1b[0m")) {
		t.Error("teardown did not reset SGR (ESC[0m never reached the terminal)")
	}

	if !bytes.Contains(ft.visible, []byte("\x1b[?25h")) {
		t.Error("teardown did not show the cursor (ESC[?25h never reached the terminal)")
	}
}

// The teardown must leave the terminal in a predictable state for whoever
// writes next: the bottom line erased to the terminal default background and
// the cursor parked at its first column. The shell's job-control notice after
// a suspend, and the app's exit message after a quit, then always land in the
// same place instead of wherever the last frame happened to leave the cursor
// (typically mid-frame, on a line still styled with the app's background).
func TestRestoreScreenParksCursorOnCleanBottomLine(t *testing.T) {
	ft := &fakeANSITransport{}
	p := newANSIPresenter(ft, backend.ModeRaw, false)

	if err := p.InitScreen(geom.Size{W: 4, H: 2}); err != nil {
		t.Fatalf("InitScreen: %v", err)
	}

	if err := p.RestoreScreen(); err != nil {
		t.Fatalf("RestoreScreen: %v", err)
	}

	if len(ft.pending) != 0 {
		t.Fatalf("%d teardown bytes still buffered in the transport", len(ft.pending))
	}

	want := "\x1b[0m\x1b[2;1H\x1b[K\x1b[?25h"
	if !bytes.Contains(ft.visible, []byte(want)) {
		t.Errorf("teardown = %q, want it to contain %q (SGR reset, park at row 2 col 1, erase line, show cursor)", ft.visible, want)
	}
}

func TestFrameCursorClippingOffsetAndOverlayBoundary(t *testing.T) {
	for _, end := range []int{3, 4} {
		r := newCellRenderer(geom.Size{W: 10, H: 3})
		f := r.Frame(geom.Size{W: 10, H: 3}, style.Style{}).(*cellFrame)
		d := f.Drawer()
		d.WithClip(geom.Rect{Y: 1, W: 10, H: 1}, func(cd Drawer) {
			cd.WithOffset(0, -2, func(od Drawer) {
				cursor := od.(CursorDrawer)
				cursor.SetCursor(geom.Point{X: 3, Y: 3})
				cursor.SetCursor(geom.Point{X: 8, Y: 0}) // An off-screen request must not replace the visible cursor.
			})
		})
		d.FillRect(geom.Rect{Y: 1, W: end, H: 1}, style.Style{})
		if f.cursor.Visible != (end == 3) || f.cursor.Position != (geom.Point{X: 3, Y: 1}) {
			t.Fatalf("overlay end=%d cursor=%+v", end, f.cursor)
		}
		// A follow-up paint pass must not retain the previous focus owner's cursor.
		f.Drawer()
		if f.cursor.Visible {
			t.Fatal("stale cursor survived paint pass")
		}
	}
}

func TestPresentFramePlacesPhysicalCursorAfterRawDraws(t *testing.T) {
	for _, mode := range []backend.TerminalMode{backend.ModeRaw, backend.ModeCBreak} {
		ft := &fakeANSITransport{}
		p := newANSIPresenter(ft, mode, false)
		if err := p.InitScreen(geom.Size{W: 8, H: 3}); err != nil {
			t.Fatal(err)
		}
		f := newCellRenderer(geom.Size{W: 8, H: 3}).Frame(geom.Size{W: 8, H: 3}, style.Style{})
		d := f.Drawer()
		d.(CursorDrawer).SetCursor(geom.Point{X: 3, Y: 1})
		d.(RawDrawer).DrawRaw(geom.Point{X: 0, Y: 0}, "raw")
		if err := p.PresentFrame(f); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(ft.visible, []byte("\x1b[?25h")) {
			t.Fatalf("cursor not shown after raw draw: %q", ft.visible)
		}
		if mode == backend.ModeRaw && !bytes.Contains(ft.visible, []byte("\x1b[2;4H\x1b[?25h")) {
			t.Fatalf("cursor not placed: %q", ft.visible)
		}
		ft.visible = nil
		if err := p.PresentFrame(newCellRenderer(geom.Size{W: 8, H: 3}).Frame(geom.Size{W: 8, H: 3}, style.Style{})); err != nil {
			t.Fatal(err)
		}
		if !bytes.HasSuffix(ft.visible, []byte("\x1b[?25l")) {
			t.Fatalf("missing cursor not hidden: %q", ft.visible)
		}
	}
}

type cursorPaintView struct {
	*testView
}

func (v *cursorPaintView) Paint(d Drawer, ctx *Ctx) {
	d.FillRect(v.rect, ctx.Theme.Base)
	d.DrawText(geom.Point{X: v.rect.X, Y: v.rect.Y}, "abcdef", ctx.Theme.Base)
	if ctx.FocusedID == v.id {
		d.(CursorDrawer).SetCursor(geom.Point{X: v.rect.X + 3, Y: v.rect.Y})
	}
}

func TestCursorFollowsFocusAcrossOverlayDamage(t *testing.T) {
	be := memory.New(geom.Size{W: 12, H: 4})
	defer be.Close()
	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	root := &cursorPaintView{testView: newTestView(true)}
	app.SetRoot(root)
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Restore(); err != nil {
			t.Error(err)
		}
	}()
	check := func(want backend.Cursor) {
		t.Helper()
		f, ok := be.LastFrame()
		if !ok || f.Cursor != want {
			t.Fatalf("cursor=%+v want %+v", f.Cursor, want)
		}
		frames := be.Frames()
		if frames[len(frames)-1].Cursor != want {
			t.Fatal("frame history lost cursor")
		}
	}
	baseCursor := backend.Cursor{Position: geom.Point{X: 3}, Visible: true}
	check(baseCursor)
	overlay := newTestView(false)
	app.ShowOverlay(OverlayOpts{Root: overlay, Place: testPlacement{rect: geom.Rect{W: 3, H: 1}}})
	app.render()
	check(baseCursor)
	app.DismissOverlay()
	overlay = newTestView(false)
	app.ShowOverlay(OverlayOpts{Root: overlay, Place: testPlacement{rect: geom.Rect{W: 4, H: 1}}})
	app.render()
	check(backend.Cursor{Position: baseCursor.Position})
	app.DismissOverlay()
	app.render()
	check(baseCursor)
	focusedOverlay := &cursorPaintView{testView: newTestView(true)}
	app.ShowOverlay(OverlayOpts{Root: focusedOverlay, Modal: true, Place: testPlacement{rect: geom.Rect{X: 2, Y: 2, W: 6, H: 1}}})
	app.render()
	check(backend.Cursor{Position: geom.Point{X: 5, Y: 2}, Visible: true})
	app.DismissOverlay()
	app.render()
	check(baseCursor)
	app.handleResizeEvent(ResizeEvent{W: 10, H: 5})
	app.render()
	check(baseCursor)
	app.setRequestFocus(0)
	app.InvalidateAll()
	app.render()
	check(backend.Cursor{})
}

type cursorFailTransport struct {
	fakeANSITransport
	writeErr error
	flushErr error
}

func (t *cursorFailTransport) Write(p []byte) (int, error) {
	if t.writeErr != nil {
		return 0, t.writeErr
	}
	return t.fakeANSITransport.Write(p)
}
func (t *cursorFailTransport) Flush() error { return t.flushErr }

func TestCursorOnlyFramePreservesTransportErrors(t *testing.T) {
	failure := errors.New("cursor transport failure")
	for _, write := range []bool{false, true} {
		transport := &cursorFailTransport{}
		if write {
			transport.writeErr = failure
		} else {
			transport.flushErr = failure
		}
		presenter := newANSIPresenter(transport, backend.ModeRaw, false)
		frame := newCellRenderer(geom.Size{W: 8, H: 3}).Frame(geom.Size{W: 8, H: 3}, style.Style{})
		frame.Drawer().(CursorDrawer).SetCursor(geom.Point{X: 2, Y: 1})
		if err := presenter.PresentFrame(frame); !errors.Is(err, failure) {
			t.Fatalf("error=%v want %v", err, failure)
		}
	}
}

// Teardown sends the reset before showing the cursor, even on retry. An app
// that never requested a shape leaves it alone.
func TestRestoreScreenResetsCursorShape(t *testing.T) {
	tests := []struct {
		name, term, xtermVersion string
		shape                    CursorShape
		want                     string
	}{
		{name: "terminal default", shape: CursorDefault},
		{name: "generic reset", shape: CursorBar, want: "\x1b[0 q\x1b[?25h"},
		{name: "XTerm reset", term: "xterm-256color", xtermVersion: "XTerm(411)", shape: CursorBar, want: "\x1b[7 q\x1b[?25h"},
		{name: "older XTerm", term: "xterm-256color", xtermVersion: "XTerm(410)", shape: CursorBar, want: "\x1b[0 q\x1b[?25h"},
		{name: "tmux inside XTerm", term: "tmux-256color", xtermVersion: "XTerm(411)", shape: CursorBar, want: "\x1b[0 q\x1b[?25h"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TERM", tt.term)
			t.Setenv("XTERM_VERSION", tt.xtermVersion)
			t.Setenv("ROVEL_CURSOR_SHAPE", "1")
			ft := &fakeANSITransport{}
			p := newANSIPresenter(ft, backend.ModeRaw, false)
			if err := p.InitScreen(geom.Size{W: 4, H: 2}); err != nil {
				t.Fatal(err)
			}
			frame := newCellRenderer(geom.Size{W: 4, H: 2}).Frame(geom.Size{W: 4, H: 2}, style.Style{})
			frame.Drawer().(CursorStyleDrawer).SetCursorStyle(geom.Point{X: 1, Y: 1}, tt.shape, false)
			if err := p.PresentFrame(frame); err != nil {
				t.Fatal(err)
			}
			if tt.shape == CursorBar && !bytes.Contains(ft.visible, []byte("\x1b[6 q")) {
				t.Fatalf("setup did not present a steady bar: %q", ft.visible)
			}
			ft.visible = nil
			failure := errors.New("teardown bytes lost")
			ft.nextFlushErr = failure
			if err := p.RestoreScreen(); !errors.Is(err, failure) {
				t.Fatalf("failed teardown: got %v, want %v", err, failure)
			}
			if err := p.RestoreScreen(); err != nil {
				t.Fatalf("teardown retry: %v", err)
			}
			got := string(ft.visible)
			if tt.want == "" && strings.Contains(got, " q") {
				t.Errorf("an app without a shape sent DECSCUSR: %q", got)
			}
			if tt.want != "" && !strings.Contains(got, tt.want) {
				t.Errorf("teardown %q doesn't reset the shape before showing the cursor (%q)", got, tt.want)
			}
		})
	}
}

type fakeANSIBackend struct{ fakeANSITransport }

func (*fakeANSIBackend) Enable() (geom.Size, error) { return geom.Size{W: 4, H: 1}, nil }
func (*fakeANSIBackend) Restore() error             { return nil }
func (*fakeANSIBackend) ReadEvent() Event           { return nil }
func (*fakeANSIBackend) Size() geom.Size            { return geom.Size{W: 4, H: 1} }

// Styles that don't come from the theme, such as widget overrides and colors
// drawn directly, still reach the terminal in colors it has.
func TestANSIPresenterResolvesDrawnColorsToCapability(t *testing.T) {
	for _, tt := range []struct {
		name string
		cap  style.Capability
		rgb  bool
	}{
		{"16 colors", style.Capability{HasBasic: true}, false},
		{"true color", style.Capability{HasBasic: true, Has256Color: true, HasTrueColor: true}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := &fakeANSIBackend{}
			p, err := presenterForBackend(b, AppOpts{}, tt.cap)
			if err != nil {
				t.Fatal(err)
			}
			size := geom.Size{W: 4, H: 1}
			r := newCellRenderer(size)
			r.AddDamageRects([]geom.Rect{{W: 4, H: 1}})
			f := r.Frame(size, style.Style{})
			f.Drawer().DrawText(geom.Point{}, "x", style.Style{FG: style.ColorRGB(10, 200, 30)})
			if err := p.PresentFrame(f); err != nil {
				t.Fatal(err)
			}
			if got := bytes.Contains(b.visible, []byte("38;2;10;200;30")); got != tt.rgb {
				t.Fatalf("RGB written=%t, want %t: %q", got, tt.rgb, b.visible)
			}
		})
	}
}

// Ctx.InputCaps.CursorShapes tells an app whether the shapes it asks for are
// shown. Over ANSI it's whatever the flusher sends; a cell frame backend
// reports it itself.
func TestInputCapsCursorShapes(t *testing.T) {
	for _, tt := range []struct {
		name, term, override string
		cellFrame            bool
		want                 bool
	}{
		{name: "xterm", term: "xterm-256color", want: true},
		{name: "Linux console", term: "linux"},
		{name: "dumb", term: "dumb"},
		{name: "forced off", term: "xterm-256color", override: "0"},
		{name: "forced on", term: "linux", override: "1", want: true},
		{name: "memory backend on the Linux console", term: "linux", cellFrame: true, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("TERM", tt.term)
			t.Setenv("ROVEL_CURSOR_SHAPE", tt.override)
			if tt.override == "" {
				os.Unsetenv("ROVEL_CURSOR_SHAPE")
			}
			var be backend.Backend = &fakeANSIBackend{}
			if tt.cellFrame {
				be = memory.New(geom.Size{W: 4, H: 1})
			}
			app, err := New(AppOpts{Backend: be})
			if err != nil {
				t.Fatal(err)
			}
			app.SetRoot(newCountingRoot())
			if err := app.Enable(); err != nil {
				t.Fatal(err)
			}
			defer app.Restore()
			if got := app.mkCtx().InputCaps.CursorShapes; got != tt.want {
				t.Fatalf("InputCaps.CursorShapes=%t, want %t", got, tt.want)
			}
		})
	}
}
