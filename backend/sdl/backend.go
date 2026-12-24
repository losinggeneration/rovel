package sdl

import (
	"errors"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"unicode/utf8"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/backend/cellsurface"
	tevent "github.com/losinggeneration/rovel/event"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
	"github.com/rivo/uniseg"
	gsdl "github.com/veandco/go-sdl2/sdl"
	gttf "github.com/veandco/go-sdl2/ttf"
)

var ErrNoMonospaceFont = errors.New("tui/backend/sdl: no usable monospace font found; set Options.FontPath")

// Backend is the concrete SDL backend.
type Backend struct {
	*Core

	window   *gsdl.Window
	renderer *gsdl.Renderer
	font     *gttf.Font
	boldFont *gttf.Font // nil when no bold file is beside font; SDL_ttf then synthesizes bold
	glyphs   map[glyphKey]glyphTexture

	renderMu sync.Mutex
	blink    cellsurface.Blink // under renderMu

	running  atomic.Bool
	pollDone chan struct{}
}

func newBackend(opts Options) (*Backend, error) {
	return &Backend{
		Core: NewCore(opts),
	}, nil
}

// Enable enables SDL, opens the window and font, and starts event polling.
func (b *Backend) Enable() (geom.Size, error) {
	size, err := b.Core.Enable()
	if err != nil {
		return geom.Size{}, err
	}

	if err := gsdl.Init(gsdl.INIT_VIDEO); err != nil {
		return geom.Size{}, err
	}

	if err := gttf.Init(); err != nil {
		gsdl.Quit()

		return geom.Size{}, err
	}

	opts := b.Options()

	fontPath, err := discoverFontPath(opts.FontPath)
	if err != nil {
		gttf.Quit()
		gsdl.Quit()

		return geom.Size{}, err
	}

	window, err := gsdl.CreateWindow(
		opts.Title,
		gsdl.WINDOWPOS_UNDEFINED,
		gsdl.WINDOWPOS_UNDEFINED,
		int32(opts.WindowWidth),
		int32(opts.WindowHeight),
		gsdl.WINDOW_SHOWN|gsdl.WINDOW_RESIZABLE,
	)
	if err != nil {
		gttf.Quit()
		gsdl.Quit()

		return geom.Size{}, err
	}

	renderer, err := createRenderer(window)
	if err != nil {
		_ = window.Destroy()

		gttf.Quit()
		gsdl.Quit()

		return geom.Size{}, err
	}

	font, err := gttf.OpenFont(fontPath, opts.FontSize)
	if err != nil {
		_ = renderer.Destroy()
		_ = window.Destroy()

		gttf.Quit()
		gsdl.Quit()

		return geom.Size{}, err
	}

	b.window = window
	b.renderer = renderer
	b.font = font
	b.glyphs = map[glyphKey]glyphTexture{}

	if path := cellsurface.BoldFontPath(fontPath); path != "" {
		if bold, err := gttf.OpenFont(path, opts.FontSize); err == nil {
			b.boldFont = bold
		}
	}

	cellW, cellH := measureFontMetrics(font, opts.CellWidth, opts.CellHeight)

	b.mu.Lock()
	b.metrics = cellsurface.Metrics{CellWidth: cellW, CellHeight: cellH, UnderlineY: underlineY(cellH, font.Height(), font.Ascent())}
	b.size = geom.Size{
		W: max(1, opts.WindowWidth/cellW),
		H: max(1, opts.WindowHeight/cellH),
	}
	b.mu.Unlock()

	gsdl.StartTextInput()

	b.running.Store(true)

	b.pollDone = make(chan struct{})
	go b.pollEvents()

	return size, nil
}

func (b *Backend) Restore() error {
	b.running.Store(false)

	if b.pollDone != nil {
		<-b.pollDone
	}

	gsdl.StopTextInput()

	b.renderMu.Lock()
	defer b.renderMu.Unlock()

	for _, g := range b.glyphs {
		_ = g.tex.Destroy()
	}

	b.glyphs = nil

	if b.boldFont != nil {
		b.boldFont.Close()
		b.boldFont = nil
	}

	if b.font != nil {
		b.font.Close()
		b.font = nil
	}

	if b.renderer != nil {
		_ = b.renderer.Destroy()
		b.renderer = nil
	}

	if b.window != nil {
		_ = b.window.Destroy()
		b.window = nil
	}

	gttf.Quit()
	gsdl.Quit()
	b.Close()

	return b.Core.Restore()
}

func (b *Backend) PresentCellFrame(frame backend.CellFrame) error {
	b.renderMu.Lock()
	defer b.renderMu.Unlock()

	err := b.Core.PresentCellFrame(frame)
	if err != nil {
		return err
	}

	b.blink.Reset(time.Now())

	return b.drawFrame(frame)
}

// blinkCursor draws the last frame again when a blinking cursor turns on or
// off. A key press turns it on, so it doesn't vanish while typing.
func (b *Backend) blinkCursor(key bool) {
	b.renderMu.Lock()
	defer b.renderMu.Unlock()

	frame, ok := b.LastFrame()
	if !ok {
		return
	}

	now := time.Now()

	redraw := b.blink.Tick(now, frame)
	if key {
		redraw = b.blink.Reset(now)
	}

	if redraw {
		// A failed draw is drawn again by the next frame or blink.
		_ = b.drawFrame(frame)
	}
}

func (b *Backend) ClipboardWrite(text string) error {
	return gsdl.SetClipboardText(text)
}

func (b *Backend) ClipboardRead() (string, error) {
	return gsdl.GetClipboardText()
}

func (b *Backend) ClipboardReadRequest() error {
	text, err := gsdl.GetClipboardText()
	if err != nil {
		return err
	}

	b.SendEvent(tevent.ClipboardResponseEvent{Text: text})

	return nil
}

// drawFrame draws frame with the cursor. Call it with renderMu held.
func (b *Backend) drawFrame(frame backend.CellFrame) error {
	if b.renderer == nil || b.font == nil {
		return nil
	}

	opts := b.Options()
	metrics := b.Metrics()

	bg := opts.DefaultBG

	if err := b.renderer.SetDrawColor(bg.R, bg.G, bg.B, bg.A); err != nil {
		return err
	}

	if err := b.renderer.Clear(); err != nil {
		return err
	}

	base := style.Style{}
	// A block cursor is the cursor cell in reverse video.
	frame = cellsurface.BlockCursor(b.blink.Apply(frame))
	for y := range frame.H {
		runs := cellsurface.ResolveGlyphRuns(frame, y, base, opts.DefaultFG, opts.DefaultBG)
		for _, run := range runs {
			// Draw each glyph in its own cell. Rendering a run as one string
			// spaces glyphs by the font's advances, so bold and fallback
			// glyphs push the rest of the run out of its cells.
			x := run.X
			clusters := uniseg.NewGraphemes(run.Text)
			for clusters.Next() {
				cluster := clusters.Str()
				span := max(1, text.Width(cluster))
				cell := metrics.CellRect(x, y)
				cell.W = span * metrics.CellWidth
				x += span

				if err := b.fillRect(cell, run.BG); err != nil {
					return err
				}

				if cluster != " " || run.Attr&style.AttrStrikethrough != 0 {
					if err := b.drawCell(cluster, cell, run); err != nil {
						return err
					}
				}

				if run.Attr&style.AttrUnderline != 0 {
					for _, r := range metrics.UnderlineRects(run.Underline, cell) {
						if err := b.fillRect(r, run.UL); err != nil {
							return err
						}
					}
				}
			}
		}
	}

	if r, c, ok := metrics.CursorRect(frame, opts.DefaultFG, opts.DefaultBG); ok {
		if err := b.fillRect(r, c); err != nil {
			return err
		}
	}

	b.renderer.Present()

	return nil
}

func (b *Backend) fillRect(r cellsurface.PixelRect, c style.RGBA) error {
	if err := b.renderer.SetDrawColor(c.R, c.G, c.B, c.A); err != nil {
		return err
	}

	return b.renderer.FillRect(&gsdl.Rect{X: int32(r.X), Y: int32(r.Y), W: int32(r.W), H: int32(r.H)})
}

func (b *Backend) drawCell(cluster string, cell cellsurface.PixelRect, run cellsurface.ResolvedGlyphRun) error {
	r, n := utf8.DecodeRuneInString(cluster)
	if shapes, ok := cellsurface.CellShapes(r, cell); ok && n == len(cluster) {
		for _, s := range shapes {
			if err := b.fillRect(s.PixelRect, s.Color(run.FG, run.BG)); err != nil {
				return err
			}
		}

		return nil
	}

	g, err := b.glyph(cluster, run.Attr, run.FG)
	if err != nil {
		return err
	}

	return b.renderer.Copy(g.tex, nil, &gsdl.Rect{
		X: int32(cell.X + max(0, (cell.W-g.advance)/2)),
		Y: int32(cell.Y + max(0, (cell.H-g.h)/2)),
		W: int32(g.w),
		H: int32(g.h),
	})
}

type glyphKey struct {
	text string
	attr style.AttrMask
	fg   style.RGBA
}

type glyphTexture struct {
	tex           *gsdl.Texture
	w, h, advance int
}

// glyph returns the cached texture for a complete grapheme.
// Glyph availability and shaping depend on the selected font and SDL_ttf.
//
// NOTE: unbounded cache, one texture per grapheme/style/color seen. Add LRU
// eviction if long sessions with many colors bloat VRAM.
func (b *Backend) glyph(cluster string, attr style.AttrMask, fg style.RGBA) (glyphTexture, error) {
	key := glyphKey{text: cluster, attr: attr & (style.AttrBold | style.AttrItalic | style.AttrStrikethrough), fg: fg}
	if g, ok := b.glyphs[key]; ok {
		return g, nil
	}

	font, flags := b.font, ttfStyle(key.attr)
	if key.attr&style.AttrBold != 0 && b.boldFont != nil {
		font, flags = b.boldFont, flags&^gttf.STYLE_BOLD
	}

	font.SetStyle(flags)

	surface, err := font.RenderUTF8Blended(cluster, rgbaToSDL(fg))
	if err != nil {
		return glyphTexture{}, err
	}
	defer surface.Free()

	tex, err := b.renderer.CreateTextureFromSurface(surface)
	if err != nil {
		return glyphTexture{}, err
	}

	g := glyphTexture{tex: tex, w: int(surface.W), h: int(surface.H), advance: int(surface.W)}

	b.glyphs[key] = g

	return g, nil
}

func (b *Backend) pollEvents() {
	defer func() {
		if r := recover(); r != nil {
			b.running.Store(false)
			b.Close()
		}

		close(b.pollDone)
	}()

	for b.running.Load() {
		b.blinkCursor(false)

		ev := gsdl.PollEvent()
		if ev == nil {
			time.Sleep(8 * time.Millisecond)

			continue
		}

		switch e := ev.(type) {
		case gsdl.QuitEvent:
			b.running.Store(false)
			b.Close()

			return
		case gsdl.WindowEvent:
			if e.Event == gsdl.WINDOWEVENT_SIZE_CHANGED || e.Event == gsdl.WINDOWEVENT_RESIZED {
				b.ResizeWindow(int(e.Data1), int(e.Data2))

				continue
			}

			switch e.Event {
			case gsdl.WINDOWEVENT_SHOWN,
				gsdl.WINDOWEVENT_EXPOSED,
				gsdl.WINDOWEVENT_FOCUS_GAINED,
				gsdl.WINDOWEVENT_RESTORED:
				b.Refresh()
			default:
			}
		case gsdl.TextInputEvent:
			for _, r := range e.Text {
				b.SendEvent(tevent.KeyEvent{Key: tevent.KeyRune, Rune: r})
			}
		case gsdl.KeyboardEvent:
			if e.Type != gsdl.KEYDOWN {
				continue
			}

			b.blinkCursor(true)

			if b.handleCtrlModifiedKey(e.Keysym.Sym, e.Keysym.Mod) {
				continue
			}

			if key, ok := mapKey(e.Keysym.Sym, e.Keysym.Mod); ok {
				b.SendEvent(tevent.KeyEvent{Key: key, Mod: mapMod(e.Keysym.Mod)})
			}
		case gsdl.MouseMotionEvent:
			b.SendEvent(b.MapMouse(int(e.X), int(e.Y), tevent.MouseButtonNone, tevent.MouseMove, 0))
		case gsdl.MouseButtonEvent:
			action := tevent.MouseRelease
			if e.State == gsdl.PRESSED {
				action = tevent.MousePress
			}

			b.SendEvent(b.MapMouse(int(e.X), int(e.Y), mapMouseButton(e.Button), action, 0))
		case gsdl.MouseWheelEvent:
			x := e.MouseX

			y := e.MouseY
			if x == 0 && y == 0 {
				x, y, _ = gsdl.GetMouseState()
			}

			steps, button := wheelEventSteps(e)
			if steps > 0 && button != tevent.MouseButtonNone {
				me := b.MapMouse(int(x), int(y), button, tevent.MousePress, 0)
				me.WheelDelta = steps
				b.SendEvent(me)
			}
		}
	}
}

func (b *Backend) handleCtrlModifiedKey(sym gsdl.Keycode, mod gsdl.Keymod) bool {
	if mod&gsdl.KMOD_CTRL == 0 {
		return false
	}

	switch sym {
	case gsdl.K_v:
		if text, err := gsdl.GetClipboardText(); err == nil {
			b.SendEvent(tevent.PasteEvent{Text: text})
		}

		return true
	case gsdl.K_a, gsdl.K_b, gsdl.K_c, gsdl.K_d, gsdl.K_e, gsdl.K_f,
		gsdl.K_g, gsdl.K_h, gsdl.K_i, gsdl.K_j, gsdl.K_k, gsdl.K_l,
		gsdl.K_n, gsdl.K_o, gsdl.K_p, gsdl.K_q, gsdl.K_r, gsdl.K_s,
		gsdl.K_t, gsdl.K_u, gsdl.K_w, gsdl.K_x, gsdl.K_y, gsdl.K_z:
		b.SendEvent(tevent.KeyEvent{
			Key:  tevent.KeyRune,
			Rune: rune(sym),
			Mod:  tevent.ModCtrl,
		})

		return true
	case gsdl.K_0, gsdl.K_1, gsdl.K_2, gsdl.K_3, gsdl.K_4,
		gsdl.K_5, gsdl.K_6, gsdl.K_7, gsdl.K_8, gsdl.K_9:
		b.SendEvent(tevent.KeyEvent{
			Key:  tevent.KeyRune,
			Rune: rune(sym - 0x30),
			Mod:  tevent.ModCtrl,
		})

		return true
	default:
		return false
	}
}

// New creates a windowed SDL backend.
func New(opts Options) (backend.Backend, error) {
	return newBackend(opts)
}

func wheelEventSteps(e gsdl.MouseWheelEvent) (int, tevent.MouseButton) {
	button := tevent.MouseButtonNone

	value := int(e.Y)
	if value > 0 {
		button = tevent.MouseButtonWheelUp
	} else if value < 0 {
		button = tevent.MouseButtonWheelDown
	}

	steps := value
	if steps < 0 {
		steps = -steps
	}

	if steps == 0 && e.PreciseY != 0 {
		if e.PreciseY > 0 {
			button = tevent.MouseButtonWheelUp
		} else {
			button = tevent.MouseButtonWheelDown
		}

		steps = int(math.Ceil(math.Abs(float64(e.PreciseY))))
	}

	if steps <= 0 || button == tevent.MouseButtonNone {
		return 0, tevent.MouseButtonNone
	}

	return steps, button
}

func mapKey(sym gsdl.Keycode, mod gsdl.Keymod) (tevent.Key, bool) {
	switch sym {
	case gsdl.K_RETURN, gsdl.K_RETURN2:
		return tevent.KeyEnter, true
	case gsdl.K_ESCAPE:
		return tevent.KeyEsc, true
	case gsdl.K_TAB:
		if mod&gsdl.KMOD_SHIFT != 0 {
			return tevent.KeyShiftTab, true
		}

		return tevent.KeyTab, true
	case gsdl.K_BACKSPACE:
		return tevent.KeyBackspace, true
	case gsdl.K_UP:
		return tevent.KeyUp, true
	case gsdl.K_DOWN:
		return tevent.KeyDown, true
	case gsdl.K_LEFT:
		return tevent.KeyLeft, true
	case gsdl.K_RIGHT:
		return tevent.KeyRight, true
	case gsdl.K_HOME:
		return tevent.KeyHome, true
	case gsdl.K_END:
		return tevent.KeyEnd, true
	case gsdl.K_INSERT:
		return tevent.KeyInsert, true
	case gsdl.K_DELETE:
		return tevent.KeyDelete, true
	case gsdl.K_PAGEUP:
		return tevent.KeyPageUp, true
	case gsdl.K_PAGEDOWN:
		return tevent.KeyPageDown, true
	case gsdl.K_F1:
		return tevent.KeyF1, true
	case gsdl.K_F2:
		return tevent.KeyF2, true
	case gsdl.K_F3:
		return tevent.KeyF3, true
	case gsdl.K_F4:
		return tevent.KeyF4, true
	case gsdl.K_F5:
		return tevent.KeyF5, true
	case gsdl.K_F6:
		return tevent.KeyF6, true
	case gsdl.K_F7:
		return tevent.KeyF7, true
	case gsdl.K_F8:
		return tevent.KeyF8, true
	case gsdl.K_F9:
		return tevent.KeyF9, true
	case gsdl.K_F10:
		return tevent.KeyF10, true
	case gsdl.K_F11:
		return tevent.KeyF11, true
	case gsdl.K_F12:
		return tevent.KeyF12, true
	case gsdl.K_c:
		if mod&gsdl.KMOD_CTRL != 0 {
			return tevent.KeyCtrlC, true
		}
	default:
	}

	return tevent.KeyNone, false
}

func mapMod(mod gsdl.Keymod) tevent.ModMask {
	var out tevent.ModMask
	if mod&gsdl.KMOD_SHIFT != 0 {
		out |= tevent.ModShift
	}

	if mod&gsdl.KMOD_ALT != 0 {
		out |= tevent.ModAlt
	}

	if mod&gsdl.KMOD_CTRL != 0 {
		out |= tevent.ModCtrl
	}

	return out
}

func mapMouseButton(btn gsdl.Button) tevent.MouseButton {
	switch btn {
	case gsdl.ButtonLeft:
		return tevent.MouseButtonLeft
	case gsdl.ButtonMiddle:
		return tevent.MouseButtonMiddle
	case gsdl.ButtonRight:
		return tevent.MouseButtonRight
	case gsdl.ButtonX1:
	case gsdl.ButtonX2:
	default:
		return tevent.MouseButtonNone
	}

	return tevent.MouseButtonNone
}

func rgbaToSDL(c style.RGBA) gsdl.Color {
	return gsdl.Color{R: c.R, G: c.G, B: c.B, A: c.A}
}

func ttfStyle(attr style.AttrMask) gttf.Style {
	s := gttf.STYLE_NORMAL
	if attr&style.AttrBold != 0 {
		s |= gttf.STYLE_BOLD
	}

	if attr&style.AttrItalic != 0 {
		s |= gttf.STYLE_ITALIC
	}

	if attr&style.AttrStrikethrough != 0 {
		s |= gttf.STYLE_STRIKETHROUGH
	}

	return s
}

func discoverFontPath(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		} else {
			return "", err
		}
	}

	candidates := []string{
		"/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf",
		"/usr/share/fonts/TTF/DejaVuSansMono.ttf",
		"/usr/share/fonts/truetype/liberation2/LiberationMono-Regular.ttf",
		"/usr/share/fonts/liberation/LiberationMono-Regular.ttf",
	}

	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		}
	}

	return "", ErrNoMonospaceFont
}

func createRenderer(window *gsdl.Window) (*gsdl.Renderer, error) {
	flags := []gsdl.RendererFlags{
		gsdl.RENDERER_ACCELERATED | gsdl.RENDERER_PRESENTVSYNC,
		gsdl.RENDERER_ACCELERATED,
		gsdl.RENDERER_SOFTWARE,
		0,
	}

	var lastErr error

	for _, flag := range flags {
		renderer, err := gsdl.CreateRenderer(window, -1, flag)
		if err == nil {
			return renderer, nil
		}

		lastErr = err
	}

	return nil, lastErr
}

func measureFontMetrics(font *gttf.Font, fallbackW, fallbackH int) (int, int) {
	cellW := fallbackW
	cellH := fallbackH

	if w, _, err := font.SizeUTF8("M"); err == nil && w > 0 {
		cellW = w
	}

	if h := font.LineSkip(); h > 0 {
		cellH = h
	} else if h := font.Height(); h > 0 {
		cellH = h
	}

	if cellW <= 0 {
		cellW = 8
	}

	if cellH <= 0 {
		cellH = 16
	}

	return cellW, cellH
}

// underlineY is the underline's offset from the top of a cell: one pixel below
// the baseline of a glyph centered in the cell, as drawCell places it.
func underlineY(cellH, fontH, ascent int) int {
	return max(0, (cellH-fontH)/2) + ascent + 1
}
