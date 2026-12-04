package db

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxSessionIDRunes matches the checks on chat_attachments.session_id and session_books.session_id.
const MaxSessionIDRunes = 128

// ValidSessionID is the one rule of a conversation's id, for every endpoint that takes one (P73,
// P97; before, the API, the attached files and the bills each had their own): 1 to
// MaxSessionIDRunes characters, not only spaces, no control character.
func ValidSessionID(id string) bool {
	if n := utf8.RuneCountInString(id); n < 1 || n > MaxSessionIDRunes {
		return false
	}
	return strings.TrimSpace(id) != "" && !strings.ContainsFunc(id, unicode.IsControl)
}
