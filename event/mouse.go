package event

import "math"

// MouseButton represents a mouse button.
type MouseButton uint8

const (
	MouseButtonNone MouseButton = iota
	MouseButtonLeft
	MouseButtonMiddle
	MouseButtonRight
	MouseButtonWheelUp
	MouseButtonWheelDown
)

// MouseAction represents the type of mouse action.
type MouseAction uint8

const (
	MousePress MouseAction = iota
	MouseRelease
	MouseMove
	MouseDrag
)

// MouseEvent represents a mouse event.
type MouseEvent struct {
	X          int
	Y          int
	Button     MouseButton
	Action     MouseAction
	Mod        ModMask
	ClickCount int // 1 = single, 2 = double, 3 = triple, etc.
	WheelDelta int // wheel step count; 0 means 1 for wheel events
	WheelLines int // resolved logical lines; zero uses the legacy three-line step
}

func (MouseEvent) isEvent() {}

// ScrollLines returns the positive logical line count for a wheel event.
func (e MouseEvent) ScrollLines() int {
	if e.WheelLines > 0 {
		return e.WheelLines
	}
	return min(max(e.WheelDelta, 1), math.MaxInt/3) * 3
}
