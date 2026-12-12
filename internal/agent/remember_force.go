package agent

import (
	"regexp"
	"strings"
)

// "Запомни, че обичам планината." is a request to save a memory, and the first round must call
// create_memory (forcedFirstTool). Left to the model it was saved only now and then: on the live
// path the note of P49 next to the message (closing_note.go) took the model's attention, and it
// answered "Разбрах те, ще го помня" with no call. Measured on 2026-12-12 (Gemma 4 12B, the owner's
// context, two such requests, four answers each per note): create_memory was called 8 of 8 times
// without a note, 3 of 8 with the note that asks for a statement at the end, and 1 of 8 with the
// note that asks for a question (every fourth reply). Secrets stay out in the code of the tool
// (textutil.LooksSecret, P123), whatever the request says.

var (
	// rememberAsk is the request itself: the imperative ("запомни", "запомнете", "запомни си") or
	// "…да запомниш" ("искам да запомниш", "можеш ли да запомниш"). The boundaries are letters, not
	// \b, which RE2 knows only for ASCII ("запомних" must not match).
	rememberAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:запомн(?:и|ете)|да\s+запомни(?:ш|те))(?:[^\p{L}]|$)`)
	// rememberNot are the uses that are not a request: a question about the past ("запомни ли",
	// "защо не запомни"), a question how to remember ("как да запомниш"), and the files, which
	// have tools of their own ("запомни го във файл").
	rememberNot = regexp.MustCompile(`(?i)(?:запомн(?:и|ете)\s+ли(?:[^\p{L}]|$)|(?:^|[^\p{L}])не\s+запомн|(?:^|[^\p{L}])как\s+да\s+запомн|файл|папка)`)
)

// asksToRemember tells whether a message asks Lili to remember something about the person.
func asksToRemember(message string) bool {
	message = strings.TrimSpace(message)
	return rememberAsk.MatchString(message) && !rememberNot.MatchString(message)
}
