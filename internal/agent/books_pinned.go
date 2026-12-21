package agent

import (
	"regexp"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/retrieval"
)

var (
	// pinnedSmallTalk: a greeting, "как си?" and the like - not a question to the book.
	pinnedSmallTalk = regexp.MustCompile(`(?i)^\s*(?:(?:здравей|здравейте|здрасти|привет|добро\s+утро|добър\s+ден|добър\s+вечер|лека\s+нощ|чао|hi|hello|hey|good\s+(?:morning|evening|night))[\s,!.]*)*` +
		`(?:как\s+си|как\s+сте|как\s+си\s+днес|какво\s+правиш|how\s+are\s+you)?[\s?!.]*$`)
)

// pinnedBookTurn tells whether the first round of a turn in a conversation pinned to a book must
// search it: the message is a question or a request (not filler, not a short yes, no or stop to a
// proposal, not a greeting, not a write into a file, not a personal talk with a plan of its answer).
// The roads the person asked for by name (the internet, a page, a link, a plan, a file read) are
// forced before this and win.
func pinnedBookTurn(turn *turnState, tools []openai.Tool, message string) bool {
	if _, ok := turn.pinnedBook(); !ok || onlyTool(tools, searchDocumentsTool) == nil {
		return false
	}
	if shouldSkipRetrieval(message) || asks.IsYes(message) || asks.IsNo(message) || asks.IsStop(message) ||
		pinnedSmallTalk.MatchString(message) || asks.ToWrite(message) || turn.answerPlan() != nil {
		return false
	}
	return true
}

// onlyBookConcepts keeps the summaries of the concepts of the pinned book: the others are of books
// the conversation is not about.
func onlyBookConcepts(chunks []retrieval.SearchResult, book codeanswers.SessionBook) []retrieval.SearchResult {
	var out []retrieval.SearchResult
	for _, c := range chunks {
		if c.FileName == book.Name {
			out = append(out, c)
		}
	}
	return out
}

func (t *turnState) setPinnedBook(book codeanswers.SessionBook, ok bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.book, t.hasBook = book, ok
}

// pinnedBook is the book the conversation of the turn is pinned to.
func (t *turnState) pinnedBook() (codeanswers.SessionBook, bool) {
	if t == nil {
		return codeanswers.SessionBook{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.book, t.hasBook
}
