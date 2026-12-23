package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
	"go-monolith/internal/userfiles"
	"go-monolith/internal/webfetch"
)

const (
	pageOne = "https://a.example/articles/one"
	pageTwo = "https://b.example/articles/two"
)

func chatLine(role, content string) openai.ChatCompletionMessage {
	return openai.ChatCompletionMessage{Role: role, Content: content}
}

func TestPagesToRead(t *testing.T) {
	for _, m := range []string{
		"Вярно ли е това, което твърдят тук: " + pageOne,
		"Дълга е тази статия, какъв е изводът ѝ? " + pageOne,
		"Прочетох това и не съм съгласен: " + pageOne,
		"Направи резюме на " + pageOne + " и го запиши във файл изводи.md",
		"Струва ли си да добавя това в библиотеката? " + pageOne,
		"прочети " + pageOne + " и ми кажи какво пишат книгите ми по темата",
		"виж a.example... всъщност www.b.example/two",
	} {
		assert.Len(t, pagesToRead(m), 1, m)
	}
	assert.Equal(t, []string{pageOne, pageTwo}, pagesToRead("Сравни тези две страници: "+pageOne+" и "+pageTwo+"."), "in the order of the message, without the full stop")
	assert.Equal(t, []string{"https://www.b.example/two"}, pagesToRead("какво пише на www.b.example/two?"), "an address without its http")

	for _, m := range []string{
		"ето източниците: " + pageOne + " " + pageTwo,                                    // the material of a task
		"сравни " + pageOne + " " + pageTwo + " https://c.example/3 https://d.example/4", // more than three
		"Добави това при книгите ми: " + pageOne,                                         // add_to_library
		"Запази ми този линк: " + pageOne,                                                // the link itself
		"Искам да си имам тази страница цялата и без интернет: " + pageOne,               // save_page
		"Безопасен ли е този линк? " + pageOne,
		"Да го отворя ли? " + pageOne,
		"запомни, че сайтът ми е " + pageOne,
		"виж https://shop.example/account/verify?token=abc",
		"виж https://news.example/unsubscribe/12",
		"виж https://user:pass@a.example/x",
		"виж http://127.0.0.1:8080/x",
		"виж main.go и go.dev",
		strings.Repeat("дълъг текст ", 60) + pageOne,
	} {
		assert.Empty(t, pagesToRead(m), m)
	}
	assert.Len(t, pagesToRead("виж https://git.example/docs/git-reset"), 1, "a word inside a part of the path is no action")
}

func TestPagesToReadAgain(t *testing.T) {
	history := func(message string, before ...openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
		return append(before, chatLine(openai.ChatMessageRoleUser, message))
	}
	shown := []openai.ChatCompletionMessage{
		chatLine(openai.ChatMessageRoleUser, "ето една статия: "+pageOne), chatLine(openai.ChatMessageRoleAssistant, "Интересна тема."),
	}
	for _, m := range []string{
		"прочети я ти сега и ми кажи най-важното",
		"А какво пише в последния раздел на страницата?",
		"обобщи я в три изречения",
		"Кажи ми повече за статията",
	} {
		assert.Equal(t, []string{pageOne}, pagesToReadAgain(m, history(m, shown...), false), m)
	}
	for _, m := range []string{
		"благодаря, лека вечер",
		"Добави я в библиотеката",
		"Запиши я цялата във файл",
		"прочети бележки.md",
		"Хареса ми статията", // no question and no request
	} {
		assert.Empty(t, pagesToReadAgain(m, history(m, shown...), false), m)
	}
	it := "прочети го пак"
	assert.Empty(t, pagesToReadAgain(it, history(it, shown...), true), "with a file attached, 'it' is the file")
	assert.Len(t, pagesToReadAgain("прочети пак статията", history("x", shown...), true), 1, "the page is named")

	far := append([]openai.ChatCompletionMessage{}, shown...)
	for range pageAgainMessages {
		far = append(far, chatLine(openai.ChatMessageRoleUser, "друго"), chatLine(openai.ChatMessageRoleAssistant, "да"))
	}
	assert.Empty(t, pagesToReadAgain(it, history(it, far...), false), "too many messages back")
	assert.Empty(t, pagesToReadAgain(it, history(it), false), "no page before")
}

func TestFilesToRead(t *testing.T) {
	known := []string{"план.md", "стар план.md", "бюджет.csv", "Списък за пазар.txt"}
	for m, want := range map[string][]string{
		"Какво пише в план.md?":                               {"план.md"},
		"прочети стар план.md":                                {"стар план.md"},
		"Сравни бюджет.csv с план.md":                         {"бюджет.csv", "план.md"},
		"виж дали имам мляко в списък за пазар.txt":           {"Списък за пазар.txt"},
		"прочети план.md и запиши резюме в изводи.md":         {"план.md"},
		"промени в план.md вторник на сряда":                  {"план.md"},
		"прочети рецепти.md":                                  {"рецепти.md"}, // not there: the tool says so
		"Има ли в план.md нещо за петък?":                     {"план.md"},
		"добави мляко в списък за пазар.txt":                  nil,
		"виж, добави мляко в списък за пазар.txt":             nil,
		"запиши това в план.md":                               nil,
		"изтрий план.md":                                      nil,
		"план.md е готов":                                     nil,
		"какво пише в моя_план.md":                            {"моя_план.md"},
		"виж рецепти.md":                                      nil, // not in the folder and not plainly a reading
		"Кажи ми нещо за Рим":                                 nil,
		"за всеки файл в папката ми направи резюме в план.md": nil,
		// The file is not named (asks.FolderFile).
		"Какво има в списъка за пазар?":      {"Списък за пазар.txt"},
		"погледни си бюджета, какво остава?": {"бюджет.csv"},
		"махни хляба от списъка":             {"Списък за пазар.txt"},
		"махни срядата от план.md":           {"план.md"},
		"добави хляб в списъка":              nil,
		"виж, добави хляб в списъка":         nil,
		"виж плана ми":                       nil, // two of them
		"Имам списък за утре":                nil,
	} {
		assert.Equal(t, want, filesToRead(m, known, nil), m)
	}
	assert.Nil(t, filesToRead("какво пише в план.md?", known, []string{"план.md"}), "a file of the conversation has its own tool")
	assert.Nil(t, filesToRead("Какво има в бюджета?", []string{"бюджет.csv"}, []string{"бюджет 2026.csv"}), "it may be the attached one")
	assert.Nil(t, filesToRead("сравни a.md, b.md, c.md и d.md", []string{"a.md", "b.md", "c.md", "d.md"}, nil), "many files are a task")
	assert.Equal(t, "какво пише в моя_план.md", cutName("какво пише в моя_план.md", "план.md"), "a part of another name")
	assert.Equal(t, "какво пише в план.mdx", cutName("какво пише в план.mdx", "план.md"))
	assert.Nil(t, filesToRead(strings.Repeat("дълъг текст ", 60)+"прочети план.md", known, nil))
}

func TestFilesToReadAgain(t *testing.T) {
	known := []string{"дневник.md", "списък.txt"}
	talk := func(lines ...string) []openai.ChatCompletionMessage {
		var out []openai.ChatCompletionMessage
		for _, l := range lines {
			out = append(out, chatLine(openai.ChatMessageRoleUser, l), chatLine(openai.ChatMessageRoleAssistant, "добре"))
		}
		return out[:len(out)-1]
	}
	again := func(lines ...string) []string {
		return filesToReadAgain(lines[len(lines)-1], talk(lines...), known, nil)
	}
	first := "Какво пише в дневник.md за телескопа?"
	assert.Equal(t, []string{"дневник.md"}, again(first, "А какво пише на последния ден?"))
	assert.Equal(t, []string{"дневник.md"}, again(first, "аха, интересно", "има ли нещо за зъболекар във файла?"))
	assert.Equal(t, []string{"дневник.md"}, again("прочети дневника", "какво още пише вътре?"))
	for _, m := range []string{"А ти как си?", "Последния път беше по-добре", "Добави в него и днешния ден", "изтрий файла", "сложи го там", "Интересно е там."} {
		assert.Empty(t, again(first, m), m)
	}
	assert.Empty(t, again("прочети рецепти.md", "какво още пише вътре?"), "it is not there")
	assert.Empty(t, again("Как мина денят ти?", "а какво има вътре?"))
	assert.Empty(t, again(first, "виж "+pageOne, "А какво пише в края?"), "the page is the last one spoken of")
	assert.Empty(t, filesToReadAgain("А какво пише в края?", talk(first, "А какво пише в края?"), known, []string{"main.go"}))
	assert.Empty(t, again(first, "1", "2", "3", "А какво пише в края?"), "too many messages back")
}

func TestHowAFileIsRead(t *testing.T) {
	files := []userfiles.Info{{Name: "дневник.md", Size: 45_000}, {Name: "списък.txt", Size: 60}}
	read := func(message, name string) map[string]interface{} { return fileReading(message, name, files) }

	assert.Equal(t, map[string]interface{}{"name": "дневник.md", "start_line": -40}, read("Какво пише на последния ден във файла дневник.md?", "дневник.md"))
	found := read("Във файла дневник.md пише кога съм купил телескоп и за колко пари. Намери го.", "дневник.md")
	assert.Equal(t, "пише кога съм купил телескоп и за колко пари. Намери го.", found["find"], "without the name")
	assert.Equal(t, "Кога съм ходил на зъболекар ?", read("Кога съм ходил на зъболекар според дневник.md?", "дневник.md")["find"])
	assert.Equal(t, map[string]interface{}{"name": "дневник.md"}, read("Прочети дневник.md и ми кажи най-важното", "дневник.md"), "all of it is asked for")
	assert.Equal(t, map[string]interface{}{"name": "списък.txt"}, read("Има ли сирене в списък.txt?", "списък.txt"), "a short file is read whole")
	assert.Equal(t, map[string]interface{}{"name": "няма.md"}, read("прочети няма.md за котката", "няма.md"))
}

// The code calls one thing: the roads chosen for the message before it are left.
func TestTheGivenCallIsTheRoadOfTheTurn(t *testing.T) {
	_, turn := withTurn(context.Background(), "s", false)
	turn.setExplain("стоицизъм")
	turn.setMore(moreNext)
	turn.setRouted("web_search")
	turn.setGiven([]openai.ToolCall{givenCall(0, "web_fetch", map[string]interface{}{"url": pageOne})})
	assert.False(t, turn.explaining())
	assert.False(t, turn.asksMoreOfBook())
	routed, chosen := turn.routedTool()
	assert.True(t, chosen)
	assert.Empty(t, routed)

	turn.setExplain("стоицизъм")
	turn.setGiven(nil)
	assert.True(t, turn.explaining(), "nothing to call changes nothing")
}

func TestARetryKnowsThatThePageWasRead(t *testing.T) {
	registry := &fakeToolRegistry{result: "текстът"}
	o := newGenerateOrchestrator(&llm.MockLLM{}, registry)
	tools := o.turnTools()
	ctx, turn, messages := withGiven(o, "За какво е "+pageOne, tools)
	key := callKey("web_fetch", map[string]interface{}{"url": pageOne})
	for range 2 {
		turn.forgetCalls() // every run of the rounds begins with it
		o.withGivenCalls(ctx, messages, tools)
		assert.True(t, turn.ranBefore(key), "a second reading by the model is a repeat")
	}
	assert.Equal(t, []string{"web_fetch"}, registry.executed)
}

func TestAMessageWithALinkIsAboutTheLink(t *testing.T) {
	o := newGenerateOrchestrator(&llm.MockLLM{}, &fakeToolRegistry{})
	o.groups = []toolGroup{filesGroup()}
	tools := o.turnTools()
	calls := func(m string) []openai.ToolCall {
		return o.givenCalls(context.Background(), uuid.New(), m, nil, tools, nil)
	}
	assert.Len(t, calls("Прочети план.md"), 1)
	assert.Empty(t, calls("Прочети план.md и го сравни с https://shop.example/verify?token=abc"), "the link is left closed, and nothing else is guessed")
}

func TestALinkWithAPasswordIsNotOpened(t *testing.T) {
	assert.True(t, riskyLink("https://ivan:secret@example.com/a"))
	assert.False(t, riskyLink("https://example.com/a"))
}

func TestAsksForFolderList(t *testing.T) {
	for _, m := range []string{
		"Какво има в папката ти?", "какви файлове имаш", "Кои файлове си записала?", "Покажи ми твоите файлове", "what is in your folder?",
		"Which files have you saved for me?", "Покажи ми какво сме запазили досега с теб", "Какво си ми записала във файлове досега?",
	} {
		assert.True(t, asksForFolderList(m), m)
	}
	for _, m := range []string{
		"запиши го в папката ти", "Какви файлове имаш в библиотеката?", "какви книги имаш", "изтрий файловете си",
		"Какво има в папката на компютъра ми?", "сложих го в папката си",
		"What do you remember about me?", "какво си записала за мен?", "запази във файл какво сме говорили досега",
	} {
		assert.False(t, asksForFolderList(m), m)
	}
}

func TestALinkThatMayDoSomethingIsLeftClosed(t *testing.T) {
	for _, m := range []string{
		"виж https://shop.example/verify?token=abc", "безопасно ли е да отворя " + pageOne + "?",
		// Sent by somebody else, or a site to be believed: the code opened them (P190, 2026-12-23).
		"Дойде ми SMS с https://post.example/pay какво да правя?", "Какво мислиш за този линк, дето ми го пратиха: https://prize.example/win", "Може ли да му се вярва на този сайт https://loan.example",
		"Това сигурен магазин ли е https://shop.example", "Пише ми някой да вляза в https://dar.example", "Is https://shop.example legit?",
	} {
		assert.True(t, leavesLink(m), m)
		assert.Empty(t, pagesToRead(m), "and it is not opened: "+m)
	}
	for _, m := range []string{
		"виж " + pageOne, "Здравей", "добави в библиотеката https://a.example/x?key=1",
		"Мама ми прати рецепта: https://food.example/baklava", "Колегата ми прати тази статия https://news.example/ai обобщи я", "Получих https://news.example/ai, какво пише там?", "Какво мислиш за идеята в https://blog.example/ideya",
	} {
		assert.False(t, leavesLink(m), m)
	}
	assert.Equal(t, "виж", withoutClosingNote("виж\n\n"+linkLeftNote), "the note is not the person's words")
}

// withGiven is a turn whose calls the code makes, as prepareTurn leaves it.
func withGiven(o *Orchestrator, message string, tools []openai.Tool) (context.Context, *turnState, []openai.ChatCompletionMessage) {
	ctx, turn := withTurn(context.Background(), "s", false)
	messages := []openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, message)}
	turn.setGiven(o.givenCalls(ctx, [16]byte{1}, message, messages, tools, nil))
	return ctx, turn, messages
}

func TestAPageIsReadByTheCodeBeforeTheModelIsAsked(t *testing.T) {
	registry := &fakeToolRegistry{result: "текстът на страницата"}
	model := say("Изводът е такъв.")
	o := newGenerateOrchestrator(model, registry)
	tools := toolDefinitions()
	ctx, turn, messages := withGiven(o, "Вярно ли е това: "+pageOne, tools)

	content, executed, err := o.generateResponse(ctx, messages, tools, nil)

	require.NoError(t, err)
	assert.Equal(t, "Изводът е такъв.", content)
	assert.Equal(t, []string{"web_fetch"}, registry.executed)
	assert.Equal(t, pageOne, registry.args[0]["url"], "the address as the person wrote it")
	require.Len(t, model.Requests, 1, "the reading is no request to the model")
	sent := model.Requests[0]
	require.Len(t, sent.Messages, 3)
	assert.Equal(t, sent.Messages[1].ToolCalls[0].ID, sent.Messages[2].ToolCallID)
	assert.Contains(t, sent.Messages[2].Content, "текстът на страницата")
	assert.Nil(t, sent.ToolChoice, "the model answers: nothing is forced after the page")
	assert.Equal(t, "web_fetch", turn.givenTool())
	assert.Equal(t, "web_fetch", firstToolOf(turn, tools, messages[0].Content), "the other roads see that the turn has its tool")
	require.Len(t, executed, 1)
	assert.Empty(t, modelCalls(executed))
}

func TestAfterThePageTheBooksWhenHeAsksForThem(t *testing.T) {
	registry := &fakeToolRegistry{result: "ok"}
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query": "тема"}`)}, {textChunk("Ето.")},
	}}
	o := newGenerateOrchestrator(model, registry)
	tools := toolDefinitions()
	ctx, _, messages := withGiven(o, "прочети "+pageOne+" и ми кажи според книгите ми вярно ли е", tools)

	_, _, err := o.generateResponse(ctx, messages, tools, nil)

	require.NoError(t, err)
	assert.Equal(t, []string{"web_fetch", searchDocumentsTool}, registry.executed)
	assert.Equal(t, []string{searchDocumentsTool}, toolNames(model.Requests[0].Tools))
	assert.Equal(t, "required", model.Requests[0].ToolChoice)
}

// The answer says it wrote a file and no tool was called: the turn is asked again, and the page is in
// the second request too, read once.
func TestARetryFindsThePageThatWasRead(t *testing.T) {
	registry := &fakeToolRegistry{result: "текстът на страницата"}
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Готово, записах резюмето във файла изводи.md.")},
		{toolCallChunk(0, "c1", writeFileTool, `{"name": "изводи.md", "content": "резюме"}`)},
		{textChunk("Предлагам да го запиша, потвърди.")},
	}}
	o := newGenerateOrchestrator(model, registry)
	o.groups = []toolGroup{filesGroup()}
	tools := o.turnTools()
	ctx, turn, messages := withGiven(o, "Направи резюме на "+pageOne+" и го запиши във файл изводи.md", tools)
	turn.markExternal(sourceWebFetch) // the real web_fetch does

	_, _, err := o.generateResponse(ctx, messages, tools, nil)

	require.NoError(t, err)
	assert.Equal(t, []string{"web_fetch", writeFileTool}, registry.executed, "the page is not read twice")
	require.GreaterOrEqual(t, len(model.Requests), 2)
	again := model.Requests[1]
	assert.Contains(t, again.Messages[len(again.Messages)-1].Content, "текстът на страницата")
	assert.NotContains(t, toolNames(again.Tools), readFileTool, "no file is read after a page")
}

func TestAFileIsReadByTheCodeAndTheFileToolsAreOpen(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "план.md", "понеделник: тичане")
	require.NoError(t, err)
	model := say("В понеделник тичаш.")
	o := newGenerateOrchestrator(model, e.reg)
	o.groups = []toolGroup{filesGroup()}
	tools := o.turnTools()
	ctx, turn := e.turn("s", false)
	message := "Какво пише в план.md?"
	messages := []openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, message)}
	turn.setGiven(o.givenCalls(ctx, e.userID, message, messages, tools, nil))

	_, _, err = o.generateResponse(ctx, messages, tools, nil)

	require.NoError(t, err)
	sent := model.Requests[0]
	assert.Contains(t, sent.Messages[2].Content, "понеделник: тичане")
	names := toolNames(sent.Tools)
	assert.Contains(t, names, readFileTool, "to read on")
	assert.NotContains(t, names, filesStubTool)
	assert.NotContains(t, names, "web_fetch", "no way out after a file was read")
	assert.NotContains(t, names, "web_search")
}

func TestALongFileThatIsCutSaysWhereToReadOn(t *testing.T) {
	lines := make([]string, 400)
	for i := range lines {
		lines[i] = "ред с малко текст в него"
	}
	registry := &fakeToolRegistry{result: map[string]interface{}{
		"name": "дневник.md", "total_lines": 900, "start_line": 1, "end_line": 400, "next_start_line": 401, "content": strings.Join(lines, "\n"),
	}}
	o := newGenerateOrchestrator(say("x"), registry)
	ctx, _ := withTurn(context.Background(), "s", false)

	out := o.executeToolCalls(ctx, []openai.ToolCall{givenCall(0, readFileTool, map[string]interface{}{"name": "дневник.md"})}, 900)

	require.Len(t, out, 1)
	assert.True(t, isJSONObject(out[0].Content), "cut at a line, not in the middle of the JSON")
	assert.Contains(t, out[0].Content, "Only lines 1-")
	assert.NotContains(t, out[0].Content, `"next_start_line":401`)
}

func TestACutPageSaysThatOnlyItsBeginningIsThere(t *testing.T) {
	registry := &fakeToolRegistry{result: map[string]interface{}{"result": map[string]interface{}{"content": strings.Repeat("дума ", 4000)}}}
	o := newGenerateOrchestrator(say("x"), registry)
	ctx, _ := withTurn(context.Background(), "s", false)
	call := []openai.ToolCall{givenCall(0, "web_fetch", map[string]interface{}{"url": pageOne})}

	cut := o.executeToolCalls(ctx, call, 1000)[0].Content
	assert.True(t, strings.HasSuffix(cut, pageCutNote))
	assert.LessOrEqual(t, estimateTokens(cut), 1000)

	ctx, _ = withTurn(context.Background(), "s", false)
	whole := o.executeToolCalls(ctx, call, 100_000)[0].Content
	assert.NotContains(t, whole, pageCutNote)
}

// The model copies the link with a letter changed: when its address gives nothing, the person's is read.
func TestAWronglyCopiedLinkIsReadFromThePersonsOne(t *testing.T) {
	link := "https://www.ncbi.example/pmc/articles/PMC7654321/"
	pages := &oneAddress{good: link}
	r := (&DefaultToolRegistry{}).WithLocalWebFetch(pages)
	ctx, turn := withTurn(context.Background(), "s", false)
	turn.setUserURLs(userURLKeys([]openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, "виж "+link)}))

	_, err := r.executeWebFetch(ctx, map[string]interface{}{"url": strings.Replace(link, "PMC765", "PMC756", 1)})

	require.NoError(t, err)
	assert.Equal(t, link, pages.asked[len(pages.asked)-1])
	assert.Len(t, pages.asked, 2, "its own address is tried first: it may be another page")
}

type oneAddress struct {
	good  string
	asked []string
}

func (p *oneAddress) FetchText(_ context.Context, url string) (string, string, string, error) {
	p.asked = append(p.asked, url)
	if url != p.good {
		return "", "", "", &webfetch.Error{Reason: webfetch.ReasonNotFound}
	}
	return "Статия", "текст", url, nil
}

// The whole way: prepareTurn gives the call, no note of the talk stands next to the message, and the
// tool for adding is not on offer for a question whether to add.
func TestPrepareTurnGivesThePageAndTheFile(t *testing.T) {
	e := newAttachmentEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	_, err = store.Create(e.userID, "план.md", "сряда: басейн")
	require.NoError(t, err)
	o := orchestratorWith(t, e, answeringModel())
	o.groups = []toolGroup{filesGroup()}
	prepare := func(session, message string) preparedTurn {
		storeTurnMessages(t, e, session, [2]string{"user", message})
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: message}, false)
		require.NoError(t, err)
		return prep
	}

	assert.Equal(t, "web_fetch", prepare("p1", "Вярно ли е това: "+pageOne).turn.givenTool())
	assert.Equal(t, readFileTool, prepare("p2", "Какво пише в план.md?").turn.givenTool())
	assert.Equal(t, listFilesTool, prepare("p3", "Какво има в папката ти?").turn.givenTool())
	assert.Empty(t, prepare("p4", "Как мина денят ти?").turn.givenTool())

	whether := prepare("p5", "Струва ли си да добавя това в библиотеката? "+pageOne)
	assert.Equal(t, "web_fetch", whether.turn.givenTool())
	assert.NotContains(t, toolNames(whether.tools), addToLibraryTool)
	assert.Contains(t, toolNames(prepare("p6", "Добави това в библиотеката: "+pageOne).tools), addToLibraryTool)

	saves := prepare("p8", "Запиши цялата статия във файл: "+pageOne)
	assert.Empty(t, saves.turn.givenTool())
	assert.Equal(t, savePageTool, saves.turn.linkTool())
	closed := prepare("p7", "виж https://shop.example/verify?token=abc")
	assert.Empty(t, closed.turn.givenTool())
	assert.Contains(t, closed.messages[len(closed.messages)-1].Content, linkLeftNote)
}
