package agent

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// searched is an answer whose record of tools has a search of the books.
func searched(content string) *db.Message {
	return &db.Message{Role: "assistant", Content: content,
		ToolLog: sql.NullString{String: `search_documents "география германия": 8 passages`, Valid: true}}
}

// The candidates of the owner's real messages (measured 2026-12-19: 110 of 404).
func TestRouteCandidates(t *testing.T) {
	for _, m := range []string{
		"нещо за акне?",
		"Какво ново по света",
		"Малко да си поговорим ,кажи ми колко кости има във човешкото тяло",
		"Изкарай ми инфо за Германия",
		"Имах предвид базата с документи по икономика ,как биха оценили ситуацията",
		"Провери във кои дни и по коя немска телевизия дават предаването Deal or not Deal",
		"Какво ще правим тази вечер",
		"kakvo e vitamin D i zashto e vajen",
		"Чудя се защо хората отлагат важните неща, има ли нещо по въпроса в четивата ти",
	} {
		assert.True(t, routeCandidate(m, nil), m)
	}
	for _, m := range []string{
		"",
		"Ще си почивам малко за сега .Ще се чуем пак",
		"Добре се справяш",
		"Mersi, leka nosht",
		"Месо със грах ,става много вкусно когато успея да го приготвя добре .не винаги се получава",
		"Добре ,започни с географията", // no search before it
	} {
		assert.False(t, routeCandidate(m, nil), m)
	}
	assert.True(t, routeCandidate("Добре ,започни с географията", searched("Германия е в Централна Европа…")), "a follow-up of a search")
	assert.False(t, routeCandidate("Добре ,започни с географията", &db.Message{Content: "Радвам се!"}), "nothing was looked up before")
	long := "Добре " + strings.Repeat("и после ", 7) + "започни"
	assert.False(t, routeCandidate(long, searched("…")), "a long message is no follow-up")
}

func TestReadRoute(t *testing.T) {
	model := liftModel(t, map[string]any{"route": "web"})
	o := &Orchestrator{llmClient: model}

	route, err := o.readRoute(context.Background(), "Намерих в интернет, че днес играят Ливърпул – Интер.", "само тези ли? провери пак")

	require.NoError(t, err)
	assert.Equal(t, routeWeb, route)
	assert.Equal(t, routePrompt, model.LastRequest.Messages[0].Content)
	assert.Equal(t, "Lili's previous answer: Намерих в интернет, че днес играят Ливърпул – Интер.\n\nHis message: само тези ли? провери пак",
		model.LastRequest.Messages[1].Content)
	assert.Zero(t, model.LastRequest.Temperature)
	assert.NotNil(t, model.LastSchema)

	_, err = o.readRoute(context.Background(), "", "нещо за акне?")
	require.NoError(t, err)
	assert.Equal(t, "His message: нещо за акне?", model.LastRequest.Messages[1].Content, "no answer before: only the message")

	_, err = o.readRoute(context.Background(), strings.Repeat("я", 500), "x")
	require.NoError(t, err)
	assert.Equal(t, "Lili's previous answer: "+strings.Repeat("я", routePrevRunes)+"\n\nHis message: x", model.LastRequest.Messages[1].Content)
}

func TestReadRouteFails(t *testing.T) {
	_, err := (&Orchestrator{}).readRoute(context.Background(), "", "x")
	require.Error(t, err, "no model")
	broken := &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "книги"}}}}}
	_, err = (&Orchestrator{llmClient: broken}).readRoute(context.Background(), "", "x")
	require.Error(t, err, "not the JSON asked for")
	_, err = (&Orchestrator{llmClient: liftModel(t, map[string]any{"route": "memories"})}).readRoute(context.Background(), "", "x")
	require.Error(t, err, "a road there is not")
	_, err = (&Orchestrator{llmClient: &llm.MockLLM{}}).readRoute(context.Background(), "", "x")
	require.Error(t, err, "no answer")
}

func TestFirstToolOf(t *testing.T) {
	tools := toolDefinitions()
	routed := func(tool string) *turnState {
		_, turn := withTurn(context.Background(), "s")
		turn.setRouted(tool)
		return turn
	}
	_, notChosen := withTurn(context.Background(), "s")

	// Not chosen (off, failed): the words, as before.
	assert.Equal(t, searchDocumentsTool, firstToolOf(nil, tools, "Какво ще правим тази вечер"))
	assert.Equal(t, searchDocumentsTool, firstToolOf(notChosen, tools, "Какво ще правим тази вечер"))
	// Chosen: the broad words step back.
	assert.Empty(t, firstToolOf(routed(""), tools, "Какво ще правим тази вечер"))
	assert.Equal(t, "web_search", firstToolOf(routed("web_search"), tools, "Колко струва биткойн в момента"))
	assert.Equal(t, searchDocumentsTool, firstToolOf(routed(searchDocumentsTool), tools, "нещо за акне?"))
	assert.Equal(t, listDocumentsTool, firstToolOf(routed(listDocumentsTool), tools, "Какви книги имам"))
	// The narrow words name the road by themselves.
	assert.Equal(t, "create_memory", firstToolOf(routed(""), tools, "Запомни, че живея в Бремен"))
	assert.Equal(t, "web_search", firstToolOf(routed(searchDocumentsTool), tools, "Опитай да намериш в интернет статия за OCR"))
	assert.Equal(t, searchDocumentsTool, firstToolOf(routed("web_search"), tools, booksAndNews))
	assert.Equal(t, searchDocumentsTool, firstToolOf(routed(""), tools, "Кажи ми според книгите какво е щастие"))
	// A tool that is not on offer is not forced.
	assert.Empty(t, firstToolOf(routed("web_search"), onlyTool(tools, searchDocumentsTool), "Колко струва биткойн в момента"))
}

// The first round offers the one tool the model chose and requires a call.
func TestTheRoadTheModelChoseIsForced(t *testing.T) {
	local := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", "web_search", `{"query": "bitcoin price"}`)},
		{textChunk("Около 90 000 $.")},
	}}
	o := &Orchestrator{llmClient: local, tools: &fakeToolRegistry{result: "BTC $90,012.40"}}
	ctx, turn := withTurn(context.Background(), "s")
	turn.setRouted("web_search")

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "Колко струва биткойн в момента"}}, toolDefinitions(), nil)

	require.NoError(t, err)
	assert.Equal(t, "Около 90 000 $.", content)
	assert.Equal(t, []string{"web_search"}, toolNames(local.Requests[0].Tools))
	assert.Equal(t, "required", local.Requests[0].ToolChoice)
}

// The whole turn: on, the model says "none" and nothing is forced where the words forced the books;
// off, the words decide as before.
func TestTheModelTakesTheBooksAwayFromSmallTalk(t *testing.T) {
	for name, tc := range map[string]struct {
		on     bool
		answer any
		forced bool
	}{
		"on":                         {true, map[string]any{"route": "none"}, false},
		"off":                        {false, map[string]any{"route": "none"}, true},
		"a broken answer: the words": {true, "книги", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			model := liftModel(t, tc.answer)
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Да гледаме филм.")}
			o := orchestratorWith(t, e, model)
			if tc.on {
				o.WithRouteByModel()
			}

			out := liftChat(t, o, e, "route-"+strings.ReplaceAll(name, " ", "-"), "Какво ще правим тази вечер")

			assert.Contains(t, out, "Да гледаме филм.")
			require.NotEmpty(t, model.Requests)
			if tc.forced {
				assert.Equal(t, "required", model.Requests[0].ToolChoice)
				assert.Equal(t, []string{searchDocumentsTool}, toolNames(model.Requests[0].Tools))
			} else {
				assert.Nil(t, model.Requests[0].ToolChoice, "nothing forced")
			}
		})
	}
}

// The whole turn: what an author of the library says is searched whatever the first word is, and the
// model is not asked about the road ("Сравни какво казват Сенека и Марк Аврелий за смъртта" got no
// search, 2026-12-22). Whether there is such a book is a question to the list (when it is one the
// code does not answer by itself), and an author that is not in the library changes nothing.
func TestAQuestionAboutANamedAuthorIsSearched(t *testing.T) {
	for name, tc := range map[string]struct{ message, forced string }{
		"what he says":       {"Сравни какво казват Фройд и стоиците за смъртта", searchDocumentsTool},
		"whether he is here": {"Имаш ли книга на Фройд за сънищата?", listDocumentsTool},
		"he is not here":     {"Сравни какво казват Кант и стоиците за смъртта", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			f, err := e.db.Queries.CreateIngestedFile(context.Background(), db.CreateIngestedFileParams{
				UserID: e.userID, FileName: "1473-b.pdf", FileHash: "hash-" + uuid.NewString(),
				MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
			})
			require.NoError(t, err)
			e.card(t, f.ID, "Неврозите", "Неврозите", "Sigmund Freud", "Зигмунд Фройд", "bulgarian")
			model := liftModel(t, map[string]any{"route": "none"})
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Добре.")}

			liftChat(t, orchestratorWith(t, e, model).WithRouteByModel(), e, "named-"+strings.ReplaceAll(name, " ", "-"), tc.message)

			require.NotEmpty(t, model.Requests)
			if tc.forced == "" {
				assert.Nil(t, model.Requests[0].ToolChoice, "nothing forced")
				return
			}
			assert.Equal(t, "required", model.Requests[0].ToolChoice)
			assert.Equal(t, []string{tc.forced}, toolNames(model.Requests[0].Tools))
		})
	}
}

// Only the books the model chose are "sent": a fact they do not hold goes on to the internet (missGoesToWeb).
func TestTheRoadToTheBooksIsKept(t *testing.T) {
	for route, sent := range map[string]bool{routeBooks: true, routeWeb: false, routeNone: false} {
		o := &Orchestrator{llmClient: liftModel(t, map[string]any{"route": route})}
		ctx, turn := withTurn(context.Background(), "s")

		o.routeTurn(ctx, "Колко е висока Мусала?", nil, turn)

		assert.Equal(t, sent, turn.sentToBooks(), route)
	}
}
