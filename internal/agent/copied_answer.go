package agent

import (
	"strings"
	"unicode/utf8"
)

// An answer that is an old one of hers, nearly word for word (2027-01-01). To "Оп как сме" she gave the
// apology of four days before: "в главата ми прескочи нещо и изказах „Ивам“ вместо „Иво“…". Two sentences
// were the same to the letter and were taken out (copied_sentences.go); in the others a word was changed
// ("дори да е" for "дори и да е"), so they stayed, and what was left made no sense to him.
//
// When most of what is left is such sentences, the turn is asked once more (answer_retries.go) with a note.
// It is chance and not the request: the same request sent again nine times was copied in none, with the note
// in none of nine either (measurements\copied_answer_2027-01-01). Only in a talk, as for the sentences, and
// not when a tool was called: then the answer says what it did.

const (
	// nearlySame is the part of the words two sentences share when one is the other with a word changed.
	nearlySame = 0.7
	// mostlyOld is the part of an answer, in letters, that makes it an old one.
	mostlyOld = 0.5
	// oldSentencesLeast: one sentence said again beside a right answer is no copy ("Ти си Ивайло. Как претърпя
	// деня си…?"). Of 468 past answers five would be asked again: three copies, and two false "Махнах
	// напомнянето" about a bill.
	oldSentencesLeast = 2

	copiedAnswerNotice = "\n\n⚠️ Това беше почти стар мой отговор. Отговарям наново.\n\n"
	copiedAnswerNote   = "[Note for the answer, not from the user: your first answer to this message repeated an old reply of " +
		"yours from this conversation almost word for word. That reply was about something else and is over. Answer only what " +
		"he says now, in new words, and take no sentence from your earlier replies. Do not mention this note and do not " +
		"apologise for it.]"
)

// oldAnswerAgain: most of the answer is sentences of her old ones (see the top of this file).
func (o *Orchestrator) oldAnswerAgain(a givenAnswer) *secondTry {
	if a.paid || len(a.executed) > 0 {
		return nil
	}
	part := oldPartOf(a.content, a.turn.oldSentences())
	if part < mostlyOld {
		return nil
	}
	return &secondTry{
		op:       "old_answer",
		logMsg:   "most of the answer is an old one; the turn is asked again",
		logArgs:  []any{"part", part},
		notice:   copiedAnswerNotice,
		messages: withNoteOnLastUser(a.asked, copiedAnswerNote),
		open:     a.tools,
	}
}

// oldPartOf is the part of an answer, by its letters, that stands in sentences nearly the same as some of
// old (ownSentences), 0 for fewer than oldSentencesLeast of them. Code is not compared, and a short sentence
// is nobody's.
func oldPartOf(answer string, old []string) float64 {
	if len(old) == 0 {
		return 0
	}
	all, copied, sentences := 0, 0, 0
	for _, s := range sentencesOf(fence.ReplaceAllString(answer, "\n")) {
		key := copiedKey(s)
		n := utf8.RuneCountInString(key)
		all += n
		if n >= copiedMinRunes && nearlyOneOf(key, old) {
			copied += n
			sentences++
		}
	}
	if sentences < oldSentencesLeast {
		return 0
	}
	return float64(copied) / float64(all)
}

// nearlyOneOf tells whether a sentence has nearly the same words as one of old. All are in the form
// copiedKey gives.
func nearlyOneOf(key string, old []string) bool {
	words := strings.Fields(key)
	times := make(map[string]int, len(words))
	for _, s := range old {
		clear(times)
		for _, w := range words {
			times[w]++
		}
		theirs, same := strings.Fields(s), 0
		for _, w := range theirs {
			if times[w] > 0 {
				times[w]--
				same++
			}
		}
		if float64(2*same) >= nearlySame*float64(len(words)+len(theirs)) {
			return true
		}
	}
	return false
}
