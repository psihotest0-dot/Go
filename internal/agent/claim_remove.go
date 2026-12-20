package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// "Махни го" that no answer of the code took (no event was just noted, no reminder or memory named)
// went to the model, and the model said "Разбрах те, изтривам го веднага" (the live check of
// 2026-12-20): it has no tool that removes anything - a file, a memory, a reminder or an event - and
// nothing was removed. A note on that request tells the model so; an answer that still says it
// removes something gets a correction under it.

const (
	// removeNothingNote is added to the message of the user, for the model only, when the whole
	// message asks to remove "it". Without the words "note" and "file": the checks of the files read
	// the message with its notes (asksToRemoveFile, fileMention) and would take it for one about a file.
	removeNothingNote = "[For the assistant, not written by the user: you have no tool that deletes or removes anything " +
		"(a document, a memory, a reminder, an event), and nothing was removed. If the user means something in a text you wrote, " +
		"write that text again without it. Otherwise do not say that you removed it or are removing it: ask what they mean, " +
		"and tell them that a reminder goes with «махни напомнянето за …» and a memory with «Забрави, че …».]"
	// removeClaimCorrection goes under an answer that still says it removes something.
	removeClaimCorrection = "⚠️ Поправка: нищо не е махнато — нямам инструмент, който трие. Напомняне се маха с „махни напомнянето за …“, " +
		"спомен — със „Забрави, че …“, а събитие от календара — с „махни го“ веднага под реда „📅 Запомних“."
	// maxRemoveClaimRunes: a longer answer is a text written again without what was asked away, and
	// its "махнах го" is true.
	maxRemoveClaimRunes = 400
)

var (
	// removeItWords: the whole message asks to remove "it" and names nothing.
	removeItWords = regexp.MustCompile(`(?i)^\s*(?:моля,?\s+)?(?:махни|изтрий|премахни)\s+(?:го|я|ги|това|всичко)(?:,?\s+моля)?\s*[.!]*\s*$`)
	// removeClaim: the assistant says it removes, removed or will remove something. With "не" before
	// it the answer is honest ("не го изтрих") and is no claim; "да го изтрия" is a question or an
	// offer, not a promise.
	removeClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:го\s+|я\s+|ги\s+|това\s+)?)?(?:изтривам|изтрих|махам|махнах|премахвам|премахнах|` +
		`ще\s+(?:го\s+|я\s+|ги\s+|това\s+)?(?:изтрия|махна|премахна))(?:[^\p{L}]|$)`)
)

// asksToRemoveIt tells whether the whole message asks to remove "it": "махни го", "изтрий това".
func asksToRemoveIt(message string) bool {
	return removeItWords.MatchString(withoutClosingNote(message))
}

// claimsToRemove tells whether a short answer says the assistant removes, removed or will remove
// something. Meant for an answer to asksToRemoveIt: no tool of the model removes anything.
func claimsToRemove(answer string) bool {
	answer = strings.TrimSpace(answer)
	if utf8.RuneCountInString(answer) > maxRemoveClaimRunes {
		return false
	}
	for _, m := range removeClaim.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}
