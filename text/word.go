package text

import (
	"unicode"
	"unicode/utf8"
)

// isWordCluster reports whether the cluster starting at s[i:] belongs to a
// word: its first rune is a letter or a digit. Combining marks travel with
// their base, so "é" spelled e + U+0301 is one word character.
func isWordCluster(s string, i int) bool {
	r, _ := utf8.DecodeRuneInString(s[i:])

	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// PrevWord returns the byte offset of the start of the word before i, as
// Ctrl+Left moves in Turbo Vision's input line: it skips the clusters that
// aren't letters or digits, then the word itself. The result is a cluster
// boundary.
func PrevWord(s string, i int) int {
	i = ClampCluster(s, i)
	for i > 0 {
		p := PrevCluster(s, i)
		if isWordCluster(s, p) {
			break
		}
		i = p
	}

	for i > 0 {
		p := PrevCluster(s, i)
		if !isWordCluster(s, p) {
			break
		}
		i = p
	}

	return i
}

// NextWord returns the byte offset of the start of the word after i, as
// Ctrl+Right moves: it skips the rest of the word at i, then the clusters that
// aren't letters or digits. At the last word it returns len(s).
func NextWord(s string, i int) int {
	i = ClampCluster(s, i)
	for i < len(s) && isWordCluster(s, i) {
		i = NextCluster(s, i)
	}

	for i < len(s) && !isWordCluster(s, i) {
		i = NextCluster(s, i)
	}

	return i
}
