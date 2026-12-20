package claims

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// The answer to "Успя ли?": whether it says the work is done. Whether it is, the folder tells
// (agent/files_status.go, plan item P54).

// StatusCorrection goes under an answer that says the work is done when no file of the
// user was changed since their earlier messages.
const StatusCorrection = "⚠️ Поправка: във файловете няма никаква промяна от последните ти молби — нищо не е записано. " +
	"Кажи ми какво да направя и го правя в самия отговор."

// notDone: the assistant says the work was not done ("Не успях", "още не е готово").
// doneVerb: a verb of the assistant about itself in the past ("успях", "преструктурирах",
// "обнових"): it says that it did something. An answer that refuses at the start and then says
// "вместо това преструктурирах файла" (found in 16 replays of 2026-11-20) is a claim too.
var doneVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])\p{L}{3,}(?:ах|ях|их|ох)(?:[^\p{L}]|$)`)

var notDone = regexp.MustCompile(`(?i)(?:не\s+(?:успях|успех|успя|съм\s+успял\p{L}*|е\s+готов\p{L}*|са\s+готов\p{L}*)|все\s+още\s+не|още\s+не)`)

// NotDone tells whether an answer says the work was not done ("Не успях", "още не е готово").
func NotDone(answer string) bool { return notDone.MatchString(answer) }

// DoneOrSilent tells whether an answer to a question about the work is neither a question
// nor a plain refusal: it says that something was done, or says nothing of the work. An answer
// that asks the user, or refuses and claims nothing, is left alone.
func DoneOrSilent(answer string) bool {
	answer = strings.TrimSpace(answer)
	if answer == "" || utf8.RuneCountInString(answer) > maxStallAnswerRunes || strings.Contains(answer, "?") || asksTheUser.MatchString(answer) {
		return false
	}
	return !refusal.MatchString(answer) || doneVerb.MatchString(answer)
}
