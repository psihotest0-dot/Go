package agent

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/bookcard"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// listDocumentsTool names the tool that tells the model which books and files the
// library holds. The model cannot know that from the passages: the name of a book
// is rarely written in its text, so a search for "Принципи на психологията" finds
// the other book with "Принципи" in its text, while the file of the book is
// "the principlesof Psychology.epub".
const listDocumentsTool = "list_documents"

const (
	// maxListedRunes bounds the names of the list, which the model reads in full. The 217 files of
	// 2026-12-22 are about 9 000 runes (4 000 tokens); this is a library four times as big.
	maxListedRunes = 40_000
	// maxLibraryQuestionRunes: a long message is a story or a task, not the
	// question "do you have this book".
	maxLibraryQuestionRunes = 200
)

func libraryToolDefinition() openai.Tool {
	return openai.Tool{
		Type: openai.ToolTypeFunction,
		Function: &openai.FunctionDefinition{
			Name: listDocumentsTool,
			Description: "List all the books and files in the user's library: title, author, category and language of each. Use it to check whether a book or file exists, or to say what the library contains. " +
				"It does not list the notes and files you saved for the user in their own folder: for those use the files tool.",
			Parameters: map[string]interface{}{
				"type":       "object",
				"properties": map[string]interface{}{},
			},
		},
	}
}

var (
	// libraryAsking: the words of "do you have / may you read ..." in Bulgarian and
	// English, and the questions "which / what / how many books". \b does not know
	// Cyrillic, so a word is bounded by anything that is not a letter.
	libraryAsking = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`имаш|имате|имаме|има\s+ли|разполагаш|разполагате|достъп\s+до|налични|налична|налично|` +
		`притежаваш|качил[аи]?|качих|прочел[аи]?\s+ли|` +
		`(?:кои|какви|колко)\s+(?:книг|книж)|` +
		`do\s+you\s+have|have\s+you\s+got|do\s+you\s+own|access\s+to|which\s+books|what\s+books` +
		`)`)

	// libraryObject: a book, a volume, a file, a document or the library itself.
	// "том" must be a whole word (not "атом", "томат").
	libraryObject = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`книг|книж|том(?:а|ове|овете|ът)?(?:[^\p{L}]|$)|файл|документ|библиотек|epub|pdf|book|file|document|librar` +
		`)`)

	// libraryFolder: a folder, notes and what was saved are the assistant's own files for
	// the user (plan item P44), not the library of books. "Какви файлове имаш в папката?"
	// and "Какво имаш записано във файлове за мен?" are about those, and the list of the
	// library would answer "няма файлове" to them (found in the live acceptance). A book
	// or the library named in the same message keeps it a question about the library:
	// "има ли в папката с книги книга за готвене".
	libraryFolder = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:папк|folder|записал|записан|запазил|запазен|бележк|notes?(?:[^\p{L}]|$)|saved)`)
	libraryBooks  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:книг|книж|библиотек|book|librar)`)
)

var (
	// bookWhether: "имаш ли книга на Сенека", "има ли в библиотеката роман за…": is the book there.
	bookWhether = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имаш|имате|имам|имаме|има|разполагаш|разполагате|притежаваш)\s+ли\s+` +
		`(?:(?:и|още|друг[аи]|някак\p{L}+|някоя|някои|изобщо|в\s+(?:библиотеката|базата)(?:\s+(?:си|ти|ни|ми))?)\s+){0,3}(?:книг|книж|роман)|` +
		`(?:^|[^\p{L}])do\s+(?:you|we|i)\s+have\s+(?:the\s+|a\s+|any\s+)?(?:book|novel)`)
	// booksWhich: "какви книги имаш за…", "кои от книгите са на български", "кои книги на Фройд имаме".
	booksWhich = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:кои|какви|колко|which|what|how\s+many)\s+(?:от\s+|of\s+)?(?:\p{L}+\s+){0,2}(?:книг|книж|роман|books?|novels?)`)
	// booksHeld: such a question is about what is there, not advice what to read.
	booksHeld = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:имаш|имате|имам|имаме|има|разполагаш|разполагате|притежаваш|библиотек\p{L}*|` +
		`са\s+на\s+(?:български|английски|немски|руски|френски)|do\s+(?:you|we|i)\s+have|library|are\s+in\s+\p{L}+)(?:[^\p{L}]|$)`)
)

// somethingToRead: "коя от тях да прочета първо", "какво да прочета за инвестиране", "препоръчай ми книга".
var somethingToRead = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
	`(?:кой|коя|кои|какво|какви|каква)\s+(?:\p{L}+\s+){0,3}да\s+(?:прочета|чета|зачета|почна\s+да\s+чета)|` +
	`(?:препоръч|предлож|посъветв)\p{L}*\s+(?:\p{L}+\s+){0,3}(?:книг\p{L}*|книж\p{L}*|роман\p{L}*|четиво|за\s+четене)|` +
	`what\s+(?:should|to)\s+(?:i\s+)?read|recommend\s+(?:me\s+)?(?:a|some)\s+(?:books?|novels?)` +
	`)(?:[^\p{L}]|$)`)

// readingOfFile: "кои редове да прочета от файла" is not about a book.
var readingOfFile = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:файл|линк|страниц|сайт|статия|статии|новин|писмо|имейл|редове|file|link|page|article|news)`)

// asksWhatToRead tells whether a message asks for a book to read: the list answers it. The help of the
// books in a conversation (books_lift.go) asks the model not to name a book, and "Коя от тях да
// прочета първо?" got advice with no title 2 times of 3 (2026-12-22).
func asksWhatToRead(message string) bool {
	message = strings.TrimSpace(message)
	return utf8.RuneCountInString(message) <= maxLibraryQuestionRunes && somethingToRead.MatchString(message) && !readingOfFile.MatchString(message)
}

// whatToReadNote is added to the list when a book to read is asked for.
const whatToReadNote = " He asks what to read: name one book of this list, or two, and say in a sentence why it fits him; do not ask him to choose by himself."

// asksForBooks tells whether a message asks which books are there, or whether a book is: the list
// answers it, not the passages. The local model that chooses the road (route_by_model.go) sent
// "Имаш ли книга на Уилям Джеймс?" to the passages, which do not say who wrote the book, and the
// answer was "няма" (2026-12-22). A subject asked in the books ("имаш ли в книгите нещо за съня") is
// not such a question.
func asksForBooks(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxLibraryQuestionRunes {
		return false
	}
	return bookWhether.MatchString(message) || booksWhich.MatchString(message) && booksHeld.MatchString(message)
}

// asksAboutLibrary tells whether a message asks if the library has a book or a
// file, or what it holds. It is a plain filter, not a judgement: a message with
// both a word of asking and a word for a book or a file ("имаш ли идея как да
// подредя файловете в проекта") is a false alarm, and that costs one list of the
// files (about 2 000 tokens) and one more round. A miss costs more: the model
// answers "Не разполагам с книгата" from nothing, as it did for "имаш ли достъп до
// книгата принципи на психологията".
func asksAboutLibrary(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > maxLibraryQuestionRunes {
		return false
	}
	if libraryFolder.MatchString(message) && !libraryBooks.MatchString(message) {
		return false
	}
	if !libraryAsking.MatchString(message) {
		return false
	}
	// "Мека проверим медицината - какви данни имаш" (2026-11-30, answered with no tool): data with
	// no subject is what the library holds; with one ("… данни за синузит") the books are searched
	// (asksForDataOn). Not about the two who talk ("какви данни имаш за мен").
	dataOfLibrary := informationWords.MatchString(message) && !aboutSubject.MatchString(message) &&
		!conversationalWords.MatchString(message) && !currentAffairs.MatchString(message)
	return libraryObject.MatchString(message) || dataOfLibrary
}

// lastUserContent is the text of the message the model is about to answer, as the person
// wrote it: the closing note of the turn (note_closing.go) is for the model and is cut off,
// because the filters that read this text (a question to the library, a request to delete
// a file) are made for the person's own words - they have a limit on the length of the
// message, and the note has words they look for ("notes").
func lastUserContent(messages []openai.ChatCompletionMessage) string {
	if n := len(messages); n > 0 && messages[n-1].Role == openai.ChatMessageRoleUser {
		return withoutClosingNote(messages[n-1].Content)
	}
	return ""
}

// onlyTool returns the definition of the named tool alone, or nil when the
// model is not offered it.
func onlyTool(tools []openai.Tool, name string) []openai.Tool {
	for _, t := range tools {
		if t.Function != nil && t.Function.Name == name {
			return []openai.Tool{t}
		}
	}
	return nil
}

// libraryShelf is one category of the library: how many books it has and their names, by language.
type libraryShelf struct {
	category string
	count    int
	books    map[string][]string
}

// libraryListNote is what the model has to know about the list. The measurement of 2026-12-22, before
// the cards: "Кои от книгите са на български?" was answered with 3-5 books of about 30 as if they were
// all, and "Имаш ли книга на Уилям Джеймс?" with "няма", for the file of his book does not name him.
const libraryListNote = "This is the whole library: every book in it is here, by category and by the language it is written in, and search_documents reads any of them by its title or its author. " +
	"A book is there only if it is in this list. If you name only some of the books that were asked for, say how many there are and that these are a part of them."

// withoutCard is the language of the files whose card is not made yet.
const withoutCard = "other files"

// executeListDocuments answers with all the finished files of the user's library: the title and the
// author of each, by category and by language, with the counts the model would get wrong by itself.
// Until 2026-12-22 it was the names of the files, cut at 200 of 217 - all the 17 with Bulgarian names.
func (r *DefaultToolRegistry) executeListDocuments(ctx context.Context, userID uuid.UUID) (interface{}, error) {
	rows, err := r.db.Queries.GetLibrary(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list documents: %w", err)
	}
	shelves := map[string]*libraryShelf{}
	languages := map[string]int{}
	files := retrieval.FilesOf(rows)
	for _, book := range files {
		language := book.Language
		if language == "" {
			language = withoutCard
		}
		shelf := shelves[book.Category]
		if shelf == nil {
			shelf = &libraryShelf{category: book.Category, books: map[string][]string{}}
			shelves[book.Category] = shelf
		}
		shelf.count++
		languages[language]++
		shelf.books[language] = append(shelf.books[language], textutil.Fit(book.Book(), codeanswers.MaxListedNameRunes))
	}
	if len(rows) > 0 {
		// The names come from uploaded files, which may come from anywhere.
		turnFrom(ctx).markExternal(sourceListDocuments)
	}
	result := map[string]interface{}{
		"status":      "success",
		"count":       len(rows),
		"by_language": languages,
		"library":     shelvesForModel(shelves, maxListedRunes),
	}
	if len(rows) > 0 {
		note := libraryListNote
		if asksWhatToRead(currentQuery(ctx)) {
			note += whatToReadNote
		}
		result["note"] = note
	}
	if _, named := retrieval.BooksNamed(files, currentQuery(ctx), ""); len(named) > 0 {
		result[namedInQuestion] = bookNames(named)
	}
	return result, nil
}

// namedInQuestion is the field of a result that holds the books of the library whose title or author
// the message says.
const namedInQuestion = "books_named_in_the_question"

// maxNamedInQuestion bounds that field.
const maxNamedInQuestion = 8

// bookNames are the names of books for the model.
func bookNames(books []retrieval.NamedFile) []string {
	out := make([]string, 0, min(len(books), maxNamedInQuestion))
	for _, b := range books {
		if len(out) == maxNamedInQuestion {
			break
		}
		out = append(out, textutil.Fit(b.Book(), codeanswers.MaxListedNameRunes))
	}
	return out
}

// shelvesForModel are the shelves, the largest first, each with its books in alphabetical order. A
// list longer than limit keeps the count of its largest shelves without the names, and says so: a
// list that is cut in silence hides books.
func shelvesForModel(shelves map[string]*libraryShelf, limit int) []map[string]interface{} {
	sorted := make([]*libraryShelf, 0, len(shelves))
	runes := map[*libraryShelf]int{}
	total := 0
	for _, s := range shelves {
		for language, books := range s.books {
			sort.Slice(books, func(i, j int) bool { return strings.ToLower(books[i]) < strings.ToLower(books[j]) })
			s.books[language] = bookcard.JoinSeries(books, "files")
			for _, b := range s.books[language] {
				runes[s] += utf8.RuneCountInString(b)
			}
		}
		total += runes[s]
		sorted = append(sorted, s)
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].count != sorted[j].count {
			return sorted[i].count > sorted[j].count
		}
		return sorted[i].category < sorted[j].category
	})
	out := make([]map[string]interface{}, 0, len(sorted))
	for _, s := range sorted {
		shelf := map[string]interface{}{"category": s.category, "count": s.count}
		if total > limit {
			total -= runes[s]
			shelf["books"] = "too many to list here; " + searchDocumentsTool + " finds them by subject, title or author"
		} else {
			for language, books := range s.books {
				shelf[language] = books
			}
		}
		out = append(out, shelf)
	}
	return out
}
