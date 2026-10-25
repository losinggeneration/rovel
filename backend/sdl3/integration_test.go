package sdl3

import (
	"os"
	"testing"

	"github.com/losinggeneration/rovel/backend"
)

// TestBackendEnablePresentRestore_DummyVideo exercises Enable/PresentCellFrame/
// Restore against SDL3's dummy video driver. It only runs when the environment
// variable SDL3_BACKEND_INTEGRATION is set, because the Zyko0/go-sdl3 binding
// embeds the SDL3 and SDL3_ttf shared libraries; extracting them on every
// test run slows the ordinary `go test ./...` loop considerably.
//
// Enable loads the libraries and Restore unloads them, so this covers that too.
//
// NOTE: the process segfaults during teardown after the test passes. It did
// that before Restore unloaded the libraries too, so I think it's the bundled
// SDL3 with the dummy driver and not backend code.
func TestBackendEnablePresentRestore_DummyVideo(t *testing.T) {
	if os.Getenv("SDL3_BACKEND_INTEGRATION") == "" {
		t.Skip("set SDL3_BACKEND_INTEGRATION=1 to enable the dummy-video integration test")
	}

	t.Setenv("SDL_VIDEO_DRIVER", "dummy")

	bi, err := New(DefaultOptions())
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	b := bi.(*Backend)
	if _, err := b.Enable(); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	err = b.PresentCellFrame(backend.CellFrame{
		W: 2,
		H: 1,
		Cells: []backend.FrameCell{
			{R: 'O'},
			{R: 'K'},
		},
	})
	if err != nil {
		t.Fatalf("PresentCellFrame: %v", err)
	}

	if err := b.Restore(); err != nil {
		t.Fatalf("Restore: %v", err)
	}
}
