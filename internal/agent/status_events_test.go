package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/answerplan"
	"go-monolith/internal/llm"
	"go-monolith/internal/webfetch"
)

// statusesIn are the statuses of a stream, in the order they were sent.
func statusesIn(t *testing.T, body string) []string {
	t.Helper()
	var out []string
	for _, frame := range strings.Split(body, "\n\n") {
		data, ok := strings.CutPrefix(frame, "event: status\ndata: ")
		if !ok {
			continue
		}
		var v map[string]string
		require.NoError(t, json.Unmarshal([]byte(data), &v), frame)
		require.Len(t, v, 1, "the frame has the status and nothing else: %s", frame)
		out = append(out, v["status"])
	}
	return out
}

// statusStream is a turn's stream that asked (or not) for statuses, and what it wrote.
func statusStream(asked bool) (context.Context, *streamOut, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	out := newStreamOut(rec, streamAsks{status: asked})
	return withStreamOut(context.Background(), out), out, rec
}

// --- the stream ----------------------------------------------------------------------------

// The old clients take a frame they do not know for text: only a client that asked is told.
func TestNobodyIsToldWhatTheTurnDoesWithoutAsking(t *testing.T) {
	ctx, out, rec := statusStream(false)
	out.say("Търся в книгите…")
	sayStatus(ctx, "Търся в книгите…")
	assert.Empty(t, rec.Body.String())
	assert.Empty(t, rec.Header().Get("Content-Type"), "the stream has not begun: a failure can still be an HTTP status")

	// Outside a streamed turn (Telegram, the runner) there is no stream to say it in.
	var none *streamOut
	none.say("Търся в книгите…")
	sayStatus(context.Background(), "Търся в книгите…")
}

func TestAStatusIsAFrameOfItsOwnAndIsNotSaidTwiceInARow(t *testing.T) {
	ctx, out, rec := statusStream(true)

	sayStatus(ctx, "Търся в книгите…")
	assert.Equal(t, "event: status\ndata: {\"status\":\"Търся в книгите…\"}\n\n", rec.Body.String())
	assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"), "a status begins the stream")

	out.say("Търся в книгите…")
	out.say("")
	assert.Equal(t, []string{"Търся в книгите…"}, statusesIn(t, rec.Body.String()), "the same status twice in a row is one")

	out.sendData(map[string]string{"content": "Ето"})
	out.say("Търся в книгите…")
	out.say("Обмислям намереното…")
	assert.Equal(t, []string{"Търся в книгите…", "Търся в книгите…", "Обмислям намереното…"}, statusesIn(t, rec.Body.String()),
		"text takes the place of the status, so the same status may come again after it")

	out.done()
	out.say("Чета страницата…")
	out.send("event: sources\ndata: []\n\n")
	out.sendData(map[string]string{"content": "късно"})
	assert.True(t, strings.HasSuffix(rec.Body.String(), "data: [DONE]\n\n"), "nothing after the end: %q", rec.Body.String())
}

// A status begins the stream, so a failure after it can no longer be an HTTP status.
func TestAFailureBeforeTheStreamIsAStatusLineAndAfterItAFrame(t *testing.T) {
	t.Run("nothing went out", func(t *testing.T) {
		_, out, rec := statusStream(true)
		out.failure(http.StatusInternalServerError, "internal server error")
		out.say("Търся в книгите…")

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "internal server error\n", rec.Body.String(), "and nothing after the refusal")
	})
	t.Run("a status went out", func(t *testing.T) {
		_, out, rec := statusStream(true)
		out.say("Чета за какво е „доклад.txt“…")
		out.failure(http.StatusInternalServerError, "internal server error")
		out.say("Търся в книгите…")
		out.done()

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "event: status\ndata: {\"status\":\"Чета за какво е „доклад.txt“…\"}\n\n"+
			"event: error\ndata: {\"error\":\"internal server error\"}\n\n", rec.Body.String())
	})
	t.Run("the handler ended", func(t *testing.T) {
		_, out, rec := statusStream(true)
		out.end()
		out.say("Проверявам линковете: 3 от 10…")
		assert.Empty(t, rec.Body.String(), "work that outlives the turn writes nothing")
	})
}

// The link checks say their count from several goroutines at once; every frame stays whole.
func TestStatusesFromManyGoroutinesAreWholeFrames(t *testing.T) {
	_, out, rec := statusStream(true)
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range 50 {
				out.say(fmt.Sprintf(statusCheckingLinks, g*50+k+1, 400))
				out.sendData(map[string]string{"content": "дума "})
			}
		}()
	}
	wg.Wait()
	out.done()

	texts := 0
	for _, frame := range strings.Split(strings.TrimSuffix(rec.Body.String(), "\n\n"), "\n\n") {
		switch {
		case strings.HasPrefix(frame, "event: status\ndata: "):
			var v map[string]string
			require.NoError(t, json.Unmarshal([]byte(strings.TrimPrefix(frame, "event: status\ndata: ")), &v), frame)
		case frame == `data: {"content":"дума "}`:
			texts++
		case frame == "data: [DONE]":
		default:
			t.Fatalf("a broken frame: %q", frame)
		}
	}
	assert.Equal(t, 400, texts)
	assert.Len(t, statusesIn(t, rec.Body.String()), 400, "text came between every two statuses")
}

// --- the words -----------------------------------------------------------------------------

func TestAToolCallIsSaidInTheWordsOfThePerson(t *testing.T) {
	type args = map[string]interface{}
	for _, c := range []struct {
		name string
		args args
		want string
	}{
		{searchDocumentsTool, args{"query": "Марк Аврелий", "limit": 3}, "Търся в книгите: „Марк Аврелий“…"},
		{"search_knowledge_base", args{"query": "стоицизъм"}, "Търся в книгите: „стоицизъм“…"},
		{"search_memories", args{"query": "колата"}, "Търся в спомените си: „колата“…"},
		{"web_search", args{"query": "  курс\nна   еврото "}, "Търся в интернет: „курс на еврото“…"},
		{"web_fetch", args{"url": "https://www.bg.wikipedia.org/wiki/Стоицизъм"}, "Чета страницата: „bg.wikipedia.org“…"},
		{"web_fetch", args{"url": "не е линк"}, "Чета страницата…"},
		{savePageTool, args{"url": "https://a.org/x"}, "Запазвам страницата: „a.org“…"},
		{readAttachmentTool, args{"name": "договор.pdf"}, "Чета прикачения файл: „договор.pdf“…"},
		{readFileTool, args{"name": "бележки.txt"}, "Чета файла: „бележки.txt“…"},
		{writeFileTool, args{"name": "план.md", "content": "..."}, "Пиша във файла: „план.md“…"},
		{appendFileTool, args{"name": "план.md", "content": "..."}, "Пиша във файла: „план.md“…"},
		{listFilesTool, nil, "Гледам папката си…"},
		{listDocumentsTool, nil, "Гледам списъка на библиотеката…"},
		{addToLibraryTool, args{"url": "https://a.org/book.pdf"}, "Добавям в библиотеката…"},
		{searchDocumentsTool, nil, "Търся в книгите…"},
		{searchDocumentsTool, args{"query": 42}, "Търся в книгите…"},
		// What the person would not care about says nothing: the status before it stays.
		{"create_memory", args{"content": "x"}, ""},
		{filesStubTool, nil, ""},
		{"", nil, ""},
	} {
		assert.Equal(t, c.want, toolStatus(c.name, c.args), "%s %v", c.name, c.args)
	}

	long := strings.Repeat("дълга заявка ", 10)
	got := toolStatus("web_search", map[string]interface{}{"query": long})
	detail := strings.TrimSuffix(strings.TrimPrefix(got, "Търся в интернет: „"), "“…")
	assert.Equal(t, statusDetailRunes, utf8.RuneCountInString(detail), "a long query is cut: the status is one line")
	assert.True(t, strings.HasPrefix(detail, "дълга заявка дълга"), detail)
}

func TestARoundThatMustCallOneToolSaysWhatFor(t *testing.T) {
	def := func(name string) openai.Tool {
		return openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{Name: name}}
	}
	assert.Equal(t, "Търся в интернет…", forcedStatus([]openai.Tool{def("web_search")}))
	assert.Equal(t, "Търся в книгите…", forcedStatus([]openai.Tool{def(searchDocumentsTool)}))
	assert.Equal(t, "Търся в книгите…", forcedStatus([]openai.Tool{def(searchDocumentsTool), def(listDocumentsTool)}), "the button „Книги“ (P116)")
	assert.Equal(t, "Търся в интернет…", forcedStatus([]openai.Tool{def("web_search"), def("web_fetch")}), "the button „Интернет“ (P116)")
	assert.Empty(t, forcedStatus([]openai.Tool{def("web_search"), def(readFileTool)}), "a choice of tools says nothing yet")
	assert.Empty(t, forcedStatus([]openai.Tool{def(searchDocumentsTool), def("web_search")}), "two places: nothing yet")
	assert.Empty(t, forcedStatus([]openai.Tool{def("web_search"), {Type: openai.ToolTypeFunction}}))
	assert.Empty(t, forcedStatus([]openai.Tool{{Type: openai.ToolTypeFunction}}))
	assert.Empty(t, forcedStatus(nil))
}

// --- where the work is ---------------------------------------------------------------------

// The rounds of a turn: the forced round, the tool with its query, the wait for the model to read
// the results; the text of the answer comes after them.
func TestTheRoundsSayWhatTheyDoBetweenTheWords(t *testing.T) {
	webSearch := openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{Name: "web_search"}}
	turn := func(t *testing.T, asked bool, must []openai.Tool) (string, *fakeToolRegistry) {
		t.Helper()
		tools := &fakeToolRegistry{result: "резултати"}
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "c1", "web_search", `{"query":"курс на еврото"}`)},
			{textChunk("Ето.")},
		}}
		o := newGenerateOrchestrator(mock, tools)
		rec := httptest.NewRecorder()
		out := newStreamOut(rec, streamAsks{status: asked})
		ctx, _ := withTurn(context.Background(), "s", false)
		ctx = withStreamOut(ctx, out)
		onDelta := func(content, _ string) error {
			if content != "" {
				out.sendData(map[string]string{"content": content})
			}
			return nil
		}
		user := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "какъв е курсът на еврото?"}}

		answer, _, err := o.runRounds(ctx, user, []openai.Tool{webSearch}, onDelta, must)
		require.NoError(t, err)
		assert.Equal(t, "Ето.", answer)
		return rec.Body.String(), tools
	}

	t.Run("a free round", func(t *testing.T) {
		body, tools := turn(t, true, nil)
		assert.Equal(t, []string{"Търся в интернет: „курс на еврото“…", "Обмислям намереното…"}, statusesIn(t, body))
		assert.True(t, strings.HasSuffix(body, "data: {\"content\":\"Ето.\"}\n\n"), "the text comes after the statuses: %q", body)
		assert.Equal(t, []string{"web_search"}, tools.executed)
	})
	t.Run("a round that must call the tool", func(t *testing.T) {
		body, _ := turn(t, true, []openai.Tool{webSearch})
		assert.Equal(t, []string{"Търся в интернет…", "Търся в интернет: „курс на еврото“…", "Обмислям намереното…"}, statusesIn(t, body),
			"the model writes the call, which shows nothing: the person is told what it is for")
	})
	t.Run("the button Интернет: one of two tools", func(t *testing.T) {
		webFetch := openai.Tool{Type: openai.ToolTypeFunction, Function: &openai.FunctionDefinition{Name: "web_fetch"}}
		body, _ := turn(t, true, []openai.Tool{webSearch, webFetch})
		assert.Equal(t, []string{"Търся в интернет…", "Търся в интернет: „курс на еврото“…", "Обмислям намереното…"}, statusesIn(t, body),
			"the button requires two tools: the status comes before the model writes the call (P116)")
	})
	t.Run("a client that did not ask", func(t *testing.T) {
		body, tools := turn(t, false, []openai.Tool{webSearch})
		assert.Equal(t, "data: {\"content\":\"Ето.\"}\n\n", body)
		assert.Equal(t, []string{"web_search"}, tools.executed, "the work is the same")
	})
}

// "Анализ" of a long file: the person counts the parts as the model reads them.
func TestThePartsOfALongFileAreCountedAsTheyAreRead(t *testing.T) {
	mock := &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{
		{Message: openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Бележки за частта."}},
	}}}
	o := newGenerateOrchestrator(mock, nil)
	ctx, _, rec := statusStream(true)
	lines := []string{"първи ред", "втори ред", "трети ред"}
	parts := []docPart{{from: 1, to: 1}, {from: 2, to: 2}, {from: 3, to: 3}}

	o.readParts(ctx, "дълъг файл.txt", lines, parts)

	assert.Equal(t, []string{"Чета част 2 от 3 на „дълъг файл.txt“…", "Чета част 3 от 3 на „дълъг файл.txt“…"}, statusesIn(t, rec.Body.String()),
		"the first part goes to the answer whole and is not read here")
	assert.Equal(t, "Бележки за частта.", parts[2].notes)
}

// A list of links takes a while: they are counted as they are checked, never backwards.
func TestTheLinksAreCountedAsTheyAreChecked(t *testing.T) {
	docs := map[string]*webfetch.Document{}
	var links []string
	for i := range 6 {
		link := fmt.Sprintf("https://a.example/%d", i)
		docs[link] = htmlDoc(fmt.Sprintf("Страница %d", i), "текст")
		links = append(links, link)
	}
	r := addTool(&fakeFetcher{docs: docs}, &fakeAdder{})
	ctx, _, rec := statusStream(true)

	probes := r.probeLinks(ctx, uuid.New(), links)

	require.Len(t, probes, 6)
	var want []string
	for i := 0; i <= 6; i++ {
		want = append(want, fmt.Sprintf(statusCheckingLinks, i, 6))
	}
	assert.Equal(t, want, statusesIn(t, rec.Body.String()))
}

type ownLinksWork struct{}

func (ownLinksWork) canProbeLinks() bool { return true }
func (ownLinksWork) probeLinks(_ context.Context, _ uuid.UUID, links []string) []linkProbe {
	out := make([]linkProbe, len(links))
	for i, l := range links {
		out[i].Link = l
	}
	return out
}

type searchFindsNothing struct{}

func (searchFindsNothing) canResearch() bool                                   { return true }
func (searchFindsNothing) searchWeb(context.Context, string) ([]webHit, error) { return nil, nil }

// The sources of a list: only those looked for are counted (a working link of the person's is not).
func TestTheSearchesForSourcesAreCounted(t *testing.T) {
	refs := []reference{
		{Title: "A Tug of War", Link: "https://a.example/paper.pdf"},
		{Title: "Maxing out"},
		{Title: "Data-Snooping"},
	}
	ctx, _, rec := statusStream(true)

	finds := (&Orchestrator{}).findSources(ctx, uuid.New(), refs, ownLinksWork{}, searchFindsNothing{}, nil)

	require.Len(t, finds, 3)
	assert.Equal(t, []string{
		fmt.Sprintf(statusSearchingSources, 0, 2), fmt.Sprintf(statusSearchingSources, 1, 2), fmt.Sprintf(statusSearchingSources, 2, 2),
	}, statusesIn(t, rec.Body.String()))

	ctx, _, rec = statusStream(true)
	(&Orchestrator{}).findSources(ctx, uuid.New(), refs[:1], ownLinksWork{}, searchFindsNothing{}, nil)
	assert.Empty(t, rec.Body.String(), "nothing to look for, nothing to count")
}

// A question to the books: the forced search, the search with its query, then the check of the
// passages by the local model - the code answers after it, with no round of the model.
func TestAQuestionToTheBooksSaysItsSearchAndTheCheckOfThePassages(t *testing.T) {
	model := searchThenAnswer(verdict(`{"subject": "отглеждане на домати в градината", "about": []}`))
	o := &Orchestrator{llmClient: model, tools: &fakeToolRegistry{result: cookbookPassages()}}
	ctx, out, rec := statusStream(true)
	ctx, _ = withTurn(ctx, "s", false)

	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: tomatoQuestion}},
		toolDefinitions(), func(c, _ string) error { out.sendData(map[string]string{"content": c}); return nil })

	require.NoError(t, err)
	assert.Contains(t, content, "Да потърся ли в интернет?")
	assert.Equal(t, []string{"Търся в книгите…", "Търся в книгите: „отглеждане на домати“…", statusCheckingExcerpts},
		statusesIn(t, rec.Body.String()))
}

// "Анализ" of a file too big for the prompt: what it is about, the books, then every part.
func TestAnAnalysisSaysEachStepOfItsWork(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "a-status", "huge.go", bigFile())
	o := analysisOrchestrator(t, e, analysisModel(t, docTopic{Category: "programming", Keywords: []string{"handlers"}, Language: "go"}))
	rec, req := (&sanitizeFixture{userID: e.userID}).request(t, "/chat/stream",
		ChatRequest{SessionID: "a-status", Content: "анализирай", Mode: ModeAnalyze, StatusEvents: true})

	o.HandleStreamChat(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	want := []string{"Чета за какво е „huge.go“…", statusSearchingBooks}
	for i := 2; i <= analyzeMaxParts; i++ {
		want = append(want, fmt.Sprintf(statusReadingPart, i, analyzeMaxParts, "huge.go"))
	}
	body := rec.Body.String()
	assert.Equal(t, want, statusesIn(t, body))
	assert.Less(t, strings.LastIndex(body, "event: status"), strings.Index(body, "Анализът е готов."))
}

// A turn that waits for a slot of the model (the other is busy with work in the background) is
// told so; the stream of the turn is what withStreamOut gives the model's client.
func TestATurnThatWaitsForTheModelIsToldSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"m"}]}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"id\":\"1\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"x\"}}]}\n\ndata: [DONE]\n\n"))
	}))
	t.Cleanup(srv.Close)
	client := llm.NewLemonadeClientWithOptions(llm.Options{BaseURL: srv.URL + "/v1", Model: "m", Slots: 1, BackgroundSlots: 1})
	ask := openai.ChatCompletionRequest{Messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "здравей"}}}

	holder, err := client.ChatStream(context.Background(), ask)
	require.NoError(t, err)
	// The test reads the stream while the waiting turn writes it: a writer with its own lock.
	rec, quietRec := newLiveWriter(), newLiveWriter()
	ctx := withStreamOut(context.Background(), newStreamOut(rec, streamAsks{status: true}))
	quiet := withStreamOut(context.Background(), newStreamOut(quietRec, streamAsks{}))
	type result struct {
		stream llm.Stream
		err    error
	}
	waiting := make(chan result, 2)
	for _, c := range []context.Context{ctx, quiet} {
		go func() {
			s, err := client.ChatStream(c, ask)
			waiting <- result{s, err}
		}()
	}

	require.Eventually(t, func() bool { return strings.Contains(rec.body(), "event: status") }, 5*time.Second, 10*time.Millisecond)
	assert.Equal(t, []string{statusWaitingForModel}, statusesIn(t, rec.body()))
	holder.Close()
	for range 2 {
		select {
		case r := <-waiting:
			require.NoError(t, r.err)
			r.stream.Close()
		case <-time.After(5 * time.Second):
			t.Fatal("a waiting turn did not get the slot")
		}
	}
	assert.Empty(t, quietRec.body(), "a client that did not ask is not told")
}

// --- through the handlers ------------------------------------------------------------------

// The statuses go out while the turn works and stay out of the stored answer; a client that did
// not ask gets the stream it always had.
func TestATurnThatAskedIsToldWhatItDoesAndTheAnswerKeepsNoneOfIt(t *testing.T) {
	for _, asked := range []bool{true, false} {
		t.Run(fmt.Sprintf("asked=%v", asked), func(t *testing.T) {
			f := newSanitizeFixture(t, "x")
			f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
				{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"Марк Аврелий"}`)},
				{textChunk("Ето какво намерих.")},
			}
			rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-status", Content: "Здравей", StatusEvents: asked})

			f.orchestrator.HandleStreamChat(rec, req)

			body := rec.Body.String()
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"), body)
			assert.Equal(t, []string{"user: Здравей", "assistant: Ето какво намерих."}, f.stored(t, "s-status"))
			if !asked {
				assert.NotContains(t, body, "event: status")
				assert.True(t, strings.HasPrefix(body, "event: sources"), "the stream begins as it always did: %q", body)
				return
			}
			assert.Equal(t, []string{"Търся в книгите: „Марк Аврелий“…", "Обмислям намереното…"}, statusesIn(t, body))
			assert.Less(t, strings.LastIndex(body, "event: status"), strings.Index(body, "Ето какво намерих"))
		})
	}
}

// The text of the answer and the statuses go through the turn's one writer: text the model wrote
// between two rounds takes the place of the status, so the same status is said again after it.
func TestTheTextAndTheStatusesOfATurnShareOneWriter(t *testing.T) {
	f := newSanitizeFixture(t, "x")
	f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"Марк Аврелий"}`)},
		{textChunk("Намерих нещо. "), toolCallChunk(0, "c2", "lookup_weather", `{}`)},
		{textChunk("Ето.")},
	}
	rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-one-writer", Content: "Здравей", StatusEvents: true})

	f.orchestrator.HandleStreamChat(rec, req)

	body := rec.Body.String()
	assert.Equal(t, []string{"Търся в книгите: „Марк Аврелий“…", statusThinkingOver, statusThinkingOver}, statusesIn(t, body),
		"a tool the person would not care about says nothing; the wait after it is said again after the text")
	first := strings.Index(body, "Намерих нещо.")
	require.Positive(t, first, body)
	assert.Less(t, strings.Index(body, "event: status"), first)
	assert.Greater(t, strings.LastIndex(body, "event: status"), first)
}

// "Регенерирай" passes the ask on, as it does plan_events.
func TestARegenerationIsToldWhatItDoesToo(t *testing.T) {
	f := newSanitizeFixture(t, "x")
	f.seedTurn(t, "s-regen-status", "Въпрос", "Стар отговор")
	f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "c1", "web_search", `{"query":"курс на еврото"}`)},
		{textChunk("Нов отговор.")},
	}
	rec, req := f.request(t, "/chat/regenerate", RegenerateRequest{SessionID: "s-regen-status", StatusEvents: true})

	f.orchestrator.HandleRegenerate(rec, req)

	body := rec.Body.String()
	assert.Contains(t, statusesIn(t, body), "Търся в интернет: „курс на еврото“…")
	assert.Contains(t, body, "Нов отговор.")
	assert.True(t, strings.HasSuffix(body, "data: [DONE]\n\n"), body)
}

// --- the answer that is stored (replace_events) --------------------------------------------

func TestTheStoredAnswerIsGivenOnlyToAClientThatAsked(t *testing.T) {
	for _, asks := range []streamAsks{{}, {status: true}} {
		rec := httptest.NewRecorder()
		newStreamOut(rec, asks).replaceWith("Чист отговор.")
		assert.Empty(t, rec.Body.String(), "%+v", asks)
	}

	rec := httptest.NewRecorder()
	out := newStreamOut(rec, streamAsks{replace: true})
	out.replaceWith("Чист „отговор“.\nВтори ред.")
	out.done()
	out.replaceWith("късно")
	assert.Equal(t, "event: replace\ndata: {\"content\":\"Чист „отговор“.\\nВтори ред.\"}\n\ndata: [DONE]\n\n", rec.Body.String())
}

// The frame carries the answer as the history keeps it: without the thinking of the model and
// without the marks of a plan.
func TestTheStoredAnswerIsSentAsTheHistoryKeepsIt(t *testing.T) {
	mock := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("<think>да видим</think>Помня, че обичаш чай [1].")}}
	o := newGenerateOrchestrator(mock, nil)
	ctx, turn := withTurn(context.Background(), "s", false)
	turn.setAnswerPlan(&answerplan.Plan{Memories: []answerplan.Memory{{ID: uuid.New(), Content: "Обича чай."}}})
	turn.markAskedAgain()
	rec := httptest.NewRecorder()
	ctx = withStreamOut(ctx, newStreamOut(rec, streamAsks{replace: true}))
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", nil).WithContext(ctx)

	_, err := o.streamResponse(rec, req, "s", nil, nil, nil, nil)

	require.NoError(t, err)
	assert.Contains(t, rec.Body.String(), "event: replace\ndata: {\"content\":\"Помня, че обичаш чай.\"}\n\ndata: [DONE]\n\n")
}

// Every way a turn is asked again after the person saw its first answer marks the turn; an answer
// that is kept is not marked.
func TestATurnAskedAgainIsMarked(t *testing.T) {
	type script = [][]openai.ChatCompletionStreamResponse
	asked := func(t *testing.T, s script, message string) bool {
		t.Helper()
		o := newGroupOrchestrator(&llm.MockLLM{StreamScript: s}, &fakeToolRegistry{result: map[string]any{"results": []any{}}})
		ctx, turn := withTurn(t.Context(), "s", false)
		_, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}},
			o.turnTools(), func(string, string) error { return nil })
		require.NoError(t, err)
		return turn.wasAskedAgain()
	}
	claim := realLookupClaims[0]

	assert.True(t, asked(t, script{
		{textChunk(claim.answer)},
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"OCR"}`)},
		{textChunk("В книгите ти няма нищо за OCR.")},
	}, claim.message), "a search the answer claimed and no tool made")
	assert.True(t, asked(t, script{
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"Hacking Secret Ciphers With Python Al Sweigart"}`)},
		{textChunk(elsewhereAnswer)},
		{toolCallChunk(0, "c2", "web_search", `{"query":"Hacking Secret Ciphers with Python free pdf"}`)},
		{textChunk("Авторът я дава свободно на сайта си.")},
	}, elsewhereMessage), "only the library, when another place was asked for")
	assert.True(t, asked(t, script{
		{textChunk("Записах файла ideas.txt.")},
		{textChunk("Ето.")},
	}, "създай файл ideas.txt и добави първата идея"), "a write the answer claimed and no tool made")
	assert.False(t, asked(t, script{{textChunk("Здравей! Как си?")}}, "здравей"), "an answer that is kept")

	var none *turnState
	none.markAskedAgain()
	assert.False(t, none.wasAskedAgain(), "outside a turn there is nothing to mark")
}

// "Тема OCR" - "Търсих в библиотеката ти…" with no tool, through the handler: the person saw the
// false answer, the line under it and the second answer; a client that asked is then given the
// stored one, before [DONE], to show in their place.
func TestAClientThatAskedGetsTheStoredAnswerAfterATurnAskedAgain(t *testing.T) {
	claim := realLookupClaims[0]
	for _, replace := range []bool{true, false} {
		t.Run(fmt.Sprintf("replace=%v", replace), func(t *testing.T) {
			f := newSanitizeFixture(t, "x")
			f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
				{textChunk(claim.answer)},
				{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"OCR"}`)},
				{textChunk("В книгите ти няма нищо за OCR.")},
			}
			rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-replace", Content: claim.message, ReplaceEvents: replace})

			f.orchestrator.HandleStreamChat(rec, req)

			body := rec.Body.String()
			assert.Contains(t, body, "не откривам специфични книги", "the first answer was shown as it streamed")
			assert.Equal(t, []string{"user: " + claim.message, "assistant: В книгите ти няма нищо за OCR."}, f.stored(t, "s-replace"))
			frame := "event: replace\ndata: {\"content\":\"В книгите ти няма нищо за OCR.\"}\n\n"
			if !replace {
				assert.NotContains(t, body, "event: replace")
				return
			}
			assert.Equal(t, 1, strings.Count(body, "event: replace"))
			assert.True(t, strings.HasSuffix(body, frame+"data: [DONE]\n\n"), "the stored answer, last before the end: %q", body)
			assert.Contains(t, body[:strings.Index(body, frame)], "data: {\"content\":\"В книгите ти няма нищо за OCR.\"}", "after all the text")
		})
	}
}

// An answer that is kept as it was shown is not sent again.
func TestAnAnswerKeptAsItWasShownIsNotSentAgain(t *testing.T) {
	f := newSanitizeFixture(t, "Здравей! ", "Как си?")
	rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-no-replace", Content: "здравей", ReplaceEvents: true, StatusEvents: true})

	f.orchestrator.HandleStreamChat(rec, req)

	assert.NotContains(t, rec.Body.String(), "event: replace")
	assert.True(t, strings.HasSuffix(rec.Body.String(), "data: [DONE]\n\n"))
}

// "Регенерирай" passes replace_events on too.
func TestARegenerationAskedAgainGivesTheStoredAnswer(t *testing.T) {
	claim := realLookupClaims[0]
	f := newSanitizeFixture(t, "x")
	f.seedTurn(t, "s-regen-replace", claim.message, "Стар отговор")
	f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
		{textChunk(claim.answer)},
		{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"OCR"}`)},
		{textChunk("Нов отговор за OCR.")},
	}
	rec, req := f.request(t, "/chat/regenerate", RegenerateRequest{SessionID: "s-regen-replace", ReplaceEvents: true})

	f.orchestrator.HandleRegenerate(rec, req)

	assert.Contains(t, rec.Body.String(), "event: replace\ndata: {\"content\":\"Нов отговор за OCR.\"}\n\ndata: [DONE]\n\n")
	assert.Equal(t, []string{"user: " + claim.message, "assistant: Нов отговор за OCR."}, f.stored(t, "s-regen-replace"))
}
