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

var (
	// removesIt: "изтривам го веднага", "Вече го премахнах от паметта си", "изтрих напомнянето". The first
	// and the second group are a "не" before it.
	removesIt = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(не\s+)?(?:изтривам|изтрих|махам|махнах|премахвам|премахнах|заличавам|заличих)\s+` +
		`(?:го|я|ги|това|онова|всичко|напомнян\p{L}*|спомен\p{L}*|събити\p{L}*|файл\p{L}*)|` +
		`(не\s+)?(?:го|я|ги)\s+(?:изтривам|изтрих|махам|махнах|премахвам|премахнах|заличавам|заличих))(?:[^\p{L}]|$)`)
	// willRemoveIt: "ще го изтрия веднага".
	willRemoveIt = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+(?:го|я|ги|това)\s+(?:изтрия|махна|премахна|залича)(?:[^\p{L}]|$)`)
	// keptThing: what she keeps for him besides the files, also as the words that forget one: "просто кажи
	// „Забрави, че...“" and then "изтривам го" to his "да" had no correction (P182, 2026-12-23).
	keptThing = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:забрави,?\s+че|памет(?:та)?|спомен\p{L}*|напомнян\p{L}*|събити\p{L}*|календар\p{L}*|memory|memories|reminders?)(?:[^\p{L}]|$)`)
)

// RemovesIt tells whether a short answer says that the assistant removes something, or did. A promise in
// a sentence with a condition or in an answer that ends with a question is none.
func RemovesIt(answer string) bool {
	answer = strings.TrimSpace(answer)
	if utf8.RuneCountInString(answer) > maxRemoveClaimRunes {
		return false
	}
	for _, m := range removesIt.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" && m[2] == "" {
			return true
		}
	}
	if strings.HasSuffix(answer, "?") {
		return false
	}
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if at := willRemoveIt.FindStringIndex(sentence); at != nil && !offeredBefore(sentence[:at[0]]) {
			return true
		}
	}
	return false
}

// KeptThing tells whether a text is about a memory, a reminder or an event.
func KeptThing(text string) bool { return keptThing.MatchString(text) }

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
