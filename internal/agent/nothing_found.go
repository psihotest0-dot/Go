package agent

import (
	"context"
	"log/slog"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/metrics"
)

// Neither the books nor the internet have it (P196, built on 2026-12-26 when the owner asked for it).
//
// With no passage on the question in the books and an internet that was down or gave no result, the model
// answered from memory all the same, 4 times of 4 (staged, go-monolith-backups\measurements\p196_2026-12-25):
// the note about what the results do not say (webSearchNote) ends results, and there were none. Nothing is
// left to write an answer from, so the code says it: what was looked in, and that nothing was found.
//
// Only where the books were looked in first and held nothing: in this turn, when the local model had chosen
// them (missGoesToWeb), or in the one before, when he says yes to the offer of the internet
// (yesToWebOffer). A search that failed is told apart from one without results: it is worth another try, and
// a yes to that searches again.

// webOutcome is what the searches of the internet of a turn brought; the better one counts.
type webOutcome int

const (
	webNotSearched webOutcome = iota
	webFailed
	webEmpty
	webBrought
)

const (
	// booksMissHead begins the answer of the code that the books have nothing (booksMissText), and
	// nothingFoundHead the one that the internet has nothing either: a yes to one of them is a yes after
	// empty books.
	booksMissHead    = "Търсенето в книгите ти не намери нищо"
	nothingFoundHead = "Не намерих отговор: в книгите ти няма нищо по този въпрос"

	nothingFoundText = nothingFoundHead + ", а търсенето в интернет не върна нито един резултат. " +
		"По памет не искам да ти казвам, може да сбъркам.\n\nПопитай ме с други думи и ще опитам отново."
	webFailedText = nothingFoundHead + ", а търсенето в интернет сега не се получи. " +
		"По памет не искам да ти казвам, може да сбъркам.\n\n" + webAgainQuestion
	// webAgainQuestion ends the answer after a failed search; a yes searches again (webOfferWords).
	webAgainQuestion = "Да потърся ли пак в интернет?"
)

// noteWebOutcome keeps what one search of the internet brought; result is nil for one that failed.
func (t *turnState) noteWebOutcome(result any) {
	if t == nil {
		return
	}
	outcome := webBrought
	switch {
	case result == nil:
		outcome = webFailed
	case broughtNothing(result):
		outcome = webEmpty
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.web = max(t.web, outcome)
}

// webOutcome is what the searches of the internet of the turn brought.
func (t *turnState) webOutcome() webOutcome {
	if t == nil {
		return webNotSearched
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.web
}

// broughtNothing tells whether a search that worked gave nothing to read: no results, or results without a
// word. An answer of another form is left to the model, which sees it (trimSearchResult).
func broughtNothing(result any) bool {
	m, _ := result.(map[string]any)
	answer, _ := m["result"].(map[string]any)
	list, there := answer["results"]
	if _, isList := list.([]any); isList || (there && list == nil) {
		return webTexts(result) == ""
	}
	return webResultBytes(result, minWebResultBytes) < minWebResultBytes
}

// leaveOutSources forgets the passages the client was not told of yet: nothing of them is in the answer.
func (t *turnState) leaveOutSources() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.found = t.found[:t.announced]
}

// answerHeRepliesTo is the answer right before his last message, without the record of its tools: "" when the
// message follows another one of his.
func answerHeRepliesTo(messages []openai.ChatCompletionMessage) string {
	seenUser := false
	for i := len(messages) - 1; i >= 0; i-- {
		switch messages[i].Role {
		case openai.ChatMessageRoleUser:
			if seenUser {
				return ""
			}
			seenUser = true
		case openai.ChatMessageRoleAssistant:
			if seenUser {
				answer, _, _ := strings.Cut(messages[i].Content, codeanswers.ToolLogNoteHead)
				return answer
			}
		}
	}
	return ""
}

// yesAfterEmptyBooks tells whether he says yes to the internet after the code told him that the books have
// nothing on his question.
func yesAfterEmptyBooks(tools []openai.Tool, messages []openai.ChatCompletionMessage) bool {
	if !yesToWebOffer(tools, messages) {
		return false
	}
	before := answerHeRepliesTo(messages)
	return strings.Contains(before, booksMissHead) || strings.Contains(before, nothingFoundHead)
}

// nothingFoundAnswer is the answer of the code after a round of tools of a turn whose books held nothing: ""
// while the internet was not searched, or when it brought something and the model is to answer.
func (o *Orchestrator) nothingFoundAnswer(ctx context.Context) string {
	turn := turnFrom(ctx)
	text, what := nothingFoundText, booksMissWebEmpty
	switch turn.webOutcome() {
	case webNotSearched, webBrought:
		return ""
	case webFailed:
		text, what = webFailedText, booksMissWebFailed
		o.dropWaiting(ctx)
	}
	metrics.BooksMiss.WithLabelValues(what).Inc()
	passport.From(ctx).Mark(passport.StepBooksMiss, passport.Used, what, 0, time.Time{})
	slog.InfoContext(ctx, "neither the books nor the internet have it; the code says so", "result", what)
	turn.leaveOutSources()
	return text
}
