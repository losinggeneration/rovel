// Package style provides color and style types for the tui library.
//
// These types are shared across render, backend, and the root tui package
// to avoid import cycles.
//
// This package is unstable before v0.1.0.
package style

// Color is now defined in color.go as a tagged uint32.
// This file provides the Style type and derivation helpers.

// AttrMask represents text attributes (bold, dim, italic, etc.).
type AttrMask uint16

const (
	AttrBold AttrMask = 1 << iota
	AttrDim
	AttrItalic
	AttrUnderline
	AttrBlink
	AttrReverse
	AttrStrikethrough
)

// UnderlineStyle is the shape of an underline. It only matters while Attr has
// AttrUnderline, so the zero value keeps AttrUnderline a single underline.
type UnderlineStyle uint8

const (
	UnderlineSingle UnderlineStyle = iota
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Style represents foreground color, background color, and text attributes.
type Style struct {
	FG        Color
	BG        Color
	Attr      AttrMask
	Underline UnderlineStyle // the shape while Attr has AttrUnderline
	UL        Color          // underline color; the default follows the text color
}

// WithFG returns a new style with the foreground color set.
func (s Style) WithFG(c Color) Style {
	s.FG = c

	return s
}

// WithBG returns a new style with the background color set.
func (s Style) WithBG(c Color) Style {
	s.BG = c

	return s
}

// WithAttr returns a new style with the attribute added.
func (s Style) WithAttr(a AttrMask) Style {
	s.Attr |= a

	return s
}

// WithoutAttr returns a new style with the attribute removed.
func (s Style) WithoutAttr(a AttrMask) Style {
	s.Attr &^= a

	return s
}

// WithUnderline returns a new style underlined in shape u.
func (s Style) WithUnderline(u UnderlineStyle) Style {
	s.Attr |= AttrUnderline
	s.Underline = u

	return s
}

// WithUnderlineColor returns a new style with the underline color set.
func (s Style) WithUnderlineColor(c Color) Style {
	s.UL = c

	return s
}

// Merge combines base and override styles.
// Non-default colors from override replace base colors.
// Attributes are OR'd together, and an override that sets AttrUnderline
// brings its own shape.
func Merge(base, override Style) Style {
	result := base
	if override.FG != 0 { // non-default
		result.FG = override.FG
	}

	if override.BG != 0 {
		result.BG = override.BG
	}

	if override.UL != 0 {
		result.UL = override.UL
	}

	if override.Attr&AttrUnderline != 0 {
		result.Underline = override.Underline
	}

	result.Attr |= override.Attr

	return result
}

// Equals returns true if two styles are identical.
func (s Style) Equals(other Style) bool {
	return s == other
}
