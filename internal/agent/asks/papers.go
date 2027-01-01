package asks

import (
	"regexp"
	"strings"
)

// The words of a request about a document - PDF, Word and the like - and about a letter with a file in it (P202). Wide gates:
// the local model says whether something of it is asked, and of which file (codeanswers/papers.go).

const (
	// paperKind are the kinds that are made, by their name or the one of their program.
	paperKind = `(?:pdf|пдф|word|уърд|ворд|docx|odt|rtf)(?:-?\p{L}{1,3})?`
	// paperChange is something done to pages or whole documents.
	paperChange = `(?:слей|слееш|слееме|обедини|обединиш|съедини|съединиш|събери|събереш|извади|извадиш|отдели|отделиш|остави|оставиш|раздели|разделиш|` +
		`завърти|завъртиш|обърни|обърнеш|намали|намалиш|смали|смалиш|компресирай|компресираш|merge|combine|join|split|extract|rotate|compress|shrink)`
	// paperRemoval of a whole document is no business of these answers, of a page it is.
	paperRemoval = `(?:махни|махнеш|премахни|премахнеш|изтрий|изтрии|изтриеш|remove|delete)`
)

var (
	paperMade    = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + makeVerb + `|запиши|запишеш|запази|запазиш|съхрани|конвертирай|конвертираш|преобразувай|преобразуваш|превърни|превърнеш|искам|трябва\s+ми|може\s+ли|save|convert|turn|need|want)(?:\P{L}|$)`)
	paperKinds   = regexp.MustCompile(`(?i)(?:^|\P{L})` + paperKind + `(?:\P{L}|$)`)
	paperChanged = regexp.MustCompile(`(?i)(?:^|\P{L})` + paperChange + `(?:\P{L}|$)`)
	paperThing   = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + paperKind + `|страниц\p{L}*|документ\p{L}*|файл\p{L}*|pages?|documents?|files?)(?:\P{L}|$)`)
	pageRemoved  = regexp.MustCompile(`(?i)(?:^|\P{L})` + paperRemoval + `(?:\P{L}.{0,60}?)??\P{L}(?:страниц\p{L}*|pages?)(?:\P{L}|$)`)

	mailVerb = regexp.MustCompile(`(?i)(?:^|\P{L})(?:прати|пратиш|изпрати|изпратиш|препрати|препратиш|send|forward|e-?mail\s+(?:it|this|them))(?:\P{L}|$)`)
	mailWord = regexp.MustCompile(`(?i)(?:^|\P{L})(?:e-?mail|(?:[еиeэ]-?)?м[еа][йи]л\p{L}*|електронна(?:та)?\s+поща|пощата|gmail|джимейл\p{L}*)(?:\P{L}|$)`)
	// givesVerb hands over a file that is there: "дай ми файла", "качи ми го"; "дай ми файл с …" is still to be written.
	givesVerb    = regexp.MustCompile(`(?i)(?:^|\P{L})(?:дай|дадеш|качи|качиш|give|upload)\s+(?:(?:ми|me)\s+)?(?:го|я|ги|(?:файл|документ)(?:а|ът|ите|овете)|` + paperKind + `-(?:а|ът)|the\s+(?:file|document)|it)(?:\P{L}|$)`)
	telegramWord = regexp.MustCompile(`(?i)(?:^|\P{L})(?:телеграм\p{L}*|telegram|на\s+телефона)(?:\P{L}|$)`)
	itWord       = regexp.MustCompile(`(?i)(?:^|\P{L})(?:го|я|ги|това|it|this|them)(?:\P{L}|$)`)
	themWord     = regexp.MustCompile(`(?i)(?:^|\P{L})(?:ги|them)(?:\P{L}|$)`)
	// copyVerb puts a file in the clipboard, and copyElsewhere is a copy of another kind: "копирай го в нов файл".
	copyVerb      = regexp.MustCompile(`(?i)(?:^|\P{L})(?:копирай|копираш|copy)(?:\P{L}|$)|(?:^|\P{L})(?:клипборд\p{L}*|clipboard)(?:\P{L}|$)`)
	copyElsewhere = regexp.MustCompile(`(?i)(?:^|\P{L})(?:в|във|на|към|под|in|into|to|as)\s+(?:(?:нов\p{L}*|друг\p{L}*|същ\p{L}*|моя\p{L}*|a|the|another|new|my)\s+)*(?:файл\p{L}*|папк\p{L}*|директори\p{L}*|диск\p{L}*|флаш\p{L}*|десктоп\p{L}*|библиотек\p{L}*|бележк\p{L}*|files?|folders?|disks?|drives?|desktop|library|notes?)(?:\P{L}|$)`)
	// openVerb with gmailWord opens a letter in the browser, for the person to send.
	openVerb  = regexp.MustCompile(`(?i)(?:^|\P{L})(?:отвори|отвориш|open)(?:\P{L}|$)`)
	gmailWord = regexp.MustCompile(`(?i)(?:^|\P{L})(?:gmail|(?:дж|г)и?мейл\p{L}*)(?:\P{L}|$)`)
	// mergeWord makes one document of several: "прати ги", also "в едно писмо", is every file by itself.
	mergeWord = regexp.MustCompile(`(?i)(?:^|\P{L})(?:слей|слееш|слееме|слети|обедини|обединиш|съедини|съединиш|събери|събереш|merge|combine|join|` +
		`(?:в|във|на|като)\s+(?:един|едно|общ)(?:\s+общ)?(?:\s+(?:файл|документ|` + paperKind + `)|\s*(?:[.,!?]|$))|(?:in|into|as)\s+one(?:\s+(?:file|document|` + paperKind + `)|\s*(?:[.,!?]|$)))(?:\P{L}|$)`)
	// mailAddress is where a letter goes.
	mailAddress = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._%+-]*@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+`)
	// writesMail with an address is an order for a letter too: "напиши имейл на …, че …".
	writesMail = regexp.MustCompile(`(?i)(?:^|\P{L})(?:напиши|напишеш|пиши|пусни|пуснеш|драсни|write)(?:\P{L}|$)`)
	// ownMail: the letter is for the person: "прати ми го по имейл", "на мен", "на моя мейл".
	ownMail     = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:из)?прат(?:и|иш)\s+ми|ми\s+(?:(?:го|я|ги)\s+)?(?:из)?прат(?:и|иш)|(?:на|до)\s+(?:мен|мене|себе\s+си)|(?:моя|моят|личния\s+ми)\s+(?:[еиeэ]-?)?м[еа][йи]л|(?:м[еа][йи]ла|поща(?:та)?)\s+ми|(?:send|mail|email)\s+me|to\s+me|my\s+(?:e-?mail|mail))(?:\P{L}|$)`)
	saysSubject = regexp.MustCompile(`(?i)(?:^|\P{L})(?:тема(?:та)?|относно|заглавие(?:то)?|subject)(?:\P{L}|$)`)
	// ofLater: the letter is something to remember, not to send now.
	ofLater = regexp.MustCompile(`(?i)^\s*(?:(?:моля(?:\s+те)?|лили)[,\s]+)*(?:напомни|запомни|remind|remember)(?:\P{L}|$)`)
)

// ForPaper tells whether a message may ask for a document to be made or changed: "направи го на PDF", "махни страница 3",
// "слей двата файла", "завърти документа".
func ForPaper(message string) bool {
	if notForPaper(message) || officeTalk.MatchString(message) {
		return false
	}
	return paperKinds.MatchString(message) && paperMade.MatchString(message) ||
		paperChanged.MatchString(message) && paperThing.MatchString(message) || pageRemoved.MatchString(message)
}

// changedIt is the same with no word for what is changed: "завърти го надясно", "остави само първите две".
var changedIt = regexp.MustCompile(`(?i)^\s*(?:(?:моля(?:\s+те)?|добре|ок|сега|а\s+сега)[,\s]+){0,2}(?:може\s+ли\s+да\s+(?:го|я|ги)\s+` + paperChange + `(?:\P{L}|$)|` + paperChange +
	`\s+(?:(?:го|я|ги|това|it|this|them)(?:\P{L}|$)|(?:само\s+)?(?:първ|последн|втор|only|the\s+first)))`)

// ToChangeIt tells whether a message may ask for a change of the document that was just spoken of, without naming one.
func ToChangeIt(message string) bool { return !notForPaper(message) && changedIt.MatchString(message) }

// ToMail tells whether a message may ask for something to be sent by e-mail: "прати го по имейл".
func ToMail(message string) bool {
	return !notForPaper(message) && mailVerb.MatchString(message) && (mailWord.MatchString(message) || mailAddress.MatchString(message))
}

// ToLetter tells whether a message may ask for a letter to be sent, also one that is still to be written.
func ToLetter(message string) bool {
	return ToMail(message) || !notForPaper(message) && writesMail.MatchString(message) && mailAddress.MatchString(message)
}

// ToOwnMail tells whether the letter a message asks for is to go to the person.
func ToOwnMail(message string) bool { return ownMail.MatchString(message) }

// SaysSubject tells whether a message speaks of the subject of a letter.
func SaysSubject(message string) bool { return saysSubject.MatchString(message) }

// ToHandOver tells whether a message may ask for a file to be given to the person here or in Telegram, not by e-mail:
// "прати ми договора", "изпрати го в Телеграм", "дай ми файла". Whether a file is meant at all is for the caller to see.
func ToHandOver(message string) bool {
	return !notForPaper(message) && !ToMail(message) && (mailVerb.MatchString(message) || givesVerb.MatchString(message))
}

// ToCopy tells whether a message may ask for a file to be put in the clipboard of the computer: "копирай ми договора".
func ToCopy(message string) bool {
	return !notForPaper(message) && !ToMail(message) && copyVerb.MatchString(message) && !copyElsewhere.MatchString(message)
}

// ToOpenMail tells whether a message may ask for a letter to be opened in the browser, for the person to send it: "отвори
// го в Gmail".
func ToOpenMail(message string) bool {
	return !notForPaper(message) && openVerb.MatchString(message) && gmailWord.MatchString(message)
}

// ToMerge tells whether a message asks for several files to become one.
func ToMerge(message string) bool { return mergeWord.MatchString(message) }

// SaysTelegram tells whether a message names Telegram, or the phone, as the place.
func SaysTelegram(message string) bool { return telegramWord.MatchString(message) }

// SaysPaper tells whether a message names a document, a file or a kind of them.
func SaysPaper(message string) bool { return paperThing.MatchString(message) }

// SaysIt tells whether a message has a word for what was just spoken of.
func SaysIt(message string) bool { return itWord.MatchString(message) }

// SaysThem tells whether a message speaks of several things by a pronoun.
func SaysThem(message string) bool { return themWord.MatchString(message) }

// notForPaper: a question about the way, a link, a program or something for later.
func notForPaper(message string) bool {
	return howToWords.MatchString(message) || codeWanted.MatchString(message) || PageLink.MatchString(message) || ofLater.MatchString(message)
}

// MailAddresses are the addresses written in a message, with a comma between them.
func MailAddresses(message string) string {
	return strings.Join(mailAddress.FindAllString(message, -1), ",")
}

// WithoutMailAddresses is a message without the addresses written in it: a word of one is no word of the message.
func WithoutMailAddresses(message string) string {
	return mailAddress.ReplaceAllString(message, " ")
}
