package text

import (
	"iter"
	"strconv"
	"strings"

	"github.com/losinggeneration/rovel/style"
	"github.com/rivo/uniseg"
)

// Span is text with a complete native style, not an override. Terminal controls,
// ANSI sequences, newlines and tabs are removed by RichText operations.
type Span struct {
	Text  string
	Style style.Style
}

// RichText is a single line of styled spans. It uses the same grapheme and
// cell-width policy as ordinary text. A grapheme spanning style boundaries uses
// the style of its first code point. Operations never split that grapheme.
// The slice and strings remain caller-owned; do not mutate during drawing.
type RichText []Span

// Clusters yields sanitized complete graphemes with their native styles.
func (r RichText) Clusters() iter.Seq[Span] {
	return func(yield func(Span) bool) {
		var b strings.Builder
		var spans RichText
		var ends []int
		for _, span := range r {
			clean := strings.Map(func(c rune) rune {
				if c == '\n' || c == '\t' {
					return -1
				}
				return c
			}, Sanitize(span.Text))
			if clean == "" {
				continue
			}
			b.WriteString(clean)
			spans = append(spans, span)
			ends = append(ends, b.Len())
		}
		g := uniseg.NewGraphemes(b.String())
		i := 0
		for g.Next() {
			start, _ := g.Positions()
			for i < len(ends)-1 && start >= ends[i] {
				i++
			}
			if !yield(Span{Text: g.Str(), Style: spans[i].Style}) {
				return
			}
		}
	}
}

// Width returns the visible cell width after sanitization.
func (r RichText) Width() int {
	w := 0
	for cluster := range r.Clusters() {
		w += Width(cluster.Text)
	}
	return w
}

// Truncate returns a styled prefix occupying at most width cells. It does not
// append an ellipsis or pad. Wide graphemes crossing the boundary are omitted.
func (r RichText) Truncate(width int) RichText {
	if width <= 0 {
		return nil
	}
	var out RichText
	for cluster := range r.Clusters() {
		w := Width(cluster.Text)
		if w > width {
			break
		}
		out = appendSpan(out, cluster)
		width -= w
	}
	return out
}

func appendSpan(out RichText, span Span) RichText {
	if span.Text == "" {
		return out
	}
	if len(out) > 0 && out[len(out)-1].Style == span.Style {
		out[len(out)-1].Text += span.Text
		return out
	}
	return append(out, span)
}

// ParseANSI translates SGR foreground/background (16, 256 and RGB), bold, dim,
// italic, underline, blink and reverse into native spans. Full and selective
// resets restore base attributes/colors. Unsupported SGR attributes are ignored;
// malformed SGR parameters are ignored as a unit. Other terminal sequences
// (including title, clipboard, hyperlink and graphics commands) are discarded,
// never executed. No escape sequences are retained in the result. Controls,
// newlines and tabs are removed by the single-line RichText operations.
// Each call starts from base; style cannot leak from another parse or draw.
// Backend capability determines color degradation and attribute availability;
// logical frames retain the native style even when a backend cannot display it.
func ParseANSI(s string, base style.Style) RichText {
	var out RichText
	current := base
	for i := 0; i < len(s); {
		token, next := nextANSICluster(s, i)
		i = next
		if strings.HasPrefix(token, "\x1b") {
			if strings.HasPrefix(token, "\x1b[") && strings.HasSuffix(token, "m") {
				current = applySGR(current, base, token[2:len(token)-1])
			}
			continue
		}
		out = appendSpan(out, Span{Text: Sanitize(token), Style: current})
	}
	return out
}

func applySGR(current, base style.Style, params string) style.Style {
	original := current
	fields := strings.Split(params, ";")
	values := make([]int, len(fields))
	for i, field := range fields {
		if field == "" {
			continue
		}
		for _, c := range field {
			if c < '0' || c > '9' {
				return current
			}
		}
		n, err := strconv.Atoi(field)
		if err != nil {
			return current
		}
		values[i] = n
	}
	for i := 0; i < len(values); i++ {
		n := values[i]
		switch {
		case n == 0:
			current = base
		case n >= 1 && n <= 9:
			attrs := map[int]style.AttrMask{1: style.AttrBold, 2: style.AttrDim, 3: style.AttrItalic, 4: style.AttrUnderline, 5: style.AttrBlink, 7: style.AttrReverse, 9: style.AttrStrikethrough}
			if n == 4 {
				current.Underline = style.UnderlineSingle
			}
			current.Attr |= attrs[n]
		case n == 22:
			current.Attr = (current.Attr &^ (style.AttrBold | style.AttrDim)) | (base.Attr & (style.AttrBold | style.AttrDim))
		case n >= 23 && n <= 29:
			attrs := map[int]style.AttrMask{23: style.AttrItalic, 24: style.AttrUnderline, 25: style.AttrBlink, 27: style.AttrReverse, 29: style.AttrStrikethrough}
			attr := attrs[n]
			if n == 24 {
				current.Underline = base.Underline
			}
			current.Attr = (current.Attr &^ attr) | (base.Attr & attr)
		case n == 39:
			current.FG = base.FG
		case n == 49:
			current.BG = base.BG
		case n >= 30 && n <= 37:
			current.FG = style.ColorBasic(uint8(n - 30))
		case n >= 40 && n <= 47:
			current.BG = style.ColorBasic(uint8(n - 40))
		case n >= 90 && n <= 97:
			current.FG = style.ColorBasic(uint8(n - 90 + 8))
		case n >= 100 && n <= 107:
			current.BG = style.ColorBasic(uint8(n - 100 + 8))
		case n == 38 || n == 48:
			var color style.Color
			if i+2 < len(values) && values[i+1] == 5 && values[i+2] <= 255 {
				color = style.ColorIndex(uint8(values[i+2]))
				i += 2
			} else if i+4 < len(values) && values[i+1] == 2 && values[i+2] <= 255 && values[i+3] <= 255 && values[i+4] <= 255 {
				color = style.ColorRGB(uint8(values[i+2]), uint8(values[i+3]), uint8(values[i+4]))
				i += 4
			} else {
				return original
			}
			if n == 38 {
				current.FG = color
			} else {
				current.BG = color
			}
		}
	}
	return current
}
