package codeanswers

import (
	"regexp"
	"strings"
)

// The questions of the code that wait for "да" or "не" (P100): a bill ("Да я запиша ли?"), a
// standing bill ("Да я запиша ли в базата? Кажи „да“ или „не“."), a reminder ("Така ли? Кажи „да“ и
// ще го запиша…"), a task the server walks ("Да започна ли?"), the internet after the books had
// nothing ("Да потърся ли в интернет?"), a memory to forget ("Да го забравя ли?", P103), a waiting proposal or bill ("кажи „да“, … или „не“"),
// the code of a project that would go to the paid model (code_project.go). In
// Telegram the answer to them was typed; a client can put two buttons under such an answer, each
// of which sends the word, and the turn goes on as if it had been written.
//
// Only these fixed questions: the model's own ("Искаш ли първо историята или техниката?") need not
// be answered with a yes or a no.

// awaitsYesTailRunes: the question closes the answer (the bills and the reminders put one more
// sentence after it).
const awaitsYesTailRunes = 400

var awaitsYesQuestion = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:да\s+(?:(?:я|го|ги)\s+)?(?:запиша|започна|потърся|забравя)\s+ли(?:\s+[\p{L}\s]{1,20})?\?|кажи\s+„да“)`)

// AwaitsYes tells whether an answer ends with a question of the code that waits for "да" or "не".
func AwaitsYes(answer string) bool {
	answer = strings.TrimSpace(answer)
	if r := []rune(answer); len(r) > awaitsYesTailRunes {
		answer = string(r[len(r)-awaitsYesTailRunes:])
	}
	return strings.HasSuffix(answer, projectConsent) || awaitsYesQuestion.MatchString(answer)
}
