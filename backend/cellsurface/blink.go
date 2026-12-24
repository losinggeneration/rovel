package cellsurface

import (
	"time"

	"github.com/losinggeneration/rovel/backend"
)

// BlinkInterval is how long a blinking cursor stays on, and then off.
const BlinkInterval = 500 * time.Millisecond

// Blink is the phase of a blinking cursor for a backend that draws its own.
// The zero value is on. It isn't safe for concurrent use; keep it under the
// lock that guards drawing.
type Blink struct {
	off   bool
	since time.Time
}

// Reset turns the cursor on and starts the phase again. Call it for every new
// frame and key press, so the cursor doesn't vanish while typing. It reports
// whether the cursor was off, so the last frame needs drawing again.
func (b *Blink) Reset(now time.Time) bool {
	wasOff := b.off
	b.off, b.since = false, now

	return wasOff
}

// Tick turns a blinking cursor on or off once BlinkInterval has passed, and
// reports whether it did, so frame needs drawing again. A cursor that doesn't
// blink stays on.
func (b *Blink) Tick(now time.Time, frame backend.CellFrame) bool {
	if !blinks(frame.Cursor) {
		b.Reset(now)

		return false
	}

	if now.Sub(b.since) < BlinkInterval {
		return false
	}

	b.off, b.since = !b.off, now

	return true
}

// Apply returns frame with a blinking cursor hidden while it's off.
func (b *Blink) Apply(frame backend.CellFrame) backend.CellFrame {
	if b.off && blinks(frame.Cursor) {
		frame.Cursor.Visible = false
	}

	return frame
}

// blinks reports whether c asks to blink. Blink only applies with a shape.
func blinks(c backend.Cursor) bool {
	return c.Visible && c.Blink && c.Shape != backend.CursorDefault
}
