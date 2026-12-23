package rovel

import (
	"errors"
	"fmt"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
)

var errNoSinkOrTransport = errors.New("backend provides neither CellFrameSink nor ANSITransport")

type runtimeFrame interface {
	Drawer() Drawer
	RawDraws() []rawDraw
}

type runtimeRenderer interface {
	Resize(w, h int)
	ResetDamage()
	AddDamageRects(rects []geom.Rect)
	IsDamaged() bool
	ResetFrontBuffer()
	ClearDamaged(base style.Style)
	Frame(size geom.Size, base style.Style) runtimeFrame
}

type runtimePresenter interface {
	InitScreen(size geom.Size) error
	RestoreScreen() error
	ResetCursor()
	ResetStyle()
	PresentFrame(frame runtimeFrame) error
	// TerminalReply applies a capability reply and reports whether every
	// cell needs repainting.
	TerminalReply(seq string) bool
}

type cellRenderer struct {
	backBuf  *render.Buffer
	frontBuf *render.Buffer
	damage   *render.Damage
}

type cellFrame struct {
	backBuf  *render.Buffer
	frontBuf *render.Buffer
	damage   *render.Damage
	size     geom.Size
	base     style.Style
	raw      []rawDraw
	cursor   backend.Cursor
}

func newCellRenderer(size geom.Size) *cellRenderer {
	return &cellRenderer{
		backBuf:  render.NewBuffer(size.W, size.H),
		frontBuf: render.NewBuffer(size.W, size.H),
		damage:   render.NewDamage(size.W, size.H),
	}
}

func (r *cellRenderer) Resize(w, h int) {
	r.backBuf.Resize(w, h)
	r.frontBuf.Resize(w, h)
	r.damage.Reset(w, h)
}

func (r *cellRenderer) ResetDamage() {
	r.damage.Clear()
}

func (r *cellRenderer) AddDamageRect(rect geom.Rect) {
	r.damage.AddRect(rect)
}

func (r *cellRenderer) AddDamageRects(rects []geom.Rect) {
	for _, rect := range rects {
		r.damage.AddRect(rect)
	}
}

func (r *cellRenderer) IsDamaged() bool {
	return !r.damage.IsEmpty()
}

func (r *cellRenderer) ResetFrontBuffer() {
	r.frontBuf.Clear(render.Cell{})
}

func (r *cellRenderer) ClearDamaged(base style.Style) {
	baseCell := render.Cell{
		R:     ' ',
		Style: base,
		Wide:  false,
	}

	for y := range r.damage.H {
		spans := r.damage.Rows[y]
		for _, sp := range spans {
			for x := sp.X0; x < sp.X1; x++ {
				cell := r.backBuf.At(x, y)
				*cell = baseCell
			}
		}
	}
}

func (r *cellRenderer) Frame(size geom.Size, base style.Style) runtimeFrame {
	return &cellFrame{
		backBuf:  r.backBuf,
		frontBuf: r.frontBuf,
		damage:   r.damage,
		size:     size,
		base:     base,
	}
}

func (f *cellFrame) Drawer() Drawer {
	clip := geom.Rect{X: 0, Y: 0, W: f.size.W, H: f.size.H}
	rp := render.NewPainter(f.backBuf, clip, f.base)

	f.cursor = backend.Cursor{}
	return &painterDrawer{p: NewPainter(rp, f.base), raw: &f.raw, cursor: &f.cursor}
}

func (f *cellFrame) RawDraws() []rawDraw {
	out := append([]rawDraw(nil), f.raw...)
	f.raw = nil

	return out
}

// cellFrameFor fills the presenter's reusable cell buffer from f and returns a
// CellFrame borrowing it. The returned Cells slice is valid only until the next
// call; sinks that retain the frame must copy it.
func (p *cellFramePresenter) cellFrameFor(f *cellFrame) backend.CellFrame {
	n := f.size.W * f.size.H
	if cap(p.cells) < n {
		p.cells = make([]backend.FrameCell, n)
	}

	p.cells = p.cells[:n]

	for y := range f.size.H {
		for x := range f.size.W {
			cell := f.backBuf.At(x, y)
			p.cells[y*f.size.W+x] = backend.FrameCell{
				R:        cell.R,
				Suffix:   cell.Suffix,
				Style:    cell.Style,
				Wide:     cell.Wide,
				WideCont: cell.WideCont,
			}
		}
	}

	return backend.CellFrame{
		Cursor: f.cursor,
		W:      f.size.W,
		H:      f.size.H,
		Cells:  p.cells,
	}
}

type ansiPresenter struct {
	transport   backend.ANSITransport
	flusher     *render.ANSIFlusher
	mode        backend.TerminalMode
	regionH     int // inline-region height, set in InitScreen for cbreak
	screenH     int // render height in raw mode, for teardown cursor parking
	clearOnExit bool
	altScreen   bool // raw mode only
}

func newANSIPresenter(t backend.ANSITransport, mode backend.TerminalMode, clearOnExit bool) *ansiPresenter {
	return &ansiPresenter{
		transport:   t,
		flusher:     render.NewANSIFlusher(t),
		mode:        mode,
		clearOnExit: clearOnExit,
	}
}

const (
	enterAltScreen = "\x1b[?1049h"
	leaveAltScreen = "\x1b[?1049l"
)

func (p *ansiPresenter) InitScreen(size geom.Size) error {
	// Whatever SGR the terminal had (a program run by Release may have left
	// any), the flusher must not assume its last one is still active.
	p.flusher.ResetStyle()

	if p.mode == backend.ModeCBreak {
		// Create an inline region of size.H rows anchored at the current
		// cursor position. Relative positioning keeps the region stable.
		p.regionH = size.H

		if err := p.flusher.SetupInlineRegion(size.H); err != nil {
			return err
		}
	} else {
		// Raw mode: clear the screen so rendering starts from a blank state.
		p.screenH = size.H

		if p.altScreen {
			if _, err := p.transport.Write([]byte(enterAltScreen)); err != nil {
				return err
			}
		}

		if err := p.flusher.ClearScreen(); err != nil {
			return err
		}
	}

	if err := p.flusher.HideCursor(); err != nil {
		return err
	}

	if err := p.flusher.QueryUnderline(); err != nil {
		return err
	}

	return p.flusher.Flush()
}

func (p *ansiPresenter) RestoreScreen() error {
	// In cbreak mode, either clear the inline region (erase the rendered
	// content and reset the cursor to where rendering began) or park the
	// cursor just below it so the next shell prompt lands on a fresh line.
	if p.mode == backend.ModeCBreak && p.regionH > 0 {
		var err error
		if p.clearOnExit {
			err = p.flusher.ClearInlineRegion(p.regionH)
		} else {
			err = p.flusher.LeaveInlineRegion(p.regionH)
		}

		if err != nil {
			return err
		}
	}

	// Reset SGR so we don't leak styles into the shell after exit.
	if _, err := p.transport.Write([]byte("\x1b[0m")); err != nil {
		return err
	}

	// Raw mode: park the cursor at the bottom-left on a line erased to the
	// terminal default background. The first output after the process stops
	// or exits — the shell's job-control notice on suspend, or the app's exit
	// message — then always lands in the same place rather than wherever the
	// last frame left the cursor, on a line still carrying the app's
	// background color.
	if p.mode != backend.ModeCBreak && p.screenH > 0 {
		if err := p.flusher.ParkBottom(p.screenH); err != nil {
			return err
		}
	}

	// Reset the shape before showing the cursor for the shell.
	if err := p.flusher.ResetCursorShape(); err != nil {
		return err
	}

	err := p.flusher.ShowCursor()
	if err != nil {
		return err
	}

	// Leave the alternate screen last, so the parking and cursor resets above
	// happen on it and the shell's screen comes back as it was. They're still
	// in the flusher's buffer, so push them out first.
	if p.mode != backend.ModeCBreak && p.altScreen && p.screenH > 0 {
		if err := p.flusher.Flush(); err != nil {
			return err
		}

		if _, err := p.transport.Write([]byte(leaveAltScreen)); err != nil {
			return err
		}
	}

	// Flush all the way to the terminal before the process can suspend.
	return p.flusher.Flush()
}

func (p *ansiPresenter) ResetCursor() {
	p.flusher.ResetCursor()
}

func (p *ansiPresenter) ResetStyle() {
	p.flusher.ResetStyle()
}

func (p *ansiPresenter) TerminalReply(seq string) bool {
	return p.flusher.TerminalReply(seq)
}

func (p *ansiPresenter) PresentFrame(frame runtimeFrame) error {
	f, ok := frame.(*cellFrame)
	if !ok {
		return nil
	}

	if err := p.flusher.HideCursor(); err != nil {
		return err
	}
	runs := render.DiffRuns(f.backBuf, f.frontBuf, f.damage)
	if len(runs) > 0 {
		err := p.flusher.FlushRuns(f.backBuf, f.frontBuf, runs)
		if err != nil {
			return err
		}
	}

	for _, raw := range f.RawDraws() {
		if err := p.flusher.Raw(raw.pos.Y, raw.pos.X, raw.text); err != nil {
			return err
		}
	}

	return p.flusher.PresentCursor(f.cursor)
}

type cellFramePresenter struct {
	sink backend.CellFrameSink
	// cells is reused across frames to avoid allocating a W×H slice per
	// present. The CellFrame handed to the sink borrows it, so sinks that
	// retain the frame must copy (the memory and SDL backends do).
	cells []backend.FrameCell
}

func newCellFramePresenter(sink backend.CellFrameSink) *cellFramePresenter {
	return &cellFramePresenter{sink: sink}
}

func (p *cellFramePresenter) InitScreen(_ geom.Size) error {
	return nil
}

func (p *cellFramePresenter) RestoreScreen() error {
	return nil
}

func (p *cellFramePresenter) ResetCursor() {}

func (p *cellFramePresenter) ResetStyle() {}

func (p *cellFramePresenter) TerminalReply(string) bool { return false }

func (p *cellFramePresenter) PresentFrame(frame runtimeFrame) error {
	if p.sink == nil {
		return nil
	}

	f, ok := frame.(*cellFrame)
	if !ok {
		return nil
	}

	return p.sink.PresentCellFrame(p.cellFrameFor(f))
}

// presenterForBackend chooses the presenter for b. ANSI output resolves every
// color to capability, including colors that didn't come from the theme.
func presenterForBackend(b backend.Backend, opts AppOpts, capability style.Capability) (runtimePresenter, error) {
	if sink, ok := b.(backend.CellFrameSink); ok {
		return newCellFramePresenter(sink), nil
	}

	if t, ok := b.(backend.ANSITransport); ok {
		p := newANSIPresenter(t, opts.TerminalMode, opts.ClearOnExit)
		p.altScreen = opts.AltScreen && opts.TerminalMode != backend.ModeCBreak
		p.flusher.SetCapability(capability)

		return p, nil
	}

	return nil, fmt.Errorf("%w: %T", errNoSinkOrTransport, b)
}

func (a *App) beginFrame(rects []geom.Rect) bool {
	a.renderer.ResetDamage()
	a.renderer.AddDamageRects(rects)

	return a.renderer.IsDamaged()
}

func (a *App) paintFramePass() {
	if a.root == nil {
		return
	}

	a.renderer.ClearDamaged(a.resolvedTheme.Base)
	if a.frame == nil {
		a.frame = a.renderer.Frame(a.size, a.resolvedTheme.Base)
	}

	ctx := a.mkCtx()
	d := a.frame.Drawer()
	a.paintView(a.root, d, ctx)
	a.overlays.paintOverlays(d, ctx)
}

func (a *App) presentFrame() {
	if a.frame == nil {
		a.frame = a.renderer.Frame(a.size, a.resolvedTheme.Base)
	}
	a.errs.Add(a.presenter.PresentFrame(a.frame))
	a.frame = nil
}

func (a *App) paintView(v View, d Drawer, ctx *Ctx) {
	v.Paint(d, ctx)
}
