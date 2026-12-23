package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/metrics"
)

// "За всяка книга по философия ми направи кратко резюме в отделен файл" (P179, 2026-12-22): the task of
// the server was only over the documents added in the conversation, and left to its own plan the model
// stopped after one or two books with no file made, 3 of 3. The code reads which books are meant as it
// reads "имаш ли книги по философия?" (library_books.go), names them and asks; the yes starts the same
// walk as for the added documents.

// eachBook: "за всяка книга по философия", "за всички книги на Фройд", "for each book ...": what follows
// says which.
var eachBook = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:всяка|всички|всичките|всяка\s+една|всяка\s+от|всички\s+от|each|every|all)\s+(?:(?:мои|моите|от|the|my)\s+)*` +
	`(?:книга|книги|книгите|book|books)(?:\s+ми)?(?:[^\p{L}]+(.*))?$`)

// afterBooks is where the words that say which books end and those of the work begin.
var afterBooks = regexp.MustCompile(`(?i)[,.;:!?\n]|(?:^|[^\p{L}])(?:ми|ти|да|в|във|с|със|направ\p{L}*|създа\p{L}*|напиш\p{L}*|напрай|запиш\p{L}*|запаз\p{L}*|изготв\p{L}*|подготв\p{L}*|` +
	`извлеч\p{L}*|обобщ\p{L}*|резюм\p{L}*|make|write|create|save|in|into|with)(?:[^\p{L}]|$)`)

// whichBooks are the words of a message that say which books a task is over; ok is false when it is not
// over every book of some kind.
func whichBooks(message string) (words string, ok bool) {
	m := eachBook.FindStringSubmatch(strings.TrimSpace(message))
	if m == nil {
		return "", false
	}
	rest := m[1]
	if at := afterBooks.FindStringIndex(rest); at != nil {
		rest = rest[:at[0]]
	}
	return strings.Join(strings.Fields(rest), " "), true
}

// libraryTaskAnswer is the answer of the code to a task over the books of a category, a language or an
// author: the proposal, or why there is none; "" when the message is no such task.
func (a *Answers) libraryTaskAnswer(ctx context.Context, userID uuid.UUID, session, message string) string {
	if a.RunPlans == nil || a.Retrieval == nil {
		return ""
	}
	kind := taskRunKind(message)
	if kind != taskrun.KindKeyFacts && kind != taskrun.KindSummary {
		return ""
	}
	words, ok := whichBooks(message)
	if !ok || libraryAdded.MatchString(message) {
		return ""
	}
	files, err := a.Retrieval.Library(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the library for a task over its books; the model answers", "err", err)
		return ""
	}
	books, which := booksOfTask(files, words)
	if len(books) == 0 {
		metrics.TaskRuns.WithLabelValues(kind, "no_documents").Inc()
		return noBooksOfTask(words, len(files))
	}
	left := a.withoutFileYet(userID, kind, books)
	if len(left) == 0 {
		return fmt.Sprintf("За всяка от книгите %s (%d) вече има такъв файл в папката ми. Ако искаш някой наново, изтрий го (кошчето до него) и ми кажи пак.", which, len(books))
	}
	var steps []taskplan.Step
	for _, f := range left {
		if len(steps) == taskplan.MaxSteps {
			break
		}
		steps = append(steps, taskplan.Step{ID: len(steps) + 1, Text: f.Name, Title: bookFileTitle(f), Ref: f.ID.String(), Status: taskplan.StepPending})
	}
	if _, err := a.RunPlans.Propose(ctx, userID, session, kind, libraryTaskGoal(kind, len(steps), which), steps); err != nil {
		slog.WarnContext(ctx, "could not store the proposed task over the books; the model answers", "err", err)
		return ""
	}
	metrics.TaskRuns.WithLabelValues(kind, "proposed").Inc()
	a.DropOtherProposals(ctx, userID, session, ProposalTask)
	return libraryTaskText(kind, which, left, len(steps), len(books)-len(left))
}

// libraryAdded: the documents added in the conversation are the task of task_run.go.
var libraryAdded = regexp.MustCompile(`(?i)(?:добавен|току-що|\badded\b)`)

// booksOfTask are the books the words name - "по философия", "на немски", "на Фройд" - and how the
// answer calls them; none when the words name no shelf, language or author, or name nothing.
func booksOfTask(files []retrieval.NamedFile, words string) (books []retrieval.NamedFile, which string) {
	ask, ok := readBooksAsked(files, "имаш ли книги "+words)
	if !ok { // with no shelf, language or author in the words too
		return nil, ""
	}
	if len(ask.named) > 0 {
		return ask.named, words
	}
	for _, f := range files {
		if asked(ask.categories, f.Category) && asked(ask.languages, f.Language) {
			books = append(books, f)
		}
	}
	return books, whichOnes(ask)
}

// noBooksOfTask says why there is no task: every book of the library is too many, or the words name no
// shelf.
func noBooksOfTask(words string, all int) string {
	const how = "Кажи ми кои: по категория („за всяка книга по философия …“), по автор („… на Фройд“) или по език („… на немски“). " +
		"Категориите са: програмиране, медицина, икономика, литература, психология, философия, история и самопомощ."
	if words == "" {
		return fmt.Sprintf("В библиотеката има %d книги и документа — за всички наведнъж е много. ", all) + how + " Нищо не съм започнала."
	}
	return fmt.Sprintf("Не намирам в библиотеката книги „%s“, затова нищо не съм започнала. ", words) + how
}

// withoutFileYet are the books that have no file of this kind in the folder: a second "за всяка книга по
// програмиране" goes on with the next ones.
func (a *Answers) withoutFileYet(userID uuid.UUID, kind string, books []retrieval.NamedFile) []retrieval.NamedFile {
	lister, ok := a.Tools.(folderLister)
	if !ok {
		return books
	}
	files, err := lister.FolderFiles(userID)
	if err != nil {
		return books
	}
	there := map[string]bool{}
	for _, f := range files {
		there[strings.ToLower(f.Name)] = true
	}
	var left []retrieval.NamedFile
	for _, b := range books {
		if !there[strings.ToLower(taskrun.FileFor(kind, bookFileTitle(b)))] {
			left = append(left, b)
		}
	}
	return left
}

// bookFileTitle is the name the file of a book gets: its title in Bulgarian when it has one, so that the
// person finds it in the folder.
func bookFileTitle(f retrieval.NamedFile) string {
	title := f.Title
	if f.TitleBG != "" {
		title = f.TitleBG
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(title, ".", " ")), " ")
}

// libraryTaskGoal is the goal of the plan, the way the report and the status answer name it.
func libraryTaskGoal(kind string, n int, which string) string {
	if kind == taskrun.KindSummary {
		return fmt.Sprintf("резюме на %d %s %s", n, plural(n, "книга", "книги"), which)
	}
	return fmt.Sprintf("ключовите факти на %d %s %s", n, plural(n, "книга", "книги"), which)
}

// libraryTaskText is the question before the start.
func libraryTaskText(kind, which string, books []retrieval.NamedFile, steps, made int) string {
	noun, suffix := "файл с ключовите факти", "ключови факти"
	if kind == taskrun.KindSummary {
		noun, suffix = "файл с резюме", "резюме"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Мога да направя отделен %s за %d %s %s:\n", noun, steps, plural(steps, "книга", "книги"), which)
	for _, f := range books[:steps] {
		b.WriteString("• " + f.Book() + "\n")
	}
	if len(books) > steps {
		fmt.Fprintf(&b, "(Наведнъж правя до %d; останалите %d — когато ми кажеш същото пак.)\n", steps, len(books)-steps)
	}
	if made > 0 {
		fmt.Fprintf(&b, "(Пропускам %d — за тях такъв файл вече има.)\n", made)
	}
	fmt.Fprintf(&b, "\nВсеки файл е „<заглавие> - %s.md“ и е писан по началото на книгата, края ѝ и най-важните откъси, не по целия текст; "+
		"числата се проверяват срещу тях. За цяла книга, част по част: „обобщи книгата <име>“. "+
		"Ще отнеме около %s и върви на заден план; нищо в папката не се заменя.\n\nДа започна ли?", suffix, estimate(steps))
	return b.String()
}
