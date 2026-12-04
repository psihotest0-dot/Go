package db

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// P73, P97: the one rule of a conversation's id.
func TestValidSessionID(t *testing.T) {
	for id, want := range map[string]bool{
		"default": true, "tg-1607252727": true, "сесия": true, strings.Repeat("я", MaxSessionIDRunes): true, " a ": true,
		"": false, "   ": false, strings.Repeat("я", MaxSessionIDRunes+1): false, "a\x00b": false, "a\nb": false, "a\x7fb": false,
	} {
		assert.Equal(t, want, ValidSessionID(id), "%q", id)
	}
}
