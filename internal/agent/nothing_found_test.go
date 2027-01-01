package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/llm"
)

// booksThenWeb gives the books and the internet their own results; a nil web is an internet that is down.
type booksThenWeb struct {
	books, web any
	executed   []string
}

func (r *booksThenWeb) ExecuteTool(ctx context.Context, name string, _ map[string]interface{}) (interface{}, error) {
	r.executed = append(r.executed, name)
	if name != "web_search" {
		turnFrom(ctx).addSources([]api.SourceInfo{{ChunkID: uuid.New(), FileName: "Gotvarska kniga.pdf"}})
		return r.books, nil
	}
	if r.web == nil {
		return nil, errors.New("web_search API returned status 502")
	}
	return r.web, nil
}

// fromWeb is an answer of the search as callWebTool wraps it.
func fromWeb(answer map[string]any) map[string]any {
	return map[string]any{"source": "web", "untrusted": true, "notice": webContentNotice, "result": answer}
}

func webResults(texts ...string) map[string]any {
	list := []any{}
	for _, text := range texts {
		list = append(list, map[string]any{"title": "", "text": text})
	}
	return fromWeb(map[string]any{"results": list})
}

const musala = "Колко е висока Мусала?"

// The books have nothing and the internet is down or has nothing: the model gave a number from memory
// 4 times of 4 (P196). It is not asked any more.
func TestNothingInTheBooksAndNothingInTheInternetIsSaidByTheCode(t *testing.T) {
	for name, c := range map[string]struct {
		web          any
		text, result string
	}{
		"no results":             {webResults(), nothingFoundText, booksMissWebEmpty},
		"results without a word": {webResults("", ""), nothingFoundText, booksMissWebEmpty},
		"no list of results":     {fromWeb(map[string]any{"results": nil, "request": strings.Repeat("a", 80)}), nothingFoundText, booksMissWebEmpty},
		"an empty answer":        {fromWeb(map[string]any{}), nothingFoundText, booksMissWebEmpty},
		"the internet is down":   {nil, webFailedText, booksMissWebFailed},
	} {
		t.Run(name, func(t *testing.T) {
			model := searchThenWeb(verdict(`{"subject": "височина на Мусала", "about": []}`))
			tools := &booksThenWeb{books: cookbookPassages(), web: c.web}
			o := &Orchestrator{llmClient: model, tools: tools}
			before := booksMissCount(c.result)
			ctx, way := passport.Start(context.Background())
			ctx, turn := withTurn(ctx, "s")
			turn.setRouted(searchDocumentsTool)
			turn.setSentToBooks()
			var streamed strings.Builder

			content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: musala}},
				toolDefinitions(), func(c, _ string) error { streamed.WriteString(c); return nil })

			require.NoError(t, err)
			assert.Equal(t, c.text, content, "no check finds it wrong either")
			assert.Equal(t, content, streamed.String())
			assert.Equal(t, []string{searchDocumentsTool, "web_search"}, tools.executed)
			assert.Len(t, model.Requests, 2, "the model writes nothing")
			assert.Empty(t, turn.foundSources(), "no book is named under it")
			assert.EqualValues(t, 1, booksMissCount(c.result)-before)
			assert.Equal(t, c.result, way.Steps()[passport.StepBooksMiss].What)
			assert.Equal(t, passport.Used, way.Steps()[passport.StepBooksMiss].State)
		})
	}
}

func TestWhatTheInternetGaveIsAnsweredByTheModel(t *testing.T) {
	for name, web := range map[string]any{
		"a result":              webResults("", "Мусала е 2925 метра."),
		"an answer of new form": fromWeb(map[string]any{"items": []any{strings.Repeat("Мусала е 2925 метра. ", 5)}}),
	} {
		t.Run(name, func(t *testing.T) {
			o := &Orchestrator{llmClient: searchThenWeb(verdict(`{"subject": "Мусала", "about": []}`)), tools: &booksThenWeb{books: cookbookPassages(), web: web}}
			assert.Equal(t, "Мусала е висок 2925 метра.", sentToBooksTurn(t, o, musala, toolDefinitions(), nil))
		})
	}
}

// Of two searches in a round one that brought something is enough.
func TestOneSearchOfTwoIsEnough(t *testing.T) {
	_, turn := withTurn(context.Background(), "s")
	assert.Equal(t, webNotSearched, turn.webOutcome())
	turn.noteWebOutcome(nil)
	assert.Equal(t, webFailed, turn.webOutcome())
	turn.noteWebOutcome(webResults())
	assert.Equal(t, webEmpty, turn.webOutcome())
	turn.noteWebOutcome(nil)
	assert.Equal(t, webEmpty, turn.webOutcome())
	turn.noteWebOutcome(webResults("нещо"))
	turn.noteWebOutcome(webResults())
	assert.Equal(t, webBrought, turn.webOutcome())
}

// He says yes to the offer of the code after empty books, or to one more try: the same holds. After an offer
// of the model's own the books may never have been looked in, and a search he asked for himself says nothing of them.
func TestAYesAfterEmptyBooksWithNothingInTheInternet(t *testing.T) {
	record := codeanswers.HistoryToolNote(`search_documents "Мусала": 3 passages`)
	turns := func(before, his string) []openai.ChatCompletionMessage {
		return []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion},
			{Role: openai.ChatMessageRoleAssistant, Content: before},
			{Role: openai.ChatMessageRoleUser, Content: his},
		}
	}
	for name, c := range map[string]struct {
		messages []openai.ChatCompletionMessage
		content  string
	}{
		"the offer of the code":  {turns(booksMissText("домати", nil)+record, "да"), nothingFoundText},
		"no subject":             {turns(booksMissText("", nil), "Да, давай"), nothingFoundText},
		"one more try":           {turns(webFailedText+record, "да"), nothingFoundText},
		"an offer of the model":  {turns("Ако искаш, мога да потърся в интернет.", "да"), "отговорът на модела"},
		"he asks for it himself": {turns(booksMissText("домати", nil), "потърси в интернет колко е висока Мусала"), "отговорът на модела"},
	} {
		t.Run(name, func(t *testing.T) {
			model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
				{toolCallChunk(0, "c1", "web_search", `{"query": "tomatoes"}`)},
				{textChunk("отговорът на модела")},
			}}
			o := &Orchestrator{llmClient: model, tools: &booksThenWeb{web: webResults()}}
			ctx, _ := withTurn(context.Background(), "s")

			content, _, err := o.generateResponse(ctx, c.messages, toolDefinitions(), nil)

			require.NoError(t, err)
			assert.Equal(t, c.content, content)
		})
	}
}

func TestTheTextsOfNothingFound(t *testing.T) {
	assert.True(t, codeanswers.AwaitsYes(webFailedText), "a client can put the buttons under it")
	assert.False(t, codeanswers.AwaitsYes(nothingFoundText))
	yes := func(answer string) bool {
		return yesToWebOffer(toolDefinitions(), []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleAssistant, Content: answer}, {Role: openai.ChatMessageRoleUser, Content: "да"}})
	}
	assert.True(t, yes(webFailedText), "a yes searches again")
	assert.False(t, yes(nothingFoundText), "the same search would find the same nothing")
}

func TestOnlySourcesTheClientHasNotSeenAreLeftOut(t *testing.T) {
	_, turn := withTurn(context.Background(), "s")
	turn.addSources([]api.SourceInfo{{ChunkID: uuid.New(), FileName: "a.pdf"}})
	require.Len(t, turn.newSources(), 1)
	turn.addSources([]api.SourceInfo{{ChunkID: uuid.New(), FileName: "b.pdf"}})
	turn.leaveOutSources()
	require.Len(t, turn.foundSources(), 1)
	assert.Equal(t, "a.pdf", turn.foundSources()[0].FileName)
	assert.Empty(t, turn.newSources())
	(*turnState)(nil).leaveOutSources()
}
