package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

// answerThen is a conversation whose last answer is answer and whose last message is message.
func answerThen(answer, message string) []openai.ChatCompletionMessage {
	return []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "закачи книгата в разговора"},
		{Role: openai.ChatMessageRoleAssistant, Content: answer},
		{Role: openai.ChatMessageRoleUser, Content: message},
	}
}

// pinnedTurn is the state of a turn of a conversation pinned to a book.
func pinnedTurn(book codeanswers.SessionBook) (context.Context, *turnState) {
	ctx, turn := withTurn(context.Background(), "s", false)
	turn.setPinnedBook(book, true)
	return ctx, turn
}

func TestPinnedBookTurn(t *testing.T) {
	_, turn := pinnedTurn(codeanswers.SessionBook{ID: uuid.New(), Name: "Сенека - Писма.pdf"})
	for _, m := range []string{
		"Какво казва за гнева?",
		"А защо?",
		"авторът смята ли, че болката е полезна",
		"разкажи ми за втората глава",
		"какво мислиш за тази идея на автора?",
	} {
		assert.True(t, pinnedBookTurn(turn, toolDefinitions(), m), m)
	}
	for _, m := range []string{
		"благодаря", "да", "да, запиши го", "добре, давай", "да, започни", "не", "спри", "здравей, как си?", "добро утро!",
		"запиши резюмето в бележки.md", "",
	} {
		assert.False(t, pinnedBookTurn(turn, toolDefinitions(), m), m)
	}
	assert.False(t, pinnedBookTurn(turn, onlyTool(toolDefinitions(), "web_search"), "Какво казва за гнева?"), "no search on offer")
	_, free := withTurn(context.Background(), "s", false)
	assert.False(t, pinnedBookTurn(free, toolDefinitions(), "авторът смята ли, че болката е полезна"), "no book pinned")
}

// A message that the model is left to choose for in a free conversation must search the pinned
// book first; the answer round has every tool again.
func TestAPinnedConversationSearchesTheBookFirst(t *testing.T) {
	const question = "авторът смята ли, че болката е полезна"
	run := func(ctx context.Context) *llm.MockLLM {
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "call_0", searchDocumentsTool, `{"query":"болката полезна"}`)},
			{textChunk("Според книгата...")},
		}}
		o := newGenerateOrchestrator(mock, &fakeToolRegistry{result: map[string]interface{}{"status": "success"}})
		_, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: "system"},
			{Role: openai.ChatMessageRoleUser, Content: question},
		}, toolDefinitions(), nil)
		require.NoError(t, err)
		return mock
	}

	free, _ := withTurn(context.Background(), "s", false)
	mock := run(free)
	assert.Nil(t, mock.Requests[0].ToolChoice, "without a pin the model chooses")

	ctx, _ := pinnedTurn(codeanswers.SessionBook{ID: uuid.New(), Name: "Сенека - Писма.pdf"})
	mock = run(ctx)
	require.Len(t, mock.Requests, 2)
	first, second := mock.Requests[0], mock.Requests[1]
	assert.Equal(t, []string{searchDocumentsTool}, toolNames(first.Tools), "the first round offers the search alone")
	assert.Equal(t, "required", first.ToolChoice)
	assert.Greater(t, len(second.Tools), 1)
	assert.Nil(t, second.ToolChoice)
}

// The internet asked for by name wins over the pinned book.
func TestARoadAskedForWinsOverThePinnedBook(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_0", "web_search", `{"query":"златото"}`)},
		{textChunk("Цената е …")},
	}}
	o := newGenerateOrchestrator(mock, &fakeToolRegistry{result: map[string]interface{}{"status": "success"}})
	ctx, _ := pinnedTurn(codeanswers.SessionBook{ID: uuid.New(), Name: "Сенека - Писма.pdf"})
	_, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "потърси в интернет цената на златото днес"},
	}, toolDefinitions(), nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"web_search"}, toolNames(mock.Requests[0].Tools))
}

// fileIDOf is the id of the user's file of that name.
func (e *toolEnv) fileIDOf(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(),
		`SELECT id FROM ingested_files WHERE user_id = $1 AND file_name = $2`, e.userID, name).Scan(&id))
	return id
}

// The search of a pinned conversation stays in the book; a message that names another file
// searches that one.
func TestTheSearchStaysInThePinnedBook(t *testing.T) {
	e := newToolEnv(t)
	e.book(t, "Сенека - Писма.pdf", 4)
	e.book(t, "Марк Аврелий - Към себе си.pdf", 6)
	e.book(t, "Готварска книга.pdf", 6)
	seneca := codeanswers.SessionBook{ID: e.fileIDOf(t, "Сенека - Писма.pdf"), Name: "Сенека - Писма.pdf"}

	search := func(message string) ([]string, map[string]interface{}) {
		ctx, turn := e.turn("s", false)
		turn.setPinnedBook(seneca, true)
		res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, message), searchDocumentsTool, map[string]interface{}{"query": message})
		require.NoError(t, err)
		out := res.(map[string]interface{})
		var files []string
		for _, r := range out["results"].([]map[string]interface{}) {
			files = append(files, r["file_name"].(string))
		}
		return files, out
	}

	files, out := search("какво се казва за смъртта")
	require.Len(t, files, 4)
	for _, f := range files {
		assert.Equal(t, "Сенека - Писма.pdf", f)
	}
	assert.Equal(t, "Сенека - Писма.pdf", out["searched_only_in_file"])

	files, out = search("какво пише в книгата Марк Аврелий - Към себе си.pdf за смъртта")
	require.NotEmpty(t, files)
	for _, f := range files {
		assert.Equal(t, "Марк Аврелий - Към себе си.pdf", f, "the file the message names")
	}
	assert.Equal(t, "Марк Аврелий - Към себе си.pdf", out["searched_only_in_file"])

	// "ок" is searched too: the pinned book is the subject (the code does not force it, the model asked).
	files, _ = search("ок")
	assert.NotEmpty(t, files)
}

func bookOrchestrator(e *toolEnv) *Orchestrator {
	return NewOrchestrator(e.db, retrieval.NewRetrievalService(e.db, &llm.MockEmbedder{}), &llm.MockLLM{}, e.reg)
}

// pinSays is what the code answers to a message about the book of the conversation.
func pinSays(o *Orchestrator, userID uuid.UUID, session, message string, earlier codeanswers.EarlierAnswer, history ...openai.ChatCompletionMessage) string {
	_, text := o.codeAnswers().First(context.Background(), codeanswers.Input{UserID: userID, SessionID: session, Message: message, History: history, Earlier: earlier})
	return text
}

func TestTheWordsPinListAndUnpinTheBook(t *testing.T) {
	e := newToolEnv(t)
	e.book(t, "Python Cookbook, 3rd Edition.pdf", 1)
	e.book(t, "Python Crash Course.pdf", 1)
	e.book(t, "Сенека - Писма.pdf", 1)
	o := bookOrchestrator(e)
	ctx := context.Background()
	answer := func(message string, history ...openai.ChatCompletionMessage) string {
		return pinSays(o, e.userID, "s", message, codeanswers.EarlierAnswer{}, history...)
	}
	pinned := func() string {
		b, ok := o.codeAnswers().SessionBook(ctx, e.userID, "s")
		if !ok {
			return ""
		}
		return b.Name
	}

	assert.Contains(t, answer("коя книга е закачена?"), "няма закачена книга")
	assert.Equal(t, "", answer("какво казва Сенека за гнева?"), "not about the pin")
	assert.Equal(t, "", answer("закачи Марк Аврелий"), "a bare name of no book is not a request")

	got := answer("закачи книгата сенека")
	assert.Contains(t, got, "📌 Закачих „Сенека - Писма.pdf“ към този разговор")
	assert.Equal(t, "Сенека - Писма.pdf", pinned())
	assert.Contains(t, answer("коя книга е закачена?"), "„Сенека - Писма.pdf“")
	assert.Contains(t, answer("закачи книгата Сенека - Писма"), "вече е закачена")

	list := answer("закачи книгата python")
	assert.Contains(t, list, "1. Python Crash Course.pdf\n2. Python Cookbook, 3rd Edition.pdf\n", "the newest first")
	assert.Equal(t, "Сенека - Писма.pdf", pinned(), "a list pins nothing")
	got = answer("2",
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "закачи книгата python"},
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: list},
		openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "2"})
	assert.Contains(t, got, "Закачих „Python Cookbook, 3rd Edition.pdf“ на мястото на „Сенека - Писма.pdf“")
	assert.Equal(t, "Python Cookbook, 3rd Edition.pdf", pinned())

	assert.Contains(t, answer("закачи книгата Марк Аврелий"), "Не намерих в библиотеката книга с „Марк Аврелий“")
	assert.Contains(t, answer("закачи книгата"), "Коя книга да закача")

	assert.Equal(t, "Откачих „Python Cookbook, 3rd Edition.pdf“. Отсега търся пак в цялата библиотека.", answer("откачи книгата"))
	assert.Equal(t, "", pinned())
	assert.Contains(t, answer("откачи книгата"), "няма закачена книга")

	// Another conversation has its own pin.
	assert.Contains(t, pinSays(o, e.userID, "other", "закачи книгата сенека", codeanswers.EarlierAnswer{}), "Закачих")
	assert.Equal(t, "", pinned())
}

// The name written as an answer to the question which book pins it (2026-11-29 17:10: it went to the
// model, which said that it pins, and nothing was pinned).
func TestANameAfterTheQuestionPinsTheBook(t *testing.T) {
	e := newToolEnv(t)
	e.book(t, "Python Cookbook, 3rd Edition.pdf", 1)
	e.book(t, "Python Crash Course.pdf", 1)
	e.book(t, "Сенека - Писма.pdf", 1)
	o := bookOrchestrator(e)
	ctx := context.Background()
	// first is what the answer about the pin says, last what is said when no answer took the message.
	say := func(answer, message string) (first, last string) {
		by, text := o.codeAnswers().First(ctx, codeanswers.Input{UserID: e.userID, SessionID: "s", Message: message, History: answerThen(answer, message)})
		if by == "pin_not_found" {
			return "", text
		}
		return text, ""
	}
	pinned := func() string {
		b, ok := o.codeAnswers().SessionBook(ctx, e.userID, "s")
		if !ok {
			return ""
		}
		return b.Name
	}

	which, _ := say("Добре.", "закачи книгата в разговора")
	require.True(t, strings.HasPrefix(which, "Коя книга да закача към разговора?"), which)

	first, _ := say(which, "сенека")
	assert.Contains(t, first, "📌 Закачих „Сенека - Писма.pdf“ към този разговор")
	assert.Equal(t, "Сенека - Писма.pdf", pinned())
	first, _ = say("Добре.", "Python Crash")
	assert.Equal(t, "", first, "no question before it")
	assert.Equal(t, "Сенека - Писма.pdf", pinned())

	list, _ := say(which, "Python")
	require.True(t, strings.HasPrefix(list, "Има няколко книги с "), list)
	assert.Equal(t, "Сенека - Писма.pdf", pinned(), "a list pins nothing")
	first, _ = say(list, "crash course")
	assert.Contains(t, first, "Закачих „Python Crash Course.pdf“")

	first, last := say(which, "Artificial Inteligence")
	assert.Equal(t, "", first, "the other answers of the code come first")
	require.True(t, strings.HasPrefix(last, "Не намерих в библиотеката книга с „Artificial Inteligence“"), last)
	assert.Contains(t, last, "не закачих нищо")
	first, _ = say(last, "Cookbook")
	assert.Contains(t, first, "Закачих „Python Cookbook, 3rd Edition.pdf“")

	for _, m := range []string{"какво е Python?", "разкажи ми виц за двама програмисти", "не", "благодаря"} {
		first, last = say(which, m)
		assert.Equal(t, "", first+last, m)
	}
	assert.Equal(t, "Python Cookbook, 3rd Edition.pdf", pinned())
}

// The turn itself: that no book has the name is the last word of the code, after its other answers.
func TestTheTurnSaysThatNoBookHasTheName(t *testing.T) {
	e := newAttachmentEnv(t)
	e.book(t, "Сенека - Писма.pdf", 1)
	o := orchestratorWith(t, e, answeringModel())
	ask := func(session, message string) string {
		for _, m := range answerThen("Коя книга да закача към разговора? Напиши името ѝ.", message) {
			storeTurnMessages(t, e, session, [2]string{m.Role, m.Content})
		}
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: message}, false)
		require.NoError(t, err)
		return prep.turn.statusAnswerText()
	}
	assert.Contains(t, ask("a", "Artificial Intelligence"), "Не намерих в библиотеката книга с „Artificial Intelligence“")
	assert.Contains(t, ask("b", "сенека"), "Закачих „Сенека - Писма.pdf“")
	assert.Contains(t, ask("c", "закачена ли е?"), "няма закачена книга")
	help := ask("d", "какво можеш")
	assert.NotEmpty(t, help)
	assert.NotContains(t, help, "Не намерих в библиотеката книга с ")
	help = ask("e", "покажи какво можеш")
	assert.NotContains(t, help, "Не намерих в библиотеката книга с ")
}

// "Закачи тази книга" after an answer from a book pins that book.
func TestPinThisBookPinsTheBookOfTheEarlierAnswer(t *testing.T) {
	e := newToolEnv(t)
	seneca := e.book(t, "Сенека - Писма.pdf", 3)
	aurelius := e.book(t, "Марк Аврелий - Към себе си.pdf", 3)
	o := bookOrchestrator(e)

	got := pinSays(o, e.userID, "s", "закачи тази книга към разговора",
		codeanswers.EarlierAnswer{ChunkIDs: []uuid.UUID{aurelius[0], seneca[0], aurelius[1]}})
	assert.Contains(t, got, "Закачих „Марк Аврелий - Към себе си.pdf“")
	got = pinSays(o, e.userID, "s2", "закачи я", codeanswers.EarlierAnswer{})
	assert.Contains(t, got, "Коя книга да закача", "no earlier answer from a book")
}

// The turn of a pinned conversation carries the book; a deleted or unfinished file pins nothing.
func TestTheTurnOfAPinnedConversationKnowsTheBook(t *testing.T) {
	e := newAttachmentEnv(t)
	e.book(t, "Сенека - Писма.pdf", 2)
	id := e.fileIDOf(t, "Сенека - Писма.pdf")
	o := orchestratorWith(t, e, answeringModel())
	ctx := context.Background()

	_, err := e.db.Queries.PinSessionBook(ctx, db.PinSessionBookParams{SessionID: "pb", FileID: id, UserID: e.userID})
	require.NoError(t, err)
	storeTurnMessages(t, e, "pb", [2]string{"user", "какво казва за гнева?"})
	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "pb", Content: "какво казва за гнева?"}, false)
	require.NoError(t, err)
	book, ok := prep.turn.pinnedBook()
	assert.True(t, ok)
	assert.Equal(t, "Сенека - Писма.pdf", book.Name)

	_, err = e.db.DeleteFile(ctx, e.userID, id)
	require.NoError(t, err)
	prep, err = o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "pb", Content: "какво казва за гнева?"}, false)
	require.NoError(t, err)
	_, ok = prep.turn.pinnedBook()
	assert.False(t, ok, "the deleted file is pinned no more")

	// The words are answered by the code in the turn.
	e.book(t, "Дао дъ дзин.pdf", 1)
	storeTurnMessages(t, e, "pb", [2]string{"user", "закачи книгата дао"})
	prep, err = o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "pb", Content: "закачи книгата дао"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "Закачих „Дао дъ дзин.pdf“")

	// A pin of a file that is not completed is refused by the database.
	pending, err := e.db.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: e.userID, FileName: "Нова.pdf", FileHash: "hash-" + uuid.NewString(),
		MimeType: "application/pdf", FileSize: 1, Status: "pending", LocalPath: "storage/none",
	})
	require.NoError(t, err)
	_, err = e.db.Queries.PinSessionBook(ctx, db.PinSessionBookParams{SessionID: "pb", FileID: pending.ID, UserID: e.userID})
	assert.Error(t, err)
}

func TestOnlyTheConceptsOfThePinnedBookStay(t *testing.T) {
	chunks := []retrieval.SearchResult{
		{Content: "a", FileName: "Сенека - Писма.pdf"},
		{Content: "b", FileName: "Готварска книга.pdf"},
		{Content: "c", FileName: "Сенека - Писма.pdf"},
	}
	got := onlyBookConcepts(chunks, codeanswers.SessionBook{Name: "Сенека - Писма.pdf"})
	require.Len(t, got, 2)
	assert.Equal(t, "a", got[0].Content)
	assert.Equal(t, "c", got[1].Content)
	assert.Empty(t, onlyBookConcepts(chunks, codeanswers.SessionBook{Name: "Дао.pdf"}))
}

// "А какво още има в нея?" in a pinned conversation goes on in the book of the earlier answer, which
// the person may have named instead of the pinned one; the passages already used are left out.
func TestAskingForMoreInAPinnedConversationGoesOnInTheBookOfTheAnswer(t *testing.T) {
	e := newToolEnv(t)
	e.book(t, "Сенека - Писма.pdf", 4)
	aurelius := e.book(t, "Марк Аврелий - Към себе си.pdf", 6)
	seneca := codeanswers.SessionBook{ID: e.fileIDOf(t, "Сенека - Писма.pdf"), Name: "Сенека - Писма.pdf"}

	ctx, turn := e.turn("s", false)
	turn.setPinnedBook(seneca, true)
	turn.setEarlierAnswer(codeanswers.EarlierAnswer{Question: "Какво пише Марк Аврелий за смъртта?", ChunkIDs: aurelius[:2]})
	res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, "А какво още има в нея?"), searchDocumentsTool, map[string]interface{}{"query": "още"})
	require.NoError(t, err)
	rows := res.(map[string]interface{})["results"].([]map[string]interface{})
	require.Len(t, rows, 4)
	for _, r := range rows {
		assert.Equal(t, "Марк Аврелий - Към себе си.pdf", r["file_name"])
		assert.NotContains(t, aurelius[:2], r["id"], "a passage the answer used is not new")
	}
}

// The summaries of the concepts in the prompt of a pinned conversation are only the book's.
func TestThePromptOfAPinnedConversationHasOnlyTheConceptsOfTheBook(t *testing.T) {
	e := newContextEnv(t)
	e.summaries(t, map[string]float64{"Summary of the book": 0.12})
	book := e.fileID
	e.fileID = func() uuid.UUID {
		f, err := e.d.Queries.CreateIngestedFile(context.Background(), db.CreateIngestedFileParams{
			UserID: e.userID, FileName: "other.txt", FileHash: "hash-" + uuid.NewString(),
			MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "storage/none",
		})
		require.NoError(t, err)
		return f.ID
	}()
	e.summaries(t, map[string]float64{"Summary of another book": 0.11})

	chatCtx, _ := e.load(t)
	assert.ElementsMatch(t, []string{"Summary of another book", "Summary of the book"}, chatCtx.Chunks, "no pin: both")

	_, err := e.d.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "session", FileID: book, UserID: e.userID})
	require.NoError(t, err)
	chatCtx, _ = e.load(t)
	assert.Equal(t, []string{"Summary of the book"}, chatCtx.Chunks)
	require.Len(t, chatCtx.Sources, 1)
	assert.Equal(t, "book.txt", chatCtx.Sources[0].FileName)
	assert.True(t, chatCtx.HasBook)
	assert.Equal(t, "book.txt", chatCtx.Book.Name)
}
