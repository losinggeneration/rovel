//go:build linux

package ansi

import (
	"testing"
	"time"

	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/internal/errbuf"
	"golang.org/x/sys/unix"
)

// The erase character in the terminal settings decides which byte is
// Backspace. The other one, when it's BS, is Ctrl+H.
func TestBackendEraseCharacter(t *testing.T) {
	backspace := event.KeyEvent{Key: event.KeyBackspace}
	ctrlH := event.KeyEvent{Key: event.KeyRune, Rune: 'h', Mod: event.ModCtrl}
	for _, tt := range []struct {
		name    string
		verase  byte
		wantBS  event.KeyEvent
		wantDEL event.KeyEvent
	}{
		{name: "erase is DEL", verase: 0x7f, wantBS: ctrlH, wantDEL: backspace},
		{name: "erase is BS", verase: 0x08, wantBS: backspace, wantDEL: backspace},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ptm, pts := openPTY(t)
			tio, err := unix.IoctlGetTermios(int(pts.Fd()), ioctlReadTermios)
			if err != nil {
				t.Fatal(err)
			}
			tio.Cc[unix.VERASE] = tt.verase
			if err := unix.IoctlSetTermios(int(pts.Fd()), ioctlWriteTermios, tio); err != nil {
				t.Fatal(err)
			}

			b, err := New(errbuf.New(10), Options{Input: pts, Output: pts})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := b.Enable(); err != nil {
				t.Fatal(err)
			}
			defer b.Restore()

			if _, err := ptm.Write([]byte{0x08}); err != nil {
				t.Fatal(err)
			}
			expectKey(t, b, tt.wantBS)
			if _, err := ptm.Write([]byte{0x7f}); err != nil {
				t.Fatal(err)
			}
			expectKey(t, b, tt.wantDEL)
		})
	}
}

func expectKey(t *testing.T, b *Backend, want event.KeyEvent) {
	t.Helper()
	select {
	case ev := <-b.eventCh:
		if ev != want {
			t.Fatalf("got %#v, want %#v", ev, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no event, want %#v", want)
	}
}
