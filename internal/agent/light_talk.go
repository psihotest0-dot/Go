package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Light talk - a greeting, "как си", "какво правиш", "лека нощ", "благодаря" - gets a short answer.
// The owner's note on how to talk says so ("В лек разговор … пише кратко. Отговаряй кратко: едно-две
// изречения"), and it did nothing: measured on 2026-12-12 (Gemma 4 12B, the real Telegram history) the
// greetings got two sentences or fewer 3 of 12 times with the notes and 3 of 12 without them. The
// closing note of P49, next to the message, asks for "a thought, an observation or an offer" at the end,
// and the prompt for two to four sentences; the notes stand far above. So the code tells it, in the place
// of that note (closingNoteFor). Measured the same day with the closing note as the server adds it (4
// greetings x 4, real history): 201 -> 95 characters on average, an offer at the end 2/16 -> 0/16, and
// the same without a history (160 -> 82, 6/16 -> 0/16); other messages kept their length.

const (
	closingNoteShort         = "\n\n[Note for the answer, not from the user: this is light talk. Answer in one or two short sentences, warmly, and end with a statement; no offer of help or of a topic at the end.]"
	closingNoteShortQuestion = "\n\n[Note for the answer, not from the user: this is light talk. Answer in one or two short sentences, warmly; the second may be ONE short question back to him. No offer of help or of a topic.]"
)

// maxLightTalkRunes and maxLightTalkWords keep a message with something more in it out: "здравей, как си?
// искам да ми разкажеш за Аврелий" is a question to the books.
const (
	maxLightTalkRunes = 40
	maxLightTalkWords = 6
)

// lightTalkStart is how light talk opens. "Какво ново" is not here: "какво ново по света" asks for the
// news (currentAffairs); nor the weather, which a forecast question sends to the web (web_force.go).
var lightTalkStart = regexp.MustCompile(`(?i)^(?:здравей(?:те)?|здрасти|здрасе|хей|ей|привет|добро\s+утро|добър\s+(?:ден|вечер)|лека\s+нощ|приятна\s+вечер|как\s+(?:си|сте|мина|е\s+(?:денят|вечерта|при\s+теб))|какво\s+(?:правиш|става)(?:\s+(?:при\s+теб|днес|сега|мила|скъпа))?[^\p{L}]*$|мерси|благодаря|чао|до\s+(?:скоро|после|утре)|ок|окей|супер|(?:ха){2,}а*)(?:[^\p{L}]|$)`)

// isLightTalk tells whether a message is light talk that wants a short answer.
func isLightTalk(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxLightTalkRunes || len(strings.Fields(message)) > maxLightTalkWords {
		return false
	}
	return lightTalkStart.MatchString(message)
}
