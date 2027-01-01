package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestPieces(t *testing.T) {
	assert.Equal(t, []string{"кратък"}, Pieces("кратък", 100))
	assert.Empty(t, Pieces("", 100))
	assert.Equal(t, []string{"one two", "three", "four"}, Pieces("one two three four", 8))
	assert.Equal(t, []string{"a bbbbbb", "bbb"}, Pieces("a bbbbbbbbb", 8), "a space too near the start is no place to break")
	for _, p := range Pieces(strings.Repeat("ъ", 50), 7) {
		assert.True(t, utf8.ValidString(p), "never inside a character")
		assert.LessOrEqual(t, len(p), 7)
	}
	assert.Equal(t, strings.Repeat("ъ", 50), strings.Join(Pieces(strings.Repeat("ъ", 50), 1), ""), "a piece holds one character at least")
}

// A line of bytes that are no characters made the search for the start of one go below zero (found by FuzzCutting, 2027-01-01).
func TestPiecesOfALineThatIsNotValidUTF8(t *testing.T) {
	got := Pieces("\x80\x80\x80\x80\x80\x80", 4)
	if len(got) != 2 || got[0]+got[1] != "\x80\x80\x80\x80\x80\x80" {
		t.Errorf("Pieces = %q", got)
	}
}
