package agent

import (
	"regexp"
)

// "Махни го" that no answer of the code took (no event was just noted, no reminder or memory named)
// went to the model, and the model said "Разбрах те, изтривам го веднага" (the live check of
// 2026-12-20): it has no tool that removes anything - a file, a memory, a reminder or an event - and
// nothing was removed. A note on that request tells the model so; an answer that still says it
// removes something gets a correction under it (claims/remove.go).

// removeNothingNote is added to the message of the user, for the model only, when the whole
// message asks to remove "it". Without the words "note" and "file": the checks of the files read
// the message with its notes (asks.ToRemoveFile, claims.MentionsFile) and would take it for one about a file.
const removeNothingNote = "[For the assistant, not written by the user: you have no tool that deletes or removes anything " +
	"(a document, a memory, a reminder, an event), and nothing was removed. If the user means something in a text you wrote, " +
	"write that text again without it. Otherwise do not say that you removed it or are removing it: ask what they mean, " +
	"and tell them that a reminder goes with «махни напомнянето за …» and a memory with «Забрави, че …».]"

// removeItWords: the whole message asks to remove "it" and names nothing.
var removeItWords = regexp.MustCompile(`(?i)^\s*(?:моля,?\s+)?(?:махни|изтрий|премахни)\s+(?:го|я|ги|това|всичко)(?:,?\s+моля)?\s*[.!]*\s*$`)

// asksToRemoveIt tells whether the whole message asks to remove "it": "махни го", "изтрий това".
func asksToRemoveIt(message string) bool {
	return removeItWords.MatchString(withoutClosingNote(message))
}
