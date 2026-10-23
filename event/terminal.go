package event

// TerminalReplyEvent is a complete terminal capability or color reply, never keyboard input.
// String replies use the canonical ESC-backslash terminator regardless of the received terminator.
type TerminalReplyEvent struct {
	Sequence string
}

func (TerminalReplyEvent) isEvent() {}
