package agent

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/metrics"
)

// The button "Анализ" on a book of the library (P117, the owner, 2026-12-06). On 2026-12-01 he
// uploaded a book of 53 MB to the library ("закачих към чата", in his words), pressed "Анализ" and
// wrote "обобщи книгата": the button took only a file of the paperclip and said so. Now, when no
// attached file is meant, the code finds the book and proposes its summary - a task the server
// walks in the background (taskrun, the kind "book": the summaries of its distillation, part by
// part, then put together). The person's yes starts it, as for any task of the server.
//
// The book is the one the message names; else the one pinned to the conversation; else, when the
// message says "книгата", the one the earlier answer came from, or the one added to the library
// last (in the last bookRecentDays days). The proposal names it, so a wrong guess costs a "не".
//
// "Обобщи книгата …" without the button gets the same proposal (P190, 2026-12-23): it was answered
// from eight passages of the book, and "обобщи ми книгата" with "Коя книга?". And with a book attached to
// the conversation "книгата" is that one, not the one added to the library last.

// bookRecentDays: "книгата" with nothing else to go by is the book added to the library last, when
// it was added in these last days.
const bookRecentDays = 3

// bookWords: the person means a book (a textbook, a PDF) of the library.
var bookWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:книг\p{L}*|учебник\p{L}*|book\p{L}*|pdf)(?:\P{L}|$)`)

// bookNotFoundText answers "Анализ" on a book that is not in the library.
const bookNotFoundText = "Не намерих тази книга в библиотеката. Назови я както е в таб „Файлове“ (стига и част от името) " +
	"или я закачи към разговора с „Закачи книга“ и натисни „Анализ“ пак."

// bookAnalysis is the answer of the code to a turn of "Анализ" about a book of the library: the
// proposal of its summary, or why there is none. ok is false when the turn is about an attached
// file (or about nothing the code knows), and the analysis of a file goes on.
func (o *Orchestrator) bookAnalysis(ctx context.Context, userID uuid.UUID, session, message string, files []promptFile, turn *turnState) (string, bool) {
	saysBook := bookWords.MatchString(message)
	// With nothing attached the button is about a book of the library, so its title alone names it.
	names := "книга " + message
	if len(files) > 0 {
		if !saysBook {
			return "", false
		}
		lower := strings.ToLower(message)
		for _, f := range files {
			if namesFile(lower, strings.ToLower(f.Name)) {
				return "", false
			}
		}
	}
	books := o.analysisBooks(ctx, userID, session, names, saysBook && !longDocumentIn(files), turn)
	switch {
	case len(books) == 1:
		return o.proposeBookSummary(ctx, userID, session, books[0]), true
	case len(books) > 1:
		return whichBook(books), true
	case saysBook && len(files) == 0:
		metrics.Analyses.WithLabelValues("book_not_found").Inc()
		return bookNotFoundText, true
	}
	return "", false
}

// whichBook asks which of several books is meant.
func whichBook(books []retrieval.NamedFile) string {
	metrics.Analyses.WithLabelValues("book_choice").Inc()
	var b strings.Builder
	b.WriteString("Има няколко книги с това име — коя да обобщя? Напиши „обобщи книгата“ с цялото име:")
	for _, book := range books {
		b.WriteString("\n• " + book.Name)
	}
	return b.String()
}

// longDocumentIn tells whether a document is attached that the prompt does not show whole: a book, or as
// good as one.
func longDocumentIn(files []promptFile) bool {
	return slices.ContainsFunc(files, func(f promptFile) bool { return f.Inline == "" && isDocument(f.Name) })
}

// analysisBooks are the books of the library a turn of "Анализ" may be about (see the comment at
// the top); several only when the message names several.
func (o *Orchestrator) analysisBooks(ctx context.Context, userID uuid.UUID, session, message string, saysBook bool, turn *turnState) []retrieval.NamedFile {
	if o.retrieval != nil {
		if named := o.retrieval.FilesNamedIn(ctx, userID, message, ""); len(named) > 0 {
			return named
		}
	}
	if book, ok := o.codeAnswers().SessionBook(ctx, userID, session); ok {
		return []retrieval.NamedFile{book}
	}
	if !saysBook {
		return nil
	}
	if book, ok := o.earlierOrNewestBook(ctx, userID, turn); ok {
		return []retrieval.NamedFile{book}
	}
	return nil
}

// earlierOrNewestBook is "книгата" with nothing else to go by.
func (o *Orchestrator) earlierOrNewestBook(ctx context.Context, userID uuid.UUID, turn *turnState) (retrieval.NamedFile, bool) {
	if o.db == nil {
		return retrieval.NamedFile{}, false
	}
	if book, ok := o.codeAnswers().EarlierBook(ctx, userID, turn.earlierAnswerOfTurn()); ok {
		return book, true
	}
	steps, names, err := o.codeAnswers().NewestAddedDocument(ctx, userID, time.Now().AddDate(0, 0, -bookRecentDays))
	if err != nil || len(steps) == 0 {
		return retrieval.NamedFile{}, false
	}
	id, err := uuid.Parse(steps[0].Ref)
	if err != nil {
		return retrieval.NamedFile{}, false
	}
	return retrieval.NamedFile{ID: id, Name: names[0]}, true
}

// severalBooks: "обобщи всички книги" is no one book.
var severalBooks = regexp.MustCompile(`(?i)(?:^|\P{L})(?:книги(?:те)?|всички|books)(?:\P{L}|$)`)

// notTheBookWords: "обобщи го" in a conversation about a book is mostly what she said.
var notTheBookWords = regexp.MustCompile(`(?i)(?:^|\P{L})(?:го|него|ги|тях|това|горното|this|that|them)(?:\P{L}|$)`)

// shortBookPassages: a book of so many passages is told at once from all its notes (books_place.go), with
// no task in the background.
const shortBookPassages = 60

// bookSummaryByWords is the answer of the code to "обобщи книгата …" without the button: the proposal of the
// button. "" when the message asks for something else, names what is no book of the library, or is about an
// attached book, and for a short book: the search then gives the whole of it.
func (o *Orchestrator) bookSummaryByWords(ctx context.Context, userID uuid.UUID, session, message string, files []promptFile, turn *turnState) string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if o.retrieval == nil || o.db == nil || o.runPlans == nil || utf8.RuneCountInString(message) > attachmentAskMaxRunes || !bookSummaryAsk.MatchString(message) ||
		severalBooks.MatchString(message) || len(linksOf(message)) > 0 {
		return ""
	}
	// A file of her folder or an attached one, named like a book of the library.
	others := fileNamesOf(o.folderFiles(ctx, userID))
	for _, f := range files {
		others = append(others, f.Name)
	}
	lower := strings.ToLower(message)
	if slices.ContainsFunc(others, func(name string) bool { return namesFile(lower, strings.ToLower(name)) }) {
		return ""
	}
	var known []string
	named := o.retrieval.FilesNamedIn(ctx, userID, "книга "+message, "")
	rest := message
	for _, b := range named {
		known = append(known, namesOfBook(b)...)
	}
	for _, name := range known {
		rest = withoutBookName(rest, name)
	}
	// "Обобщи какво пише за страха", "обобщи глава 3", a title that is in no library: not all of a book.
	if len(restOf(rest, known...)) > 0 || asksForPart(rest) {
		return ""
	}
	searched := len(named) == 1 && len(o.retrieval.FilesNamedIn(ctx, userID, message, "")) == 1
	var book retrieval.NamedFile
	switch {
	case len(named) > 1:
		return whichBook(named)
	case len(named) == 1:
		book = named[0]
	case notTheBookWords.MatchString(rest):
		return ""
	default:
		ok := false
		if book, ok = o.codeAnswers().SessionBook(ctx, userID, session); ok {
			searched = true
		} else if !bookWords.MatchString(rest) || longDocumentIn(files) {
			return ""
		} else if book, ok = o.earlierOrNewestBook(ctx, userID, turn); !ok {
			return ""
		}
	}
	if searched {
		counts, err := o.db.Queries.CountFileChunksByType(ctx, db.CountFileChunksByTypeParams{FileID: book.ID, UserID: userID})
		if err == nil && counts.Raw <= shortBookPassages {
			return ""
		}
	}
	return o.proposeBookSummary(ctx, userID, session, book)
}

// proposeBookSummary proposes the summary of a book, or says why it cannot be made now.
func (o *Orchestrator) proposeBookSummary(ctx context.Context, userID uuid.UUID, session string, book retrieval.NamedFile) string {
	if o.runPlans == nil || o.db == nil {
		return "Обобщение на цяла книга правя като задача на заден план, а задачите на сървъра сега не работят: папката на файловете не се отвори (виж backend.log)."
	}
	texts, err := o.db.Queries.GetConceptSummariesByFile(ctx, db.GetConceptSummariesByFileParams{FileID: book.ID, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the summaries of a book could not be read", "err", err)
		return "Не успях да прочета бележките на книгата. Опитай пак след малко."
	}
	parts := taskrun.BookParts(texts)
	if len(parts) == 0 {
		metrics.Analyses.WithLabelValues("book_not_distilled").Inc()
		return fmt.Sprintf("„%s“ още няма кратки бележки от дистилацията, а от тях пиша обобщението на цяла книга. "+
			"Дистилацията върви на заден план: питай „докъде е дистилацията?“ и поискай обобщението пак, когато свърши.", book.Name)
	}
	if len(parts) > taskrun.BookMaxParts {
		return fmt.Sprintf("„%s“ е твърде голяма за обобщение (%d части по ~%d знака бележки). Питай ме за отделни теми от нея.",
			book.Name, len(parts), taskrun.BookPartRunes)
	}
	note := ""
	if counts, err := o.db.Queries.CountFileChunksByType(ctx, db.CountFileChunksByTypeParams{FileID: book.ID, UserID: userID}); err == nil {
		note = distillationShare(counts.Summaries, counts.Raw)
	}
	steps := []taskplan.Step{{ID: 1, Text: book.Name, Ref: book.ID.String(), Status: taskplan.StepPending, Parts: len(parts)}}
	goal := fmt.Sprintf("обобщение на книгата „%s“", book.Name)
	if _, err := o.runPlans.Propose(ctx, userID, session, taskrun.KindBook, goal, steps); err != nil {
		slog.WarnContext(ctx, "could not store the proposed summary of a book", "err", err)
		return "Не успях да запиша задачата. Опитай пак след малко."
	}
	metrics.TaskRuns.WithLabelValues(taskrun.KindBook, "proposed").Inc()
	metrics.Analyses.WithLabelValues("book_proposed").Inc()
	// The "да" that follows is for the summary, not for a bill or a reminder that waited.
	o.codeAnswers().DropOtherProposals(ctx, userID, session, codeanswers.ProposalTask)
	slog.InfoContext(ctx, "the summary of a book is proposed", "summaries", len(texts), "parts", len(parts))
	if writer, ok := o.runner.(interface{ PaidBooks() bool }); ok && writer.PaidBooks() {
		usual, most := taskrun.BookDollars(len(parts))
		note += fmt.Sprintf("Пише го DeepSeek (платеният модел): при него отиват само тези бележки, не и разговорите и спомените ти. "+
			"Струва %s. ", bookPrice(usual, most))
	}
	return fmt.Sprintf("Ще направя обобщение на „%s“ от кратките бележки на дистилацията: %d бележки в %d части (≈ %s). %s"+
		"Работя на заден план; накрая пиша обобщението тук, а цялото — с темите по части — е във файл в папката ти. "+
		"Ако ти стига с няколко думи, питай „за какво се разказва в книгата?“. Да започна ли?",
		book.Name, len(texts), len(parts), codeanswers.EstimateSeconds(taskrun.BookSeconds(len(parts))), note)
}

// bookPrice says what a summary costs, from the usual and the highest sum in dollars.
func bookPrice(usual, most float64) string {
	low, high := int(math.Ceil(usual*100)), int(math.Ceil(most*100))
	switch {
	case high <= 1:
		return "под цент"
	case low <= 1:
		return fmt.Sprintf("обикновено под цент, най-много %d цента", high)
	}
	return fmt.Sprintf("обикновено около %d цента, най-много %d", low, high)
}

// distillationShare says how much of the book the distillation has covered, when it is not all of
// it: a summary is made of distillationBatch passages of the raw text.
func distillationShare(summaries, raw int64) string {
	const distillationBatch = 5 // jobs.distillationBatchSize
	if raw == 0 {
		return ""
	}
	expected := (raw + distillationBatch - 1) / distillationBatch
	share := summaries * 100 / expected
	if share >= 90 {
		return ""
	}
	return fmt.Sprintf("Дистилацията е стигнала около %d %% от книгата, затова обобщението ще е само за тази част. ", share)
}
