package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/db"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The road of a question chosen by the local model (P171, point 2): the words of the code pick the
// candidates, the local model says where the first round goes - the books, the internet, the list of
// the library or nowhere - and only the narrow words that name the road ("Запомни, че", a link,
// "според книгите", "потърси в интернет") still decide by themselves.
//
// Measured on 2026-12-19 (go-monolith-backups\measurements\forced_route_2026-12-19, the criterion
// written before each run). The broad words of forcedFirstTool over the owner's 317 real messages:
// 5 forced where nothing should be ("Какво ще правим тази вечер", "Коя история ?") and 20 missed
// (follow-ups - "Добре, започни с географията", "а за …" - "нещо за акне?", "Какво ново по
// света"); on 50 unseen messages 30 right ("Защо винаги ми е тъжно вечер" went to the books). This
// road: 4 + 5 and 2 at the wrong place, the unseen 49 of 50; the model is asked for about one
// message in four, ~0.48 s. It missed the limit written before (3 forced where nothing should be)
// by one; the owner chose to build it behind its flag (2026-12-19).

// WithRouteByModel turns the road chosen by the local model on (ROUTE_BY_MODEL_ENABLED).
func (o *Orchestrator) WithRouteByModel() *Orchestrator {
	o.routeByModel = true
	return o
}

// routeTimeout bounds the choice; past it the words decide, as without the model.
const routeTimeout = 10 * time.Second

const (
	// routeFollowUpWords: a message this short right after a search may go on with it ("още
	// подробности", "а за алергиите?").
	routeFollowUpWords = 12
	// routePrevRunes and routeMessageRunes: what the model reads of the answer before and of the
	// message (the measured harness read 300 and 1200).
	routePrevRunes    = 300
	routeMessageRunes = 1200
)

var (
	// routeOpening: a question or a request at the start of the message, after the little words.
	routeOpening = regexp.MustCompile(`(?i)^[^\p{L}\p{N}]*(?:(?:лили|lili|а|и|ами|добре|е|но|да|малко\s+да\s+си\s+поговорим)[,\s]+){0,3}` +
		`(?:какво|какви|какъв|каква|как|защо|кой|коя|кое|кои|къде|кога|колко|разкажи|обясни|кажи|дай|даи|` +
		`изкарай|покажи|провери|потърси|намери|анализирай|изброй|опитай)(?:[^\p{L}\p{N}]|$)`)
	// routeWords: a word of knowledge or of a source anywhere in the message.
	routeWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:инфо|информация\p{L}*|данни\p{L}*|факт\p{L}*|подробност\p{L}*|` +
		`книг\p{L}*|четив\p{L}*|документ\p{L}*|баз[аи]\p{L}*|интернет\p{L}*|новини\p{L}*|ново)(?:[^\p{L}\p{N}]|$)`)
)

// latinQuestion: a question in Bulgarian written with Latin letters ("kakvo e vitamin D i zashto e vajen"
// was answered with no search, 3 of 3, P179).
var latinQuestion = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:kakvo|kakvi|kakav|kakva|zashto|za6to|zasto|koi|koq|koia|koya|koga|kude|kyde|kade|kolko|razkaji|razkazhi|obqsni|obyasni|obiasni|potarsi|potursi|nameri|imash\s+li)(?:[^\p{L}]|$)`)

// routeSearchRecords are the records of a look somewhere next to an answer (tool_log.go).
var routeSearchRecords = []string{searchDocumentsTool, "web_search", listDocumentsTool}

// routeCandidate tells whether the model is asked about the message: a question mark, a question or
// a request at its start, a word of knowledge or of a source, or a short message right after an
// answer that looked somewhere.
func routeCandidate(message string, last *db.Message) bool {
	message = strings.TrimSpace(message)
	if message == "" {
		return false
	}
	if strings.Contains(message, "?") || routeOpening.MatchString(message) || routeWords.MatchString(message) || latinQuestion.MatchString(message) {
		return true
	}
	if last == nil || len(strings.Fields(message)) > routeFollowUpWords {
		return false
	}
	for _, r := range routeSearchRecords {
		if strings.Contains(last.ToolLog.String, r) {
			return true
		}
	}
	return false
}

// routePrompt is "prompt 2" of the measurement, word for word.
const routePrompt = `You read one message a man wrote to Lili, his companion. Lili can search his library of books (medicine, programming, economics, psychology, philosophy, history, the world factbooks and more), search the internet, and list what the library holds. Decide what her FIRST step for this message must be.
"books": he asks for knowledge on a subject - an explanation, facts, a passage - or asks whether there is something on a subject ("do you have anything on X", "check if something is written about X"), or names the books, the documents or the data base as the source (even together with the news), or he goes on with such a request right after an answer from the books ("more details", "and then?", "and about Y?").
"web": he asks for news, prices now, today's matches, a programme, the weather, opening hours, something on the internet, or asks her to look on the internet, or goes on with such a search.
"library": he asks what books, files or data the library holds in general, with no subject named ("what books do I have", "what do you have in the library").
"none": everything else - small talk, his day, feelings, jokes, flirting, plans, questions about Lili or the two of them, his own bills, reminders or memories, what she said before, where her information came from.
Answer with the JSON only.`

// The roads the model may choose, and the tool each one forces.
const (
	routeBooks   = "books"
	routeWeb     = "web"
	routeLibrary = "library"
	routeNone    = "none"
	routeFailed  = "error"
	// routeNamedBook is chosen by the code (asksOfNamedBook), the model is not asked.
	routeNamedBook = "named_book"
)

var routeTools = map[string]string{
	routeBooks:   searchDocumentsTool,
	routeWeb:     "web_search",
	routeLibrary: listDocumentsTool,
	routeNone:    "",
}

func init() {
	for _, e := range []string{routeBooks, routeWeb, routeLibrary, routeNone, routeFailed} {
		metrics.RouteByModel.WithLabelValues(e)
	}
}

func routeSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{"route": map[string]any{
			"type": "string", "enum": []string{routeBooks, routeWeb, routeLibrary, routeNone},
		}},
		"required":             []string{"route"},
		"additionalProperties": false,
	})
	return raw
}

// routeInput is what the model reads: the answer before the message, when there is one, and the message.
func routeInput(prev, message string) string {
	var b strings.Builder
	if prev = strings.TrimSpace(prev); prev != "" {
		b.WriteString("Lili's previous answer: " + string([]rune(prev)[:min(len([]rune(prev)), routePrevRunes)]) + "\n\n")
	}
	b.WriteString("His message: " + textutil.Fit(message, routeMessageRunes))
	return b.String()
}

// readRoute asks the local model where the first round of the message goes.
func (o *Orchestrator) readRoute(ctx context.Context, prev, message string) (string, error) {
	if o.llmClient == nil {
		return "", errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(ctx, routeTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: routePrompt},
			{Role: openai.ChatMessageRoleUser, Content: routeInput(prev, message)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0,
	}, routeSchema())
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the model gave no answer")
	}
	var v struct {
		Route string `json:"route"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return "", err
	}
	if _, ok := routeTools[v.Route]; !ok {
		return "", errors.New("the answer names no road")
	}
	return v.Route, nil
}

// routeTurn lets the local model choose the road of a candidate message and keeps its choice in the
// turn. A message that is no candidate goes nowhere; a failed call leaves the words to decide.
func (o *Orchestrator) routeTurn(ctx context.Context, message string, last *db.Message, turn *turnState) {
	message = strings.TrimSpace(withoutClosingNote(message))
	if !routeCandidate(message, last) {
		turn.setRouted("")
		wayFrom(ctx).no(stepRoute, time.Time{})
		return
	}
	prev := ""
	if last != nil {
		prev = last.Content
	}
	start := time.Now()
	route, err := o.readRoute(ctx, prev, message)
	if err != nil {
		slog.WarnContext(ctx, "could not read the road of the message; the words decide", "err", err)
		metrics.RouteByModel.WithLabelValues(routeFailed).Inc()
		wayFrom(ctx).failed(stepRoute, start)
		return
	}
	metrics.RouteByModel.WithLabelValues(route).Inc()
	slog.InfoContext(ctx, "the local model chose the road of the message (P171)", "route", route, "ms", time.Since(start).Milliseconds())
	wayFrom(ctx).mark(stepRoute, wayUsed, route, 0, start)
	turn.setRouted(routeTools[route])
	if route == routeBooks {
		turn.setSentToBooks()
	}
}

// asksOfNamedBook tells whether the message asks what an author or a book of the library says: the
// books are searched, whatever its first word is. "Сравни какво казват Сенека и Марк Аврелий за
// смъртта" was answered with no search in 2 of 3, from what the model knew (2026-12-22). In the 457
// messages of the owner by then there was no false alarm.
func (o *Orchestrator) asksOfNamedBook(ctx context.Context, userID uuid.UUID, message string) bool {
	if o.retrieval == nil {
		return false
	}
	start := time.Now()
	library, err := o.retrieval.Library(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not list the files to see whether the question names one", "error", err)
		return false
	}
	named, _ := retrieval.BooksNamed(library, strings.TrimSpace(withoutClosingNote(message)), "")
	if book, ok := bookOfPart(library, message); ok && len(named) == 0 {
		named = []retrieval.NamedFile{book}
	}
	if len(named) == 0 {
		return false
	}
	wayFrom(ctx).mark(stepRoute, wayUsed, routeNamedBook, len(named), start)
	return true
}

func (t *turnState) setRouted(tool string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.routed, t.routedSet = tool, true
}

// setSentToBooks keeps that the local model chose the books for the message, not his words or a book he named.
func (t *turnState) setSentToBooks() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.booksByModel = true
}

func (t *turnState) sentToBooks() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.booksByModel
}

// routedTool is the tool the model chose for the message ("" for none) and whether it chose.
func (t *turnState) routedTool() (string, bool) {
	if t == nil {
		return "", false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.routed, t.routedSet
}

// narrowFirstTool is the tool of the words that name the road by themselves (forcedFirstTool keeps
// their order): work on many items, "Запомни, че", the books and the news together, a page with a
// word, "потърси в интернет", which books are there (asksForBooks) or which to read (asksWhatToRead),
// "според книгите", a request for the words of a book.
func narrowFirstTool(tools []openai.Tool, message string) string {
	switch {
	case asks.ForManySteps(message) && onlyTool(tools, planStubTool) != nil:
		return planStubTool
	case asksForRule(message) && onlyTool(tools, ruleTool) != nil:
		return ruleTool
	case asksToRemember(message) && onlyTool(tools, "create_memory") != nil:
		return "create_memory"
	case booksAndWebTurn(tools, message):
		return searchDocumentsTool
	case asksAboutPage(message) && onlyTool(tools, "web_fetch") != nil:
		return "web_fetch"
	case asksToSearchWeb(message) && onlyTool(tools, "web_search") != nil:
		return "web_search"
	case (asksForBooks(message) || asksWhatToRead(message)) && onlyTool(tools, listDocumentsTool) != nil:
		return listDocumentsTool
	case (asksByTheBooks(message) || asksForPassage(message)) && onlyTool(tools, searchDocumentsTool) != nil:
		return searchDocumentsTool
	}
	return ""
}

// firstToolOf is the first tool of the turn, or "": the one the code calls itself (given_calls.go), what
// is to be done with a link (linkCommand: a question of hers next to "Запиши цялата статия" would take
// the yes the page waits for), then
// the narrow words, then the road the local model chose; when it did not choose (off, not asked,
// failed), forcedFirstTool.
func firstToolOf(turn *turnState, tools []openai.Tool, message string) string {
	if given := turn.givenTool(); given != "" {
		return given
	}
	if link := turn.linkTool(); link != "" {
		return link
	}
	if turn.followedMemory() != nil && onlyTool(tools, createMemoryTool) != nil {
		return createMemoryTool
	}
	if turn.wantsToneNote() && onlyTool(tools, styleNoteTool) != nil {
		return styleNoteTool
	}
	if appendsToNamedFile(turn, tools, message) {
		return appendFileTool
	}
	if writesMadeUp(turn, tools) {
		return writeFileTool
	}
	routed, chosen := turn.routedTool()
	if !chosen {
		first := forcedFirstTool(tools, message)
		if first == searchDocumentsTool && turn.isAboutAttached() {
			return "" // the file is what he asks about (attachment_books.go)
		}
		return first
	}
	if narrow := narrowFirstTool(tools, message); narrow != "" {
		return narrow
	}
	if routed != "" && onlyTool(tools, routed) != nil {
		return routed
	}
	return ""
}
