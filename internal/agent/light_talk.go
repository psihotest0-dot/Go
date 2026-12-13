package agent

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Light talk - a greeting, "как си", "какво правиш", "лека нощ", "благодаря" - gets a note of its own.
//
// Since 2026-12-13 it asks for an answer "as long as the moment asks", warm, with a word about herself
// or his day and no offer at the end. The short note before it (one or two sentences) made her answer
// "с две думи" (the owner, 2026-12-13: 65-82 characters to "Здравей мило", "какво правиш"). Measured
// on the real history (11 messages x 4, measurements\light_2026-12-13): light talk short 79, this note
// 152, no note (before 2026-12-12) 183 characters; an offer at the end 0 / 1 / 2 of 28; the other
// messages kept their length. Blind, the owner chose this note 16 times of 22 (no note 5, short 1).
//
// Before, 2026-12-12 (the short note): the owner's note on how to talk said so ("В лек разговор …
// пише кратко. Отговаряй кратко: едно-две изречения"), and it did nothing: measured on 2026-12-12 (Gemma 4 12B, the real Telegram history) the
// greetings got two sentences or fewer 3 of 12 times with the notes and 3 of 12 without them. The
// closing note of P49, next to the message, asks for "a thought, an observation or an offer" at the end,
// and the prompt for two to four sentences; the notes stand far above. So the code tells it, in the place
// of that note (closingNoteFor). Measured the same day with the closing note as the server adds it (4
// greetings x 4, real history): 201 -> 95 characters on average, an offer at the end 2/16 -> 0/16, and
// the same without a history (160 -> 82, 6/16 -> 0/16); other messages kept their length.

const (
	closingNoteLight         = "\n\n[Note for the answer, not from the user: this is light talk. Answer warmly and naturally, as long as the moment asks: a real person would greet him back and add a word about herself or about his day. End with a statement; no offer of help or of a topic at the end.]"
	closingNoteLightQuestion = "\n\n[Note for the answer, not from the user: this is light talk. Answer warmly and naturally, as long as the moment asks; you may end with ONE short question back to him. No offer of help or of a topic.]"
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

// isLightTalk tells whether a message is light talk, which gets the notes above.
func isLightTalk(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxLightTalkRunes || len(strings.Fields(message)) > maxLightTalkWords {
		return false
	}
	return lightTalkStart.MatchString(message)
}
