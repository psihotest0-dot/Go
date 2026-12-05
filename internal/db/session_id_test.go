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

// P107: an archived conversation and one kept for the memory analysis get no new messages.
func TestWritableSessionID(t *testing.T) {
	for id, want := range map[string]bool{
		"default": true, "tg-1607252727": true, "my archived: chat": true,
		"": false, "a\nb": false, "archived:1234": false, "deleted:chat": false, "deleted:archived:1": false,
	} {
		assert.Equal(t, want, WritableSessionID(id), "%q", id)
	}
}

// P107: the name an archived conversation keeps: on one line, without control characters, cut to
// MaxArchiveNameRunes.
func TestArchiveName(t *testing.T) {
	assert.Equal(t, "Чат 3", archiveName("  Чат\n\t 3 \x00 "))
	assert.Equal(t, "", archiveName(" \n "))
	long := archiveName(strings.Repeat("я", MaxArchiveNameRunes+5))
	assert.Equal(t, strings.Repeat("я", MaxArchiveNameRunes), long)
}
