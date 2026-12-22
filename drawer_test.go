package rovel

import (
	"bytes"
	"strings"
	"testing"

	"github.com/losinggeneration/rovel/backend"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
)

func TestDrawRichTextClippingAndOutput(t *testing.T) {
	red := style.Style{FG: style.ColorRed, Attr: style.AttrBold}
	base := style.Style{FG: style.ColorGreen}
	rich := text.RichText{{Text: "a", Style: red}, {Text: "\u0301👩", Style: base}, {Text: "\u200d💻日!", Style: red}}
	for width := 1; width <= 7; width++ {
		buf, front := render.NewBuffer(10, 2), render.NewBuffer(10, 2)
		buf.Clear(render.Cell{R: ' '})
		front.Clear(render.Cell{R: ' '})
		drawer := NewDrawer(NewPainter(render.NewPainter(buf, geom.Rect{W: 10, H: 2}, style.Style{}), style.Style{}))
		drawer.WithClip(geom.Rect{X: 1, Y: 1, W: width, H: 1}, func(d Drawer) {
			d.WithOffset(1, 1, func(d Drawer) { DrawRichText(d, geom.Point{}, rich.Truncate(width)) })
		})
		if buf.At(1, 1).Text() != "a\u0301" || buf.At(1, 1).Style != red {
			t.Fatal("lost split-span combining grapheme/style")
		}
		var visible strings.Builder
		for x := 1; x <= width; x++ {
			visible.WriteString(buf.At(x, 1).Text())
		}
		if text.Width(visible.String()) != width {
			t.Fatalf("width=%d text=%q", width, visible.String())
		}
		if width >= 3 && (buf.At(2, 1).Text() != "👩\u200d💻" || buf.At(2, 1).Style != base || !buf.At(3, 1).WideCont) {
			t.Fatal("emoji geometry/style lost")
		}
		if buf.At(0, 1).Text() != " " || buf.At(width+1, 1).Text() != " " {
			t.Fatal("clip leaked")
		}
		// Full, untruncated draws obey the same complete-grapheme clipping.
		drawer.WithClip(geom.Rect{X: 1, W: width, H: 1}, func(d Drawer) { DrawRichText(d, geom.Point{X: 1}, rich) })
		for x := 1; x <= width; x++ {
			if buf.At(x, 0).Text() != buf.At(x, 1).Text() || buf.At(x, 0).Style != buf.At(x, 1).Style {
				t.Fatalf("truncate vs clip differs at %d", x)
			}
		}
		drawer.DrawText(geom.Point{X: 8, Y: 1}, "z", style.Style{})
		if buf.At(8, 1).Style != (style.Style{}) {
			t.Fatal("style leaked into next draw")
		}
		damage := render.NewDamage(10, 2)
		damage.AddRect(geom.Rect{W: 10, H: 2})
		var output bytes.Buffer
		if err := render.NewANSIFlusher(&output).FlushRuns(buf, front, render.DiffRuns(buf, front, damage)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output.String(), "a\u0301") || width >= 3 && !strings.Contains(output.String(), "👩\u200d💻") {
			t.Fatal("ANSI output lost grapheme")
		}
	}
}

func TestSetCursorStyle(t *testing.T) {
	tests := []struct {
		name string
		set  func(d Drawer)
		want backend.Cursor
	}{
		{
			name: "SetCursor keeps the terminal's shape",
			set:  func(d Drawer) { d.(CursorStyleDrawer).SetCursor(geom.Point{X: 2, Y: 1}) },
			want: backend.Cursor{Position: geom.Point{X: 2, Y: 1}, Visible: true},
		},
		{
			name: "a blinking bar",
			set:  func(d Drawer) { d.(CursorStyleDrawer).SetCursorStyle(geom.Point{X: 2, Y: 1}, CursorBar, true) },
			want: backend.Cursor{Position: geom.Point{X: 2, Y: 1}, Visible: true, Shape: CursorBar, Blink: true},
		},
		{
			name: "blink needs a shape",
			set:  func(d Drawer) { d.(CursorStyleDrawer).SetCursorStyle(geom.Point{X: 2, Y: 1}, CursorDefault, true) },
			want: backend.Cursor{Position: geom.Point{X: 2, Y: 1}, Visible: true},
		},
		{
			name: "outside the clip it is ignored",
			set: func(d Drawer) {
				d.WithClip(geom.Rect{W: 1, H: 1}, func(cd Drawer) {
					cd.(CursorStyleDrawer).SetCursorStyle(geom.Point{X: 2, Y: 1}, CursorBlock, false)
				})
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newCellRenderer(geom.Size{W: 4, H: 2}).Frame(geom.Size{W: 4, H: 2}, style.Style{}).(*cellFrame)
			tt.set(f.Drawer())
			if f.cursor != tt.want {
				t.Errorf("cursor = %+v, want %+v", f.cursor, tt.want)
			}
		})
	}
}
