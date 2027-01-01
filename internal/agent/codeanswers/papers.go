package codeanswers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/attachments"
	"go-monolith/internal/paperwork"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// "Направи го на PDF", "махни страница 3 от договора", "слей двата файла", "прати го по имейл на …" (P202, 2026-12-31). The
// file tools of the model write plain text; the documents are made by the person's own program (package paperwork).
//
// A gate of words (asks.ForPaper, asks.ToMail) lets few messages through; the local model picks the files that are meant
// by their numbers and says what is to be done; the code does it, always in a new file, and tells what came of it. What is
// still to be written ("направи ми Word документ с план за …") is left to the model, and the document is made of its file
// (agent/paper_kind.go).
//
// A letter she sends herself after a yes (letter.go). Without a password for it, and when the person wants it in Gmail, it
// is only opened, in the browser of the computer the server is on, with the file in the clipboard: it is the person who
// sends it. "Копирай ми договора" only puts the file there. A password is never asked for here, for it would stay in the conversation.

const (
	// paperMaxRunes: a longer message has the text itself in it.
	paperMaxRunes = 300
	// paperMaxFiles bounds the files the model picks from, the newest first.
	paperMaxFiles = 40
	// paperAtOnce bounds the files of one new document.
	paperAtOnce  = 20
	paperTimeout = 25 * time.Second
	// paperBefore is how much of the answer before the message the model reads.
	paperBefore = 700
	// mailPictures is the size the pictures of a PDF are made smaller for when no other is said: with what the mail
	// adds, a letter of Gmail holds it.
	mailPictures = 18 << 20
	// mailHolds is about the most a file of a letter may be.
	mailHolds = 24 << 20
)

// PaperMaker makes documents (paperwork.Tool).
type PaperMaker interface {
	Make(ctx context.Context, parts []paperwork.Part, to string, maxBytes int64) (paperwork.Made, error)
	Mail(ctx context.Context, files []string, address, subject string) (paperwork.Made, error)
	Copy(ctx context.Context, files []string) (paperwork.Made, error)
}

// PaperDesk is what makes the documents and where they are kept.
type PaperDesk struct {
	Maker PaperMaker
	Files *userfiles.Store
	// ToChat sends a file to the Telegram chat of the person (ErrNoChat, ErrPaperTooBig); nil: there is none.
	ToChat func(ctx context.Context, userID uuid.UUID, name, path string) error
}

// Document makes a new document called stem, of the kind ending, from parts; it returns its name and path too.
func (d *PaperDesk) Document(ctx context.Context, userID uuid.UUID, parts []paperwork.Part, stem, ending string, maxBytes int64) (name, path string, made paperwork.Made, err error) {
	for range 2 {
		if name, path, err = d.Files.NewDocument(userID, stem, ending); err != nil {
			return "", "", made, err
		}
		made, err = d.Maker.Make(ctx, parts, path, maxBytes)
		var refusal *paperwork.Refusal
		if !errors.As(err, &refusal) || refusal.Why != paperwork.WhyExists { // taken in between: another number
			break
		}
	}
	if err != nil {
		metrics.UserFileOps.WithLabelValues("document", "refused").Inc()
		return "", "", made, err
	}
	metrics.UserFileOps.WithLabelValues("document", "saved").Inc()
	intoTray(ctx, name, path)
	slog.InfoContext(ctx, "a document was made", "user_id", userID, "kind", ending, "parts", len(parts), "size_bytes", made.Bytes)
	return name, path, made, nil
}

// OfFile makes a document of the kind ending from a file of the assistant's folder.
func (d *PaperDesk) OfFile(ctx context.Context, userID uuid.UUID, file, ending string) (name, path string, made paperwork.Made, err error) {
	source, err := d.Files.PathOfFile(userID, file)
	if err != nil {
		return "", "", made, err
	}
	return d.Document(ctx, userID, []paperwork.Part{{File: source}}, withoutEnding(file), ending, 0)
}

// paperOfYes makes the document that was asked for together with a file, once the person said yes to the file: "напиши
// писмо … и го запази като pdf" kept only the text (the live try of 2026-12-31). "" when none was asked for.
func (a *Answers) paperOfYes(ctx context.Context, userID uuid.UUID, history []openai.ChatCompletionMessage, file string) string {
	if a.Papers == nil || a.PaperKind == nil || file == "" {
		return ""
	}
	asked := false // the answer with the line is passed; the message before it is what was asked for
	for i := len(history) - 2; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			asked = asked || confirmLine.MatchString(history[i].Content)
			continue
		}
		if !asked || history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		ending := a.PaperKind(history[i].Content)
		if ending == "" {
			return ""
		}
		a.say(ctx, "Правя документа…")
		name, path, made, err := a.Papers.OfFile(ctx, userID, file, ending)
		if err != nil {
			return "\n\n" + whyNoPaper(ctx, err)
		}
		return "\n\n" + paperMadeText(name, path, made, nil)
	}
	return ""
}

// paperSource is something the person may mean.
type paperSource struct {
	name string
	// where tells the model, and the code, what it is.
	where string
	// id is the number of an attachment, proposal the one of a new file that waits for a yes.
	id       uuid.UUID
	proposal int64
}

// The places of a paperSource.
const (
	paperText     = "the words of the answer before the message"
	paperWaiting  = "new, written in the answer before the message"
	paperAttached = "attached to the conversation by the person"
	paperDocument = "a document"
	paperFile     = "a file of the assistant"
)

// paperWish is what a message asks for, as the model read it.
type paperWish struct {
	What    string `json:"what"`
	Files   string `json:"files"`
	To      string `json:"to"`
	Keep    string `json:"keep"`
	Without string `json:"without"`
	Turn    string `json:"turn"`
	Turned  string `json:"turned"`
	Smaller bool   `json:"smaller"`
	Name    string `json:"name"`
}

// What a message asks for (paperWish.What).
const (
	paperOfFiles = "files"
	paperMissing = "missing"
	paperNew     = "new"
)

// The pages and the numbers are asked for as texts: a list with a bound was filled up to it by the model.
var paperSchema = json.RawMessage(`{"type": "object", "properties": {` +
	`"what": {"type": "string", "enum": ["files", "missing", "new", "none"]}, "files": {"type": "string", "maxLength": 60}, ` +
	`"to": {"type": "string", "enum": ["same", "pdf", "word", "odt", "rtf"]}, "keep": {"type": "string", "maxLength": 60}, ` +
	`"without": {"type": "string", "maxLength": 60}, "turn": {"type": "string", "enum": ["no", "right", "left", "over"]}, ` +
	`"turned": {"type": "string", "maxLength": 60}, "smaller": {"type": "boolean"}, "name": {"type": "string", "maxLength": 60}}, ` +
	`"required": ["what", "files", "to", "keep", "without", "turn", "turned", "smaller", "name"], "additionalProperties": false}`)

const paperPrompt = `A program can make a PDF, Word, ODT or RTF document from the things below, take pages out of one, turn its pages, put several together, make one smaller, and open an e-mail with one%s. Read the last message of the person and tell what it asks for.

Things:
%s
Answer with "what":
- "files": the message asks for something of this to be done now with one or more of the things above.
- "new": the text is still to be written: "Направи ми Word документ с план за градината", "Напиши писмо до наемодателя и го направи на PDF".
- "missing": it asks for it for one certain document that is not among the things above.
- "none": it is something else: a question, a story, a request to read, explain, sum up or translate, or to delete a whole file.
"files": the numbers of the things that are meant, in the order the new document is to have them, separated by commas; "0" when "what" is not "files".
- The name may be said shorter or in another form: "договора" is "Договор за наем.pdf".
- "го", "я", "това", "файла", "документа" without a name is what the answer before the message is about: the document or the file it names, or its own words (number 1) when it names none.
"to": the kind the new document is to be: "pdf", "word", "odt" or "rtf"; "same" when the message does not ask for another kind. The kind that is only said of the thing as it is now is not it: "Махни страница 2 от PDF-а" is "same", "Направи Word файла на PDF" is "pdf".
"keep": the only pages that are to stay, like "1-3,5"; "" for all, and "" when the message only says which pages go. "Остави първите две страници" is "1-2".
"without": the pages that are to go, like "3" or "2,4-5"; "" for none. In all lists the last page is "last" and the last two are "last 2".
"turn": how pages are turned: "right", "left", "over" (upside down, 180 degrees), or "no".
"turned": the pages that are turned, like "2"; "" for all.
"smaller": true when the file is to take less room.
"name": the name the message gives to the new document, without its ending; else, when the thing is number 1 (the words of an answer), a short title of 2 to 5 words in the language of the message; else "".`

// paperSends is added to what the program can do when a file may be wanted in the chat: the requests for the rest are read
// by the words they were measured with.
const paperSends = `, and send one of the things, as it is or changed, to the person in the chat ("прати ми го", "прати ми договора", "дай ми файла")`

// paperCopies is added in the same way when a file may be wanted in the clipboard or in a letter of Gmail.
const paperCopies = `, and copy one or more of the things, as they are or changed, to the clipboard of the computer or into a new letter in Gmail for the person ("копирай ми го", "копирай ми договора", "отвори го в Gmail")`

// paperAnswer makes, changes, sends or mails the documents a message asks for; "" leaves it to the model.
func (a *Answers) paperAnswer(ctx context.Context, in Input) string {
	if a.Attachments == nil {
		return a.paper(ctx, in, nil)
	}
	return a.paper(ctx, in, a.Attachments)
}

// paper is paperAnswer with the files attached to the conversation.
func (a *Answers) paper(ctx context.Context, in Input, attached attachedFiles) string {
	message := strings.TrimSpace(in.Message)
	if a.Papers == nil || a.LLM == nil || message == "" || utf8.RuneCountInString(message) > letterMaxRunes {
		return ""
	}
	toCopy, open := asks.ToCopy(message), asks.ToOpenMail(message)
	letter := a.Letters != nil && !open && asks.ToLetter(message) // she sends it herself (letter.go)
	if !letter && utf8.RuneCountInString(message) > paperMaxRunes {
		return ""
	}
	mail := letter || !open && asks.ToMail(message)
	// A file is wanted in the chat, in the clipboard or in a letter of Gmail.
	sends := ""
	switch {
	case open || toCopy:
		sends = paperCopies
	case wantsPaperInChat(ctx, message):
		sends = paperSends
	}
	give := sends != ""
	asked := mail || asks.ForPaper(message) || give && asks.SaysPaper(message)
	if !asked && !give && !asks.ToChangeIt(message) {
		return ""
	}
	before := answerBefore(in.History)
	things := a.paperSources(ctx, in, attached)
	if !asked && give && !speaksOfSending(message, before, things) {
		return ""
	}
	// "Завърти го надясно" is of a document when the answer before names one, or one is attached.
	if !asked && !give && !paperDone.MatchString(before) && !slices.ContainsFunc(things, func(t paperSource) bool {
		return t.where == paperAttached && userfiles.IsDocument(t.name) || t.where == paperDocument && strings.Contains(before, t.name)
	}) {
		return ""
	}
	if letter && onlySays(message, things) {
		if text := a.letterOfWords(ctx, in); text != "" {
			return text
		}
	}
	wish, picked, err := a.readPaperWish(ctx, message, before, things, sends)
	if err != nil {
		slog.WarnContext(ctx, "could not tell which document is meant; the model answers", "err", err)
		return ""
	}
	if wish.What == paperMissing {
		return a.noSuchPaper(in.UserID, things)
	}
	picked = paperMeant(message, before, things, picked)
	if letter && (len(picked) == 0 || wish.What != paperOfFiles || picked[0].where == paperText && !asks.SaysIt(message)) {
		if named := letterFilesNamed(message, things); len(named) > 0 {
			wish.What, picked = paperOfFiles, named
		}
	}
	if letter {
		picked = closestNamed(message, picked)
	}
	// "Може ли писмото да е на PDF?" was "new" with the right file picked.
	if len(picked) == 0 || wish.What != paperOfFiles && (wish.What != paperNew || picked[0].where == paperText) {
		if letter && paperEndings[wish.To] == "" {
			return a.letterOfWords(ctx, in)
		}
		return ""
	}
	// "Прати имейл на …, че ще закъснея" is not about the words of the answer before.
	if letter && len(picked) == 1 && picked[0].where == paperText && !asks.SaysIt(message) {
		if text := a.letterOfWords(ctx, in); text != "" {
			return text
		}
	}
	text := a.doPaper(ctx, in, attached, wish, picked, paperWay{mail: mail || open, open: open, copied: toCopy && !open, chat: sends == paperSends})
	if letter && letterSays.MatchString(message) {
		return text // what else it says is in the letter
	}
	return text + besidesPaperNote(message)
}

// paperSources are the things the person may mean: the words of the answer before, the file that waits for a yes, the
// attached files, then the documents and the files of the folder, the newest first.
func (a *Answers) paperSources(ctx context.Context, in Input, attached attachedFiles) []paperSource {
	var out []paperSource
	if before := answerBefore(in.History); before != "" && !paperDone.MatchString(before) {
		out = append(out, paperSource{name: "(no name)", where: paperText})
	}
	var kept []paperSource
	for _, f := range a.savables(ctx, in, attached) {
		switch {
		case f.proposal != 0:
			out = append(out, paperSource{name: f.name, where: paperWaiting, proposal: f.proposal})
		case !f.attached:
			kept = append(kept, paperSource{name: f.name, where: paperFile})
		}
	}
	if attached != nil {
		list, err := attached.List(ctx, in.UserID, in.SessionID)
		if err != nil {
			slog.WarnContext(ctx, "could not list the attached files for a document", "err", err)
		}
		for _, f := range list {
			out = append(out, paperSource{name: f.Name, where: paperAttached, id: f.ID})
		}
	}
	documents, err := a.Papers.Files.Documents(in.UserID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the documents", "err", err)
	}
	for _, d := range documents[:min(len(documents), paperMaxFiles)] {
		out = append(out, paperSource{name: d.Name, where: paperDocument})
	}
	return append(out, kept...)
}

// readPaperWish asks the local model what a message wants done, and with which of the things.
func (a *Answers) readPaperWish(ctx context.Context, message, before string, things []paperSource, sends string) (paperWish, []paperSource, error) {
	var list strings.Builder
	for i, t := range things {
		fmt.Fprintf(&list, "%d. %s (%s)\n", i+1, t.name, t.where)
	}
	if len(things) == 0 {
		list.WriteString("(none)\n")
	}
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(paperPrompt, sends, list.String())}}
	if before != "" {
		messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: textutil.Fit(before, paperBefore)})
	}
	messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: message})
	var wish paperWish
	if err := a.askShortly(ctx, messages, paperSchema, 200, &wish); err != nil {
		return wish, nil, err
	}
	var picked []paperSource
	for _, number := range wholeNumber.FindAllString(wish.Files, -1) {
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 || n > len(things) || slices.Contains(picked, things[n-1]) || len(picked) == paperAtOnce {
			continue
		}
		picked = append(picked, things[n-1])
	}
	return wish, picked, nil
}

// paperMeant mends what the model picked for a message that names nothing, "запази го като Word": the document or the file
// the answer before names, else the words of that answer. It picked "Мотивационно писмо.docx" for a recipe, since that
// is a Word file (2026-12-31).
func paperMeant(message, before string, things, picked []paperSource) []paperSource {
	if told := papersTold(message, before, things); len(picked) > 0 && len(told) > 1 {
		return told
	}
	if len(picked) != 1 || picked[0].where == paperAttached || slices.ContainsFunc(things, func(t paperSource) bool { return t.where != paperText && namedIn(t.name, message) }) {
		return picked
	}
	at, named := -1, paperSource{}
	for _, t := range things {
		if i := strings.LastIndex(before, "„"+t.name+"“"); i > at {
			at, named = i, t
		}
	}
	switch {
	case at >= 0:
		return []paperSource{named}
	case things[0].where == paperText && !namedIn(picked[0].name, before):
		return things[:1]
	}
	return picked
}

const (
	// nameWord is from how many letters on a word of a name tells it from others, and nameRoot how many of them have to be
	// the same: "договора" is "Договор за наем.pdf".
	nameWord = 4
	nameRoot = 5
)

// namedIn tells whether a word of a file's name stands in text, in any form.
func namedIn(name, text string) bool {
	said := strings.FieldsFunc(strings.ToLower(text), notOfWord)
	for _, word := range strings.FieldsFunc(strings.ToLower(withoutEnding(name)), notOfWord) {
		root := []rune(word)
		if len(root) < nameWord {
			continue
		}
		start := string(root[:min(len(root), nameRoot)])
		if slices.ContainsFunc(said, func(w string) bool { return strings.HasPrefix(w, start) }) {
			return true
		}
	}
	return false
}

func notOfWord(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// askShortly asks the local model for a small JSON of the shape schema and reads it into out.
func (a *Answers) askShortly(ctx context.Context, messages []openai.ChatCompletionMessage, schema json.RawMessage, tokens int, out any) error {
	return a.askWithin(ctx, paperTimeout, messages, schema, tokens, out)
}

// askWithin is askShortly with its own time.
func (a *Answers) askWithin(ctx context.Context, limit time.Duration, messages []openai.ChatCompletionMessage, schema json.RawMessage, tokens int, out any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	resp, err := a.LLM.ChatWithJSONSchema(ctx, openai.ChatCompletionRequest{
		Messages: messages,
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   tokens,
		Temperature: 0.1,
	}, schema)
	if err != nil {
		return err
	}
	if len(resp.Choices) == 0 {
		return errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	if err := json.Unmarshal([]byte(content), out); err != nil {
		return fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	return nil
}

// paperEndings are the endings of the kinds (paperWish.To).
var paperEndings = map[string]string{"pdf": ".pdf", "word": ".docx", "odt": ".odt", "rtf": ".rtf"}

// paperTurns are the quarters to the right (paperWish.Turn).
var paperTurns = map[string]int{"right": 1, "over": 2, "left": 3}

// paperJob is what is to be made of the things that are meant.
type paperJob struct {
	ending string
	// change: a new document is needed; false when the one that is there is what is asked for.
	change bool
	// pages: some of its pages are chosen or turned.
	pages bool
	notes []string
}

// paperJobOf decides what kind the new document is and whether one is needed.
func paperJobOf(wish paperWish, picked []paperSource) paperJob {
	own := strings.ToLower(filepath.Ext(picked[0].name))
	isPaper := picked[0].where != paperText && slices.Contains([]string{".pdf", ".docx", ".odt", ".rtf"}, own)
	job := paperJob{ending: ".pdf", pages: wish.Keep != "" || wish.Without != "" || paperTurns[wish.Turn] != 0}
	if asked, ok := paperEndings[wish.To]; ok {
		job.ending = asked
	} else if isPaper && len(picked) == 1 {
		job.ending = own
	}
	if job.ending != ".pdf" {
		switch {
		case len(picked) > 1:
			job.ending, job.notes = ".pdf", append(job.notes, "Няколко файла мога да събера само в PDF.")
		case (job.pages || wish.Smaller) && own != ".pdf":
			job.ending, job.notes = ".pdf", append(job.notes, "С отделни страници и с размера работя само в PDF, затова новият файл е PDF.")
		}
	}
	job.change = len(picked) > 1 || job.pages || wish.Smaller || !isPaper || job.ending != own
	return job
}

// paperWay is where a document goes besides its folder: into a letter, to the chat of the person, or to the clipboard.
type paperWay struct {
	mail, chat, copied bool
	// open: the letter is opened in Gmail for the person, also when she can send one herself.
	open bool
	// words are the text of a letter she sends herself: those of an answer are no file then.
	words string
}

// doPaper makes the document a message asks for, when a new one is needed, and sends it the way that is asked for.
func (a *Answers) doPaper(ctx context.Context, in Input, attached attachedFiles, wish paperWish, picked []paperSource, way paperWay) string {
	if way.mail && !way.open && a.Letters != nil && paperEndings[wish.To] == "" {
		if i := slices.IndexFunc(picked, func(p paperSource) bool { return p.where == paperText }); i >= 0 {
			way.words = a.paperTextOf(ctx, answerBefore(in.History))
			if picked = slices.Delete(slices.Clone(picked), i, i+1); len(picked) == 0 {
				return a.proposeLetter(ctx, in, nil, way.words)
			}
		}
	}
	job := paperJobOf(wish, picked)
	if (way.chat || way.copied) && goesAsItIs(wish, picked, job) {
		job.change = false
	}
	if job.pages && len(picked) > 1 {
		return "Избирането на страници и събирането на няколко файла ги правя едно по едно. Кажи ми първо от кой файл кои страници, после ще ги събера."
	}
	if !job.change && way == (paperWay{}) {
		return fmt.Sprintf("„%s“ вече е такъв документ и няма какво да променям. Мога да го направя на PDF, Word, ODT или RTF, да махна или завъртя страници, да го слея с друг, да го смаля или да го пратя по имейл.", picked[0].name)
	}
	// "Прати ги" is each of them by itself; they became one PDF nobody asked for (2027-01-01).
	apart := len(picked) > 1 && way != (paperWay{}) && !wish.Smaller && !asks.ToMerge(in.Message)
	temp, err := os.MkdirTemp("", "lili-source-")
	if err != nil {
		slog.ErrorContext(ctx, "no temporary folder for a document", "err", err)
		return paperFailed
	}
	defer os.RemoveAll(temp)
	if job.change && !apart {
		a.say(ctx, "Правя документа…")
	}
	parts := make([]paperwork.Part, len(picked))
	for i, p := range picked {
		path, why := a.paperPath(ctx, in, attached, p, temp)
		if why != "" {
			return why
		}
		parts[i] = paperwork.Part{File: path}
	}
	if apart {
		return a.sendApart(ctx, in, wish, picked, parts, way)
	}
	if !job.change && way.chat {
		return a.handPaper(ctx, in.UserID, picked[0].name, parts[0].File)
	}
	if !job.change && way.copied {
		return a.copyPapers(ctx, in.UserID, []ChatPaper{{Name: picked[0].name, Path: parts[0].File}})
	}
	if !job.change {
		return a.mailPapers(ctx, in, []ChatPaper{{Name: picked[0].name, Path: parts[0].File}}, way)
	}
	if !choosePages(&parts[0], in.Message, wish) {
		return "Не разбрах точно кои страници. Напиши ми ги с номера, например „2“ или „3-5“. Нищо не е променено."
	}
	var limit, was int64
	if info, err := os.Stat(parts[0].File); err == nil && len(parts) == 1 {
		was = info.Size()
	}
	if wish.Smaller {
		limit = smallerThan(in.Message, was)
	}
	name, path, made, err := a.Papers.Document(ctx, in.UserID, parts, paperName(in.Message, wish, picked), job.ending, limit)
	if err != nil {
		return whyNoPaper(ctx, err)
	}
	if wish.Smaller {
		job.notes = append(job.notes, sizeNote(was, made.Bytes, limit))
	}
	if picked[0].where == paperDocument || picked[0].where == paperAttached {
		job.notes = append(job.notes, "Оригиналът си остава, както беше.")
	}
	text := paperMadeText(name, path, made, job.notes)
	switch {
	case way.mail:
		text += "\n\n" + a.mailPapers(ctx, in, []ChatPaper{{Name: name, Path: path}}, way)
	case way.copied:
		text += "\n\n" + a.copyPapers(ctx, in.UserID, []ChatPaper{{Name: name, Path: path}})
	case way.chat && !PapersGoToChat(ctx): // what is made in a turn of the bot goes by itself
		text += "\n\n" + a.handPaper(ctx, in.UserID, name, path)
	}
	return text
}

// paperPath is where the thing p can be read by the program; why is what the person is told when it cannot. What has
// no file of its own gets one in the folder temp.
func (a *Answers) paperPath(ctx context.Context, in Input, attached attachedFiles, p paperSource, temp string) (path, why string) {
	var err error
	switch p.where {
	case paperText:
		path = filepath.Join(temp, "text.md")
		err = os.WriteFile(path, []byte(a.paperTextOf(ctx, answerBefore(in.History))), 0o600)
	case paperWaiting:
		// To ask for it as a document is the yes, as it is for the library.
		if _, err := a.Proposals.Approve(ctx, in.UserID, p.proposal); err != nil {
			text, known := ProposalErrorText(err)
			if !known {
				slog.ErrorContext(ctx, "the new file for a document could not be saved", "proposal_id", p.proposal, "err", err)
			}
			return "", text
		}
		a.DropOtherProposals(ctx, in.UserID, in.SessionID, proposalSaved)
		path, err = a.Papers.Files.PathOfFile(in.UserID, p.name)
	case paperFile:
		path, err = a.Papers.Files.PathOfFile(in.UserID, p.name)
	case paperDocument:
		path, err = a.Papers.Files.PathOfDocument(in.UserID, p.name)
	case paperAttached:
		if userfiles.IsDocument(p.name) {
			path, err = a.Papers.Files.PathOfOriginal(in.UserID, p.id)
			if errors.Is(err, userfiles.ErrNotFound) {
				return "", fmt.Sprintf("От „%s“ е останал само текстът му, не и самият файл. Закачи го пак и ще го направя.", p.name)
			}
			break
		}
		var file attachments.File
		if file, err = attached.Find(ctx, in.UserID, in.SessionID, p.name); err == nil {
			ending := strings.ToLower(filepath.Ext(p.name))
			if ending != ".md" && ending != ".csv" {
				ending = ".txt"
			}
			path = filepath.Join(temp, p.id.String()+ending)
			err = os.WriteFile(path, []byte(file.Content), 0o600)
		}
	}
	if errors.Is(err, userfiles.ErrNotFound) || errors.Is(err, attachments.ErrNotFound) {
		return "", fmt.Sprintf("„%s“ вече го няма.", p.name)
	}
	if err != nil {
		slog.ErrorContext(ctx, "the source of a document could not be read", "err", err)
		return "", paperFailed
	}
	return path, ""
}

var paperLinesSchema = json.RawMessage(`{"type": "object", "properties": {"first": {"type": "integer", "minimum": 1}, "last": {"type": "integer", "minimum": 1}}, ` +
	`"required": ["first", "last"], "additionalProperties": false}`)

const paperLinesPrompt = `Below is a message, the number of each line in brackets before it. The person wants it as a document. Give the first and the last line of what belongs in the document: the plan, the recipe, the list, the letter or the text itself, with its title and all of its parts. ` +
	`Leave out what is only said to the person around it: a greeting, "Ето го плана", an offer or a question at the end, a list of sources. When all of it is the text, give the first and the last line of the message.`

// paperTextOf is the part of an answer that belongs in a document, without what she says around it; all of it when the
// model does not tell.
func (a *Answers) paperTextOf(ctx context.Context, answer string) string {
	lines := strings.Split(answer, "\n")
	var numbered strings.Builder
	full := 0
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			full++
			fmt.Fprintf(&numbered, "[%d] %s\n", i+1, line)
		}
	}
	if full < 3 {
		return answer
	}
	var part struct {
		First int `json:"first"`
		Last  int `json:"last"`
	}
	err := a.askShortly(ctx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleSystem, Content: paperLinesPrompt},
		{Role: openai.ChatMessageRoleUser, Content: numbered.String()},
	}, paperLinesSchema, 40, &part)
	if err != nil || part.First < 1 || part.Last > len(lines) || part.First > part.Last {
		slog.WarnContext(ctx, "the text of a document is the whole answer", "first", part.First, "last", part.Last, "lines", len(lines), "err", err)
		return answer
	}
	return strings.Join(lines[part.First-1:part.Last], "\n")
}

var (
	// onePages is one place of a list of pages, and pageWords what may stand around it: "стр. 1–3" is "1-3".
	onePages  = regexp.MustCompile(`last(?:\s+\d+)?|\d+\s*-\s*(?:\d+|last)?|-\s*\d+|\d+`)
	pageWords = regexp.MustCompile(`^(?:[\s,.]|стр(?:аници|аница)?|pages?)*$`)
	// keepsPages: the message says which pages stay, not only which go.
	keepsPages = regexp.MustCompile(`(?i)(?:^|\P{L})(?:остав\p{L}*|само|извад\p{L}*|отдел\p{L}*|вземи|only|keep|extract)(?:\P{L}|$)`)
	// paperDone is an answer of this file: its words are no text for a document.
	paperDone = regexp.MustCompile(`^(?:✅ Готово: „|✉️ |📎 Пра(?:щам|тих) ти „|📋 Копирах „)`)
	// givesName: the message says what the new document is to be called, "кръсти го Бюджет 2027", "запази го като план.docx".
	givesName = regexp.MustCompile(`(?i)(?:^|\P{L})(?:кръсти|наречи|наречен|(?:с|на)\s+име|името?\s+да|да\s+се\s+казва|named?|call(?:ed)?)(?:\P{L}|$)|[\p{L}\p{N}]\.(?:pdf|docx|odt|rtf)(?:\P{L}|$)`)
	// sizeSaid is "под 5 MB".
	sizeSaid = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(kb|кб|mb|мб|мегабайт\p{L}*)`)
	// restAfterPaper: another request after the one for the document.
	restAfterPaper = regexp.MustCompile(`(?i)(?:[,;.!?]+\s*(?:(?:и|а|после|също)\s+)*|\s(?:и|а)\s+(?:после\s+|също\s+)?)((?:ми\s+)?(?:` + restAsks + `|напомни|запомни)[^\p{L}].*)$`)
)

// choosePages puts in part the pages a message asks for; ok is false when they cannot be told, for a document that is
// said to be changed and is not is worse than a question.
func choosePages(part *paperwork.Part, message string, wish paperWish) (ok bool) {
	var fine [3]bool
	part.Pages, fine[0] = pagesSaid(wish.Keep)
	part.Without, fine[1] = pagesSaid(wish.Without)
	if part.Without != "" && !keepsPages.MatchString(message) {
		// "Махни страница 2" of a document of two pages came with keep "1,3" as well (the live try of 2026-12-31).
		part.Pages, fine[0] = "", true
	}
	fine[2] = true
	if quarters := paperTurns[wish.Turn]; quarters != 0 {
		part.Turn = quarters
		part.Turned, fine[2] = pagesSaid(wish.Turned)
	}
	return fine[0] && fine[1] && fine[2]
}

// pagesSaid is a list of pages as the program reads it, "" for all; ok is false for words that are no pages.
func pagesSaid(said string) (pages string, ok bool) {
	said = strings.ToLower(strings.TrimSpace(strings.NewReplacer("–", "-", "—", "-", ";", ",").Replace(said)))
	if said == "" || said == "all" {
		return "", true
	}
	found := onePages.FindAllString(said, -1)
	if len(found) == 0 || !pageWords.MatchString(onePages.ReplaceAllString(said, "")) {
		return "", false
	}
	for i, one := range found {
		if from, isRange := strings.CutSuffix(one, "last"); isRange && from != "" {
			one = from // "3-last" is "3-"
		}
		if strings.Contains(one, "-") {
			one = strings.ReplaceAll(one, " ", "")
		}
		found[i] = one
	}
	return strings.Join(found, ","), true
}

// smallerThan is the size a document of was bytes is to be made smaller than: the one the message says, else half of what
// it is, and never more than a letter holds.
func smallerThan(message string, was int64) int64 {
	if m := sizeSaid.FindStringSubmatch(message); m != nil {
		if n, err := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64); err == nil && n > 0 {
			if unit := strings.ToLower(m[2]); unit == "kb" || unit == "кб" {
				return int64(n * (1 << 10))
			}
			return int64(n * (1 << 20))
		}
	}
	if half := was / 2; half > 0 && half < mailPictures {
		return half
	}
	return mailPictures
}

// papersTold are the files "ги" means when the answer before names several: the model added a third one with a name like
// theirs, and it would have gone into the letter (2027-01-01). nil when the message names one itself.
func papersTold(message, before string, things []paperSource) []paperSource {
	if !asks.SaysThem(message) {
		return nil
	}
	var told []paperSource
	for _, t := range things {
		switch {
		case t.where == paperText:
		case namedIn(t.name, message):
			return nil
		case strings.Contains(before, "„"+t.name+"“"):
			told = append(told, t)
		}
	}
	return told
}

// paperName is the name of the new document without its ending: the one the message gives, else the one of its source.
func paperName(message string, wish paperWish, picked []paperSource) string {
	name := strings.TrimSpace(wish.Name)
	if userfiles.IsDocument(name) || strings.HasSuffix(strings.ToLower(name), ".md") {
		name = withoutEnding(name)
	}
	if name != "" && (picked[0].where == paperText || givesName.MatchString(message)) {
		return name
	}
	switch {
	case picked[0].where == paperText:
		return ""
	case len(picked) == 1 || picked[1].where == paperText:
		return withoutEnding(picked[0].name)
	case len(picked) == 2:
		return withoutEnding(picked[0].name) + " и " + withoutEnding(picked[1].name)
	}
	return withoutEnding(picked[0].name) + " и още"
}

func withoutEnding(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

const paperFailed = "Не успях да направя документа заради грешка при мен и нищо не е променено. Опитай пак."

// whyNoPaper says why no document was made.
func whyNoPaper(ctx context.Context, err error) string {
	var refusal *paperwork.Refusal
	switch {
	case errors.As(err, &refusal) && refusal.Why == paperwork.WhyPassword:
		return "Документът е с парола и не мога да го отворя. Не ми я пиши тук, защото ще остане в разговора: отвори го в Ивод Офис, запази копие без парола и ми дай копието."
	case errors.As(err, &refusal):
		slog.WarnContext(ctx, "a document was refused", "why", refusal.Why, "message", refusal.Message)
		return "Документът не стана: " + strings.TrimSpace(refusal.Message) + " Нищо не е променено."
	case errors.Is(err, context.DeadlineExceeded):
		return "Документът отне твърде много време и го спрях. Нищо не е променено."
	}
	slog.ErrorContext(ctx, "a document could not be made", "err", err)
	return paperFailed
}

// paperMadeText tells that a document is made: its name, size, place, and what to know about it.
func paperMadeText(name, path string, made paperwork.Made, notes []string) string {
	size := sizeText(made.Bytes)
	switch {
	case made.Pages == 1:
		size = "1 страница, " + size
	case made.Pages > 1:
		size = fmt.Sprintf("%d страници, %s", made.Pages, size)
	}
	return fmt.Sprintf("✅ Готово: „%s“ (%s).\nТук е: %s", name, size, path) + PaperNotes(made, notes)
}

// PaperNotes are the lines on what of the source is not in a new document, after notes; "" for none.
func PaperNotes(made paperwork.Made, notes []string) string {
	if len(made.Lost) > 0 {
		notes = append(notes, "Не се пренесоха: "+strings.Join(made.Lost, ", ")+".")
	}
	if made.WasSigned {
		notes = append(notes, "Цифровият подпис важи само за оригинала, не и за новия файл.")
	}
	if made.Unread > 0 {
		notes = append(notes, fmt.Sprintf("Сканирани страници, чийто текст не се прочете: %d.", made.Unread))
	}
	if len(notes) == 0 {
		return ""
	}
	return "\n\n" + strings.Join(notes, "\n")
}

// sizeNote tells how much smaller a document became.
func sizeNote(was, is, limit int64) string {
	switch {
	case was > 0 && is >= was:
		return fmt.Sprintf("По-малък не става: беше %s. Смаляват се само снимките в него.", sizeText(was))
	case is > limit:
		return fmt.Sprintf("Беше %s; под %s не успях да го сваля.", sizeText(was), sizeText(limit))
	case was > 0:
		return fmt.Sprintf("Беше %s.", sizeText(was))
	}
	return ""
}

// sizeText is a size as it is said: "340 KB", "1,2 MB".
func sizeText(n int64) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", max(1, n>>10))
	}
	return strings.Replace(fmt.Sprintf("%.1f MB", float64(n)/(1<<20)), ".", ",", 1)
}

// pasteHow is how a copied file is pasted.
const pasteHow = "натисни Ctrl+V или десен бутон → „Поставяне“"

// forClipboard are the paths of files as they go to the clipboard, under the names the person knows.
func (a *Answers) forClipboard(ctx context.Context, userID uuid.UUID, files []ChatPaper) []string {
	named, paths := make([]userfiles.Named, len(files)), make([]string, len(files))
	for i, f := range files {
		named[i], paths[i] = userfiles.Named(f), f.Path
	}
	fine, err := a.Papers.Files.ForPasting(userID, named)
	if err != nil {
		slog.WarnContext(ctx, "the files for the clipboard keep the names they are stored under", "err", err)
		return paths
	}
	return fine
}

// copyPapers puts the files in the clipboard of the computer.
func (a *Answers) copyPapers(ctx context.Context, userID uuid.UUID, files []ChatPaper) string {
	names, paths := make([]string, len(files)), a.forClipboard(ctx, userID, files)
	for i, f := range files {
		names[i] = "„" + f.Name + "“"
	}
	made, err := a.Papers.Maker.Copy(ctx, paths)
	if err != nil || !made.Copied {
		metrics.UserFileOps.WithLabelValues("copy", "refused").Inc()
		slog.WarnContext(ctx, "files could not be copied", "err", err)
		return "⚠️ Не успях да копирам " + strings.Join(names, ", ") + ": може друга програма да държи клипборда. Кажи ми да опитам пак или вземи оттук:\n" + strings.Join(paths, "\n")
	}
	metrics.UserFileOps.WithLabelValues("copy", "copied").Inc()
	return "📋 Копирах " + strings.Join(names, ", ") + " на компютъра. Отиди където искаш и " + pasteHow + "."
}

// mailPapers shows a letter with the files for a yes, when she can send one herself; else, and for way.open, it opens one in the browser
// and tells what is left to the person.
func (a *Answers) mailPapers(ctx context.Context, in Input, files []ChatPaper, way paperWay) string {
	if a.Letters != nil && !way.open {
		return a.proposeLetter(ctx, in, files, way.words)
	}
	address := asks.MailAddresses(in.Message)
	shown := ""
	if address == "" {
		if address = a.addressOfWaiting(ctx, in); address != "" {
			shown = "\nТекстът на писмото не се пренася: копирай го от съобщението ми горе."
		}
	}
	names, paths := make([]string, len(files)), a.forClipboard(ctx, in.UserID, files)
	for i, f := range files {
		names[i] = "„" + f.Name + "“"
	}
	several := len(files) > 1
	made, err := a.Papers.Maker.Mail(ctx, paths, address, mailSubject(files))
	if err != nil {
		metrics.UserFileOps.WithLabelValues("mail", "refused").Inc()
		slog.ErrorContext(ctx, "a letter could not be opened", "err", err)
		if several {
			return "Писмото не успях да отворя. Файловете са тук и можеш да ги закачиш сам:\n" + strings.Join(paths, "\n")
		}
		return "Писмото не успях да отворя. Файлът е тук и можеш да го закачиш сам: " + paths[0]
	}
	metrics.UserFileOps.WithLabelValues("mail", "opened").Inc()
	text := "✉️ Отворих ново писмо в Gmail в браузъра на компютъра, до " + address + "."
	if address == "" {
		text = "✉️ Отворих ново писмо в Gmail в браузъра на компютъра. До кого е, попълни ти."
	}
	switch {
	case made.Copied && several:
		text += " Копирани са " + strings.Join(names, ", ") + ": щракни в текста на писмото, " + pasteHow + " и после „Изпрати“."
	case made.Copied:
		text += " " + names[0] + " е копиран: щракни в текста на писмото, " + pasteHow + " и после „Изпрати“."
	case several:
		text += " Не успях да копирам файловете, затова ги закачи с кламера и натисни „Изпрати“. Те са тук:\n" + strings.Join(paths, "\n")
	default:
		text += " Не успях да копирам файла, затова го закачи с кламера и натисни „Изпрати“. Той е тук: " + paths[0]
	}
	text += shown
	if made.Bytes > mailHolds && several {
		text += fmt.Sprintf("\nОбщо са %s, а в писмо влизат до 25 MB. Прати ги в отделни писма.", sizeText(made.Bytes))
	} else if made.Bytes > mailHolds {
		text += fmt.Sprintf("\nФайлът е %s, а в писмо влизат до 25 MB. Кажи „смали го“ и ще пробвам да го сваля.", sizeText(made.Bytes))
	}
	return text
}

// mailSubject is the subject of a letter with the files: their names without the endings, each once.
func mailSubject(files []ChatPaper) string {
	var names []string
	for _, f := range files {
		if name := withoutEnding(f.Name); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) > 2 {
		return names[0] + " и още"
	}
	return strings.Join(names, " и ")
}

// noSuchPaper says that the document is not there, and how one gets here.
func (a *Answers) noSuchPaper(userID uuid.UUID, things []paperSource) string {
	var names []string
	for _, t := range things {
		if t.where != paperText && len(names) < librarySaveShown {
			names = append(names, "• "+t.name)
		}
	}
	text := "Не намирам такъв документ при мен."
	if len(names) > 0 {
		text += " Виждам тези:\n" + strings.Join(names, "\n")
	}
	return text + "\n\nЗакачи го в разговора или го сложи в папката " + a.Papers.Files.DocumentsPath(userID) + " и ми кажи пак."
}

// besidesPaperNote names what else a message asks for.
func besidesPaperNote(message string) string {
	m := restAfterPaper.FindStringSubmatch(message)
	if m == nil {
		return ""
	}
	rest := strings.Trim(strings.Join(strings.Fields(m[1]), " "), " ,;.!?")
	if len(strings.Fields(rest)) < restMinWords {
		return ""
	}
	return "\n\n(Тук гледам само документа. Другото — „" + rest + "“ — ми го прати отделно и ще го направя.)"
}
