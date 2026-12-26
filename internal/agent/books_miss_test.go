package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
	"go-monolith/metrics"
)

// A question of the replay of 2026-11-28 the library has no book on.
const tomatoQuestion = "според книгите как се отглеждат домати в градината"

func cookbookPassages() map[string]interface{} {
	return map[string]interface{}{"status": "success", "results": []map[string]interface{}{
		{"file_name": "Avtor-Edno_-_Gotvarska_kniga_-_1111-b.pdf", "content": "ДОМАТИ С ЯЙЦА Продукти: 2 по-големи домата, 2 яйца …"},
		{"file_name": "Avtor-Dve_-_Retsepti_za_vseki_den_-_2222-b.pdf", "content": "заливаме с вода и изваряваме доматите в три води …"},
		{"file_name": "Avtor-Edno_-_Gotvarska_kniga_-_1111-b.pdf", "content": "лукът се върти непрекъснато в ръката …"},
	}}
}

func verdict(json string) openai.ChatCompletionResponse {
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: json}}}}
}

func booksMissCount(result string) float64 {
	c := metrics.BooksMiss.WithLabelValues(result)
	var m dto.Metric
	_ = c.Write(&m)
	return m.GetCounter().GetValue()
}

// searchThenAnswer: the forced search of the books, then the answer of the model.
func searchThenAnswer(judge openai.ChatCompletionResponse) *llm.MockLLM {
	return &llm.MockLLM{
		StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "c1", searchDocumentsTool, `{"query": "отглеждане на домати"}`)},
			{textChunk("отговорът на модела")},
		},
		Response: judge,
	}
}

func TestNoPassageOnTheSubjectIsSaidByTheCodeWithAnOfferOfTheInternet(t *testing.T) {
	model := searchThenAnswer(verdict(`{"subject": "отглеждане на домати в градината", "about": []}`))
	found, long := cookbookPassages(), strings.Repeat("лукът се реже ", 60)+"и накрая доматите."
	found["results"].([]map[string]interface{})[2]["content"] = long
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: found}}
	before := booksMissCount(booksMissOffered)
	var streamed strings.Builder
	ctx, _ := withTurn(context.Background(), "s")

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion}},
		toolDefinitions(), func(c, _ string) error { streamed.WriteString(c); return nil })

	require.NoError(t, err)
	assert.Equal(t, "Търсенето в книгите ти не намери нищо за „отглеждане на домати в градината“ — най-близките откъси са от "+
		"„Avtor Edno Gotvarska kniga“ и „Avtor Dve Retsepti za vseki den“, но не са за това.\n\nДа потърся ли в интернет?", content)
	assert.Equal(t, content, streamed.String(), "the client gets the answer too")
	assert.Len(t, model.Requests, 1, "no round of the model after the search")
	assert.EqualValues(t, 1, booksMissCount(booksMissOffered)-before)
	require.NotNil(t, model.LastSchema, "the passages were judged")
	judged := model.LastRequest.Messages[1].Content
	assert.Contains(t, judged, "Question: "+tomatoQuestion)
	assert.Contains(t, judged, "[2] Avtor Dve Retsepti za vseki den\nзаливаме с вода")
	assert.Contains(t, judged, long, "a whole paragraph")
}

func TestAPassageOnTheSubjectLeavesTheAnswerToTheModel(t *testing.T) {
	for name, judge := range map[string]openai.ChatCompletionResponse{
		"a passage on it":           verdict(`{"subject": "домати", "about": [2]}`),
		"a number outside the list": verdict(`{"subject": "домати", "about": [9]}`),
	} {
		t.Run(name, func(t *testing.T) {
			model := searchThenAnswer(judge)
			o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}

			content, _, err := ask(t, o, context.Background(), tomatoQuestion)

			require.NoError(t, err)
			assert.Equal(t, "отговорът на модела", content)
			assert.Len(t, model.Requests, 2)
		})
	}
}

// scoringTools is a search whose best passage the reranking model gave a score.
type scoringTools struct {
	*fakeToolRegistry
	score float64
}

func (s scoringTools) ExecuteTool(ctx context.Context, name string, args map[string]interface{}) (interface{}, error) {
	turnFrom(ctx).noteBestPassage(s.score)
	return s.fakeToolRegistry.ExecuteTool(ctx, name, args)
}

// A passage the reranking model is sure of is not judged (P181): the judge could only be wrong about it.
func TestAPassageTheRerankerIsSureOfIsNotJudged(t *testing.T) {
	for _, c := range []struct {
		score   float64
		content string
	}{
		{2.9, "отговорът на модела"},
		{0, "отговорът на модела"},
		{-0.1, "Търсенето в книгите ти не намери нищо за „домати“ — "},
	} {
		model := searchThenAnswer(verdict(`{"subject": "домати", "about": []}`))
		o := &Orchestrator{llmClient: model, tools: scoringTools{&fakeToolRegistry{result: cookbookPassages()}, c.score}}
		before := booksMissCount(booksMissFound)

		content, _, err := ask(t, o, context.Background(), tomatoQuestion)

		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(content, c.content), "%v: %s", c.score, content)
		assert.Equal(t, c.score < booksMissSure, model.LastSchema != nil, "judged: %v", c.score)
		assert.InDelta(t, booksMissCount(booksMissFound)-before, map[bool]float64{true: 1, false: 0}[c.score >= booksMissSure], 0)
	}

	// The score of a search after the first one, or in a turn that is not checked, says nothing.
	_, turn := withTurn(context.Background(), "s")
	turn.noteBestPassage(3)
	assert.False(t, turn.sureOfBooks())
	turn.watchBookSearch()
	turn.noteBestPassage(-3)
	turn.noteBookSearch(searchDocumentsTool, cookbookPassages())
	turn.noteBestPassage(3)
	assert.False(t, turn.sureOfBooks())
	turn.watchBookSearch()
	turn.noteBestPassage(3)
	assert.True(t, turn.sureOfBooks())
	turn.watchBookSearch()
	assert.False(t, turn.sureOfBooks(), "a new watch begins without it")
}

// failingJudge streams as its mock does, and its short call fails.
type failingJudge struct{ *llm.MockLLM }

func (f failingJudge) ChatWithJSONSchema(context.Context, openai.ChatCompletionRequest, interface{}) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("timeout")
}

func TestAFailedCheckLeavesTheAnswerToTheModel(t *testing.T) {
	for name, model := range map[string]llm.LLMClient{
		"an error":  failingJudge{searchThenAnswer(openai.ChatCompletionResponse{})},
		"no JSON":   searchThenAnswer(verdict("не мога")),
		"no choice": searchThenAnswer(openai.ChatCompletionResponse{}),
	} {
		t.Run(name, func(t *testing.T) {
			o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}
			before := booksMissCount(booksMissFailed)

			content, _, err := ask(t, o, context.Background(), tomatoQuestion)

			require.NoError(t, err)
			assert.Equal(t, "отговорът на модела", content)
			assert.EqualValues(t, 1, booksMissCount(booksMissFailed)-before)
		})
	}
}

func TestASearchThatFoundNoPassageIsSaidByTheCode(t *testing.T) {
	model := searchThenAnswer(openai.ChatCompletionResponse{})
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: map[string]interface{}{"status": "success", "results": []map[string]interface{}{}}}}

	content, _, err := ask(t, o, context.Background(), tomatoQuestion)

	require.NoError(t, err)
	assert.Equal(t, "Търсенето в книгите ти не намери нищо по този въпрос.\n\nДа потърся ли в интернет?", content)
	assert.Nil(t, model.LastSchema, "nothing to judge")
}

// A search that gave only passages of the earlier answer found the subject in the books - it is in
// that answer - so the model answers, with no "nothing in the books" and no judge (P144).
func TestOnlyPassagesOfTheEarlierAnswerLeaveTheAnswerToTheModel(t *testing.T) {
	earlier := map[string]interface{}{"status": "success", "results": []map[string]interface{}{
		{"file_name": "Avtor-Edno_-_Gotvarska_kniga_-_1111-b.pdf", "content": "ДОМАТИ С ЯЙЦА …", "from_earlier_answer": true},
	}}
	model := searchThenAnswer(openai.ChatCompletionResponse{})
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: earlier}}
	before := booksMissCount(booksMissEarlier)

	content, _, err := ask(t, o, context.Background(), tomatoQuestion)

	require.NoError(t, err)
	assert.Equal(t, "отговорът на модела", content)
	assert.Nil(t, model.LastSchema, "nothing to judge")
	assert.EqualValues(t, 1, booksMissCount(booksMissEarlier)-before)
}

func TestOnlyAQuestionToTheBooksWithTheInternetOnOfferIsChecked(t *testing.T) {
	skipped := map[string]interface{}{"status": statusSkipped, "results": []interface{}{}}
	for name, c := range map[string]struct {
		message string
		tools   []openai.Tool
		result  interface{}
	}{
		"not to the books":          {"как се отглеждат домати в градината?", toolDefinitions(), cookbookPassages()},
		"no internet":               {tomatoQuestion, onlyTool(toolDefinitions(), searchDocumentsTool), cookbookPassages()},
		"the books and the news":    {"според книгите и новините как се отглеждат домати", toolDefinitions(), cookbookPassages()},
		"the words of a book":       {"дай ми цитат от книгите за доматите", toolDefinitions(), cookbookPassages()},
		"a search that was skipped": {tomatoQuestion, toolDefinitions(), skipped},
	} {
		t.Run(name, func(t *testing.T) {
			model := searchThenAnswer(verdict(`{"subject": "домати", "about": []}`))
			model.StreamScript = append(model.StreamScript, []openai.ChatCompletionStreamResponse{textChunk("отговорът на модела")})
			o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: c.result}}
			ctx, _ := withTurn(context.Background(), "s")

			content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: c.message}}, c.tools, nil)

			require.NoError(t, err)
			assert.NotContains(t, content, booksMissQuestion)
			assert.Nil(t, model.LastSchema, "no check")
		})
	}
}

func TestTheButtonOfTheBooksIsCheckedToo(t *testing.T) {
	model := searchThenAnswer(verdict(`{"subject": "домати", "about": []}`))
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}
	ctx, turn := withTurn(context.Background(), "s")
	turn.setMode(ModeBooks)

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "как се отглеждат домати"}}, toolDefinitions(), nil)

	require.NoError(t, err)
	assert.Contains(t, content, booksMissQuestion)
	assert.True(t, codeanswers.AwaitsYes(content), "a client can put the buttons under it")
}

func TestTheOfferDropsAProposalThatWaited(t *testing.T) {
	e := newAttachmentEnv(t)
	model := searchThenAnswer(verdict(`{"subject": "домати", "about": []}`))
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}
	plans := withTasks(e, o)
	proposeTask(t, e, plans, "s")
	ctx, _ := withTurn(context.WithValue(context.Background(), api.ParsedUserIDKey, e.userID), "s")

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion}}, toolDefinitions(), nil)

	require.NoError(t, err)
	assert.Contains(t, content, booksMissQuestion)
	assert.True(t, codeanswers.AwaitsYes(content), "a client can put the buttons under it")
	waiting, err := plans.Proposed(context.Background(), e.userID, "s")
	require.NoError(t, err)
	assert.Nil(t, waiting, "the yes is for the question asked last: the task that waited is dropped")
}

func TestAYesToTheOfferSearchesTheInternet(t *testing.T) {
	offer := booksMissText("отглеждане на домати", nil)
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", "web_search", `{"query": "how to grow tomatoes"}`)},
		{textChunk("От интернет: …")},
	}}
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: "ok"}}
	ctx, _ := withTurn(context.Background(), "s")

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion},
		{Role: openai.ChatMessageRoleAssistant, Content: offer + codeanswers.HistoryToolNote(`search_documents "домати": 3 passages`)},
		{Role: openai.ChatMessageRoleUser, Content: "да"},
	}, toolDefinitions(), nil)

	require.NoError(t, err)
	assert.Equal(t, "От интернет: …", content)
	assert.Equal(t, []string{"web_search"}, toolNames(model.Requests[0].Tools))
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
}

func TestYesToWebOffer(t *testing.T) {
	turns := func(answer, reply string) []openai.ChatCompletionMessage {
		return []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion},
			{Role: openai.ChatMessageRoleAssistant, Content: answer},
			{Role: openai.ChatMessageRoleUser, Content: reply},
		}
	}
	tools := toolDefinitions()
	// The model's own offers, from the replay of 2026-11-28.
	for _, answer := range []string{
		booksMissText("домати", nil),
		"В книгите няма инструкции. Ако искаш, мога да потърся в интернет за подробни насоки за отглеждането им.",
		"Мога да потърся в интернет за конкретните параметри, ако искаш да разбереш как да го направиш правилно.",
		"В библиотеката няма. Ако искаш, можем да потърсим по-подробни методи в интернет за конкретни тренировъчни планове.",
		"Мога да потърся по интернет за текущите данъчни ставки в България, ако желаеш.",
	} {
		assert.True(t, yesToWebOffer(tools, turns(answer, "да")), answer)
	}
	assert.True(t, yesToWebOffer(tools, turns(booksMissText("домати", nil), "Да, давай")))
	for name, msgs := range map[string][]openai.ChatCompletionMessage{
		// The last question is another one: "да" is for it.
		"another question last": turns("Мога да потърся в интернет, ако желаеш. Да кажа ли какво знам за него от общата ми памет?", "да"),
		// Where to look is not said: the books, perhaps.
		"no place":         turns("Мога да потърся конкретни пропорции за някой от тези варианти, ако искаш.", "да"),
		"a no":             turns(booksMissText("домати", nil), "не"),
		"not a reply":      turns(booksMissText("домати", nil), "а какво пише за краставиците в книгите?"),
		"no answer before": {{Role: openai.ChatMessageRoleUser, Content: "да"}},
	} {
		assert.False(t, yesToWebOffer(tools, msgs), name)
	}
	assert.False(t, yesToWebOffer(onlyTool(tools, searchDocumentsTool), turns(booksMissText("домати", nil), "да")), "no internet on offer")
}

func TestBooksMissText(t *testing.T) {
	one := []bookPassage{{file: "Antichen-Avtor_-_Razmisli_-_3333-b.pdf"}, {file: "Antichen-Avtor_-_Razmisli_-_3333-b.pdf"}}
	assert.Equal(t, "Търсенето в книгите ти не намери нищо за „Марк Аврелий и гнева“ — най-близките откъси са от „Antichen Avtor Razmisli“, но не са за това.\n\nДа потърся ли в интернет?",
		booksMissText(" „Марк  Аврелий и гнева“. ", one))
	assert.Equal(t, "Търсенето в книгите ти не намери нищо по този въпрос.\n\nДа потърся ли в интернет?", booksMissText("", nil))
}

// "Според книгите кой е Зевс" searched for "Зевс", which is shorter than a question: it was skipped as
// filler, and the model said the library had no book (the replay of 2026-11-28).
func TestAShortQueryOfAQuestionIsSearched(t *testing.T) {
	e := newToolEnv(t)
	ctx := context.WithValue(context.Background(), api.ParsedUserIDKey, e.userID)

	res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, "според книгите кой е Зевс"), searchDocumentsTool, map[string]interface{}{"query": "Зевс"})
	require.NoError(t, err)
	assert.Equal(t, "success", res.(map[string]interface{})["status"])

	res, err = e.reg.ExecuteTool(WithCurrentQuery(ctx, "да"), searchDocumentsTool, map[string]interface{}{"query": "да"})
	require.NoError(t, err)
	assert.Equal(t, statusSkipped, res.(map[string]interface{})["status"], "filler to filler stays skipped")
}

// sentToBooksTurn asks a question the local model sent to the books; prepare changes the turn.
func sentToBooksTurn(t *testing.T, o *Orchestrator, question string, tools []openai.Tool, prepare func(*turnState)) string {
	t.Helper()
	ctx, turn := withTurn(context.Background(), "s")
	turn.setRouted(searchDocumentsTool)
	turn.setSentToBooks()
	if prepare != nil {
		prepare(turn)
	}
	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: question}}, tools, nil)
	require.NoError(t, err)
	return content
}

// searchThenWeb: the books, the internet, the answer.
func searchThenWeb(judge openai.ChatCompletionResponse) *llm.MockLLM {
	model := searchThenAnswer(judge)
	model.StreamScript = [][]openai.ChatCompletionStreamResponse{
		model.StreamScript[0],
		{toolCallChunk(0, "c2", "web_search", `{"query": "Мусала височина"}`)},
		{textChunk("Мусала е висок 2925 метра.")},
	}
	return model
}

// "Колко е висока Мусала?" was answered 2994 metres after a look at the books that gave nothing
// (2026-12-25): he did not ask for the books, the local model chose them, so the internet is searched.
func TestAFactTheBooksDoNotHoldIsSearchedInTheInternet(t *testing.T) {
	const question = "Колко е висока Мусала?"
	for name, c := range map[string]struct {
		found  map[string]interface{}
		judged bool
	}{
		"no passage at all":         {map[string]interface{}{"status": "success", "results": []map[string]interface{}{}}, false},
		"no passage on the subject": {cookbookPassages(), true},
	} {
		t.Run(name, func(t *testing.T) {
			model := searchThenWeb(verdict(`{"subject": "височина на Мусала", "about": []}`))
			o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: c.found}}
			before, offered := booksMissCount(booksMissWeb), booksMissCount(booksMissOffered)+booksMissCount(booksMissEmpty)

			content := sentToBooksTurn(t, o, question, toolDefinitions(), nil)

			assert.Equal(t, "Мусала е висок 2925 метра.", content)
			require.Len(t, model.Requests, 3)
			assert.Equal(t, []string{"web_search"}, toolNames(model.Requests[1].Tools))
			assert.Equal(t, "required", model.Requests[1].ToolChoice)
			assert.NotEqual(t, "required", model.Requests[2].ToolChoice, "the search is asked for once")
			assert.Equal(t, c.judged, model.LastSchema != nil)
			assert.EqualValues(t, 1, booksMissCount(booksMissWeb)-before)
			assert.EqualValues(t, offered, booksMissCount(booksMissOffered)+booksMissCount(booksMissEmpty), "nothing was offered")
		})
	}
}

func TestAFactTheBooksHoldIsAnsweredFromThem(t *testing.T) {
	model := searchThenAnswer(verdict(`{"subject": "домати", "about": [1]}`))
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}

	assert.Equal(t, "отговорът на модела", sentToBooksTurn(t, o, "как се готвят домати с яйца?", toolDefinitions(), nil))
	require.Len(t, model.Requests, 2)
	assert.NotEqual(t, "required", model.Requests[1].ToolChoice)
}

// The internet takes the place of the books only when they were not his own choice.
func TestTheInternetIsNotSearchedInThePlaceOfHisBooks(t *testing.T) {
	const question = "Колко е висока Мусала?"
	_, plain := withTurn(context.Background(), "s")
	plain.setSentToBooks()
	assert.True(t, missGoesToWeb(plain, toolDefinitions(), question))
	assert.False(t, missGoesToWeb(plain, onlyTool(toolDefinitions(), searchDocumentsTool), question), "no internet")
	assert.False(t, missGoesToWeb(nil, toolDefinitions(), question))
	for _, his := range []string{"имаш ли нещо за акне?", "какво пише в книгите за акне?", "провери в базата за акне", "кои документи са за акне",
		"какво има в библиотеката за акне", "дай ми цитат за гнева", "what do the books say about acne"} {
		assert.False(t, missGoesToWeb(plain, toolDefinitions(), his), his)
	}
	for name, change := range map[string]func(*turnState){
		"a button":      func(turn *turnState) { turn.setMode(ModeBooks) },
		"a pinned book": func(turn *turnState) { turn.setPinnedBook(codeanswers.SessionBook{}, true) },
		"both sources":  func(turn *turnState) { turn.markBooksAndWeb() },
		"his book":      func(turn *turnState) { turn.setBooksOfTalk([]retrieval.NamedFile{{}}) },
	} {
		_, turn := withTurn(context.Background(), "s")
		turn.setSentToBooks()
		change(turn)
		assert.False(t, missGoesToWeb(turn, toolDefinitions(), question), name)
	}
	_, words := withTurn(context.Background(), "s")
	words.setRouted(searchDocumentsTool)
	assert.False(t, missGoesToWeb(words, toolDefinitions(), question), "an author he named, not the choice of the model")
}
