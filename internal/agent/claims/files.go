package claims

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// What an answer says about the files of the person: that it wrote, added or removed something,
// that the work goes on or comes later, or that it leaves the work undone. Meant for a turn that
// called no file tool; the story, and the retry with the file tools, are in agent/guard_files.go.

const (
	// RemovalCorrection and WriteCorrection go under an answer that claims what did not happen.
	RemovalCorrection = "⚠️ Поправка: нямам инструмент за изтриване или преименуване на файлове и нищо не е изтрито. " +
		"Можеш да го направиш сам от таба „Файлове на Лили“ (кошчето)."
	WriteCorrection = "⚠️ Поправка: в това съобщение нищо не е записано и не е добавено във файл — не е извикан инструмент за файлове. " +
		"Кажи ми пак какво да направя."
	// WaitsCorrection goes under an answer that says it saved what only waits for the person's yes: the
	// line of the code with the number of the proposal follows it (codeanswers.ConfirmLine).
	WaitsCorrection = "⚠️ Поправка: още нищо не е записано — чака твоето „да“."
	// ListCorrection goes under "Добавих яйца в списъка" with no tool called: a list is a file.
	ListCorrection = "⚠️ Поправка: нищо не е добавено в списъка — не е извикан инструмент за файлове. " +
		"Кажи ми името на файла, например „добави яйца в списък.md“."
	// StallCorrection goes under an answer that still promises work for later or says it
	// is going on, after no tool was called. Nothing happens between two messages.
	StallCorrection = "⚠️ Поправка: не работя на заден план — нищо не се прави между съобщенията ми и в този отговор не е направено нищо. " +
		"Кажи ми какво да направя и го правя в самия отговор."
	// maxStallAnswerRunes: a long answer has done its work in words; a stray phrase in it is
	// not a promise.
	maxStallAnswerRunes = 1500
)

var (
	// removalClaim: the assistant says it deleted, removed or renamed something.
	removalClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:изтрих|премахнах|преименувах|унищожих|deleted|removed)(?:[^\p{L}]|$)`)
	// writeClaim: it says it wrote or added something.
	// "създадох" and the rest were added on 2026-11-20: asked to "create the file first",
	// the model answered "Създадох файла …" with no call in 8 of 8 replays of the real chat.
	// Such a word counts only in an answer about a file (FileChange).
	writeClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:записах|запазих|съхраних|добавих|прехвърлих|създадох|направих|подготвих|изготвих|пренаписах|презаписах|обнових|замених|замянах|saved|wrote|created)(?:[^\p{L}]|$)`)
	// savedClaim: it says that something is saved already, a file or not; the first group is a "не"
	// before the word ("още не го записах").
	savedClaim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:(?:го|я|ги|съм)\s+)?)?(?:записах|запазих|съхраних|добавих|запомних|запаметих|пренаписах|презаписах|обнових|замених|замянах|записано\s+е|запазено\s+е|saved|wrote|added)(?:[^\p{L}]|$)`)
	// listMention and moneyMention: a list that is not one of bills or reminders.
	listMention  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:списък\p{L}*|(?:shopping|to-?do)\s+list|list)(?:[^\p{L}]|$)`)
	moneyMention = regexp.MustCompile(`(?i)(?:сметк|наем|плащан|платих|разход|напомн|вноск|абонамент)`)
	// fileMention: the sentence is about a file.
	fileMention = regexp.MustCompile(`(?i)(?:файл|папк|\.(?:txt|md|csv|json|ya?ml|log)(?:[^\p{L}]|$)|(?:^|[^\p{L}])(?:file|folder)(?:[^\p{L}]|$))`)

	// workInProgress: the assistant says that it is working on something now, or that it
	// will tell when it is done. No tool was called, so nothing is going on: nothing runs
	// between two messages. First person only - "в процес на" alone is also how a text says
	// that a city is being rebuilt.
	workInProgress = regexp.MustCompile(`(?i)(?:` +
		`(?:съм|сме)\s+в\s+процес\s+на|` +
		`в\s+момента\s+(?:работя|обработвам|пиша|пренаписвам|извличам|преобразувам|записвам|подготвям|изготвям)|` +
		`(?:още|все\s+още)\s+(?:обработвам|пиша|пренаписвам|извличам|преобразувам|записвам|подготвям)|` +
		`(?:щом|когато|след\s+като)\s+(?:завърша|приключа|свърша|довърша)|` +
		`i['’]m\s+(?:currently\s+)?(?:working\s+on|processing|in\s+the\s+process)|` +
		`(?:when|once|as\s+soon\s+as)\s+i(?:['’]m|\s+am|\s+have)?\s+(?:done|finished)|` +
		// "Веднага ще го конвертирам… Дай ми само минутка да го подготвя" (P190, 2026-12-23).
		`дай\s+ми\s+(?:(?:само|една|един|няколко|две)\s+){0,2}(?:минут|момент|секунд)|` +
		`give\s+me\s+(?:just\s+)?(?:a|one|a\s+few)\s+(?:minute|moment|second)|` +
		`i['’]ll\s+let\s+you\s+know\s+(?:when|once|as)` +
		`)`)
	// workReady: "щом са готови" - work said to end later; whose it is the sentence tells (waitsForHim).
	workReady = regexp.MustCompile(`(?i)(?:щом|когато|след\s+като)\s+(?:е|са|бъде|бъдат)\s+готов\p{L}*`)
	// waitsForHim: she waits for him - "Когато са готови, просто ми кажи", "Ще изчакам да ми кажеш,
	// когато са готови за анализ" (the owner's Flet, 2026-11-30, 20:22 and 21:07: his files were being
	// uploaded, and both answers got "не работя на заден план" for nothing).
	waitsForHim = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:из|по)?чакам|кажи|кажеш|пишеш|напишеш|съобщиш|let\s+me\s+know|tell\s+me)(?:[^\p{L}]|$)`)
	// workStartsNow: "ще започна веднага", "започвам сега" - a promise to start. After the
	// answer is over it is a promise of work no one does, but "ще го запиша веднага щом ми
	// кажеш името" is a condition and not one (PromisesWork looks at what follows).
	workStartsNow = regexp.MustCompile(`(?i)(?:` +
		`ще\s+(?:започна|го\s+направя|го\s+запиша|го\s+запазя|се\s+заема|продължа|пренапиша|запиша)\s+(?:веднага|сега|незабавно)|` +
		`започвам\s+(?:веднага|сега|незабавно)|` +
		`i['’]ll\s+(?:start|begin|do\s+it|get\s+started)\s+(?:right\s+away|now|immediately)` +
		`)`)
	// atOnceWill: the same with the words the other way round: "веднага ще го конвертирам и запазя като PDF".
	// The rest of its sentence may hold a condition anywhere: "веднага ще го запиша във файл, щом ми кажеш името".
	atOnceWill = regexp.MustCompile(`(?i)веднага\s+ще\s+(?:(?:го|я|ги|ти|се|си)\s+){0,2}` +
		`(?:направя|запиша|запазя|започна|подготвя|изготвя|конвертирам|преобразувам|създам|подредя|оформя|пренапиша|напиша|сложа|добавя|заема)(?:[^\p{L}]|$)`)
	// afterCondition: what follows "веднага" when it is the start of a condition.
	afterCondition = regexp.MustCompile(`(?i)^\s+(?:щом|след|като|когато|ако|as\s+soon|once|when|after)`)
	// onHisWord: the sentence before it waits for his word: "просто кажи и ще го направя веднага" got "не
	// работя на заден план" under a list of the folder (P176). What he is asked to send counts as well: "Кажи ми
	// файла или текста и веднага ще го направя за теб" got "Обещах го, но нищо не беше направено" and a second
	// answer (P190, 2026-12-23). "Дай ми минутка" is no such word.
	onHisWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ако|щом|кажи|кажеш|пожелаеш|потвърди|потвърдиш|(?:из)?прати|напиши|посочи|уточни|избери|if|once|tell\s+me|send\s+me|just\s+say|say\s+so)(?:[^\p{L}.!?\n][^.!?\n]*)?$`)
	// quotedWords are what he is to say, and no words of hers: "кажи ми „напомни ми...“ с часа и ще го запиша
	// веднага" got the same line, for the dots of the quotation ended its sentence (P176, group 3, 2026-12-23).
	quotedWords = regexp.MustCompile(`„[^“”\n]*[“”]|«[^»\n]*»`)
	// codeWords are code and names from it.
	codeWords = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")
	// refusal: the assistant says it cannot, or has nothing to do it with.
	refusal = regexp.MustCompile(`(?i)(?:не\s+мога|нямам|не\s+разполагам|не\s+е\s+възможно|не\s+съм\s+в\s+състояние|i\s+can['’]?t|cannot|i\s+don['’]?t\s+have|unable\s+to)`)
	// asksTheUser: the answer asks for what it needs ("кажи ми името на файла") without a
	// question mark.
	asksTheUser = regexp.MustCompile(`(?i)(?:кажи\s+ми|кажете\s+ми|дай\s+ми|уточни|посочи|избери|изпрати\s+ми|прати\s+ми|напиши\s+ми|tell\s+me|let\s+me\s+know|please\s+(?:specify|provide|send))`)
)

// PromisesWork tells whether an answer promises work for later or says that it is going
// on - "Ще започна веднага да пренаписвам файла… Когато завърша, ще ти кажа.", "В момента
// съм в процес на преобразуване" (the real answers of 2026-11-20, 19:01 and 19:06) - and
// is not an answer that asks the user something it needs. Meant to be called for an answer
// after which no tool was called: then nothing is going on, and nothing will. A plain
// filter: a false alarm costs one more request to the model, or a line under the answer.
func PromisesWork(answer string) bool {
	answer = strings.TrimSpace(answer)
	if answer == "" || utf8.RuneCountInString(answer) > maxStallAnswerRunes {
		return false
	}
	answer = quotedWords.ReplaceAllString(answer, "„“")
	if workInProgress.MatchString(answer) {
		return true
	}
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if workReady.MatchString(sentence) && !waitsForHim.MatchString(sentence) {
			return true
		}
	}
	// "Ще започна веднага. Искаш ли да продължа?" hands the turn back to the user.
	if strings.HasSuffix(answer, "?") {
		return false
	}
	for _, at := range workStartsNow.FindAllStringIndex(answer, -1) {
		if !afterCondition.MatchString(answer[at[1]:]) && !onHisWord.MatchString(answer[:at[0]]) {
			return true
		}
	}
	for _, at := range atOnceWill.FindAllStringIndex(answer, -1) {
		rest := sentenceEnd.Split(answer[at[1]-1:], 2)[0]
		if !lookupCondition.MatchString(rest) && !onHisWord.MatchString(answer[:at[0]]) {
			return true
		}
	}
	return false
}

// fileWillVerb: "ще създам", "ще го запиша", "ще изготвя" - a file promised for later.
var fileWillVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])ще\s+(?:(?:го|я|ги|ти|те)\s+)?(?:създам|запиша|запазя|изготвя|подготвя|направя|напиша|съставя|сложа|добавя|допиша|оформя)(?:[^\p{L}]|$)`)

// fileNowVerb: a sentence that opens with the saving - "Записвам ти този списък в твоите файлове", under
// it a question about the journey (P179, 2026-12-22). Said of now, it is false whatever comes after it.
var fileNowVerb = regexp.MustCompile(`(?i)^\s*(?:(?:готово|добре|ок|окей|ето|сега|веднага|разбира\s+се|чудесно|супер|разбрах|дадено)[\s,.!:—–-]+){0,2}(?:(?:го|я|ги|ти)\s+)?` +
	`(?:записвам|запазвам|съхранявам|създавам|дописвам|добавям|слагам)(?:[^\p{L}]|$)`)

// fileGiven: the text is shown as the one that is being saved - "Ето резюмето, което записвам в файла
// `сън.md`:" with "Готова съм с файла!" under it, and no file (P182, 2026-12-23).
var fileGiven = regexp.MustCompile(`(?i)(?:^\s*(?:ето|това\s+е)(?:[^\p{L}][^.!?]*)?,\s*ко(?:ето|йто|ято|ито)\s+(?:ти\s+)?(?:записвам|запазвам|съхранявам|слагам)(?:[^\p{L}]|$)|` +
	`(?:^|[^\p{L}])готов[аи]?\s+(?:съм|сме)\s+с\s+файла(?:[^\p{L}]|$))`)

// filePurpose is the end of a sentence that says what the file is for: the "когато" of "ще запиша списъка в
// файл, за да го имаш, когато се подготвяш" is no condition.
var filePurpose = regexp.MustCompile(`(?i)[\s,]+(?:за\s+да|така\s+че|so\s+that|so\s+you)\s.*$`)

// asksOfTheFile: a question about the file itself - "Искаш ли друго име?", "Да го запиша ли?".
var asksOfTheFile = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:продълж\p{L}*|файл\p{L}*|папк\p{L}*|им(?:е|ето)|нарек\p{L}*|кръст\p{L}*|запиш\p{L}*|запаз\p{L}*|добав\p{L}*|включ\p{L}*|name|file|save|add)(?:[^\p{L}]|$)`)

// asksForLeave: "Искаш ли?", "Става ли така?": a question of a few words after a promise is about it. In a
// longer one "да" says nothing: "Ще създам файл с този списък… Към кое място планираш да отидеш?" passed as
// a question about the file, and there was none (2026-12-22).
var asksForLeave = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:искаш|желаеш|предпочиташ|харесва|съгласен|става|да|want|should|shall|ok|okay)(?:[^\p{L}]|$)`)

// leaveWords is the longest question asksForLeave is looked for in.
const leaveWords = 4

// asksBack tells whether the answer ends with a question that hands the turn back. Under a list written
// out a question about something else does not: "[списъкът] Ще запиша този списък в отделен файл… Къде
// точно ще отиваш?" (P179, 2026-12-22) - the text is there and no file is.
func asksBack(answer string) bool {
	if !strings.HasSuffix(answer, "?") {
		return false
	}
	sentences := sentenceEnd.Split(strings.TrimRight(answer, "?! "), -1)
	last := sentences[len(sentences)-1]
	return !ShowsList(answer) || asksOfTheFile.MatchString(last) || len(strings.Fields(last)) <= leaveWords && asksForLeave.MatchString(last)
}

// PromisesFile tells whether an answer promises a file for later: "Ще създам този файл в папката ти
// като `OCR_Project_Guide.md`…" (the owner's Telegram, 2026-11-24, 21:35) closed an outline of the
// file in the chat, and no tool was called; PromisesWork wants "веднага" or "в момента" and missed
// it. The verb and the file are in one sentence, which is not a condition or a question and does not
// wait for his word first (onHisWord), and the answer does not hand the turn back with a question. Meant for an answer after which no tool was
// called. A plain filter: a false alarm costs one more request to the model, with the file tools.
func PromisesFile(answer string) bool {
	answer = strings.TrimSpace(answer)
	asks := asksBack(answer)
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if !fileMention.MatchString(sentence) || lookupCondition.MatchString(filePurpose.ReplaceAllString(sentence, "")) {
			continue
		}
		if fileNowVerb.MatchString(sentence) || fileGiven.MatchString(sentence) || !asks && willMakeFile(sentence) {
			return true
		}
	}
	return false
}

// willMakeFile tells whether the sentence promises a file without waiting for his word: "Кажи ми файла и
// веднага ще го направя" waits, "Ще го направя във файл, кажи ми после дали става" does not.
func willMakeFile(sentence string) bool {
	at := fileWillVerb.FindStringIndex(sentence)
	return at != nil && !onHisWord.MatchString(sentence[:at[0]])
}

// LeavesTheWork tells whether an answer to a request to write, given after no tool was
// called, does neither of the honest things: asks the user for what it needs, or says it
// cannot. What is left is talk about what the assistant will do. The real answers of
// 2026-11-20, 8 replays of one turn (one with a call): "ще презапиша файла…", "ще започна
// работа по … веднага", "ще обновя файла…", "мога да започна с първия блок веднага" - six
// wordings of one promise, so the promise itself is not looked for, its absence of a
// question is.
func LeavesTheWork(answer string) bool {
	answer = strings.TrimSpace(answer)
	if answer == "" || utf8.RuneCountInString(answer) > maxStallAnswerRunes {
		return false
	}
	return !strings.Contains(answer, "?") && !refusal.MatchString(answer) && !asksTheUser.MatchString(answer)
}

// ownWords is an answer without what is not said by her: code, names from it and quoted words. An analysis of a
// document told that a message "се мести в `deleted:<id>`", and "нищо не е изтрито" went under it (P197, 2026-12-26).
func ownWords(answer string) string {
	return quotedWords.ReplaceAllString(codeWords.ReplaceAllString(answer, "``"), "„“")
}

// FileChange returns the correction to show under an answer that says a file was
// written, added to or removed when it was not, or "" when there is nothing to correct.
// wrote tells that a file tool wrote or added something in this turn. A removal is never
// backed: no tool does it.
//
// The answer is about a file when it names one, or when askedAboutFile: the message named
// a file and the turn called no tool at all. "Записах го веднага." to "добави във същия
// файл …" names nothing (1 of 4 in the acceptance run of P52, 2026-11-16), and without a
// tool call it cannot be a memory the model saved either.
func FileChange(answer string, wrote, askedAboutFile bool) string {
	if !askedAboutFile && !fileMention.MatchString(answer) {
		return ""
	}
	said := ownWords(answer)
	switch {
	case removalClaim.MatchString(said):
		return RemovalCorrection
	case !wrote && writeClaim.MatchString(said):
		return WriteCorrection
	}
	return ""
}

var (
	// listAdd: "Добавих масло към списъка ти".
	listAdd = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:(?:го|я|ги|съм)\s+)?)?(?:добавих|включих|сложих|записах|вписах|допълних)(?:[^\p{L}]|$)`)
	// listLine is a line of a list written in the answer itself.
	listLine = regexp.MustCompile(`(?m)^\s*(?:[-*•]|\d{1,2}[.)])\s+\S`)
)

// ShowsList tells whether the answer has the list itself in it: what it says it added is there to see.
func ShowsList(answer string) bool { return len(listLine.FindAllStringIndex(answer, 2)) == 2 }

// AddedToList tells whether an answer says it put something in a list, and does not show the list. Meant
// for a turn that called no tool, right after a file was written: "Сложи вътре и масло" got "Добавих масло
// към списъка ти" and the file stayed as it was (P179, 2026-12-22).
func AddedToList(answer string) bool {
	if moneyMention.MatchString(answer) || ShowsList(answer) {
		return false
	}
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if m := listAdd.FindStringSubmatch(sentence); m != nil && m[1] == "" && listMention.MatchString(sentence) {
			return true
		}
	}
	return false
}

// savedToNotes: "Запазих го в твоите бележки"; the first group is a "не" before the word.
var savedToNotes = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:(?:го|я|ги|съм)\s+)?)?` +
	`(?:записах|запазих|съхраних|добавих|сложих|записвам|запазвам|съхранявам|добавям|слагам)(?:\s+\p{L}+){0,4}?\s+(?:в|във|към|при)\s+(?:\p{L}+\s+){0,2}бележк\p{L}*`)

// SavedToNotes tells whether an answer says it put something in the notes: a list "Запазих го в твоите
// бележки, за да го провериш лесно", and no file was there (the exam of 2026-12-22). Meant for a turn that
// called no tool: a memory or a rule may be meant by the same words.
func SavedToNotes(answer string) bool {
	for _, m := range savedToNotes.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

// SaysSaved tells whether an answer says that something is saved. Meant for a turn whose write waits for
// the person's yes.
func SaysSaved(answer string) bool {
	for _, m := range savedClaim.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

// AboutList tells whether the talk is about a list that is a file: "сложи и яйца в списъка", "Добавих масло
// към списъка", not the list of the bills or of the reminders.
func AboutList(message, answer string) bool {
	return (listMention.MatchString(message) || listMention.MatchString(answer)) && !moneyMention.MatchString(message) && !moneyMention.MatchString(answer)
}

// MentionsFile tells whether a text is about a file: it names a file, a folder or a name with an
// extension of the file tools.
func MentionsFile(text string) bool {
	return fileMention.MatchString(text)
}
