package api

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The code review of 2026-11-27: the limits said "characters" and counted bytes, so a message of
// 20 000 Cyrillic characters (40 000 bytes) was refused under a limit of 32 000 characters.
func TestTheLimitsCountCharacters(t *testing.T) {
	assert.NoError(t, validateContent(strings.Repeat("я", 20000)))
	assert.Error(t, validateContent(strings.Repeat("я", maxContentChars+1)))
	assert.NoError(t, validateSessionID(strings.Repeat("я", maxSessionIDChars)))
	assert.Error(t, validateSessionID(strings.Repeat("я", maxSessionIDChars+1)))
}

// P107: POST /messages writes nothing into an archived conversation or one kept for the memories.
func TestAMessageIsNotWrittenIntoTheArchive(t *testing.T) {
	assert.NoError(t, validateSessionID("chat-1"))
	assert.ErrorContains(t, validateSessionID("archived:1234"), "archived conversation")
	assert.ErrorContains(t, validateSessionID("deleted:chat-1"), "archived conversation")
}
