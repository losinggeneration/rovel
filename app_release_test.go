package rovel

import (
	"bytes"
	"errors"
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/memory"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
)

func TestReleaseRunsFnBetweenHooksAndRepaints(t *testing.T) {
	be := memory.New(geom.Size{W: 20, H: 4})
	root := newCountingRoot()
	var order []string
	app, err := New(AppOpts{
		Backend:   be,
		OnSuspend: func() error { order = append(order, "suspend"); return nil },
		OnResume:  func() error { order = append(order, "resume"); return nil },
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
	// As if Enable had negotiated mouse input with the backend.
	app.inputFeatures = backend.InputFeatures{Mouse: true}

	want := errors.New("child failed")
	paintsBefore := root.paints.Load()
	framesBefore := be.FrameCount()
	calls := 0
	err = app.Release(func() error {
		calls++
		order = append(order, "fn")
		if f := be.Features(); f.Mouse {
			t.Error("input features still on while released")
		}
		return want
	})
	if !errors.Is(err, want) || err == want {
		t.Fatalf("Release = %v, want %v wrapped", err, want)
	}
	if calls != 1 {
		t.Fatalf("fn ran %d times", calls)
	}
	if len(order) != 3 || order[0] != "suspend" || order[1] != "fn" || order[2] != "resume" {
		t.Fatalf("order = %v", order)
	}
	if !be.Features().Mouse {
		t.Error("input features not turned back on")
	}
	if root.paints.Load() == paintsBefore || be.FrameCount() == framesBefore {
		t.Fatal("no repaint after Release")
	}
	frame, _ := be.LastFrame()
	if frame.W != 20 || frame.H != 4 {
		t.Fatalf("repaint frame = %dx%d", frame.W, frame.H)
	}

	if err := app.Release(func() error { return nil }); err != nil {
		t.Fatalf("Release with nil fn error = %v", err)
	}
	if ctx := app.mkCtx(); ctx.Release == nil {
		t.Fatal("Ctx.Release is nil for a backend that can release")
	}
}

// noReleaseBackend draws cell frames but has no Release.
type noReleaseBackend struct {
	backend.Backend
	backend.CellFrameSink
}

func TestReleaseUnsupported(t *testing.T) {
	mem := memory.New(geom.Size{W: 20, H: 4})
	hooks := 0
	app, err := New(AppOpts{
		Backend:   noReleaseBackend{mem, mem},
		OnSuspend: func() error { hooks++; return nil },
	})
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

	called := false
	err = app.Release(func() error { called = true; return nil })
	if !errors.Is(err, ErrSuspendUnsupported) || called || hooks != 0 {
		t.Fatalf("Release = %v, called %v, hooks %d", err, called, hooks)
	}
	if ctx := app.mkCtx(); ctx.Release != nil {
		t.Fatal("Ctx.Release set for a backend that can't release")
	}
}

func TestANSIPresenterAltScreen(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts AppOpts
		want bool
	}{
		{"off", AppOpts{}, false},
		{"on", AppOpts{AltScreen: true}, true},
		{"cbreak ignores it", AppOpts{AltScreen: true, TerminalMode: backend.ModeCBreak}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := &fakeANSIBackend{}
			p, err := presenterForBackend(b, tt.opts, style.Capability{HasBasic: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := p.InitScreen(geom.Size{W: 4, H: 2}); err != nil {
				t.Fatal(err)
			}
			init := string(b.visible)
			b.visible = nil
			if err := p.RestoreScreen(); err != nil {
				t.Fatal(err)
			}
			restore := b.visible

			if got := bytes.Contains([]byte(init), []byte(enterAltScreen)); got != tt.want {
				t.Errorf("InitScreen = %q, enters alt screen %v, want %v", init, got, tt.want)
			}
			if got := bytes.Contains(restore, []byte(leaveAltScreen)); got != tt.want {
				t.Errorf("RestoreScreen = %q, leaves alt screen %v, want %v", restore, got, tt.want)
			}
			if bytes.Contains([]byte(init), []byte(leaveAltScreen)) || bytes.Contains(restore, []byte(enterAltScreen)) {
				t.Error("alt screen sequences in the wrong place")
			}
			if tt.want && !bytes.HasSuffix(restore, []byte(leaveAltScreen)) {
				t.Errorf("RestoreScreen = %q, want it to end by leaving the alt screen", restore)
			}
		})
	}
}
