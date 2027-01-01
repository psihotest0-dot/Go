package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The books have nothing on it (plan П55, phase 3, case Г; 2026-11-28). In Telegram on 2026-11-24 the
// owner asked three times for an answer "only from my books" about OCR, was told three times that the
// books had none, and then asked for the internet himself. Since 2026-11-26 such a question always
// searches the books, and the model answers from the nearest passages: replayed on the real model, 32
// questions "според книгите …" (go-monolith-backups\measurements\books_miss_2026-11-28), on the 12 whose
// passages hold nothing on the subject it said so in 8 and offered the internet in 7; in the others it
// stretched what it had - the passages of a book on coding theory became an answer on OCR, and with eight
// passages none of which is on anger it wrote what Marcus Aurelius says about anger.
//
// After the search of such a turn the local model is asked, in a short call of its own, which passages
// are about the subject of the question. On those 32 questions (3 times each, the same answer each time):
// 0 wrongly "none" where a passage was on the subject, "none" on 12 of the 14 subjects the library has no
// book on (one of the two others is right: a textbook of psychology on training dogs), about a second a
// call. Since 2026-12-22 (P181) a passage that the reranking model is sure of (booksMissSure) is not
// judged, and the judge reads the passages whole: they are paragraphs now, and with 500 characters of each
// it said "nothing" to 3 of 42 questions whose answer was among them, with 1000 to 1; on 26 of 30 subjects
// the library does not have it says so either way. When none is, the code answers: what the search found nothing on, the nearest books, and whether
// to search the internet; a yes searches it (yesToWebOffer).
//
// A question that names no books, and that the local model sent there (route_by_model.go), needs no
// offer: it did not ask for them. When they hold nothing on it the internet is searched in the next
// round (missGoesToWeb). The prompt asks for that search, and the model often went without it: after any
// earlier answer the road of a fact of the world is the books (14 of 15 questions, alone 8), and "Колко е
// висока Мусала?" was answered 2994 metres, "Кой е построил Рилския манастир?" IX century (2026-12-25).
// When the internet has nothing either, the code says that too (nothing_found.go).

const (
	// booksMissTimeout bounds the short call; past it the model answers as before.
	booksMissTimeout = 20 * time.Second
	// booksMissPassageRunes is how much of each passage the call reads (as measured).
	booksMissPassageRunes = 1000
	// booksMissSure is the score of the reranking model from which a passage is on the subject for certain:
	// the best passage of 30 subjects the library does not have got -1.7 at most, and that of 105 of 131
	// questions whose answer was found got more than this. A low score says nothing: a query of two words got
	// -5.6 with the right page in the library.
	booksMissSure = 0.0
	// booksMissPassages is how many passages it reads at most: those of one search.
	booksMissPassages = 8
	// booksMissQuestion ends the answer of the code; a yes to it searches the internet.
	booksMissQuestion = "Да потърся ли в интернет?"
	// booksMissSubjectRunes bounds the subject the model names.
	booksMissSubjectRunes = 80
)

const booksMissPrompt = `The person asked a question and wants the answer from their own books. A search of their library gave the numbered passages below. Decide whether the books have anything on the subject of the question. Answer with the JSON only.

subject: the subject of the question in a few words, in the language of the question.
about: the numbers of the passages that are about that subject - that would help to answer the question. A passage that only shares a word with the question, or only its broad field, is not about the subject. An empty list when no passage is.`

func booksMissSchema() json.RawMessage {
	// No maxItems: a bounded array made the local model loop (the themes of the memories, 2026-11-22).
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"subject": map[string]any{"type": "string", "maxLength": booksMissSubjectRunes},
			"about":   map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
		},
		"required":             []string{"subject", "about"},
		"additionalProperties": false,
	})
	return raw
}

// booksMissVerdict is the model's word on the passages found: what the question is about and which passages
// are about it.
type booksMissVerdict struct {
	Subject string `json:"subject"`
	About   []int  `json:"about"`
}

// bookPassage is a passage a search of the books gave the turn.
type bookPassage struct {
	file, text string
}

// Results of the check, for metrics.BooksMiss.
const (
	booksMissOffered = "offered" // no passage on the subject: the code offered the internet
	booksMissFound   = "found"   // some passage is on it: the model answers
	booksMissEmpty   = "empty"   // the search gave no passage at all: the code offered the internet
	booksMissFailed  = "failed"  // the short call failed: the model answers
	booksMissEarlier = "earlier" // only passages of the earlier answer: the model answers (P144)
	booksMissWeb     = "web"     // nothing on the subject and he named no books: the internet is searched

	// The internet searched after empty books gave nothing either: the code says so (nothing_found.go).
	booksMissWebEmpty  = "web_empty"  // it had no results
	booksMissWebFailed = "web_failed" // the search failed
)

// namesTheBooks: he speaks of what he has to read, so "nothing there" is an answer to him.
var namesTheBooks = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:книг|четив|документ|библиотек|баз[аи]|books?|documents?|library)`)

// missGoesToWeb tells whether the internet is searched when the books hold nothing on the question: the
// local model chose the books, he did not - neither in words ("според книгите", "имаш ли нещо за …") nor
// with a button, a book the conversation is pinned to or one of the talk he points at (book_of_talk.go).
func missGoesToWeb(turn *turnState, tools []openai.Tool, message string) bool {
	if !turn.sentToBooks() || onlyTool(tools, "web_search") == nil || turn.modeName() != "" || len(turn.booksOfTalk()) > 0 {
		return false
	}
	if _, pinned := turn.pinnedBook(); pinned || turn.isBooksAndWeb() || turn.explaining() || turn.asksMoreOfBook() {
		return false
	}
	return !namesTheBooks.MatchString(message) && !holdsQuestion.MatchString(message) && !asksForPassage(message)
}

// booksMissTurn tells whether the passages of this turn's search are checked: the person named the
// books as the source ("според книгите …", the button "Книги"), the internet can be searched, and the
// turn is none of the recipes that answer otherwise - the books and the news together (books_web.go)
// and the words of a book (passageQuoteNote).
func booksMissTurn(turn *turnState, tools []openai.Tool, message string) bool {
	// A request for more of the book of the earlier answer is about that book (books_more.go):
	// its passages are not judged against the words "още".
	if turn == nil || onlyTool(tools, "web_search") == nil || turn.isBooksAndWeb() || asksForPassage(message) || turn.asksMoreOfBook() {
		return false
	}
	return asksByTheBooks(message) || turn.modeName() == ModeBooks
}

func (t *turnState) watchBookSearch() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.bookWatch, t.bookSearched, t.bookPassages, t.bookEarlier, t.bookSure = true, false, nil, 0, false
}

// noteBestPassage takes the reranker's score of the best passage of a search that runs now.
func (t *turnState) noteBestPassage(score float64) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.bookWatch && !t.bookSearched && score >= booksMissSure {
		t.bookSure = true
	}
}

// sureOfBooks tells whether the first search of the books gave a passage that is on the subject for certain.
func (t *turnState) sureOfBooks() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bookSure
}

// noteBookSearch keeps the passages of the first search of the books in a turn that is checked.
func (t *turnState) noteBookSearch(tool string, res interface{}) {
	if t == nil || tool != searchDocumentsTool {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.bookWatch || t.bookSearched {
		return
	}
	m, ok := res.(map[string]interface{})
	if !ok || m["status"] != "success" {
		// A skipped or refused search says nothing about the books.
		return
	}
	t.bookSearched = true
	rows, _ := m["results"].([]map[string]interface{})
	for _, r := range rows {
		if earlier, _ := r["from_earlier_answer"].(bool); earlier {
			t.bookEarlier++
			continue
		}
		t.bookPassages = append(t.bookPassages, bookPassage{file: fmt.Sprint(r["file_name"]), text: fmt.Sprint(r["content"])})
	}
}

// takeBookSearch is what the first search of the books gave - its new passages and how many of the
// earlier answer it gave again - and ends the watch; searched is false (and the watch goes on) while
// there was none - a turn may read an attached file first.
func (t *turnState) takeBookSearch() (passages []bookPassage, earlier int, searched bool) {
	if t == nil {
		return nil, 0, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.bookSearched {
		return nil, 0, false
	}
	passages, earlier = t.bookPassages, t.bookEarlier
	t.bookWatch, t.bookSearched, t.bookPassages, t.bookEarlier = false, false, nil, 0
	return passages, earlier, true
}

// booksMissAnswer is what the code does after a round of tools of a checked turn. decided is false while
// the books were not searched yet. When they hold nothing on the subject, text is the answer of the code
// with its offer of the internet, or, with toWeb, next is the tool of the next round. Both are "" when the
// model is to answer: some passage is on the subject, or the check failed.
func (o *Orchestrator) booksMissAnswer(ctx context.Context, message string, toWeb bool) (text, next string, decided bool) {
	way, start := passport.From(ctx), time.Now()
	passages, earlier, searched := turnFrom(ctx).takeBookSearch()
	if !searched {
		return "", "", false
	}
	// Only passages the earlier answer already used (P144): the books have it - it is in that
	// answer - so the model answers from them, and no "nothing in the books" is said.
	if len(passages) == 0 && earlier > 0 {
		metrics.BooksMiss.WithLabelValues(booksMissEarlier).Inc()
		way.No(passport.StepBooksMiss, start)
		return "", "", true
	}
	if len(passages) > 0 && turnFrom(ctx).sureOfBooks() {
		metrics.BooksMiss.WithLabelValues(booksMissFound).Inc()
		way.No(passport.StepBooksMiss, start)
		return "", "", true
	}
	subject, result := "", booksMissEmpty
	if len(passages) > 0 {
		sayStatus(ctx, statusCheckingExcerpts)
		verdict, err := o.judgeBookPassages(ctx, message, passages)
		if err != nil {
			slog.WarnContext(ctx, "could not check whether the passages are on the subject; the model answers", "err", err)
			metrics.BooksMiss.WithLabelValues(booksMissFailed).Inc()
			way.Failed(passport.StepBooksMiss, start)
			return "", "", true
		}
		// Any number, even one outside the list, keeps the answer of the model: only an empty list
		// says that nothing is on the subject.
		if len(verdict.About) > 0 {
			metrics.BooksMiss.WithLabelValues(booksMissFound).Inc()
			way.No(passport.StepBooksMiss, start)
			return "", "", true
		}
		subject, result = verdict.Subject, booksMissOffered
	}
	if toWeb {
		metrics.BooksMiss.WithLabelValues(booksMissWeb).Inc()
		slog.InfoContext(ctx, "the books have nothing on the subject; the internet is searched", "passages", len(passages))
		way.Mark(passport.StepBooksMiss, passport.Used, "web_search", len(passages), start)
		return "", "web_search", true
	}
	metrics.BooksMiss.WithLabelValues(result).Inc()
	slog.InfoContext(ctx, "the books have nothing on the subject; the internet is offered", "passages", len(passages))
	way.Mark(passport.StepBooksMiss, passport.Used, "", len(passages), start)
	o.dropWaiting(ctx)
	return booksMissText(subject, passages), "", true
}

// dropWaiting drops the proposals that wait before the code asks a question of its own: a yes is for the
// question asked last (codeanswers/waiting.go).
func (o *Orchestrator) dropWaiting(ctx context.Context) {
	if userID, ok := ctx.Value(api.ParsedUserIDKey).(uuid.UUID); ok {
		o.codeAnswers().DropOtherProposals(ctx, userID, turnFrom(ctx).session(), "")
	}
}

// judgeBookPassages asks the local model which passages are about the subject of the question.
func (o *Orchestrator) judgeBookPassages(ctx context.Context, message string, passages []bookPassage) (booksMissVerdict, error) {
	if o.llmClient == nil {
		return booksMissVerdict{}, errors.New("no local model")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Question: %s\n\n", strings.TrimSpace(withoutClosingNote(message)))
	for i, p := range passages {
		if i == booksMissPassages {
			break
		}
		fmt.Fprintf(&b, "[%d] %s\n%s\n\n", i+1, textutil.BookTitle(p.file), textutil.Fit(strings.Join(strings.Fields(p.text), " "), booksMissPassageRunes))
	}
	callCtx, cancel := context.WithTimeout(ctx, booksMissTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: booksMissPrompt}, {Role: openai.ChatMessageRoleUser, Content: b.String()}},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   120,
		Temperature: 0.1,
	}, booksMissSchema())
	if err != nil {
		return booksMissVerdict{}, err
	}
	if len(resp.Choices) == 0 {
		return booksMissVerdict{}, errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var v booksMissVerdict
	if err := json.Unmarshal([]byte(content), &v); err != nil {
		return booksMissVerdict{}, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	return v, nil
}

// booksMissText is the answer of the code: what the search found nothing on, the books of the nearest
// passages, and the question.
func booksMissText(subject string, passages []bookPassage) string {
	subject = textutil.Fit(strings.Trim(strings.Join(strings.Fields(subject), " "), " .,;:!?\"'„“”«»"), booksMissSubjectRunes)
	var b strings.Builder
	if subject == "" {
		b.WriteString(booksMissHead + " по този въпрос")
	} else {
		fmt.Fprintf(&b, booksMissHead+" за „%s“", subject)
	}
	var books []string
	seen := map[string]bool{}
	for _, p := range passages {
		if t := textutil.BookTitle(p.file); t != "" && !seen[t] && len(books) < 2 {
			seen[t] = true
			books = append(books, "„"+t+"“")
		}
	}
	switch len(books) {
	case 0:
		b.WriteString(".")
	case 1:
		fmt.Fprintf(&b, " — най-близките откъси са от %s, но не са за това.", books[0])
	default:
		fmt.Fprintf(&b, " — най-близките откъси са от %s и %s, но не са за това.", books[0], books[1])
	}
	b.WriteString("\n\n" + booksMissQuestion)
	return b.String()
}

// webOfferWords: the last sentence of an answer offers to look on the internet - the question of the
// code ("Да потърся ли в интернет?") or the model's own ("Ако искаш, мога да потърся в интернет …",
// "можем да потърсим … в интернет").
var webOfferWords = regexp.MustCompile(`(?i)търс\p{L}*[^.?!\n]{0,80}(?:(?:в|по)\s+интернет|онлайн|в\s+мрежата)|(?:(?:в|по)\s+интернет|онлайн)[^.?!\n]{0,40}търс`)

// lastSentence is the last sentence of a text.
func lastSentence(text string) string {
	text = strings.TrimSpace(text)
	end := strings.TrimRight(text, ".?!… \n")
	if at := strings.LastIndexAny(end, ".?!\n"); at >= 0 {
		return strings.TrimSpace(text[at+1:])
	}
	return text
}

// yesToWebOffer tells whether the first round must search the internet: the message is a yes to an
// answer whose last sentence offered it, and the tool is on offer. In the replay of 2026-11-28 the
// model offered the internet itself in 7 of 12 answers that found nothing in the books; replayed with a
// "да" after the offer (10 times), it searched in 6 and in the other 4 wrote "Намерих няколко …" or
// "Търся в интернет…" without a call - which the lookup guard does not take, the sentence names no
// place (guard_lookup.go).
func yesToWebOffer(tools []openai.Tool, messages []openai.ChatCompletionMessage) bool {
	if onlyTool(tools, "web_search") == nil || !asks.IsYes(withoutClosingNote(lastUserContent(messages))) {
		return false
	}
	return webOfferWords.MatchString(lastSentence(answerHeRepliesTo(messages)))
}
