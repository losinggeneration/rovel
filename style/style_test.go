package style

import "testing"

func TestStyle_Equals(t *testing.T) {
	tests := []struct {
		name     string
		s        Style
		other    Style
		expected bool
	}{
		{
			name:     "identical styles",
			s:        Style{FG: ColorRed, BG: ColorBlue, Attr: AttrBold},
			other:    Style{FG: ColorRed, BG: ColorBlue, Attr: AttrBold},
			expected: true,
		},
		{
			name:     "different foreground",
			s:        Style{FG: ColorRed, BG: ColorBlue, Attr: AttrBold},
			other:    Style{FG: ColorGreen, BG: ColorBlue, Attr: AttrBold},
			expected: false,
		},
		{
			name:     "different background",
			s:        Style{FG: ColorRed, BG: ColorBlue, Attr: AttrBold},
			other:    Style{FG: ColorRed, BG: ColorGreen, Attr: AttrBold},
			expected: false,
		},
		{
			name:     "different attributes",
			s:        Style{FG: ColorRed, BG: ColorBlue, Attr: AttrBold},
			other:    Style{FG: ColorRed, BG: ColorBlue, Attr: AttrDim},
			expected: false,
		},
		{
			name:     "zero styles",
			s:        Style{},
			other:    Style{},
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.s.Equals(tt.other); got != tt.expected {
				t.Errorf("Equals() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestColor_Constants(t *testing.T) {
	// Verify color constants are distinct
	colors := []Color{
		ColorDefault,
		ColorBlack,
		ColorRed,
		ColorGreen,
		ColorYellow,
		ColorBlue,
		ColorMagenta,
		ColorCyan,
		ColorWhite,
		ColorBrightBlack,
		ColorBrightRed,
		ColorBrightGreen,
		ColorBrightYellow,
		ColorBrightBlue,
		ColorBrightMagenta,
		ColorBrightCyan,
		ColorBrightWhite,
	}

	seen := make(map[Color]bool)
	for _, c := range colors {
		if seen[c] {
			t.Errorf("Duplicate color value: %v", c)
		}

		seen[c] = true
	}
}

func TestAttrMask_Constants(t *testing.T) {
	// Verify each attribute is a distinct bit
	attrs := []AttrMask{
		AttrBold,
		AttrDim,
		AttrItalic,
		AttrUnderline,
		AttrBlink,
		AttrReverse,
		AttrStrikethrough,
	}

	for _, attr := range attrs {
		if attr == 0 {
			t.Errorf("Attribute %v is zero", attr)
		}
		// Check it's a single bit
		if attr&(attr-1) != 0 {
			t.Errorf("Attribute %v is not a single bit", attr)
		}
	}

	// Verify no overlapping bits
	seen := make(map[AttrMask]bool)
	for _, attr := range attrs {
		if seen[attr] {
			t.Errorf("Duplicate attribute bit: %v", attr)
		}

		seen[attr] = true
	}
}

func TestStyle_Underline(t *testing.T) {
	red := ColorRGB(255, 0, 0)
	curlyRed := Style{FG: ColorGreen}.WithUnderline(UnderlineCurly).WithUnderlineColor(red)

	tests := []struct {
		name string
		got  Style
		want Style
	}{
		{"zero style is empty", Style{}, Style{FG: ColorDefault, BG: ColorDefault, Attr: 0, Underline: UnderlineSingle, UL: ColorDefault}},
		{"with underline sets attr and shape", Style{}.WithUnderline(UnderlineDotted), Style{Attr: AttrUnderline, Underline: UnderlineDotted}},
		{"with underline color", Style{}.WithUnderlineColor(red), Style{UL: red}},
		{"merge over a colored token keeps its fg", Merge(Style{FG: ColorBlue}, Style{}.WithUnderline(UnderlineCurly).WithUnderlineColor(red)), Style{FG: ColorBlue, Attr: AttrUnderline, Underline: UnderlineCurly, UL: red}},
		{"merge underline override brings its shape", Merge(curlyRed, Style{Attr: AttrUnderline}), Style{FG: ColorGreen, Attr: AttrUnderline, Underline: UnderlineSingle, UL: red}},
		{"merge without underline keeps base shape", Merge(curlyRed, Style{Attr: AttrBold}), Style{FG: ColorGreen, Attr: AttrUnderline | AttrBold, Underline: UnderlineCurly, UL: red}},
		{"merge default ul keeps base color", Merge(curlyRed, Style{UL: ColorDefault}), curlyRed},
		{"merge ul replaces base color", Merge(curlyRed, Style{UL: ColorBlue}), Style{FG: ColorGreen, Attr: AttrUnderline, Underline: UnderlineCurly, UL: ColorBlue}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("got %+v, want %+v", tt.got, tt.want)
			}
		})
	}

	if curlyRed.Equals(curlyRed.WithUnderline(UnderlineDashed)) || curlyRed.Equals(curlyRed.WithUnderlineColor(ColorBlue)) {
		t.Error("Equals ignores underline shape or color")
	}
}
