package rovel

import (
	"os"
	"runtime"
	"time"

	"github.com/losinggeneration/rovel/event"
)

type wheelScroll struct {
	lines      int
	native     bool
	last       time.Time
	direction  event.MouseButton
	averageGap float64
	carry      float64
}

func (w *wheelScroll) next(direction event.MouseButton, now time.Time) int {
	if w.lines > 0 {
		return w.lines
	}
	if w.native {
		return 1
	}
	gap := float64(now.Sub(w.last)) / float64(time.Millisecond)
	same := !w.last.IsZero() && direction == w.direction && gap >= 0 && gap <= 200
	w.last = now
	w.direction = direction
	if !same {
		w.averageGap = 0
		w.carry = 0
		return 1
	}
	if gap < 5 {
		return 1
	}
	if w.averageGap == 0 {
		w.averageGap = gap
	} else {
		w.averageGap = (w.averageGap + gap) / 2
	}
	lines := min(6, max(1, 100/w.averageGap)) + w.carry
	whole := int(lines)
	w.carry = lines - float64(whole)
	return whole
}

// SetWheelScrollLines configures logical lines per notch, clamped to 1-100.
// Zero selects automatic acceleration. Call on the app loop or before Enable.
func (a *App) SetWheelScrollLines(lines int) {
	if lines != 0 {
		lines = min(100, max(1, lines))
	}
	a.opts.WheelScrollLines = new(lines)
	native := runtime.GOOS == "darwin"
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if _, ok := os.LookupEnv(key); ok {
			native = false
		}
	}
	a.wheel = wheelScroll{lines: lines, native: native}
}
