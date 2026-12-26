package asks

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxReplyRunes: a yes, a no or a stop is short; a longer message says more than that.
const maxReplyRunes = 40

var (
	// yesWords, noWords, stopWords are the short answers.
	// A yes is the WHOLE message: a word of yes, then only more of them or words of agreeing ("да,
	// пускай", "Разбира се, направи го", "ок 👍"), so "да, но …" and "да не започваш" are none. A
	// yes word that begins a sentence of something else is none either: "Да идеш да ми купиш
	// цигари", "Добре се справяш" (after "Да го забравя ли?" it deleted the memory), "Добре, кажи
	// ми България…", "Може ли …?", "Go е …" (P133).
	yesWords = regexp.MustCompile(`(?i)^` + yesHead + `(?:[\s,.!;:—–-]+` + yesMore + `)*[\s.!…)]*(?:\p{So}\x{FE0F}?\s*)*$`)
	noWords  = regexp.MustCompile(`(?i)^(?:не|недей|няма\s+нужда|откажи|отказ|забрави|no|nope|cancel)(?:[\s,!.]|$)`)
	// takenBack is the whole message: "не е спешно", "не бързай" and "не забравяй …" begin with a no and are none.
	takenBack = regexp.MustCompile(`(?i)^(?:(?:ама|ей|чакай|изчакай|ох|опа|всъщност)[\s,.!]+)*(?:не+|недей|откажи(?:\s+се|\s+го|\s+я)?|отказвам\s+се|отказах\s+се|размислих|забрави(?:\s+го)?|зарежи(?:\s+го|\s+я)?|няма\s+нужда|no|nope|cancel(?:\s+it)?)` +
		`(?:[\s,.!-]+(?:не+|недей|искам|сега|още|засега|за\s+сега|започвай|почвай|(?:го\s+|я\s+)?прави(?:\s+(?:го|я))?|(?:го|я)|отказах\s+се|отказвам\s+се|размислих|няма\s+нужда|благодаря|мерси|моля(?:\s+те)?|лили))*[\s.!]*$`)
	stopWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:спри|стоп|прекрати|прекъсни|откажи\s+(?:задачата|работата)|stop|cancel)(?:[^\p{L}]|$)`)
)

const (
	// yesHead is a word a yes begins with.
	yesHead = `(?:да|дa|давай|започни|започвай|започвайте|почни|пускай|пусни\s+го|хайде|добре|ок|окей|ok|okay|yes|yep|go|разбира\s+се|естествено|може|действай)`
	// yesMore is what may follow it in a yes: another yes word, a word of agreeing, thanks, or a verb
	// that asks for what was proposed ("направи го", "изтрий я", "запиши ги всички").
	yesMore = `(?:` + yesHead + `|моля(?:\s+те)?|благодаря(?:\s+ти)?|мерси|ако\s+обичаш|точно(?:\s+така)?|така(?:\s+е)?|правилно|съгласен|съгласна|` +
		`(?:направи|запиши|запази|изтрий|махни|пусни|продължи|продължавай|забрави|смени|промени|потърси|търси|прати|изпрати)(?:\s+(?:го|ги|я|това|ги\s+всички))?|` +
		`записвай|пиши|карай|искам|please|sure|do\s+it|go\s+ahead|thanks)`
)

// ShortReply is the message trimmed, when it is short enough to be a yes, a no or a stop.
func ShortReply(message string) (string, bool) {
	message = strings.TrimSpace(message)
	return message, message != "" && utf8.RuneCountInString(message) <= maxReplyRunes
}

// IsYes tells whether the whole message is a yes (yesWords).
func IsYes(message string) bool {
	m, ok := ShortReply(message)
	return ok && yesWords.MatchString(m)
}

// IsNo tells whether a short message begins with a no.
func IsNo(message string) bool {
	m, ok := ShortReply(message)
	return ok && noWords.MatchString(m)
}

// TakesBack tells whether the whole message takes back what was just begun: "не", "недей", "отказах се".
func TakesBack(message string) bool {
	m, ok := ShortReply(message)
	return ok && takenBack.MatchString(m)
}

// IsStop tells whether a short message asks for the work to stop.
func IsStop(message string) bool {
	m, ok := ShortReply(message)
	return ok && stopWords.MatchString(m)
}
