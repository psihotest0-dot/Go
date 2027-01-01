package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

const herCode = "Готово, мило мое!\n```python\ndef broi(xs):\n    return len(xs)\n```\nПрегръщам те."

// everything is what is sent with a request: its messages, its tools and its calls.
func everything(t *testing.T, req openai.ChatCompletionRequest) string {
	t.Helper()
	raw, err := json.Marshal(req)
	require.NoError(t, err)
	return string(raw)
}

func toolNamesOf(req openai.ChatCompletionRequest) []string {
	var names []string
	for _, tool := range req.Tools {
		names = append(names, tool.Function.Name)
	}
	return names
}

// personalTalk is a conversation with something of his in every place a prompt takes it from.
func personalTalk(t *testing.T, e *attachmentEnv, session, message string) {
	t.Helper()
	_, err := e.db.SqlDB.ExecContext(context.Background(), "INSERT INTO global_rules (user_id, key, value) VALUES ($1, 'k', 'Правило за Тайнавода')", e.userID)
	require.NoError(t, err)
	writeDiaryEntry(t, e, e.userID, "Разказа ми за Тайнавода.", "Обича да го слушам.")
	storeTurnMessages(t, e, session,
		[2]string{"user", "Живея в Тайнавода и съм тъжен."}, [2]string{"assistant", "До теб съм, в Тайнавода."},
		[2]string{"user", "напиши ми функция, която брои списък"}, [2]string{"assistant", herCode},
		[2]string{"user", message})
}

func paidOrchestrator(t *testing.T, e *attachmentEnv, local, paid *llm.MockLLM) *Orchestrator {
	t.Helper()
	return orchestratorWith(t, e, local).WithPaidModel(paid, "deepseek-flash", true).WithPaidTasks(PaidTasks{Code: true, Web: true, Analyze: true}).WithExplainCloud(true)
}

// takeTurn prepares a turn and answers it.
func takeTurn(t *testing.T, o *Orchestrator, e *attachmentEnv, ctx context.Context, req ChatRequest) (string, preparedTurn) {
	t.Helper()
	prep, err := o.prepareTurn(ctx, e.userID, req, false)
	require.NoError(t, err)
	content, _, err := o.generateResponse(prep.ctx, prep.messages, prep.tools, nil)
	require.NoError(t, err)
	return content, prep
}

// The task goes out and nothing else: not the profile, the diary, the rules or the words of the talk.
func TestOnlyTheTaskGoesOut(t *testing.T) {
	e := newAttachmentEnv(t)
	local, paid := say("локално"), say("облак")
	o := paidOrchestrator(t, e, local, paid)
	const message = "добави и проверка за празен списък"
	personalTalk(t, e, "s", message)
	before := routeCount("paid", paidCode)

	content, prep := takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})

	assert.Equal(t, "облак", content)
	assert.Equal(t, answeredBy{Provider: "deepseek", Model: "deepseek-flash"}, prep.turn.answeredByWhom())
	assert.EqualValues(t, 1, routeCount("paid", paidCode)-before)
	assert.Empty(t, local.Requests)
	require.Len(t, paid.Requests, 1)
	sent := everything(t, paid.Requests[0])
	for _, his := range []string{"Тайнавода", "Прегръщам", "мило мое", "тъжен"} {
		assert.NotContains(t, sent, his)
	}
	turn := strings.Join(contents(prep.messages), "\n")
	for _, there := range []string{"Правило за Тайнавода", "Разказа ми за Тайнавода", "Живея в Тайнавода"} {
		assert.Contains(t, turn, there, "the turn itself has it, for the local model")
	}
	assert.Contains(t, paid.Requests[0].Messages[1].Content, "Yours:\n```python\ndef broi(xs):", "the code of the talk goes along")
	assert.Equal(t, "user: "+message, contents(paid.Requests[0].Messages)[2], "his words, without the notes for the talk")
	for _, name := range toolNamesOf(paid.Requests[0]) {
		assert.Contains(t, paidTaskTools[paidCode], name)
	}
	assert.EqualValues(t, float32(paidCodeTemperature), paid.Requests[0].Temperature)
}

// The paid model is the woman of his level too, and still gets nothing of his.
func TestATaskGoesOutWithTheCharacterOfTheLevel(t *testing.T) {
	e := newAttachmentEnv(t)
	paid := say("облак")
	o := paidOrchestrator(t, e, say("локално"), paid).WithRelationCharacters()
	setRelationLevel(t, e, e.userID, 3)
	const message = "добави и проверка за празен списък"
	personalTalk(t, e, "s", message)

	takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})

	require.Len(t, paid.Requests, 1)
	system := paid.Requests[0].Messages[0].Content
	assert.Contains(t, system, relationCharacterFor(3).Intro)
	assert.NotContains(t, system, "his closest friend and a little more")
	assert.NotContains(t, everything(t, paid.Requests[0]), "Тайнавода")
}

// Code goes into a file only when he speaks of one; the other tools of the task stay.
func TestThePaidModelWritesCodeIntoAFileOnlyWhenAsked(t *testing.T) {
	e := newAttachmentEnv(t)
	o := paidOrchestrator(t, e, say("локално"), say("облак"))
	personalTalk(t, e, "s", "ок")
	for message, want := range map[string]bool{
		"добави и проверка за празен списък":                    false,
		"напиши ми функция на python, която смята ДДС":          false,
		"напиши ми скрипт, който брои редове, и го запиши":      true,
		"добави проверка за празен списък и го запази във файл": true,
	} {
		storeTurnMessages(t, e, "s", [2]string{"assistant", herCode}, [2]string{"user", message})
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)
		require.NoError(t, err)
		task := prep.turn.paidTask()
		require.NotNil(t, task, message)
		assert.Equal(t, paidCode, task.kind, message)
		assert.Equal(t, want, slices.ContainsFunc(task.tools, isFileTool), message)
		assert.Contains(t, task.tools, readAttachmentTool, message)
	}
	assert.Contains(t, paidTaskTools[paidCode], filesStubTool, "the list itself is not changed")
}

// Which message is which task, with all the switches on and the talk of personalTalk before it.
func TestWhichTurnsAreTasks(t *testing.T) {
	e := newAttachmentEnv(t)
	o := paidOrchestrator(t, e, say("локално"), say("облак"))
	personalTalk(t, e, "s", "ок")
	kind := func(t *testing.T, req ChatRequest) string {
		t.Helper()
		storeTurnMessages(t, e, req.SessionID, [2]string{"assistant", herCode}, [2]string{"user", req.Content})
		prep, err := o.prepareTurn(context.Background(), e.userID, req, false)
		require.NoError(t, err)
		if task := prep.turn.paidTask(); task != nil {
			return task.kind
		}
		return ""
	}
	for message, want := range map[string]string{
		"напиши ми функция, която смята ДДС":             paidCode,
		"направи ми sql заявка за клиентите без поръчки": paidCode,
		"защо връща грешка при празен списък?":           paidCode,
		"не работи":                          paidCode,
		"провери го":                         paidCode,
		"какво мислиш за кода?":              paidCode,
		"виж това\n```js\nconst a = 1;\n```": paidCode,
		"какво прави това\nimport os\nfor f in os.listdir():\n  print(f)": paidCode,
		"потърси в интернет кога е следващият мач на Левски":              paidWeb,
		"Обясни ми какво са горутините в Go":                              paidExplain,
		"Какво казва Марк Аврелий за смъртта":                             paidLibrary,
		"какво пише в книгите за смъртта?":                                paidLibrary,

		"добре съм, а ти?":                                       "",
		"защо си тъжна?":                                         "",
		"липсваш ми, направи го пак":                             "",
		"имам проблем в работата с шефа":                         "",
		"Запомни, че пия кафето без захар":                       "",
		"Благодаря ти, много си мила":                            "",
		"какви книги имаш за Go?":                                "",
		"според документите и новините какво става със златото?": "",
	} {
		assert.Equal(t, want, kind(t, ChatRequest{SessionID: "s", Content: message}), message)
	}
	assert.Equal(t, paidWeb, kind(t, ChatRequest{SessionID: "s", Content: "мачовете днес", Mode: ModeWeb}), "the button")
	assert.Empty(t, kind(t, ChatRequest{SessionID: "s", Content: "напиши ми функция", Mode: ModeFiles}))

	o.WithPaidTasks(PaidTasks{}).WithExplainCloud(false).WithPaidModel(o.paid, o.paidName, false)
	for _, message := range []string{"Какво казва Марк Аврелий за смъртта", "напиши ми функция, която смята ДДС", "потърси в интернет кога е следващият мач на Левски", "Обясни ми какво са горутините в Go"} {
		assert.Empty(t, kind(t, ChatRequest{SessionID: "s", Content: message}), "the switches are off: %s", message)
	}
}

// The local model, which has the talk, writes the query; the paid one reads what was found and answers.
func TestTheQueryOfASearchIsWrittenAtHome(t *testing.T) {
	e := newAttachmentEnv(t)
	local := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Търся, Тайнавода."), toolCallChunk(0, "c1", "web_search", `{"query":"мач Левски"}`)}}}
	paid := say("В събота.")
	o := paidOrchestrator(t, e, local, paid)
	o.tools = &fakeToolRegistry{result: map[string]any{"text": "Левски играе в събота"}}
	const message = "потърси в интернет кога е следващият мач на Левски"
	personalTalk(t, e, "s", message)

	content, prep := takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})

	assert.Contains(t, content, "В събота.")
	assert.Equal(t, "deepseek", prep.turn.answeredByWhom().Provider)
	require.Len(t, local.Requests, 1)
	assert.Contains(t, everything(t, local.Requests[0]), "Тайнавода")
	require.Len(t, paid.Requests, 1)
	sent := everything(t, paid.Requests[0])
	assert.NotContains(t, sent, "Тайнавода")
	assert.Contains(t, sent, "мач Левски")
	assert.Contains(t, sent, "Левски играе в събота")
	assert.NotContains(t, sent, "def broi", "code goes with code only")
}

// A question to the books: until 2026-12-26 the whole turn went out with it, the rules, the diary and the talk.
func TestAQuestionToTheBooksGoesOutWithItsPassagesAlone(t *testing.T) {
	e := newAttachmentEnv(t)
	local := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Търся, Тайнавода."), toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"Марк Аврелий смърт"}`)}}}
	paid := say("Че е част от природата.")
	o := paidOrchestrator(t, e, local, paid).WithPaidTasks(PaidTasks{})
	o.tools = &fakeToolRegistry{result: map[string]any{"text": "Смъртта е дело на природата"}}
	const message = "Какво казва Марк Аврелий за смъртта"
	personalTalk(t, e, "s", message)
	before := routeCount("paid", paidLibrary)

	content, prep := takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})

	assert.Contains(t, content, "Че е част от природата.")
	assert.Equal(t, "deepseek", prep.turn.answeredByWhom().Provider)
	assert.EqualValues(t, 1, routeCount("paid", paidLibrary)-before)
	require.Len(t, local.Requests, 1)
	assert.Contains(t, everything(t, local.Requests[0]), "Тайнавода", "the query is written with the talk")
	require.Len(t, paid.Requests, 1)
	sent := everything(t, paid.Requests[0])
	for _, his := range []string{"Тайнавода", "Прегръщам", "тъжен", "def broi"} {
		assert.NotContains(t, sent, his)
	}
	for _, there := range []string{message, "Марк Аврелий смърт", "Смъртта е дело на природата"} {
		assert.Contains(t, sent, there)
	}
	for _, name := range toolNamesOf(paid.Requests[0]) {
		assert.Contains(t, paidTaskTools[paidLibrary], name)
	}
}

// An attached document goes out alone, without the other files of the conversation.
func TestTheAnalysedDocumentGoesOutAlone(t *testing.T) {
	e := newAttachmentEnv(t)
	model := analysisModel(t, docTopic{Category: "general"})
	paid := say("Анализът.")
	o := analysisOrchestrator(t, e, model).WithPaidModel(paid, "deepseek-flash", true).WithPaidTasks(PaidTasks{Analyze: true})
	e.attach(t, e.userID, "s", "smetki.txt", "личната сметка на Тайнавода")
	e.attach(t, e.userID, "s", "statia.txt", "Статия за почвата.")
	storeTurnMessages(t, e, "s", [2]string{"user", "анализирай statia.txt"})

	content, _ := takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: "анализирай statia.txt", Mode: ModeAnalyze})

	assert.Contains(t, content, "Анализът.")
	require.Len(t, paid.Requests, 1)
	sent := everything(t, paid.Requests[0])
	assert.Contains(t, sent, "Статия за почвата.")
	assert.Contains(t, sent, "[Note", "the recipe of the analysis goes along")
	assert.NotContains(t, sent, "Тайнавода")
	assert.NotContains(t, sent, "smetki.txt")
}

// "Какво е хемоглобин?" right after he attached his results: the file stays at home, whoever answers.
func TestAnExplanationNeverTakesAnAttachedFileAlong(t *testing.T) {
	e := newAttachmentEnv(t)
	local, paid := say("локално"), say("облак")
	o := paidOrchestrator(t, e, local, paid)
	const message = "Какво е хемоглобин?"
	e.attach(t, e.userID, "s", "rezultati.txt", "Хемоглобин 90, пациент от Тайнавода")
	storeTurnMessages(t, e, "s", [2]string{"user", message})
	takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})
	for _, req := range paid.Requests {
		assert.NotContains(t, everything(t, req), "Тайнавода")
		assert.NotContains(t, everything(t, req), "rezultati.txt")
	}
}

// The paid model refuses, breaks before its first word or is not allowed: the local one answers from its own
// request, and has the turn to its end.
func TestATaskGoesHomeWhenThePaidModelDoesNotTakeIt(t *testing.T) {
	refused := &llm.MockLLM{StreamErrors: []error{llm.ErrSpendCap}, StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("облак")}}
	for name, paid := range map[string]llm.LLMClient{"refused": refused, "broken": brokenLLM{}} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			local := say("локално")
			o := paidOrchestrator(t, e, local, refused)
			o.paid = paid
			const message = "добави и проверка за празен списък"
			personalTalk(t, e, "s", message)
			before := routeCount("local", "fallback")

			content, prep := takeTurn(t, o, e, context.Background(), ChatRequest{SessionID: "s", Content: message})

			assert.Equal(t, "локално", content)
			assert.Equal(t, answeredBy{Provider: "local"}, prep.turn.answeredByWhom())
			assert.EqualValues(t, 1, routeCount("local", "fallback")-before)
			require.Len(t, local.Requests, 1)
			assert.Contains(t, everything(t, local.Requests[0]), "Тайнавода", "the whole request of the turn")
		})
	}
}

// brokenLLM opens a stream that brings nothing.
type brokenLLM struct{}

type brokenStream struct{}

func (brokenStream) Recv() (openai.ChatCompletionStreamResponse, error) {
	return openai.ChatCompletionStreamResponse{}, errors.New("connection reset")
}
func (brokenStream) Close() error { return nil }

func (brokenLLM) ChatStream(context.Context, openai.ChatCompletionRequest) (llm.Stream, error) {
	return brokenStream{}, nil
}
func (brokenLLM) Chat(context.Context, openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("no")
}
func (brokenLLM) ChatWithJSONSchema(context.Context, openai.ChatCompletionRequest, interface{}) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, errors.New("no")
}

// The button of the conversation decides first, either way.
func TestTheButtonDecidesBeforeATask(t *testing.T) {
	e := newAttachmentEnv(t)
	const message = "добави и проверка за празен списък"
	personalTalk(t, e, "s", message)
	req := ChatRequest{SessionID: "s", Content: message}

	local, paid := say("локално"), say("облак")
	content, _ := takeTurn(t, paidOrchestrator(t, e, local, paid), e, WithLLMChoice(context.Background(), no()), req)
	assert.Equal(t, "локално", content)
	assert.Empty(t, paid.Requests)

	content, _ = takeTurn(t, paidOrchestrator(t, e, local, paid), e, WithLLMChoice(context.Background(), yes()), req)
	assert.Equal(t, "облак", content)
	assert.Contains(t, everything(t, paid.Requests[0]), "Тайнавода", "a conversation he sent to the cloud goes whole")
}

// What does not look as it should stays at home.
func TestARequestThatMayNotGoOut(t *testing.T) {
	user := func(s string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: s}
	}
	call := func(name string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "думи",
			ToolCalls: []openai.ToolCall{{ID: "1", Function: openai.FunctionCall{Name: name}}}}
	}
	result := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleTool, ToolCallID: "1", Content: "намерено"}
	task := &paidTask{kind: paidCode, tools: paidTaskTools[paidCode], turnLen: 2, asked: "въпрос",
		messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleSystem, Content: "задача"}, user("въпрос")}}
	talk := []openai.ChatCompletionMessage{user("лично"), user("въпрос")}
	req := func(rest ...openai.ChatCompletionMessage) openai.ChatCompletionRequest {
		return openai.ChatCompletionRequest{Messages: append(append([]openai.ChatCompletionMessage{}, talk...), rest...), Tools: toolDefinitions()}
	}

	out, ok := task.request(req(call(searchDocumentsTool), result))
	require.True(t, ok)
	assert.Equal(t, []string{"system: задача", "user: въпрос", "assistant: думи", "tool: намерено"}, contents(out.Messages))
	assert.NotContains(t, toolNamesOf(out), "search_memories")
	assert.NotContains(t, toolNamesOf(out), createMemoryTool)

	noted := req()
	noted.Messages[1] = user("въпрос\n\nбележка")
	out, ok = task.request(noted)
	require.True(t, ok)
	assert.Equal(t, "user: въпрос\n\nбележка", contents(out.Messages)[1], "a note the turn got since goes along")
	assert.Equal(t, "въпрос", task.messages[1].Content, "the task itself is not changed")

	_, ok = task.request(req(call("search_memories"), result))
	assert.False(t, ok, "what was found in the memories stays at home")
	_, ok = task.request(openai.ChatCompletionRequest{Messages: []openai.ChatCompletionMessage{user("лично"), user("друго")}})
	assert.False(t, ok, "not the message of the task")
	_, ok = task.request(openai.ChatCompletionRequest{Messages: talk[:1]})
	assert.False(t, ok)
	forced := req()
	forced.Tools, forced.ToolChoice = onlyTool(toolDefinitions(), createMemoryTool), "required"
	_, ok = task.request(forced)
	assert.False(t, ok, "a round that must use a tool of the memories")

	for kind, tool := range map[string]string{paidWeb: "web_search", paidLibrary: searchDocumentsTool} {
		looks := *task
		looks.kind, looks.tools = kind, paidTaskTools[kind]
		_, ok = looks.request(req())
		assert.False(t, ok, "the query is written at home: %s", kind)
		out, ok = looks.request(req(call(tool), result))
		require.True(t, ok, kind)
		assert.Equal(t, "assistant: ", contents(out.Messages)[2], "the words next to the call are of the local model: %s", kind)
		_, ok = looks.request(req(call(listDocumentsTool), result))
		assert.False(t, ok, "the list of the library stays at home: %s", kind)
	}
}

// No tool that reads or writes what is kept about him is ever in a task.
func TestNoTaskHasAPersonalTool(t *testing.T) {
	for kind, tools := range paidTaskTools {
		for _, name := range []string{"search_memories", createMemoryTool, "save_global_rule", styleNoteTool, planStubTool, listFilesTool, listDocumentsTool, addToLibraryTool, savePageTool} {
			assert.NotContains(t, tools, name, kind)
		}
	}
}

// ANALYZE_LLM: the parts of a long document are read by the paid model too, and by the local one when it refuses.
func TestWhoReadsThePartsOfALongDocument(t *testing.T) {
	answers := func(text string) *llm.MockLLM {
		return &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: text}}}}}
	}
	local, paid := answers("местни бележки"), answers("платени бележки")
	o := (&Orchestrator{llmClient: local}).WithPaidModel(paid, "deepseek-flash", true)
	notes := func(ctx context.Context) string {
		got, err := o.notesOfPart(ctx, openai.ChatCompletionRequest{})
		require.NoError(t, err)
		return got
	}
	assert.Equal(t, "местни бележки", notes(context.Background()), "the switch is off")
	o.WithPaidTasks(PaidTasks{Analyze: true})
	assert.Equal(t, "платени бележки", notes(context.Background()))
	assert.Equal(t, "местни бележки", notes(WithLLMChoice(context.Background(), no())))
	paid.Error = llm.ErrSpendCap
	assert.Equal(t, "местни бележки", notes(context.Background()))
	paid.Error, paid.Response = nil, openai.ChatCompletionResponse{}
	assert.Equal(t, "местни бележки", notes(context.Background()), "an empty answer")
}
