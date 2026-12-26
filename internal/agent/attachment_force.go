package agent

import (
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/places"
)

// A message about an attached file that is not shown in the prompt reads it first, and a question
// about the news searches first (2026-11-26). In the Flet chat of that day the owner attached
// main.py (507 lines: too big to be shown in the prompt, which lists it as "not shown here") and
// asked "какво мислиш за този код": the answer described code "for crypto mining" that is not in
// the file, and "закачен е към чата, но не мисля, че го виждаш" got an apology - no read_attachment
// either time, although the prompt says never to say a file cannot be seen before trying the tool.
// "Какви са днешните водещи световни новини" got news made up, with no search. Replayed on the real
// model with that history, 5 times each: 0 of 15 called a tool ("Не си прикачил никакъв код" 5 of
// 5; made-up news 5 of 5) (go-monolith-backups\measurements\attach_flet_2026-11-26).

// attachmentAskMaxRunes: "какво мислиш за този код" is short; a long message is a new request.
const attachmentAskMaxRunes = 300

var (
	// attachedCodeWords: the code itself. Next to a price list "подобрения по кода" is about something else
	// (P180), so they do not count when only documents and pictures are attached.
	attachedCodeWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:код|кода|кодът|кодa|скрипт\p{L}*|програмата|code|script)(?:\P{L}|$)`)
	// attachmentWords: the attached file, the file itself.
	attachmentWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:прикач\p{L}*|закач\p{L}*|закъч\p{L}*|файла|файлът|файлa|този\s+файл|тоя\s+файл|моя\s+файл|attach\p{L}*|the\s+file|this\s+file)(?:\P{L}|$)`)
	// byTheBooksWords: the books or the library named as the source of the answer.
	byTheBooksWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:според|от|по)\s+(?:\p{L}+\s+){0,3}?(?:книгите|книги|библиотеката)|(?:в|във)\s+(?:\p{L}+\s+){0,2}?(?:книгите|книги))(?:\P{L}|$)|` +
		`(?:according\s+to|based\s+on|from|in)\s+(?:the\s+|my\s+)?(?:books|library)(?:\P{L}|$)`)
	// newsWords: the news of the day.
	newsWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:новини|новините|новина|новината|news|headlines|какво\s+(?:се\s+)?(?:случва|става)\s+(?:по|в)\s+света)(?:\P{L}|$)`)
)

// asksAboutAttachment tells whether a message is about an attached file: its words, or the name
// of one of the files. A request to write a file is not one: the file tools answer it.
func asksAboutAttachment(message string, names []string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > attachmentAskMaxRunes || asks.ToWrite(message) {
		return false
	}
	if attachmentWords.MatchString(message) || attachedCodeWords.MatchString(message) && !onlyDocuments(names) {
		return true
	}
	lower := strings.ToLower(message)
	for _, name := range names {
		if name != "" && strings.Contains(lower, strings.ToLower(codeName(name))) {
			return true
		}
	}
	return false
}

// pictureKinds are the pictures whose text is attached (attachments/document.go).
var pictureKinds = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".tif": true, ".tiff": true, ".bmp": true, ".heic": true}

// fileKind is the kind of a file by its name; a text kept from another file has the kind of that one
// ("снимка.png.txt", "main.go.txt"), a plain .txt none.
func fileKind(name string) string {
	return path.Ext(strings.TrimSuffix(strings.ToLower(name), ".txt"))
}

// onlyDocuments tells whether every file is a document or a picture by its name; the text of a picture
// is attached as "снимка.png.txt".
func onlyDocuments(names []string) bool {
	for _, name := range names {
		kind := fileKind(name)
		if !documentKinds[kind] && !pictureKinds[kind] && kind != ".epub" {
			return false
		}
	}
	return len(names) > 0
}

// isDocument tells whether a file is a text a person reads, by its name: a document, a picture, a note. The
// text of a program is not, nor what looks like it ("main.go.txt").
func isDocument(name string) bool {
	switch fileKind(name) {
	case "", ".md", ".csv", ".htm", ".html":
		return true
	}
	return onlyDocuments([]string{name})
}

// asksForPart tells whether a message asks for a part of a text by its place: a chapter, the start, the end.
func asksForPart(message string) bool {
	message = withoutClosingNote(message)
	_, _, chapter := places.ChapterAsked(message)
	return chapter || asks.ForTheStart(message) || asks.ForTheEnd(message)
}

// asksByTheBooks tells whether a message names the books or the library as the source of the answer:
// "кажи ми според книгите как да го преструктурирам", "според базата данни от книгите какъв съвет".
// Neither opens with a question word, so asksForKnowledge missed both (Flet, 2026-11-26), and the
// answer quoted a book on business principles from the passages the prompt had by chance - the library has 46
// books on programming. "Добави в библиотеката" is no question to the books (asks.HasAddWord).
func asksByTheBooks(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return utf8.RuneCountInString(message) <= asks.MaxQuestionRunes && byTheBooksWords.MatchString(message) && !asks.HasAddWord(message)
}

// asksForNews tells whether a message asks for the news, which only a search knows.
func asksForNews(message string) bool {
	message = strings.TrimSpace(message)
	return utf8.RuneCountInString(message) <= asks.MaxQuestionRunes && newsWords.MatchString(message)
}

// setHiddenAttachments records the attached files of the turn that the prompt does not show in full,
// and whether the message came right after an upload in Telegram (ChatRequest.AfterUpload).
func (t *turnState) setHiddenAttachments(names []string, afterUpload bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.hiddenAttachments = names
	t.afterUpload = afterUpload
}

// cameAfterUpload tells whether the message came right after a document was attached in Telegram.
func (t *turnState) cameAfterUpload() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.afterUpload
}

// asksRightAfterUpload: "обобщи го", "преведи го", the caption of the document - a message that comes
// right after an upload in Telegram (P164) is about that file although it names none. A long
// message is a new request, and a request to write a file goes to the file tools.
func asksRightAfterUpload(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && utf8.RuneCountInString(message) <= attachmentAskMaxRunes && !asks.ToWrite(message)
}

// hiddenAttachmentNames are the attached files of the turn that the prompt does not show in full.
func (t *turnState) hiddenAttachmentNames() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hiddenAttachments
}

// readsAttachmentFirst tells whether the first round must call read_attachment: the message is
// about an attached file (or came right after an upload in Telegram) and some attached file is not
// shown in the prompt. A question the local model took for one about the file counts too ("Колко дни
// отпуск имам?" next to a long contract, attachment_turn.go); "жалко" does not.
func readsAttachmentFirst(t *turnState, message string) bool {
	names := t.hiddenAttachmentNames()
	if len(names) == 0 || t.wholeFileName() != "" {
		return false
	}
	return asksAboutAttachment(message, names) || (t.cameAfterUpload() && asksRightAfterUpload(message)) ||
		(t.isFileByModel() && (routeCandidate(withoutClosingNote(message), nil) || asksForPart(message)))
}
