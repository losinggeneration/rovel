package rovel

import (
	"errors"
	"fmt"
	"io"

	"github.com/losinggeneration/rovel/backend"
)

type runtimeHost interface {
	Enable() (Size, error)
	Restore() error
	ReadEvent() Event
	Size() Size
	InputCapabilities() backend.InputCapabilities
	SetInputFeatures(f backend.InputFeatures) error
	ClipboardWrite(text string) error
	CanClipboardReadAsync() bool
	ClipboardReadRequest() bool
	Signals() <-chan backend.LifecycleSignal
	Suspendable() bool
	Suspend() error
	Releasable() bool
	Release(fn func() error) error
}

type appHost struct {
	raw backend.Backend
}

func newAppHost(b backend.Backend) *appHost {
	return &appHost{raw: b}
}

func (h *appHost) Enable() (Size, error) {
	return h.raw.Enable()
}

func (h *appHost) Restore() error {
	return h.raw.Restore()
}

func (h *appHost) ReadEvent() Event {
	return h.raw.ReadEvent()
}

func (h *appHost) Size() Size {
	return h.raw.Size()
}

func (h *appHost) InputCapabilities() backend.InputCapabilities {
	if cr, ok := h.raw.(backend.CapabilityReporter); ok {
		return cr.InputCapabilities()
	}

	return backend.InputCapabilities{}
}

func (h *appHost) SetInputFeatures(f backend.InputFeatures) error {
	if fe, ok := h.raw.(backend.InputFeatureEnabler); ok {
		return fe.SetInputFeatures(f)
	}

	return nil
}

// ClipboardWrite writes to the system clipboard. It returns nil (a no-op) when
// the backend has no clipboard support, and otherwise propagates the backend's
// error so the caller can route it into the error buffer.
func (h *appHost) ClipboardWrite(text string) error {
	cb, ok := h.raw.(backend.ClipboardBackend)
	if !ok {
		return nil
	}

	return cb.ClipboardWrite(text)
}

func (h *appHost) CanClipboardReadAsync() bool {
	_, ok := h.raw.(backend.ClipboardAsyncReader)

	return ok
}

func (h *appHost) ClipboardReadRequest() bool {
	ar, ok := h.raw.(backend.ClipboardAsyncReader)
	if !ok {
		return false
	}

	_ = ar.ClipboardReadRequest()

	return true
}

// Signals returns the backend's lifecycle-signal channel, or nil when the
// backend does not catch terminal lifecycle signals.
func (h *appHost) Signals() <-chan backend.LifecycleSignal {
	sc, ok := h.raw.(backend.SignalController)
	if !ok {
		return nil
	}

	return sc.Signals()
}

// Suspendable reports whether the backend can perform an orchestrated suspend.
func (h *appHost) Suspendable() bool {
	_, ok := h.raw.(backend.SignalController)

	return ok
}

// Suspend runs the backend's suspend handshake, returning ErrSuspendUnsupported
// when the backend does not implement backend.SignalController.
func (h *appHost) Suspend() error {
	sc, ok := h.raw.(backend.SignalController)
	if !ok {
		return ErrSuspendUnsupported
	}

	return sc.Suspend()
}

// Releasable reports whether the backend can hand the terminal to another
// program while the process keeps running.
func (h *appHost) Releasable() bool {
	_, ok := h.raw.(backend.Releaser)

	return ok
}

// Release runs fn with the terminal handed back, returning
// ErrSuspendUnsupported when the backend does not implement backend.Releaser.
func (h *appHost) Release(fn func() error) error {
	r, ok := h.raw.(backend.Releaser)
	if !ok {
		return ErrSuspendUnsupported
	}

	return r.Release(fn)
}

// ErrTerminalTransportUnavailable means the backend has no ANSI byte transport.
var ErrTerminalTransportUnavailable = errors.New("terminal transport unavailable")

// WriteTerminal writes and flushes a control sequence to the actual backend,
// including the default /dev/tty backend. Call on the app loop or between Enable and Run.
func (a *App) WriteTerminal(sequence string) error {
	transport, ok := a.opts.Backend.(backend.ANSITransport)
	if !ok {
		return ErrTerminalTransportUnavailable
	}
	n, err := io.WriteString(transport, sequence)
	if err != nil {
		return fmt.Errorf("write terminal control: %w", err)
	}
	if n != len(sequence) {
		return fmt.Errorf("write terminal control: %w", io.ErrShortWrite)
	}
	if err := transport.Flush(); err != nil {
		return fmt.Errorf("flush terminal control: %w", err)
	}
	return nil
}
