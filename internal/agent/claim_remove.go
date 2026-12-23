package agent

import (
	"regexp"

	"go-monolith/internal/agent/claims"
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
// "Изтрий това, моля те" and "Махни ги всичките" were not among them: "Разбрах те, изтривам го веднага" (P190).
var removeItWords = regexp.MustCompile(`(?i)^\s*(?:моля(?:\s+те)?,?\s+|добре,?\s+|а\s+сега\s+)?(?:махни|изтрий|премахни|разкарай|изчисти|remove|delete|erase)\s+` +
	`(?:го|я|ги|това|тези|тия|всичко|it|this|that|them|everything)(?:\s+(?:всичките|всички|нещо|неща|оттам|от\s+там|веднага|сега|пак|now))*(?:,?\s+(?:моля(?:\s+те)?|please))?\s*[.!]*\s*$`)

// savedMemory is the record of a turn that saved a memory (tool_log.go).
var savedMemory = regexp.MustCompile(`create_memory: saved`)

// removedByTheCode: the answer before was the code's own „Махнах напомнянето „…“ ✅“, so "вече го премахнах"
// to a second "да" is true (P176, group 3, 2026-12-23).
var removedByTheCode = regexp.MustCompile(`(?m)^(?:📅 )?(?:Махнах|Изтрих|Забравих) [^\n]{0,200}(?:✅|няма да питам)`)

// falseRemoval is the correction under an answer that says it removes something kept and called no tool,
// "" for any other: "Разбрах, изтривам го веднага" to "Няма нужда вече от напомнянето за хляба", to "да"
// after her own question what to remove, to "не, остави" after a file was made (P179, 2026-12-22: 14
// answers, 11 with no correction). What it is about is told by the message and the answer, else by the
// answer before them.
func falseRemoval(f answerFacts, fileTools bool) string {
	if len(f.executed) > 0 || !claims.RemovesIt(f.content) || removedByTheCode.MatchString(f.before) {
		return ""
	}
	for _, about := range []string{f.userMessage + "\n" + f.content, f.before} {
		switch {
		case claims.KeptThing(about):
			return claims.RemoveCorrection
		case claims.MentionsFile(about) && fileTools:
			return claims.RemovalCorrection
		}
	}
	return ""
}

// asksToRemoveIt tells whether the whole message asks to remove "it": "махни го", "изтрий това".
func asksToRemoveIt(message string) bool {
	return removeItWords.MatchString(withoutClosingNote(message))
}
