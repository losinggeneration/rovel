//go:build linux

package ansi

import (
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/internal/errbuf"
	"golang.org/x/sys/unix"
)

// openPTY opens a pseudo terminal pair: the controlling side and the terminal.
func openPTY(t *testing.T) (ptm, pts *os.File) {
	t.Helper()

	ptm, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	t.Cleanup(func() { ptm.Close() })

	fd := int(ptm.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatalf("unlockpt: %v", err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatalf("ptsname: %v", err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatalf("set size: %v", err)
	}

	pts, err = os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatalf("open pts: %v", err)
	}
	t.Cleanup(func() { pts.Close() })

	// Drain what the backend writes, so its writes never block.
	go func() {
		buf := make([]byte, 1024)
		for {
			if _, err := ptm.Read(buf); err != nil {
				return
			}
		}
	}()

	return ptm, pts
}

func TestReleaseHandsTheTerminalBack(t *testing.T) {
	ptm, pts := openPTY(t)
	fd := int(pts.Fd())

	orig, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		t.Fatal(err)
	}

	b, err := New(errbuf.New(10), Options{Input: pts, Output: pts})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Enable(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := b.Restore(); err != nil {
			t.Error(err)
		}
	}()

	if err := unix.IoctlSetWinsize(int(ptm.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100}); err != nil {
		t.Fatal(err)
	}

	err = b.Release(func() error {
		cur, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
		if err != nil {
			return err
		}
		if cur.Lflag != orig.Lflag || cur.Iflag != orig.Iflag || cur.Oflag != orig.Oflag || cur.Cflag != orig.Cflag {
			t.Error("termios during fn is not the original one")
		}

		// The program fn runs gets the input, not the read loop.
		if _, err := ptm.WriteString("hi\n"); err != nil {
			return err
		}
		time.Sleep(50 * time.Millisecond)
		buf := make([]byte, 16)
		n, err := pts.Read(buf)
		if err != nil {
			return err
		}
		if got := string(buf[:n]); got != "hi\n" {
			t.Errorf("fn read %q, want %q", got, "hi\n")
		}

		// Unread input left behind is dropped.
		_, err = ptm.WriteString("left")
		time.Sleep(50 * time.Millisecond)
		return err
	})
	if err != nil {
		t.Fatalf("Release: %v", err)
	}

	cur, err := unix.IoctlGetTermios(fd, ioctlReadTermios)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Lflag&(unix.ICANON|unix.ECHO) != 0 {
		t.Error("terminal not raw again after Release")
	}
	if got := b.Size(); got.W != 100 || got.H != 30 {
		t.Errorf("size after Release = %v, want 100x30", got)
	}

	// The read loop reads again, and the input left during fn is gone.
	if _, err := ptm.WriteString("q"); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev := <-b.eventCh:
			k, ok := ev.(event.KeyEvent)
			if !ok {
				continue // the resize
			}
			if k.Rune != 'q' {
				t.Fatalf("first key after Release = %q, want 'q'", k.Rune)
			}
			return
		case <-time.After(2 * time.Second):
			t.Fatal("no key event after Release")
		}
	}
}

func TestReleaseReturnsFnError(t *testing.T) {
	_, pts := openPTY(t)

	b, err := New(errbuf.New(10), Options{Input: pts, Output: pts})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Enable(); err != nil {
		t.Fatal(err)
	}
	defer b.Restore()

	want := os.ErrNotExist
	if err := b.Release(func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("Release = %v, want %v", err, want)
	}
}
