package asks

import (
	"regexp"
)

// WebPlace: the message names the internet as the place to look in.
var WebPlace = regexp.MustCompile(`(?i)(?:(?:в|из|от)\s+(?:интернет|мрежата|нета|google|гугъл|уеба)|онлайн|the\s+(?:internet|web)|online|on\s+google)`)

var (
	// OnlyCourtesy: a greeting, a thank you, a yes or a no and nothing more.
	OnlyCourtesy = regexp.MustCompile(
		`(?i)^\s*(здрасти|здравей|здравейте|ок|окей|мерси|благодаря|добре\s*благодаря|разбрах|добре|супер|ясно|да|не|` +
			`ok|okay|thanks|thank you|yes|no|got it|hello|hi|hey|nice|cool)\s*[.!?,…]*\s*$`,
	)
	// QuestionWords are the words a short question has.
	QuestionWords = []string{"как", "какво", "защо", "кой", "коя", "кое", "кои", "къде",
		"кога", "колко", "може ли", "what", "how", "why", "who", "where", "when", "which", "?"}
)

// MaxQuestionRunes: a long message is a story or a task.
const MaxQuestionRunes = 300
