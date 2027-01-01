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
	removalVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:изтри|изтрив|премахн|махни|махнеш|маха|унищож|преименува|премести|delete|remove|erase|rename|move)`)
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

// fileToMake is the name a file is to have: what it is kept as stands right before it. A name with spaces has
// a word of its own there.
var fileToMake = regexp.MustCompile(`(?i)(?:^|\P{L})(?:като|в|във|файла?|име(?:то)?|as|in|into|to|file|named|called)\s+["„“'` + "`" + `]?([\p{L}\p{N}_][\p{L}\p{N}_.()-]*\.(?:md|txt|csv|json|ya?ml|log))(?:[^\p{L}\p{N}]|$)`)

// FileToMake is the one file a message names for what she is to write ("запази го като разказ.md"), "" for none,
// more than one, or a name that may have more words before it.
func FileToMake(message string) string {
	if m := fileToMake.FindStringSubmatch(message); m != nil && len(FileNames(message)) == 1 {
		return m[1]
	}
	return ""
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
	return removalVerb.MatchString(message) && removalObject.MatchString(message) && !ToTakeOutOfFile(message) &&
		!removedByHim.MatchString(message) && (!howToWords.MatchString(message) || ownFile.MatchString(message) || MentionsFileName(message))
}

var (
	// howToWords: how a thing is done, by him: "Как да изтрия файл в Windows?" is no request to her (P190).
	howToWords = regexp.MustCompile(`(?i)^\s*(?:а\s+)?(?:как\s+(?:да|се|мога\s+да|става)|how\s+(?:do|can|to|does))(?:\P{L}|$)`)
	// ownFile: the files are hers, or one that was spoken of: "Как да изтрия файла?", "как се трият файловете ти".
	ownFile = regexp.MustCompile(`(?i)(?:файл(?:а|ът|овете)|бележк(?:ата|ите)|(?:твоя|твоята|твоите)|your\s+(?:files?|notes?)|the\s+(?:file|note)s?)(?:\P{L}|$)`)
	// removedByHim: he did it himself: "Изтрих файла по грешка".
	removedByHim = regexp.MustCompile(`(?i)(?:^|\P{L})(?:изтрих|премахнах|махнах|преименувах|преместих|кой|защо|кога|i\s+(?:have\s+|just\s+|accidentally\s+)?(?:deleted|removed|renamed|moved))(?:\P{L}|$)`)
)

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
//
// "Направи ми файл с 5 идеи", "Дай ми го във файл", "Напиши го в пазар.txt" were not among them, so an answer
// that left the work was not asked again (P190, 2026-12-23: 1 of 20 such messages was taken for a request).
func ToWrite(message string) bool {
	words := withoutCodeNames(message)
	return ToSave(message) || (claims.MentionsFile(message) && (appendVerb.MatchString(words) || createVerb.MatchString(words))) || ForNewFile(message)
}

const (
	// makeVerb: she is to make or give it.
	makeVerb = `(?:напиши|напишеш|направи|направиш|подготви|подготвиш|състави|съставиш|изготви|изготвиш|генерирай|генерираш|дай|дадеш|изкарай|изкараш|извади|извадиш|сложи|сложиш|събери|събереш|` +
		`прехвърли|прехвърлиш|оформи|оформиш|пусни|пуснеш|нахвърляй|нахвърляш|постави|поставиш|експортирай|write|make|give|put|prepare|generate|export|collect)`
	// newFile is a file that is not there yet: "файл", not "файла".
	newFile = `(?:(?:един|нов|отделен|малък|кратък|текстов|обикновен|a|an|one|new|separate|text|short|txt|csv|md)\s+){0,3}(?:файл|file)(?:\P{L}|$)`
	// namedFile is one with an ending of the file tools.
	namedFile = `["„“'` + "`" + `]?[\p{L}\p{N}_][\p{L}\p{N}_-]*\.(?:txt|md|csv|json|ya?ml)(?:\P{L}|$)`
)

var (
	wantsFile = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + makeVerb + `\s+(?:(?:ли|ми|го|я|ги|го\s+ми|me|us|it)\s+){0,3}|(?:искам|трябва\s+ми|ще\s+ми\s+трябва|нужен\s+ми\s+е|(?:i\s+)?(?:need|want))\s+)` + newFile)
	intoFile  = regexp.MustCompile(`(?i)(?:^|\P{L})` + makeVerb + `(?:\s[^.!?\n]{0,60})?\s(?:в|във|като|in|into|as|to)\s+(?:` + newFile + `|` + namedFile + `)`)
	// codeWanted: a program that works with files is asked for, not a file.
	codeWanted = regexp.MustCompile(`(?i)(?:^|\P{L})(?:скрипт\p{L}*|програм\p{L}*|функци\p{L}*|код(?:а|ът)?|клас(?:а|ът)?|макрос?|заявка|script|program|function|code|macro|class)(?:\P{L}|$)`)
)

// ForNewFile tells whether a message asks for a file to be made: "Направи ми файл с …", "сложи го в пазар.txt".
func ForNewFile(message string) bool {
	if howToWords.MatchString(message) {
		return false
	}
	return wantsFile.MatchString(message) || intoFile.MatchString(message) && !codeWanted.MatchString(message) || ForOfficeFile(message) != ""
}

// officeKind are the kinds of file asked for by the name of their program.
const officeKind = `(word|уърд|ворд|docx?|excel|ексел|xlsx?|pdf|пдф|power\s?point|пауър\s?пойнт|pptx?)(?:\P{L}|$)`

var (
	makesOffice = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + makeVerb + `|запиши|запишеш|запази|запазиш|съхрани|save|прати|пратиш|изпрати|изпратиш|send|искам|трябва\s+ми|нужен\s+ми\s+е|(?:need|want))\s+` +
		`(?:(?:ли|ми|го|я|ги|един|една|нов|нова|кратък|me|it|a|an|new|the)\s+){0,4}` + officeKind)
	intoOffice = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + makeVerb + `|запиши|запишеш|запази|запазиш|съхрани|save|искам|трябва\s+ми|може\s+ли\s+(?:и\s+)?(?:да\s+)?(?:ми\s+)?(?:го|я|ги|(?:в|като))|(?:need|want))` +
		`(?:\s[^.!?\n]{0,60})??\s(?:в|във|като|на|in|into|as|to)\s+(?:(?:един|нов|отделен|файл|формат|a|an|new)\s+){0,2}` + officeKind)
	mayBeOffice = regexp.MustCompile(`(?i)^\s*(?:а\s+)?може\s+ли\s+(?:и\s+)?(?:в|като)\s+` + officeKind)
	// officeTalk: the program is spoken of, not a file of it.
	officeTalk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:формул\p{L}*|обясн\p{L}*|разлика\p{L}*|как\s+(?:се|да)|съвет\p{L}*|урок\p{L}*|formula|explain|how\s+to|tips)(?:\P{L}|$)`)
)

// ForOfficeFile is the kind of file a message asks for by the name of its program, as it is written there
// ("Word", "пдф"), "" for none: "Направи ми Word документ с план", "Запази го като PDF".
func ForOfficeFile(message string) string {
	if howToWords.MatchString(message) || codeWanted.MatchString(message) || officeTalk.MatchString(message) {
		return ""
	}
	for _, asked := range []*regexp.Regexp{makesOffice, intoOffice, mayBeOffice} {
		if m := asked.FindStringSubmatch(message); m != nil {
			return m[1]
		}
	}
	return ""
}
