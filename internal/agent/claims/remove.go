package claims

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// "Махни го" that no answer of the code took (no event was just noted, no reminder or memory named)
// went to the model, and the model said "Разбрах те, изтривам го веднага" (the live check of
// 2026-12-20): it has no tool that removes anything - a file, a memory, a reminder or an event - and
// nothing was removed. A note on that request tells the model so (agent/claim_remove.go); an answer
// that still says it removes something gets a correction under it.

const (
	// RemoveCorrection goes under an answer that still says it removes something.
	RemoveCorrection = "⚠️ Поправка: нищо не е махнато — нямам инструмент, който трие. Напомняне се маха с „махни напомнянето за …“, " +
		"спомен — със „Забрави, че …“, а събитие от календара — с „махни го“ веднага под реда „📅 Запомних“."
	// maxRemoveClaimRunes: a longer answer is a text written again without what was asked away, and
	// its "махнах го" is true.
	maxRemoveClaimRunes = 400
)

// removeClaim: the assistant says it removes, removed or will remove something. With "не" before
// it the answer is honest ("не го изтрих") and is no claim; "да го изтрия" is a question or an
// offer, not a promise.
var removeClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:го\s+|я\s+|ги\s+|това\s+)?)?(?:изтривам|изтрих|махам|махнах|премахвам|премахнах|` +
	`ще\s+(?:го\s+|я\s+|ги\s+|това\s+)?(?:изтрия|махна|премахна))(?:[^\p{L}]|$)`)

// ToRemove tells whether a short answer says the assistant removes, removed or will remove
// something. Meant for an answer to a message that asks to remove "it": no tool of the model
// removes anything.
func ToRemove(answer string) bool {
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
