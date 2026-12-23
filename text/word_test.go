package text

import "testing"

func TestPrevNextWord(t *testing.T) {
	tests := []struct {
		name       string
		s          string
		at         int
		prev, next int
	}{
		{"start", "foo bar", 0, 0, 4},
		{"inside first word", "foo bar", 1, 0, 4},
		{"before space", "foo bar", 3, 0, 4},
		{"start of second word", "foo bar", 4, 0, 7},
		{"end", "foo bar", 7, 4, 7},
		{"punctuation is not a word", "a.b", 1, 0, 2},
		{"digits are words", "x 42 y", 2, 0, 5},
		{"runs of spaces", "a   b", 2, 0, 4},
		{"wide characters", "日本 語", len("日本"), 0, len("日本 ")},
		{"combining mark stays with its base", "e\u0301x y", len("e\u0301"), 0, len("e\u0301x ")},
		{"combining mark after space", "a \u0301b", 2, 0, len("a \u0301")},
		{"mid-cluster offset", "e\u0301 z", 1, 0, len("e\u0301 ")},
		{"empty", "", 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PrevWord(tt.s, tt.at); got != tt.prev {
				t.Errorf("PrevWord(%q, %d) = %d, want %d", tt.s, tt.at, got, tt.prev)
			}
			if got := NextWord(tt.s, tt.at); got != tt.next {
				t.Errorf("NextWord(%q, %d) = %d, want %d", tt.s, tt.at, got, tt.next)
			}
		})
	}
}
