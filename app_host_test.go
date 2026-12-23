package rovel

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/headless"
	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
)

type terminalControlBackend struct {
	backend.Backend
	output   strings.Builder
	writeErr error
	flushErr error
	short    bool
	flushed  bool
}

func (b *terminalControlBackend) Write(p []byte) (int, error) {
	if b.writeErr != nil {
		return 0, b.writeErr
	}
	if b.short {
		return len(p) - 1, nil
	}
	return b.output.Write(p)
}
func (b *terminalControlBackend) Flush() error { b.flushed = true; return b.flushErr }

func TestWriteTerminalUsesActualTransportAndRetainsErrors(t *testing.T) {
	wantErr := errors.New("transport failed")
	for _, mode := range []string{"success", "write", "flush", "short", "unsupported"} {
		t.Run(mode, func(t *testing.T) {
			be := &terminalControlBackend{Backend: headless.New(geom.Size{W: 20, H: 4})}
			var expected error
			switch mode {
			case "write":
				be.writeErr = wantErr
				expected = wantErr
			case "flush":
				be.flushErr = wantErr
				expected = wantErr
			case "short":
				be.short = true
				expected = io.ErrShortWrite
			case "unsupported":
				expected = ErrTerminalTransportUnavailable
			}
			app, err := New(AppOpts{Backend: be})
			if err != nil {
				t.Fatal(err)
			}
			if mode == "unsupported" {
				app.opts.Backend = nil
			}
			err = app.WriteTerminal("control")
			if !errors.Is(err, expected) {
				t.Fatalf("error = %v, want %v", err, expected)
			}
			if mode == "success" && (!be.flushed || be.output.String() != "control") {
				t.Fatalf("output = %q, flushed = %v", be.output.String(), be.flushed)
			}
		})
	}
}

type curlyRoot struct{ *testRoot }

func (r curlyRoot) Paint(d Drawer, _ *Ctx) {
	d.DrawText(Point{}, "x", Style{FG: ColorGreen}.WithUnderline(style.UnderlineCurly))
}

func TestTerminalReplyRepaintsWithStyledUnderline(t *testing.T) {
	t.Setenv("ROVEL_STYLED_UNDERLINE", "0")

	be := &terminalControlBackend{Backend: headless.New(geom.Size{W: 4, H: 1})}
	app, err := New(AppOpts{Backend: be})
	if err != nil {
		t.Fatal(err)
	}
	app.SetRoot(curlyRoot{newTestRoot()})
	if err := app.Enable(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Restore() })

	if out := be.output.String(); !strings.Contains(out, "32;49;4m") || strings.Contains(out, "4:3") {
		t.Fatalf("first frame = %q, want a single underline", out)
	}

	be.output.Reset()
	app.handleEvent(event.TerminalReplyEvent{Sequence: "\x1bP1+r536d756c78=31\x1b\\"})
	app.render()

	if out := be.output.String(); !strings.Contains(out, "32;49;4:3m") {
		t.Fatalf("frame after reply = %q, want a curly underline", out)
	}
}
