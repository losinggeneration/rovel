package main

import (
	"strings"
	"testing"

	"github.com/losinggeneration/rovel"
	"github.com/losinggeneration/rovel/geom"
	"github.com/losinggeneration/rovel/render"
	"github.com/losinggeneration/rovel/style"
	"github.com/losinggeneration/rovel/text"
)

func TestPaintEditorPreservesHeart(t *testing.T) {
	for _, line := range []string{"ASCII 日 👩‍💻 ♥️ á", "nASCII 日 👩‍💻 ♥️ á", "👩‍💻 ♥️"} {
		for cursor := 0; cursor <= len(line); cursor++ {
			buf := render.NewBuffer(40, 1)
			buf.Clear(render.Cell{R: ' '})
			d := rovel.NewDrawer(rovel.NewPainter(render.NewPainter(buf, geom.Rect{W: 40, H: 1}, style.Style{}), style.Style{}))
			st := &appState{lines: []string{line}, cursorByte: cursor}
			paintEditor(st, d.(rovel.CellDrawer), geom.Rect{W: 40, H: 1}, &rovel.Ctx{})
			heartX := text.Width(strings.Split(line, "♥")[0])
			if got := buf.At(heartX, 0).Text(); got != "♥️" {
				t.Errorf("line=%q cursorByte=%d: heart at %d = %q", line, cursor, heartX, got)
			}
		}
	}
}

func TestPaintEditorGraphemesAtEveryWidthAndCursor(t *testing.T) {
	for _, line := range []string{"ASCII 日 👩‍💻 ♥️ á", "nASCII 日 👩‍💻 ♥️ á"} {
		for width := 1; width <= text.Width(line)+2; width++ {
			for cursor := 0; cursor <= len(line); cursor = text.NextCluster(line, cursor) {
				buf := render.NewBuffer(width, 1)
				buf.Clear(render.Cell{R: ' '})
				d := rovel.NewDrawer(rovel.NewPainter(render.NewPainter(buf, geom.Rect{W: width, H: 1}, style.Style{}), style.Style{}))
				st := &appState{lines: []string{line}, cursorByte: cursor}
				paintEditor(st, d.(rovel.CellDrawer), geom.Rect{W: width, H: 1}, &rovel.Ctx{})
				var got strings.Builder
				for x := range width {
					got.WriteString(buf.At(x, 0).Text())
				}
				prefix := text.Truncate(line, width, false)
				want := prefix + strings.Repeat(" ", width-text.Width(prefix))
				if got.String() != want {
					t.Fatalf("width=%d cursor=%d got=%q want=%q", width, cursor, got.String(), want)
				}
				if cursor == len(line) {
					break
				}
			}
		}
	}
}

func TestEditorGraphemeEditing(t *testing.T) {
	line := "nASCII 日 👩‍💻 ♥️ á"
	st := &appState{lines: []string{""}}
	for _, r := range line {
		insertRune(st, r)
	}
	if st.lines[0] != line || st.cursorByte != len(line) {
		t.Fatalf("typing: %+v", st)
	}
	for cursor := len(line); cursor > 0; {
		cursor = text.PrevCluster(line, cursor)
		moveLeft(st)
		if st.cursorByte != cursor {
			t.Fatalf("left=%d want=%d", st.cursorByte, cursor)
		}
	}
	for cursor := 0; cursor < len(line); {
		cursor = text.NextCluster(line, cursor)
		moveRight(st)
		if st.cursorByte != cursor {
			t.Fatalf("right=%d want=%d", st.cursorByte, cursor)
		}
	}
	for end := len(line); end > 0; {
		end = text.PrevCluster(line, end)
		backspace(st)
		if st.lines[0] != line[:end] || st.cursorByte != end {
			t.Fatalf("backspace: %+v want=%q", st, line[:end])
		}
	}
	st.lines = []string{line}
	st.cursorByte = strings.Index(line, "♥")
	splitLine(st)
	if st.lines[0]+st.lines[1] != line || st.cursorByte != 0 {
		t.Fatal("split lost text")
	}
	backspace(st)
	if len(st.lines) != 1 || st.lines[0] != line {
		t.Fatal("join lost text")
	}
	st.lines = []string{"日ab", "abcd"}
	st.cursorByte = len("日a")
	moveDown(st)
	if st.cursorByte != 3 {
		t.Fatal("down lost display column")
	}
	moveUp(st)
	if st.cursorByte != len("日a") {
		t.Fatal("up lost display column")
	}
}

func TestPaintEditorPrefixEditSequence(t *testing.T) {
	st := &appState{lines: []string{"ASCII 日 👩‍💻 ♥️ á"}}
	back, front := render.NewBuffer(40, 1), render.NewBuffer(40, 1)
	front.Clear(render.Cell{R: ' '})
	damage := render.NewDamage(40, 1)
	damage.AddRect(geom.Rect{W: 40, H: 1})
	var out strings.Builder
	flusher := render.NewANSIFlusher(&out)
	for step := range 3 {
		if step == 1 {
			insertRune(st, 'n')
		}
		if step == 2 {
			backspace(st)
		}
		back.Clear(render.Cell{R: ' '})
		d := rovel.NewDrawer(rovel.NewPainter(render.NewPainter(back, geom.Rect{W: 40, H: 1}, style.Style{}), style.Style{}))
		paintEditor(st, d.(rovel.CellDrawer), geom.Rect{W: 40, H: 1}, &rovel.Ctx{})
		runs := render.DiffRuns(back, front, damage)
		out.Reset()
		if err := flusher.FlushRuns(back, front, runs); err != nil {
			t.Fatal(err)
		}
		heartX := text.Width(strings.Split(st.lines[0], "♥")[0])
		if back.At(heartX, 0).Text() != "♥️" || !strings.Contains(out.String(), "♥️") {
			t.Fatal("heart lost on prefix edit")
		}
	}
}
