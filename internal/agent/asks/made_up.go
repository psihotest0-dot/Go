package asks

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// "Напиши разказ за фар и го запази": a text that is made up, and goes into a file (P183).

// maxMadeUpRunes: a longer message has the text, or a story of his own, in it.
const maxMadeUpRunes = 600

const (
	// tellVerb: she is to make the text up.
	tellVerb = `(?:напиши|напишеш|съчини|съчиниш|измисли|измислиш|състави|съставиш|създай|създадеш|сътвори|сътвориш|разкажи|разкажеш|направи|направиш|нахвърляй|write|compose|invent|create|make(?:\s+up)?|tell)`
	// madeUpKind is a text that is not there yet: "разказ", not "разказа". The history of something is found
	// in the books or on the internet, not made up: "история на България".
	madeUpKind = `(?:(истори(?:я|йка)\s+на)|разказ(?:че)?|приказ(?:ка|чица)|истори(?:я|йка)|стихотворение|стихче|стих|поема|балада|песен|песничка|басня|легенда|хайку|есе|story|tale|poem|song|ballad|fable|legend|haiku|essay)`
)

var (
	// madeUp has the words between the verb and the text, and then the history of something.
	madeUp = regexp.MustCompile(`(?i)(?:^|\P{L})` + tellVerb + `((?:,?\s+[\p{L}\p{N}][\p{L}\p{N}._-]*){0,6}?),?\s+` + madeUpKind + `(?:\P{L}|$)`)
	// otherWork: between the two, it is made of something that is there, "напиши го като разказ", or another
	// thing is asked for, "направи списък с идеи за разказ".
	otherWork = regexp.MustCompile(`(?i)(?:^|\P{L})(?:го|я|ги|това|за|към|it|this|that|for|about)(?:\P{L}|$)`)
	// looksFirst: something is to be found or read before the text is written.
	looksFirst = regexp.MustCompile(`(?i)(?:^|\P{L})(?:според|потърси|потърсиш|намери|намериш|прочети|прочетеш|провери|провериш|виж|отвори|преведи|резюм\p{L}*|обобщ\p{L}*|интернет|онлайн|новини(?:те)?|библиотека(?:та)?|` +
		`(?:по|от|в|със?)\s+(?:\p{L}+\s+)?книг(?:а|ата|и|ите)|according\s+to|search|find|look\s+up|read|translate|summar\p{L}*|online|internet|library|(?:from|in|by)\s+(?:\p{L}+\s+)?books?)(?:\P{L}|$)`)
	// ofTheTwo: he, she or their things are in the text.
	ofTheTwo = regexp.MustCompile(`(?i)(?:^|\P{L})(?:мене?|нас|тебе?|мо(?:й|ят|я|ята|е|ето|и|ите)|тво(?:й|ят|я|ята|е|ето|и|ите)|наш\p{L}*|` +
		`(?:about|of|for|with|between)\s+(?:me|us|you)|my|mine|our|your|yours)(?:\P{L}|$)`)
	// hisThing is a noun and "ми": "любовта ми", "кучето ми"; "напиши ми" is none (dativeAfter).
	hisThing    = regexp.MustCompile(`(?i)(\p{L}+)\s+(?:ми|ти|ни)(?:\P{L}|$)`)
	dativeAfter = regexp.MustCompile(`(?i)^(?:` + tellVerb + `|запиши|запишеш|запази|запазиш|съхрани|съхраниш|сложи|дай|да|ли|ще|би|моля|и|а|го|я|ги|не|трябва|нужен|нужна|нужно|искам|може|можеш|лили|сега|после)$`)
	// ofTheTalk: of what was said before.
	ofTheTalk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:говорихме|говорим|разговор\p{L}*|казах|разказах|споменах|описах|пратих|горн(?:ия|ото|ата|ите)|същ(?:ия|ото|ата|ите)|` +
		`(?:за|от|по|на|със?)\s+(?:тази|този|тези|онази|онзи|онова)|(?:about|of|from|with)\s+(?:this|that|these|those)|(?:we|i)\s+(?:\p{L}+\s+)?(?:talked|told|said|mentioned)|above)(?:\P{L}|$)`)
	// notKept: "но не го запазвай", "без да го записваш".
	notKept = regexp.MustCompile(`(?i)(?:^|\P{L})(?:не|без\s+да|don'?t|do\s+not|without)\s+(?:(?:го|я|ги|ми)\s+){0,2}(?:запазвай|запазваш|записвай|записваш|съхранявай|съхраняваш|sav(?:e|ing))\p{L}*`)
)

// MadeUp is what a message says of a text to be made up and kept in a file.
type MadeUp int

const (
	// NoMadeUp: it asks for no such text.
	NoMadeUp MadeUp = iota
	// MadeUpOfHim: the text is about him, about her, or about what they talked of.
	MadeUpOfHim
	// MadeUpOfThing: it is about what the message names, and about nothing else.
	MadeUpOfThing
)

// ForMadeUpFile tells whether a message asks for a story, a poem or an essay in a file, and about whom. One
// that needs something found first, that is made of a text that is there, or that is not to be kept is none.
func ForMadeUpFile(message string) MadeUp {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxMadeUpRunes || URLPattern.MatchString(message) ||
		!ToWrite(message) || notKept.MatchString(message) || ToAppend(message) || ToRemoveFile(message) || ForManySteps(message) ||
		howToWords.MatchString(message) || looksFirst.MatchString(message) {
		return NoMadeUp
	}
	m := madeUp.FindStringSubmatch(message)
	if m == nil || m[2] != "" || otherWork.MatchString(m[1]) || codeWanted.MatchString(m[1]) {
		return NoMadeUp
	}
	if ofTheTwo.MatchString(message) || ofTheTalk.MatchString(message) {
		return MadeUpOfHim
	}
	for _, w := range hisThing.FindAllStringSubmatch(message, -1) {
		if !dativeAfter.MatchString(w[1]) {
			return MadeUpOfHim
		}
	}
	return MadeUpOfThing
}
