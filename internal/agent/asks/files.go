package asks

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-monolith/internal/agent/claims"
)

// maxRemovalQuestionRunes: a longer message is a story, not a request to remove a file.
const maxRemovalQuestionRunes = 400

var (
	// removalVerb: delete, remove, rename, move, in Bulgarian and English. A whole word or a
	// stem ("изтри", "изтрий", "изтриеш", "премахн").
	removalVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:изтри|изтрив|премахн|махни|маха|унищож|преименува|премести|delete|remove|erase|rename|move)`)
	// removalObject: a file, a folder, a note, or a name with an extension of the file tools.
	removalObject = regexp.MustCompile(`(?i)(?:файл|папк|бележк|\.(?:txt|md|csv|json|ya?ml|log)(?:[^\p{L}]|$)|(?:^|[^\p{L}])(?:files?|folder|notes?)(?:[^\p{L}]|$))`)

	// appendVerb: the message asks to add to something ("добави", "допиши", "append", "add");
	// createVerb: it says it is a new file. See ToAppend.
	appendVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:добав|допиш|дописв|допълн|прибав|append|add(?:[^\p{L}]|$))`)
	createVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:създа|нов\p{L}*\s+файл|new\s+file|create|make\s+a\s+file)`)

	// statusQuestion: the message asks how far the work is ("успя ли?"). Asking the turn
	// again with the file tools would not answer it; the answer must be honest.
	statusQuestion = regexp.MustCompile(`(?i)(?:успя\s+ли|успяла\s+ли|успя\p{L}*\s+ли|готов\p{L}*\s+ли|готово\s+ли|свърши\s+ли|приключи\s+ли|как\s+върви|докъде\s+(?:стигна|си|сме)|` +
		`did\s+you\s+(?:finish|manage|do)|is\s+it\s+(?:done|ready)|any\s+progress)`)
	// saveVerb: the message asks to keep something ("запиши цялата статия", "запази го"):
	// a request for the file tools even where no file is named. "напиши" and "създай" are
	// not here: they ask for a text as often as for a file.
	saveVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])((?:запиш|запаз|съхран|допиш|дописв|save|append)\p{L}*)`)
	// ownSaveWord: the person keeps it himself or says it is kept - "ще си го запазя за сега"
	// (2026-11-15, 19:42), "запазих го в телефона", "имам запазен час" (2026-12-05) (P134). "записах"
	// and "записан" are not here: saveVerb never takes them ("запис", not "запиш").
	ownSaveWord = regexp.MustCompile(`(?i)^(?:запиша|запазя|съхраня|допиша|запазих|съхраних|запазен\p{L}*|съхранен\p{L}*)$`)
)

// codeName is a name of a program in a message: "save_report", "appendRow", "append(". Its words are not
// the person's: "А save_report къде записва?" was taken for a request to save (P176, 2026-12-22).
var codeName = regexp.MustCompile(`[A-Za-z0-9]*_[A-Za-z0-9_]*|[a-z]+[A-Z][A-Za-z0-9]*|[A-Za-z][A-Za-z0-9]*\(`)

func withoutCodeNames(message string) string { return codeName.ReplaceAllString(message, " ") }

// fileNameWord is a name with an extension of the file tools, without a space in it.
var fileNameWord = regexp.MustCompile(`(?i)[\p{L}\p{N}_][\p{L}\p{N}_.()-]*\.(?:md|txt|csv|json|ya?ml|log)(?:[^\p{L}\p{N}]|$)`)

// FileNames are the names with an extension of the file tools in a message ("бележки.md"). A name with
// spaces gives only its last word.
func FileNames(message string) []string {
	var out []string
	for _, found := range fileNameWord.FindAllString(URLPattern.ReplaceAllString(message, " "), -1) {
		out = append(out, strings.TrimRightFunc(found, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }))
	}
	return out
}

// MentionsFileName tells whether a message names a file with an extension of the file tools.
func MentionsFileName(message string) bool { return len(FileNames(message)) > 0 }

// ToRemoveFile tells whether a message asks to delete, rename or move a file. A plain
// filter, not a judgement: a false alarm only adds a note that nothing was changed.
func ToRemoveFile(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxRemovalQuestionRunes {
		return false
	}
	return removalVerb.MatchString(message) && removalObject.MatchString(message) && !ToTakeOutOfFile(message)
}

var (
	// takeOut is "махни … от …": what goes, and what it goes out of.
	takeOut = regexp.MustCompile(`(?i)(?:^|\P{L})(?:махни|махнеш|премахни|премахнеш|изтрий|изтрии|изтриеш|зачеркни|зачеркнеш|извади|извадиш|remove|delete|erase|cross\s+out|take\s+out)\s+([^.!?\n]{0,80}?)\s*(?:^|\P{L})(?:от|из|from|out\s+of|off)\s+(.{1,80})`)
	// wholeFile: the thing that goes is a file or a folder. One that is named never gets here: takeOut
	// does not go over the point of its name.
	wholeFile = regexp.MustCompile(`(?i)(?:файл|папк|(?:^|\P{L})(?:files?|folder)(?:\P{L}|$))`)
	// outOfFile: it goes out of a file, named or not.
	outOfFile = regexp.MustCompile(`(?i)^(?:(?:the|my|your|моя|твоя|моите|твоите)\s+)?(?:файл(?:а|ът)(?:\P{L}|$)|file(?:\P{L}|$)|\S+\.(?:txt|md|csv|json|ya?ml|log)(?:\P{L}|$))`)
)

// ToTakeOutOfFile tells whether a message asks to take something out of a file: "махни хляба от
// списък.txt", "купих хляба, махни го от списъка". The file stays, so it is no request to remove one: it is
// read and written again without that part, after a yes (P176).
func ToTakeOutOfFile(message string) bool {
	m := takeOut.FindStringSubmatch(message)
	if m == nil || wholeFile.MatchString(m[1]) {
		return false
	}
	return outOfFile.MatchString(m[2]) || len(writtenThings("от "+m[2], ownBefore, true)) > 0
}

// ToAppend tells whether a message asks to add to a file and not to make one. A plain
// filter: when the message also speaks of creating or of a new file it is not one.
func ToAppend(message string) bool {
	message = withoutCodeNames(message)
	return appendVerb.MatchString(message) && !createVerb.MatchString(message)
}

// ForStatus tells whether a message asks how far some work is.
func ForStatus(message string) bool { return statusQuestion.MatchString(message) }

// ToSave tells whether a message asks to keep something: "запиши цялата статия". A word of the
// person keeping it himself ("ще си го запазя") is no request (ownSaveWord).
func ToSave(message string) bool {
	for _, w := range saveVerb.FindAllStringSubmatch(withoutCodeNames(message), -1) {
		if !ownSaveWord.MatchString(w[1]) {
			return true
		}
	}
	return false
}

// ToWrite tells whether a message asks for a change of a file: to keep something, or to
// add to or make a file it names.
func ToWrite(message string) bool {
	words := withoutCodeNames(message)
	return ToSave(message) || (claims.MentionsFile(message) && (appendVerb.MatchString(words) || createVerb.MatchString(words)))
}
