package agent

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"
)

// A question about an attached file is not a question to the books (P176, package E, 2026-12-22). "Какво
// връща този код, ако името е празно?" opens with a question word, so the library was searched for it: a
// round spent, and passages about other programs next to the few lines he asked about; "Какво прави
// delete_order в този код?" was told that it is not there, and then for a page what the books say of
// such functions. The books are searched when he names them or asks for a passage, as before.

// carriesOn: a message that goes on from the one before: "а какво връща?", "и защо?".
var carriesOn = regexp.MustCompile(`(?i)^\s*(?:а|ами|и|но|добре|окей|ок|аха|ясно|and|but|so|ok(?:ay)?)[,.\s]`)

// maxCarryOnRunes: a longer message has a subject of its own.
const maxCarryOnRunes = 60

// aboutAttachedOnly tells whether a message is about a file attached to the conversation - it says so, it
// has a name of a program in it, or it goes on from such a message - and does not ask the books.
func aboutAttachedOnly(message string, history []openai.ChatCompletionMessage, attached []string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || len(attached) == 0 || asksByTheBooks(message) || asksForPassage(message) || asksToAnalyseByTheBooks(message, attached) {
		return false
	}
	if aboutAttached(message, attached) {
		return true
	}
	if !carriesOn.MatchString(message) || utf8.RuneCountInString(message) > maxCarryOnRunes {
		return false
	}
	// history ends with the message of the turn.
	seen := 0
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		if seen++; seen == 2 {
			return aboutAttached(strings.TrimSpace(withoutClosingNote(history[i].Content)), attached)
		}
	}
	return false
}

func aboutAttached(message string, attached []string) bool {
	// "GardenCenter" is no name of a program next to a price list (P180).
	return asksAboutAttachment(message, attached) || !onlyDocuments(attached) &&
		slices.ContainsFunc(placeNames(message, attached), func(n placeName) bool { return !n.plain })
}

func (t *turnState) setAboutAttached(is bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.aboutAttached = is
}

func (t *turnState) isAboutAttached() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.aboutAttached
}
