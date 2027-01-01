package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/llm"
)

// The question, the results and the invented price are the measured ones (P179, package Б).
const (
	museumQuestion = "Потърси в интернет колко струва билетът за музея Пергамон"
	museumInvented = "Билетът обикновено струва около 12 евро за възрастни."
	museumTrue     = "Не открих цена: музеят е затворен. Виж сайта на музея."
)

func webResult(text string) map[string]any {
	return map[string]any{"notice": webContentNotice, "result": map[string]any{"results": []any{map[string]any{"title": "Pergamon & Berlin", "date": "2026-12-12", "text": text}}}}
}

func museumTurn(answers ...string) *llm.MockLLM {
	script := [][]openai.ChatCompletionStreamResponse{{toolCallChunk(0, "call_1", "web_search", `{"query":"Pergamon Ticket"}`)}}
	for _, a := range answers {
		script = append(script, []openai.ChatCompletionStreamResponse{textChunk(a)})
	}
	return &llm.MockLLM{StreamScript: script}
}

// A price the results do not name: answered again from the same results, with no tools and nothing searched
// again; only the second answer is kept.
func TestAPriceTheResultsDoNotNameIsAskedAgain(t *testing.T) {
	mock := museumTurn(museumInvented, museumTrue)
	reg := &fakeToolRegistry{result: webResult("Das Museum ist seit dem 12. Oktober 2023 geschlossen.")}

	content, executed, streamed := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, museumTrue, content, "the invented price is not stored")
	assert.Equal(t, []string{"web_search"}, toolCallNames(executed))
	assert.Equal(t, []string{"web_search"}, reg.executed, "nothing is searched again")
	assert.Equal(t, museumInvented+fmt.Sprintf(numbersNotice, "„12 евро“")+museumTrue, streamed)

	require.Len(t, mock.Requests, 3)
	second, retry := mock.Requests[1], mock.Requests[2]
	assert.Empty(t, retry.Tools)
	require.Len(t, retry.Messages, len(second.Messages)+1)
	assert.Equal(t, second.Messages, retry.Messages[:len(second.Messages)], "the same conversation, so the model's cache holds it")
	last := retry.Messages[len(retry.Messages)-1]
	assert.Equal(t, openai.ChatMessageRoleUser, last.Role)
	assert.Equal(t, fmt.Sprintf(numbersNote, "„12 евро“", numbersNone), last.Content)
}

// A second answer that has such a number too gets a line under it, and there is no third.
func TestASecondInventedPriceGetsALine(t *testing.T) {
	mock := museumTurn(museumInvented, "Около 14 евро.")
	reg := &fakeToolRegistry{result: webResult("Das Museum ist geschlossen.")}

	content, _, streamed := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, "Около 14 евро.\n\n"+fmt.Sprintf(numbersCorrection, "„14 евро“"), content)
	assert.Contains(t, streamed, fmt.Sprintf(numbersCorrection, "„14 евро“"))
	assert.Len(t, mock.Requests, 3)
}

// An empty second answer: the first one stays, with the line.
func TestAnEmptySecondAnswerKeepsTheFirst(t *testing.T) {
	mock := museumTurn(museumInvented, " ")
	mock.StreamScript = append(mock.StreamScript, []openai.ChatCompletionStreamResponse{textChunk(" ")})
	reg := &fakeToolRegistry{result: webResult("Das Museum ist geschlossen.")}

	content, _, _ := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, museumInvented+"\n\n"+fmt.Sprintf(numbersCorrection, "„12 евро“"), content)
}

// What the results hold, in any form, and what no internet was read for, is left alone.
func TestANumberWithASourceIsNotAskedAgain(t *testing.T) {
	for _, c := range []struct{ name, question, tool, text, answer string }{
		{"in the results", museumQuestion, "web_search", "Erwachsene 12,00 EUR", museumInvented},
		{"what the person said", "Потърси в интернет какъв музей има за 12 евро", "web_search", "Das Museum ist geschlossen.", museumInvented},
		{"the books gave no passage", "Какво пише в книгите за цената на билета?", searchDocumentsTool, "Нищо за билети.", museumInvented},
	} {
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "call_1", c.tool, `{"query":"x"}`)}, {textChunk(c.answer)},
		}}

		content, _, _ := lookupTurn(t, mock, &fakeToolRegistry{result: webResult(c.text)}, allTurnTools, c.question)

		assert.Equal(t, c.answer, content, c.name)
		assert.Len(t, mock.Requests, 2, c.name)
	}
}

// A number that no passage of the books holds gets a line, and nothing is asked again. The page, the score and
// the id of a passage back nothing.
func TestANumberTheBooksDoNotHoldGetsALine(t *testing.T) {
	const question = "На колко градуса се пече мусаката според книгите?"
	line := fmt.Sprintf(bookNumbersCorrection, "„180 градуса“")
	for _, c := range []struct{ name, passage, answer, want string }{
		{"not there", "Печете до златисто.", "Пече се на 180 градуса.", "Пече се на 180 градуса.\n\n" + line},
		{"there, of another thing", "Печете 180 минути.", "Пече се на 180 градуса.", "Пече се на 180 градуса.\n\n" + line},
		{"there", "Печете на 180° до златисто.", "Пече се на 180 градуса.", "Пече се на 180 градуса."},
		{"no number", "Печете до златисто.", "Пише само да се пече до златисто.", "Пише само да се пече до златисто."},
	} {
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "call_1", searchDocumentsTool, `{"query":"мусака"}`)}, {textChunk(c.answer)},
		}}
		reg := &fakeToolRegistry{result: map[string]any{"status": "success", "note": "p. 180", "results": []map[string]any{
			{"id": "180", "file_name": "601 рецепти", "content": c.passage, "score": 180, placeKey: "стр. 180"},
		}}}

		content, _, _ := lookupTurn(t, mock, reg, allTurnTools, question)

		assert.Equal(t, c.want, content, c.name)
		assert.Len(t, mock.Requests, 2, c.name)
	}
}

// The 26 of an "&" in the JSON of a result (\u0026), the day of its date and its address back no price.
func TestTheSignsOfTheJSONBackNoPrice(t *testing.T) {
	mock := museumTurn("Билетът е 26 евро.", museumTrue)
	reg := &fakeToolRegistry{result: webResult("Kunst & Kultur, https://example.org/26")}

	content, _, _ := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, museumTrue, content)
}

// After a retry for another reason the last request has no results before it: the results of the turn are
// still what the answer is checked against, and it is not asked for a third time.
func TestTheResultsOfTheTurnAreKeptThroughAnotherRetry(t *testing.T) {
	remembered := "Запомних го. Билетът е 12 евро."
	mock := museumTurn(remembered)
	mock.StreamScript = append(mock.StreamScript,
		[]openai.ChatCompletionStreamResponse{toolCallChunk(0, "call_2", createMemoryTool, `{"content":"Обича музеи."}`)},
		[]openai.ChatCompletionStreamResponse{textChunk("Запазих го. Билетът е 12 евро.")})
	reg := &fakeToolRegistry{result: webResult("Erwachsene 12,00 EUR")}

	content, executed, _ := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, "Запазих го. Билетът е 12 евро.", content)
	assert.Equal(t, []string{"web_search", createMemoryTool}, toolCallNames(executed))
	assert.Len(t, mock.Requests, 4)
}

// The same with a price from nowhere: the second request has no results of the internet to answer from, so
// the line is put and nothing is asked a third time.
func TestAPriceAfterAnotherRetryGetsOnlyTheLine(t *testing.T) {
	mock := museumTurn("Запомних го. Билетът е 12 евро.")
	mock.StreamScript = append(mock.StreamScript,
		[]openai.ChatCompletionStreamResponse{toolCallChunk(0, "call_2", createMemoryTool, `{"content":"Обича музеи."}`)},
		[]openai.ChatCompletionStreamResponse{textChunk("Запазих го. Билетът е 12 евро.")})
	reg := &fakeToolRegistry{result: webResult("Das Museum ist geschlossen.")}

	content, _, _ := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, "Запазих го. Билетът е 12 евро.\n\n"+fmt.Sprintf(numbersCorrection, "„12 евро“"), content)
	assert.Len(t, mock.Requests, 4)
}

// laterResults gives the text of a later search to its call.
type laterResults struct {
	fakeToolRegistry
	texts []string
}

func (l *laterResults) ExecuteTool(ctx context.Context, name string, args map[string]interface{}) (interface{}, error) {
	_, _ = l.fakeToolRegistry.ExecuteTool(ctx, name, args)
	return webResult(l.texts[min(len(l.executed), len(l.texts))-1]), nil
}

// The rounds for tools ran out: the last request, without tools, reads the results of the last round too.
func TestTheResultsOfTheLastRoundCount(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", "web_search", `{"query":"a"}`)},
		{toolCallChunk(0, "call_2", "web_search", `{"query":"b"}`)},
		{toolCallChunk(0, "call_3", "web_search", `{"query":"c"}`)},
		{textChunk(museumInvented)},
	}}

	content, _, _ := lookupTurn(t, mock, &laterResults{texts: []string{"geschlossen", "Erwachsene 12,00 EUR"}}, allTurnTools, museumQuestion)

	assert.Equal(t, museumInvented, content)
	assert.Len(t, mock.Requests, 4)
}

// What the turn keeps after the second answer: its words are the last ones, the turn was asked again, and
// the passport has the step.
func TestTheTurnKnowsItWasAnsweredAgain(t *testing.T) {
	for _, second := range []string{"", museumTrue} {
		mock, text := museumTurn(museumInvented, second), "Das Museum ist geschlossen."
		if second == "" {
			mock, text = museumTurn(museumInvented), "Erwachsene 12,00 EUR"
		}
		o := newGroupOrchestrator(mock, &fakeToolRegistry{result: webResult(text)})
		ctx, turn := withTurn(t.Context(), "s")
		ctx, way := passport.Start(ctx)

		_, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: museumQuestion}}, o.turnTools(), nil)

		require.NoError(t, err)
		assert.Equal(t, second != "", turn.wasAskedAgain())
		if second == "" {
			assert.Equal(t, museumInvented, turn.lastRoundWords())
			assert.Equal(t, passport.No, way.Steps()[passport.StepRetryNumbers].State)
		} else {
			assert.Equal(t, second, turn.lastRoundWords())
			assert.Equal(t, passport.Used, way.Steps()[passport.StepRetryNumbers].State)
		}
	}
}

// The results of a search end with what to do when they do not hold what was asked; a page, the books and a
// look in both have their own notes or none.
func TestTheResultsOfASearchEndWithTheirNote(t *testing.T) {
	mock := museumTurn(museumTrue)
	lookupTurn(t, mock, &fakeToolRegistry{result: webResult("geschlossen")}, allTurnTools, museumQuestion)
	read := mock.Requests[1].Messages
	assert.True(t, strings.HasSuffix(read[len(read)-1].Content, toolNoteSeparator+webSearchNote))

	ctx, turn := withTurn(t.Context(), "s")
	assert.Empty(t, toolResultNote(ctx, "web_fetch"))
	assert.Empty(t, toolResultNote(ctx, listDocumentsTool))
	turn.markBooksAndWeb()
	assert.Equal(t, booksAndWebNote, toolResultNote(ctx, "web_search"))
}

// At most maxNamedNumbers are named.
func TestTheNoteNamesAFewNumbers(t *testing.T) {
	turn := &turnState{}
	turn.noteRead([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleTool, Content: "нищо"}})
	calls := []openai.ToolCall{{Function: openai.FunctionCall{Name: "web_fetch"}}}

	many := numbersOfTheWeb(turn, "21 евро, 32 евро, 43 евро, 54 евро, 65 евро, 76 евро, 87 евро, 98 евро, 109 евро", calls).Unfounded

	assert.Len(t, many, 9)
	assert.Equal(t, "„21 евро“, „32 евро“, „43 евро“, „54 евро“, „65 евро“, „76 евро“, „87 евро“, „98 евро“", named(many))
	assert.Empty(t, numbersOfTheWeb(turn, "21 евро", nil).Unfounded, "no internet in the turn")
	assert.Empty(t, numbersOfTheWeb(nil, "21 евро", calls).Unfounded, "nothing was read")
}

// The numbers of the first answer that are in the results are named as such, and so are the other prices of
// the results - with no word of the page.
func TestTheNoteNamesTheNumbersToKeep(t *testing.T) {
	mock := museumTurn("Билетът е 14 евро, а с превоз 71 евро.", "Билетът е 14 евро.")
	reg := &fakeToolRegistry{result: webResult("Erwachsene 14,00 EUR, Kinder 7,00 EUR, geöffnet bis 18:00")}

	content, _, _ := lookupTurn(t, mock, reg, allTurnTools, museumQuestion)

	assert.Equal(t, "Билетът е 14 евро.", content)
	last := mock.Requests[2].Messages[len(mock.Requests[2].Messages)-1].Content
	assert.Equal(t, fmt.Sprintf(numbersNote, "„71 евро“", fmt.Sprintf(numbersHeld, "„14 евро“")+fmt.Sprintf(numbersOthers, "„14,00 EUR“, „7,00 EUR“")), last)
}
