package codeanswers

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/textutil"
)

// "Виж в книгите колко сън трябва на възрастен човек и ми напомни утре в 22:00 да си легна рано"
// (P190, 2026-12-23): the code takes the whole message for a reminder, and the other half was lost
// without a word. The reminder waits for a "да", so the other request is not answered in the same
// turn; the code says that it is left, with its words, and he sends it after that.

const (
	// restMinWords: "виж това и ми напомни…" asks for nothing that can be answered on its own.
	restMinWords = 3
	// restShown is how much of the other request the line repeats.
	restShown = 120
)

var (
	// restAsks begins another request: a verb that asks her to do something, or a question.
	restAsks = `(?:потърси|търси|виж|погледни|провери|прочети|намери|открий|обясни|разкажи|преведи|обобщи|сравни|сметни|пресметни|напиши|препоръчай|кажи|` +
		`какво|какви|какъв|каква|колко|кой|коя|кое|кои|кога|къде|защо|как)`
	// restBefore: the other request stands before the reminder.
	restBefore = regexp.MustCompile(`(?i)^\s*(?:(?:моля(?:\s+те)?|здравей|хей|лили)[,\s]+)*(` + restAsks + `[^\p{L}].*?)(?:[\s,;.?!]+(?:и|а|после|също|моля|ми))*[\s,;.?!]*$`)
	// restAfter: it stands after it, "…, и ми кажи какво казва Сенека". "Кажи ми да си взема чадъра" is
	// still the reminder.
	restAfter = regexp.MustCompile(`(?i)(?:[,;.?!]\s*(?:(?:и|а|после|също)\s+)*|\s(?:и|а)\s+(?:после\s+|също\s+)?)(?:ми\s+)?(` + restAsks + `[^\p{L}].*)$`)
	// restIsReminder: "кажи ми утре в 8 да си взема чадъра" still says what to remind of, but not "кажи
	// ми какво да сготвя" (restQuestion).
	restIsReminder = regexp.MustCompile(`(?i)^(?:кажи|напиши|виж)\s(?:.*\s)?(?:да|че)\s`)
	restQuestion   = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:какв\p{L}+|как|колко|ко[йяеи]|кога|къде|защо)(?:[^\p{L}]|$)`)
)

// besidesReminder is what a message asks for besides the reminder, "" when nothing.
func besidesReminder(message string) string {
	at := reminderVerbs.FindStringIndex(message)
	if at == nil {
		return ""
	}
	for _, m := range [][]string{restBefore.FindStringSubmatch(message[:at[0]]), restAfter.FindStringSubmatch(message[at[1]:])} {
		if m == nil {
			continue
		}
		rest := strings.Trim(strings.Join(strings.Fields(m[1]), " "), " ,;.!?")
		if len(strings.Fields(rest)) >= restMinWords && (!restIsReminder.MatchString(rest) || restQuestion.MatchString(rest)) {
			return rest
		}
	}
	return ""
}

// besidesNote is the line under a proposed reminder about the other request of the message.
func besidesNote(message string) string {
	rest := besidesReminder(message)
	if rest == "" {
		return ""
	}
	if utf8.RuneCountInString(rest) > restShown {
		rest = textutil.Fit(rest, restShown)
	}
	return "\n\n(Тук гледам само напомнянето. Другото — „" + rest + "“ — ми го прати след това отделно и ще ти отговоря.)"
}
