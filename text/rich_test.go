package text

import (
	"strings"
	"testing"

	"github.com/losinggeneration/rovel/style"
)

func plainRich(r RichText) string {
	var b strings.Builder
	for c := range r.Clusters() {
		b.WriteString(c.Text)
	}
	return b.String()
}
func TestRichTextAcrossSpanBoundaries(t *testing.T) {
	red := style.Style{FG: style.ColorRed}
	blue := style.Style{FG: style.ColorBlue}
	r := RichText{{"a", red}, {"\u0301👩", blue}, {"\u200d💻日!", red}}
	if r.Width() != 6 || plainRich(r) != "a\u0301👩\u200d💻日!" {
		t.Fatalf("width=%d text=%q", r.Width(), plainRich(r))
	}
	for _, tc := range []struct {
		width int
		want  string
	}{{0, ""}, {1, "a\u0301"}, {2, "a\u0301"}, {3, "a\u0301👩\u200d💻"}, {4, "a\u0301👩\u200d💻"}, {5, "a\u0301👩\u200d💻日"}, {6, "a\u0301👩\u200d💻日!"}} {
		got := r.Truncate(tc.width)
		if plainRich(got) != tc.want || got.Width() > tc.width {
			t.Fatalf("width %d: %q", tc.width, plainRich(got))
		}
		for c := range got.Clusters() {
			if c.Text == "a\u0301" && c.Style != red || c.Text == "👩\u200d💻" && c.Style != blue {
				t.Fatal("cluster style lost")
			}
		}
	}
}
func TestParseANSIPolicy(t *testing.T) {
	base := style.Style{FG: style.ColorGreen, BG: style.ColorBlack}
	r := ParseANSI("a\x1b[1;31mb\x1b[22;39mc\x1b[38;5;200;48;2;1;2;3md\x1b[0me", base)
	var spans []Span
	for c := range r.Clusters() {
		spans = append(spans, c)
	}
	if plainRich(r) != "abcde" || spans[0].Style != base || spans[1].Style.FG != style.ColorRed || spans[1].Style.Attr != style.AttrBold || spans[2].Style != base || spans[3].Style.FG != style.ColorIndex(200) || spans[3].Style.BG != style.ColorRGB(1, 2, 3) || spans[4].Style != base {
		t.Fatalf("styles: %+v", spans)
	}
	if got := ParseANSI("x", base); got[0].Style != base {
		t.Fatal("style leaked across parse calls")
	}
	for _, s := range []string{"\x1b]0;title\aOK", "\x1b]52;c;AAAA\x1b\\OK", "\x1b_Ggraphics\x1b\\OK", "\x1bPpayload\x1b\\OK", "\x1b[99mOK", "\x1b[?25lOK", "\x00\n\tOK"} {
		got := ParseANSI(s, base)
		if plainRich(got) != "OK" || got.Width() != 2 {
			t.Fatalf("unsafe/unsupported %q became %q", s, plainRich(got))
		}
	}
	malformed := ParseANSI("\x1b[31;38;2;999;1;2mOK", base)
	if malformed[0].Style != base {
		t.Fatal("malformed SGR partially applied")
	}
}
