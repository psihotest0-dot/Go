package codeanswers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/textutil"
	"go-monolith/internal/userfiles"
	"go-monolith/metrics"
)

// "Запази го в библиотеката" for a file of the assistant's folder (P190, 2026-12-23). The two stores are
// apart - the folder she writes in, the library that is not touched again - and only a button of the app
// carried a file from the one into the other. Asked for it in the chat she had no tool, and said it was
// done: "добавям „Кекс на баба“ към библиотеката ти", "Сега файлът е в библиотеката ти", and once
// "това е доста смела идея – да превърнем финансовия план в нещо философско". 0 of 4 were done.
//
// A gate of words (asks.FileIntoLibrary) lets few messages through; the local model picks the files that
// are meant, by their numbers, or none; the code puts them in, by the road of the button, and says what
// came of it. A new file that still waits for a yes is one of the files: to ask for it in the library is
// the yes. An attached text goes in too; of an attached PDF or photo only its text is kept here, so the
// person is told where the file itself is uploaded.
//
// When none of the files is meant, the model says what is: a book without a link ("Ще го направя веднага"
// was the answer for "Добави „Дон Кихот“ в библиотеката") or a file that is not there get the plain truth.
// What else the message asks for is named under the answer: "… и ми напомни утре в 9 да я прочета" was
// lost without a word.

const (
	// librarySaveMaxRunes: a longer message asks for more than this.
	librarySaveMaxRunes = 200
	// librarySaveMaxFiles bounds the files the model picks from, the newest first.
	librarySaveMaxFiles = 40
	// librarySaveAtOnce bounds the files of one message.
	librarySaveAtOnce  = 10
	librarySaveTimeout = 25 * time.Second
	// librarySaveBefore is how much of the answer before the message the model reads.
	librarySaveBefore = 700
	// librarySaveShown is how many files are named when the one he asks for is not there.
	librarySaveShown = 8
)

// libraryKeeper puts texts into the library (DefaultToolRegistry with the file tools).
type libraryKeeper interface {
	CanFillLibrary() bool
	FileToLibrary(ctx context.Context, userID uuid.UUID, name string) (api.AddedFile, error)
	TextToLibrary(ctx context.Context, userID uuid.UUID, name, text string) (api.AddedFile, error)
}

// attachedFiles are the files attached to a conversation (attachments.Service).
type attachedFiles interface {
	List(ctx context.Context, userID uuid.UUID, sessionID string) ([]attachments.Info, error)
	Find(ctx context.Context, userID uuid.UUID, sessionID, name string) (attachments.File, error)
}

// savable is a file the person may mean.
type savable struct {
	name string
	// proposal is the number of the new file that waits for a yes, 0 for none.
	proposal int64
	// attached: the file is attached to the conversation, not in the folder.
	attached bool
}

// howIntoLibraryText answers "как да сложа твой файл в библиотеката?".
const howIntoLibraryText = "Файл от моята папка влиза в библиотеката по два начина:\n" +
	"• кажи ми „запази <името> в библиотеката“;\n" +
	"• или натисни копчето „Запази в библиотеката“ до файла в таб „Файлове на Лили“.\n\n" +
	"Твой файл се качва от таб „Файлове“, а документ от интернет – с „Добави в библиотеката: <линк>“."

// originalKinds are the attached files of which only the text is kept.
var originalKinds = regexp.MustCompile(`(?i)\.(?:pdf|epub|docx?|odt|jpe?g|png|webp|heic|gif|bmp|tiff?)$`)

// librarySaveAnswer puts the files a message asks for into the library; "" when it asks for none.
func (a *Answers) librarySaveAnswer(ctx context.Context, in Input) string {
	if a.Attachments == nil {
		return a.librarySave(ctx, in, nil)
	}
	return a.librarySave(ctx, in, a.Attachments)
}

// librarySave puts the files the message asks for, attached or of her folder, into the library, or says how
// it is done; "" leaves the message to the model.
func (a *Answers) librarySave(ctx context.Context, in Input, attached attachedFiles) string {
	message := strings.TrimSpace(in.Message)
	if message == "" || utf8.RuneCountInString(message) > librarySaveMaxRunes || a.LLM == nil {
		return ""
	}
	keeper, ok := a.Tools.(libraryKeeper)
	if !ok || !keeper.CanFillLibrary() {
		return ""
	}
	if asks.HowIntoLibrary(message) {
		return howIntoLibraryText
	}
	if !asks.FileIntoLibrary(message) || asks.ToMakeFirst(message) {
		return ""
	}
	files := a.savables(ctx, in, attached)
	picked, other, err := a.pickForLibrary(ctx, message, answerBefore(in.History), files)
	if err != nil {
		slog.WarnContext(ctx, "could not tell which file goes into the library; the model answers", "err", err)
		return ""
	}
	if len(picked) == 0 {
		metrics.LibraryAdd.WithLabelValues("folder_not_meant").Inc()
		if text := notForLibrary(other, files); text != "" {
			return text + besidesLibraryNote(message)
		}
		return ""
	}
	a.say(ctx, "Слагам в библиотеката…")
	lines := make([]string, len(picked))
	for i, f := range picked {
		lines[i] = a.fileIntoLibrary(ctx, in, keeper, attached, f)
	}
	return strings.Join(lines, "\n\n") + besidesLibraryNote(message)
}

// What a message asks to be put into the library when it is none of the files (librarySaveSchema).
const (
	otherBook = "book"
	otherFile = "file"
)

// noBookText answers a request for a book that came without a link.
const noBookText = "Нямам файла на книгата, а само по име не мога да я сложа в библиотеката. Прати ми линк към нея (PDF или EPUB) " +
	"с „добави в библиотеката“ или я качи от таб „Файлове“."

// notForLibrary says why nothing went into the library; "" leaves the message to the model.
func notForLibrary(other string, files []savable) string {
	switch other {
	case otherBook:
		return noBookText
	case otherFile:
		var names []string
		for _, f := range files {
			if !f.attached && f.proposal == 0 && len(names) < librarySaveShown {
				names = append(names, "• "+f.name)
			}
		}
		if len(names) == 0 {
			return "Няма какво да сложа в библиотеката: папката ми е празна. Твой файл се качва от таб „Файлове“."
		}
		return "Нямам такъв файл в папката си, затова не сложих нищо в библиотеката. Последните файлове там са:\n" + strings.Join(names, "\n") +
			"\n\nАко файлът е твой, качи го от таб „Файлове“."
	}
	return ""
}

// savables are the files the person may mean: the one that waits for a yes, the folder's (the newest
// first), the attached ones.
func (a *Answers) savables(ctx context.Context, in Input, attached attachedFiles) []savable {
	var out []savable
	if a.Proposals != nil {
		if id, several, ok := confirmAsked(in.History); ok && !several {
			pending, err := a.Proposals.Pending(ctx, in.UserID)
			if err != nil {
				slog.WarnContext(ctx, "could not read the waiting proposals for the library", "err", err)
			}
			for _, p := range pending {
				if p.ID == id && p.FileName != "" {
					out = append(out, savable{name: p.FileName, proposal: id})
				}
			}
		}
	}
	if lister, ok := a.Tools.(filesLister); ok {
		files, err := lister.ListUserFiles(in.UserID)
		if err != nil {
			slog.WarnContext(ctx, "could not list the folder for the library", "err", err)
		}
		files = slices.Clone(files)
		slices.SortStableFunc(files, func(x, y userfiles.Info) int { return y.Modified.Compare(x.Modified) })
		for _, f := range files {
			if len(out) == 0 || out[0].name != f.Name { // the waiting change of a file that is there is the first
				out = append(out, savable{name: f.Name})
			}
		}
	}
	out = out[:min(len(out), librarySaveMaxFiles)]
	if attached != nil {
		list, err := attached.List(ctx, in.UserID, in.SessionID)
		if err != nil {
			slog.WarnContext(ctx, "could not list the attached files for the library", "err", err)
		}
		for _, f := range list {
			out = append(out, savable{name: f.Name, attached: true})
		}
	}
	return out
}

// answerBefore is the answer the message follows, "" for none.
func answerBefore(history []openai.ChatCompletionMessage) string {
	for i := len(history) - 2; i >= 0; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			return strings.TrimSpace(WithoutConfirmLine(history[i].Content))
		}
	}
	return ""
}

// The numbers of the files are asked for as a text: a list with a bound was filled up to it by the model.
var librarySaveSchema = json.RawMessage(`{"type": "object", "properties": {"files": {"type": "string", "maxLength": 40}, ` +
	`"other": {"type": "string", "enum": ["no", "book", "file", "words"]}}, "required": ["files", "other"], "additionalProperties": false}`)

const librarySavePrompt = `The assistant keeps files of its own in a folder. The person can have a copy of such a file put into the library, where the person's books are. Read the last message of the person and tell which of the files below it asks to be put into the library.

Files:
%s
Answer with "files": the numbers of the files the message asks to be put into the library, separated by commas, or "0" for none.
- The name of a file may be said shorter or in another form: "бюджета" is "бюджет 2026.csv", "рецептата за супа" is "супа.md".
- "го", "я", "това", "файла" without a name is the file the answer before the message is about.
- "0" when the message asks for something that is none of these files: a book, an article, a link, a page, a photo, the words of the answer itself, or a file with a name that is not in the list.
- "0" when the message is no request to put a file into the library: a question, a story, a note or a reminder about a library in the town, a request to compare a file with the books or to look for something in the library.
Then answer with "other": what the message asks to be put into the library when "files" is "0".
- "book": a book, by its title or its subject ("Добави „Под игото“ в библиотеката").
- "file": one certain file, note, list or report that is not among the files above.
- "words": the words of the answer before the message: a recipe, a list, an explanation, an article it read.
- "no": the message is no request to put something into the library, or "files" is not "0".`

var wholeNumber = regexp.MustCompile(`\d+`)

// pickForLibrary asks the local model which of the files a message wants in the library and, when it is
// none of them, what else (otherBook, otherFile).
func (a *Answers) pickForLibrary(ctx context.Context, message, before string, files []savable) ([]savable, string, error) {
	var list strings.Builder
	for i, f := range files {
		where := ""
		switch {
		case f.proposal != 0:
			where = " (new, from the answer before the message)"
		case f.attached:
			where = " (attached to the conversation by the person)"
		}
		fmt.Fprintf(&list, "%d. %s%s\n", i+1, f.name, where)
	}
	if len(files) == 0 {
		list.WriteString("(none)\n")
	}
	messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: fmt.Sprintf(librarySavePrompt, list.String())}}
	if before != "" {
		messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: textutil.Fit(before, librarySaveBefore)})
	}
	messages = append(messages, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: message})
	reqCtx, cancel := context.WithTimeout(ctx, librarySaveTimeout)
	defer cancel()
	resp, err := a.LLM.ChatWithJSONSchema(reqCtx, openai.ChatCompletionRequest{
		Messages: messages,
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   60,
		Temperature: 0.1,
	}, librarySaveSchema)
	if err != nil {
		return nil, "", err
	}
	if len(resp.Choices) == 0 {
		return nil, "", errors.New("the model gave no answer")
	}
	var answer struct {
		Files string `json:"files"`
		Other string `json:"other"`
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	if err := json.Unmarshal([]byte(content), &answer); err != nil {
		return nil, "", fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	var out []savable
	for _, number := range wholeNumber.FindAllString(answer.Files, -1) {
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 || n > len(files) || slices.Contains(out, files[n-1]) || len(out) == librarySaveAtOnce {
			continue
		}
		out = append(out, files[n-1])
	}
	return out, answer.Other, nil
}

var (
	// restAfterLibrary: another request after the one for the library, "… и ми напомни утре в 9".
	restAfterLibrary = regexp.MustCompile(`(?i)(?:библиотек\p{L}*|книгите)[^,;.!?]{0,30}?(?:[,;.!?]+\s*(?:(?:и|а|после|също)\s+)*|\s+(?:и|а)\s+(?:после\s+|също\s+)?)((?:ми\s+)?(?:` +
		restAsks + `|напомни|запомни|запиши|направи|прати|изпрати|добави)[^\p{L}].*)$`)
	// restBeforeLibrary: it stands before it, "Напомни ми утре в 9 да звънна и сложи бележката в библиотеката".
	restBeforeLibrary = regexp.MustCompile(`(?i)^\s*((?:` + restAsks + `|напомни|запомни|прати|изпрати)[^\p{L}].*?)(?:[\s,;.!?]+(?:и|а|после|също))+\s+(?:(?:я|го|ги)\s+)?(?:сложи|запази|запиши|добави|качи|постави|прибави)[^\p{L}].*библиотек`)
)

// besidesLibrary is what a message asks for besides the library, "" when nothing.
func besidesLibrary(message string) string {
	for _, re := range []*regexp.Regexp{restBeforeLibrary, restAfterLibrary} {
		if m := re.FindStringSubmatch(message); m != nil {
			if rest := strings.Trim(strings.Join(strings.Fields(m[1]), " "), " ,;.!?"); len(strings.Fields(rest)) >= restMinWords {
				return rest
			}
		}
	}
	return ""
}

func besidesLibraryNote(message string) string {
	rest := besidesLibrary(message)
	if rest == "" {
		return ""
	}
	return "\n\n(Тук гледам само библиотеката. Другото — „" + rest + "“ — ми го прати отделно и ще го направя.)"
}

// fileIntoLibrary puts one file into the library and says what came of it.
func (a *Answers) fileIntoLibrary(ctx context.Context, in Input, keeper libraryKeeper, attached attachedFiles, f savable) string {
	if f.attached && originalKinds.MatchString(f.name) {
		metrics.LibraryAdd.WithLabelValues("folder_original").Inc()
		return fmt.Sprintf("„%s“ е само закачен за този разговор и пазя текста му, не самия файл. За библиотеката го качи от таб „Файлове“ – оттам влиза целият, с главите и страниците.", f.name)
	}
	var added api.AddedFile
	var err error
	saved := ""
	switch {
	case f.attached:
		file, findErr := attached.Find(ctx, in.UserID, in.SessionID, f.name)
		if err = findErr; err == nil {
			added, err = keeper.TextToLibrary(ctx, in.UserID, f.name, file.Content)
		}
	default:
		if f.proposal != 0 {
			if _, approveErr := a.Proposals.Approve(ctx, in.UserID, f.proposal); approveErr != nil {
				text, known := ProposalErrorText(approveErr)
				if !known {
					slog.ErrorContext(ctx, "the new file for the library could not be saved", "proposal_id", f.proposal, "err", approveErr)
				}
				return text
			}
			a.DropOtherProposals(ctx, in.UserID, in.SessionID, proposalSaved)
			saved = fmt.Sprintf("Записах „%s“ в папката си. ", f.name)
		}
		added, err = keeper.FileToLibrary(ctx, in.UserID, f.name)
	}
	if err != nil {
		metrics.LibraryAdd.WithLabelValues("folder_error").Inc()
		why := "грешка на сървъра"
		switch {
		case errors.Is(err, api.ErrAddTooLarge):
			why = "файлът е по-голям от позволеното"
		case errors.Is(err, api.ErrAddEmpty):
			why = "файлът е празен"
		case errors.Is(err, userfiles.ErrNotFound):
			why = "няма го вече в папката"
		default:
			slog.ErrorContext(ctx, "a file could not be put into the library", "err", err)
		}
		return saved + fmt.Sprintf("Не успях да сложа „%s“ в библиотеката: %s.", f.name, why)
	}
	if added.Duplicate {
		metrics.LibraryAdd.WithLabelValues("folder_duplicate").Inc()
		if added.Name != f.name {
			return saved + fmt.Sprintf("Библиотеката вече има същия текст под името „%s“ – не го добавям втори път.", added.Name)
		}
		return saved + fmt.Sprintf("„%s“ вече е в библиотеката, със същия текст.", f.name)
	}
	metrics.LibraryAdd.WithLabelValues("folder_queued").Inc()
	text := saved + fmt.Sprintf("✅ „%s“ е в библиотеката – обработва се и след минута-две можеш да питаш за него.", cmp.Or(added.Name, f.name))
	if added.Earlier != "" {
		text += fmt.Sprintf(" Там има и по-стар „%s“ с друг текст, затова сложих датата в името. Ако старият не ти трябва, изтрий го от таб „Файлове“.", added.Earlier)
	} else if !f.attached && path.Ext(f.name) != "" {
		text += " Файлът остава и в папката ми; ако го променим, кажи ми пак да го запазя."
	}
	return text
}
