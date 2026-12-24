package cellsurface

import (
	"testing"
	"time"

	"github.com/losinggeneration/rovel/backend"
)

func TestBlink(t *testing.T) {
	start := time.Unix(1000, 0)
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
	frame := func(c backend.Cursor) backend.CellFrame { return backend.CellFrame{W: 1, H: 1, Cursor: c} }
	blinking := frame(backend.Cursor{Visible: true, Shape: backend.CursorBar, Blink: true})
	shown := func(b *Blink, f backend.CellFrame) bool { return b.Apply(f).Cursor.Visible }

	var b Blink
	b.Reset(start)
	if b.Tick(at(499), blinking) || !shown(&b, blinking) {
		t.Fatal("off before the interval")
	}
	if !b.Tick(at(500), blinking) || shown(&b, blinking) {
		t.Fatal("still on after the interval")
	}
	if b.Tick(at(999), blinking) || !b.Tick(at(1000), blinking) || !shown(&b, blinking) {
		t.Fatal("didn't come back on after another interval")
	}

	b.Tick(at(1500), blinking)
	if !b.Reset(at(1600)) || !shown(&b, blinking) {
		t.Fatal("Reset while off didn't turn it on and report it")
	}
	if b.Reset(at(1700)) {
		t.Fatal("Reset while on reported a change")
	}
	if b.Tick(at(2100), blinking) {
		t.Fatal("Reset didn't restart the phase")
	}

	for _, c := range []backend.Cursor{
		{Visible: true, Shape: backend.CursorBar},
		{Visible: true, Blink: true}, // the default shape doesn't blink
		{Shape: backend.CursorBar, Blink: true},
	} {
		var b Blink
		b.Reset(start)
		if b.Tick(at(600), frame(c)) || b.Tick(at(1200), frame(c)) || b.Apply(frame(c)).Cursor != c {
			t.Fatalf("cursor %+v blinked", c)
		}
	}
}
