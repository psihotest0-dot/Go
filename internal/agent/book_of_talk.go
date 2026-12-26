package agent

import (
	"log/slog"
	"regexp"
	"strings"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
)

// "Имаш ли книга на Сенека?" - "Какво пише в нея за гнева?": the message points at the book of the talk and does
// not name it, and the query of the model was "гнев" alone. The whole library was searched, so the answer was from
// four other books: the local model gave the advice of one of them as Seneca's, the paid one, which does not see the
// talk, told of the others (2026-12-26). The search of such a message stays inside the book of the talk
// (executeSearchDocuments), as in a conversation pinned to it. A request for more after an answer from the books has
// its own way (earlier_answer.go, books_more.go).

const (
	// bookOfTalkBack is how many questions back the book may have been named.
	bookOfTalkBack = 2
	// maxBooksOfTalk: "в тях" after a longer list is no question to each of them.
	maxBooksOfTalk = 4
)

var (
	// pointsAtBook: "в нея", "там", "в тази книга", "какво пише в книгата за гнева", "а какво казва той за смъртта".
	pointsAtBook = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:в|във|от|за|според|из)\s+(?:нея|него)|там|(?:тази|тая|същата|самата)\s+книга|книгата|романа|романът|автора|авторът|` +
		`(?:той|тя)\s+(?:\p{L}+\s+)?(?:казва|пише|твърди|смята|мисли|съветва|препоръчва|описва|разказва)|(?:казва|пише|твърди|смята|мисли|съветва|препоръчва|описва|разказва)\s+(?:той|тя)|` +
		`(?:in|from|about)\s+(?:it|there)|(?:this|that|the|same)\s+(?:book|novel|author)|(?:he|she)\s+(?:says?|writes?|thinks?|advises?))(?:\P{L}|$)`)
	// pointsAtBooks: the same for several.
	pointsAtBooks = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:в|във|от|за|според|из)\s+тях|(?:тези|тия|двете|трите)\s+(?:\p{L}+\s+)?книги|(?:in|from|about)\s+them|(?:these|those|both)\s+books)(?:\P{L}|$)`)
	// anotherBook: the book is told by something else, and it may be none of the library.
	anotherBook = regexp.MustCompile(`(?i)(?:книгата|романа|романът|book|novel)\s+(?:(?:на|от|by|of)\s+\p{L}|["„“«'])|(?:^|\P{L})(?:друг|нов|another|other|new)\p{L}*\s+(?:книг|book)`)
)

// readBooksOfTalk finds the book of the talk the message points at without naming it.
func (p *turnPrep) readBooksOfTalk() {
	message := strings.TrimSpace(withoutClosingNote(p.req.Content))
	several := pointsAtBooks.MatchString(message)
	if p.chat.HasBook || p.o.retrieval == nil || !several && !pointsAtBook.MatchString(message) || anotherBook.MatchString(message) {
		return
	}
	files, err := p.o.retrieval.Library(p.ctx, p.userID)
	if err != nil {
		slog.WarnContext(p.ctx, "could not list the files to see which book the message points at", "error", err)
		return
	}
	if len(booksNamedBy(files, message)) > 0 {
		return // it names one itself
	}
	books := p.booksOfTalk(files)
	if len(books) == 0 || len(books) > maxBooksOfTalk || len(books) > 1 && !several {
		return
	}
	slog.InfoContext(p.ctx, "the message points at a book of the talk: the books are searched inside it", "books", len(books))
	p.turn.setBooksOfTalk(books)
}

// booksNamedBy are the books a message is about, else those it mentions.
func booksNamedBy(files []retrieval.NamedFile, message string) []retrieval.NamedFile {
	meant, mentioned := retrieval.BooksNamed(files, message, "")
	if len(meant) > 0 {
		return meant
	}
	return mentioned
}

// booksOfTalk are the books the last question that has any was about: those the code listed in its answer, else
// those the question names, else the one the answer rested on, else those the answer names. nil also for an answer
// that rested on several.
func (p *turnPrep) booksOfTalk(files []retrieval.NamedFile) []retrieval.NamedFile {
	history := asWritten(p.chat.History)
	answer, back := "", 0
	for i := len(history) - 2; i >= 0 && back < bookOfTalkBack; i-- {
		if history[i].Role == openai.ChatMessageRoleAssistant {
			answer = history[i].Content + "\n" + answer
			continue
		}
		if history[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		back++
		question := history[i].Content
		if listed := codeanswers.BooksListed(files, answer); len(listed) > 0 {
			return listed
		}
		if named := booksNamedBy(files, question); len(named) > 0 {
			return named
		}
		if earlier := p.chat.EarlierAnswer; len(earlier.ChunkIDs) > 0 && earlier.Question == question {
			return p.bookOfPassages(files, earlier.ChunkIDs)
		}
		if named := booksNamedBy(files, answer); len(named) > 0 {
			return named
		}
		answer = ""
	}
	return nil
}

// bookOfPassages is the book all of the passages are of.
func (p *turnPrep) bookOfPassages(files []retrieval.NamedFile, passages []uuid.UUID) []retrieval.NamedFile {
	if p.o.db == nil {
		return nil
	}
	rows, err := p.o.db.Queries.GetDocumentChunksWithFile(p.ctx, db.GetDocumentChunksWithFileParams{ChunkIds: passages, UserID: p.userID})
	if err != nil {
		slog.WarnContext(p.ctx, "the passages of the earlier answer could not be read", "error", err)
		return nil
	}
	of := map[uuid.UUID]bool{}
	for _, r := range rows {
		of[r.FileID] = true
	}
	if len(of) != 1 {
		return nil
	}
	for _, f := range files {
		if of[f.ID] {
			return []retrieval.NamedFile{f}
		}
	}
	return nil
}

func (t *turnState) setBooksOfTalk(books []retrieval.NamedFile) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.talkBooks = books
}

// booksOfTalk are the books of the talk the message points at, nil for most turns.
func (t *turnState) booksOfTalk() []retrieval.NamedFile {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.talkBooks
}
