package agent

import (
	"context"
	"encoding/json"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// philosophers puts four books with cards into the library, two of them by one author.
func philosophers(t *testing.T, e *attachmentEnv) {
	t.Helper()
	for _, b := range [][4]string{
		{"seneca.pdf", "Нравствени писма до Луцилий", "Lucius Annaeus Seneca", "Луций Аней Сенека"},
		{"aurelius.pdf", "Към себе си", "Marcus Aurelius", "Марк Аврелий"},
		{"nevrozite.pdf", "Неврозите", "Sigmund Freud", "Зигмунд Фройд"},
		{"totem.pdf", "Тотем и табу", "Sigmund Freud", "Зигмунд Фройд"},
	} {
		e.book(t, b[0], 6)
		e.withCard(t, e.fileIDOf(t, b[0]), b[1], b[1], b[2], b[3])
	}
}

// restedOn stores an answer that rested on the first passages of the books.
func restedOn(t *testing.T, e *attachmentEnv, session, answer string, books ...string) {
	t.Helper()
	var sources []map[string]string
	for _, b := range books {
		var id string
		require.NoError(t, e.db.SqlDB.QueryRow(`SELECT id FROM document_chunks WHERE file_id = $1 AND chunk_index = 0`, e.fileIDOf(t, b)).Scan(&id))
		sources = append(sources, map[string]string{"chunk_id": id})
	}
	raw, err := json.Marshal(sources)
	require.NoError(t, err)
	_, err = e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{
		UserID: e.userID, SessionID: session, Role: "assistant", Content: answer, SourceChunkIds: pqtype.NullRawMessage{RawMessage: raw, Valid: true},
	})
	require.NoError(t, err)
}

// booksPointedAt are the files a message points at after the talk stored so far.
func booksPointedAt(t *testing.T, e *attachmentEnv, o *Orchestrator, session, message string) []string {
	t.Helper()
	storeTurnMessages(t, e, session, [2]string{"user", message})
	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: message}, false)
	require.NoError(t, err)
	var names []string
	for _, b := range prep.turn.booksOfTalk() {
		names = append(names, b.Name)
	}
	return names
}

func TestWhichBookOfTheTalkAMessagePointsAt(t *testing.T) {
	e := newAttachmentEnv(t)
	philosophers(t, e)
	o := orchestratorWith(t, e, say("ок"))
	// asked is a talk that begins with a question the code answers from the list of the library.
	asked := func(t *testing.T, session, question string) {
		t.Helper()
		storeTurnMessages(t, e, session, [2]string{"user", question})
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: question}, false)
		require.NoError(t, err)
		require.NotEmpty(t, prep.turn.statusAnswerText(), question)
		storeTurnMessages(t, e, session, [2]string{"assistant", prep.turn.statusAnswerText()})
	}
	const (
		one     = "Имаш ли книга на Сенека?"
		ofTwo   = "Имаш ли „Неврозите“ на Фройд?"
		several = "Имаш ли книги на Фройд?"
	)
	n := 0
	for _, c := range []struct {
		question, message string
		want              []string
	}{
		{one, "Какво пише в нея за гнева?", []string{"seneca.pdf"}},
		{one, "какво пише там за страха", []string{"seneca.pdf"}},
		{one, "а в тази книга има ли нещо за приятелството?", []string{"seneca.pdf"}},
		{one, "какво пише в книгата за гнева?", []string{"seneca.pdf"}},
		{one, "а какво казва той за смъртта?", []string{"seneca.pdf"}},
		{one, "what does it say in it about anger?", []string{"seneca.pdf"}},
		{ofTwo, "какво пише в нея за страха?", []string{"nevrozite.pdf"}},
		{several, "какво пише в тях за страха?", []string{"nevrozite.pdf", "totem.pdf"}},

		{several, "какво пише в нея за страха?", nil},
		{one, "какво пише в книгите за гнева?", nil},
		{one, "а какво казва Марк Аврелий за него?", nil},
		{one, "какво пише в книгата на Иван Вазов за гнева?", nil},
		{one, "какво пише в другата книга за гнева?", nil},
		{one, "какво е гневът?", nil},
		{one, "is there a book about anger?", nil},
	} {
		n++
		session := "talk-" + string(rune('a'+n))
		asked(t, session, c.question)
		assert.ElementsMatch(t, c.want, booksPointedAt(t, e, o, session, c.message), "%s - %s", c.question, c.message)
	}

	t.Run("one more question in between", func(t *testing.T) {
		asked(t, "far", one)
		storeTurnMessages(t, e, "far", [2]string{"user", "чудесно, благодаря"}, [2]string{"assistant", "Пак заповядай."})
		assert.Equal(t, []string{"seneca.pdf"}, booksPointedAt(t, e, o, "far", "какво пише в нея за гнева?"))
		storeTurnMessages(t, e, "far", [2]string{"assistant", "…"}, [2]string{"user", "добре"}, [2]string{"assistant", "Да."}, [2]string{"user", "ясно"}, [2]string{"assistant", "Да."})
		assert.Empty(t, booksPointedAt(t, e, o, "far", "какво пише в нея за гнева?"), "too far back")
	})
	t.Run("the book the answer rested on", func(t *testing.T) {
		storeTurnMessages(t, e, "sources", [2]string{"user", "как да спра да се ядосвам?"})
		restedOn(t, e, "sources", "Като Аврелий.", "seneca.pdf")
		assert.Equal(t, []string{"seneca.pdf"}, booksPointedAt(t, e, o, "sources", "какво пише в нея за страха?"), "the passages say it, not the words")
		storeTurnMessages(t, e, "mixed", [2]string{"user", "как да спра да се ядосвам?"})
		restedOn(t, e, "mixed", "Според двама от тях.", "seneca.pdf", "aurelius.pdf")
		assert.Empty(t, booksPointedAt(t, e, o, "mixed", "какво пише в нея за страха?"), "which of the two?")
	})
	t.Run("the book the answer names", func(t *testing.T) {
		storeTurnMessages(t, e, "advice", [2]string{"user", "какво да чета довечера?"}, [2]string{"assistant", "Вземи „Тотем и табу“."})
		assert.Equal(t, []string{"totem.pdf"}, booksPointedAt(t, e, o, "advice", "за какво се разказва в нея?"))
	})
	t.Run("a pinned book is the book", func(t *testing.T) {
		asked(t, "pinned", one)
		_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "pinned", FileID: e.fileIDOf(t, "aurelius.pdf"), UserID: e.userID})
		require.NoError(t, err)
		assert.Empty(t, booksPointedAt(t, e, o, "pinned", "какво пише в нея за гнева?"))
	})
}

// The whole talk of 2026-12-26, with the paid model: the query of the local one is "гнев" alone, and only the
// book that was asked for is searched and goes out.
func TestAQuestionAboutTheBookOfTheTalkIsSearchedInsideIt(t *testing.T) {
	e := newAttachmentEnv(t)
	philosophers(t, e)
	local := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{toolCallChunk(0, "c1", searchDocumentsTool, `{"query":"гнев"}`)}}}
	paid := say("Че минава.")
	o := paidOrchestrator(t, e, local, paid)
	o.tools = e.reg
	const message = "Какво пише в нея за гнева?"
	storeTurnMessages(t, e, "s", [2]string{"user", "Имаш ли книга на Сенека?"}, [2]string{"assistant", "Да, има я в библиотеката:\n• Нравствени писма до Луцилий — Луций Аней Сенека"},
		[2]string{"user", message})

	ctx := context.WithValue(context.Background(), api.ParsedUserIDKey, e.userID)
	content, prep := takeTurn(t, o, e, ctx, ChatRequest{SessionID: "s", Content: message})

	assert.Contains(t, content, "Че минава.")
	require.NotEmpty(t, prep.turn.foundSources())
	for _, s := range prep.turn.foundSources() {
		assert.Equal(t, "seneca.pdf", s.FileName)
	}
	require.NotEmpty(t, paid.Requests)
	sent := everything(t, paid.Requests[len(paid.Requests)-1])
	assert.Contains(t, sent, "searched_only_in_file")
	assert.Contains(t, sent, "Нравствени писма до Луцилий — Lucius Annaeus Seneca", "the paid model is told which book it is")
	assert.NotContains(t, sent, "Марк Аврелий")
}

// "А какво още има в нея?": the book named after the answer that has passages is the one.
func TestMoreOfTheBookNamedAfterTheEarlierAnswer(t *testing.T) {
	e := newAttachmentEnv(t)
	philosophers(t, e)
	o := orchestratorWith(t, e, say("ок"))
	storeTurnMessages(t, e, "s", [2]string{"user", "какво казва Марк Аврелий за гнева?"})
	restedOn(t, e, "s", "Че е слабост.", "aurelius.pdf")
	const message = "а какво още има в нея?"
	storeTurnMessages(t, e, "s", [2]string{"user", "Имаш ли книга на Сенека?"}, [2]string{"assistant", "Да, има я в библиотеката:\n• Нравствени писма до Луцилий — Луций Аней Сенека"},
		[2]string{"user", message})
	ctx := context.WithValue(context.Background(), api.ParsedUserIDKey, e.userID)
	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "s", Content: message}, false)
	require.NoError(t, err)

	_, err = e.reg.ExecuteTool(WithCurrentQuery(prep.ctx, message), searchDocumentsTool, map[string]any{"query": "още"})
	require.NoError(t, err)
	require.NotEmpty(t, prep.turn.foundSources())
	for _, s := range prep.turn.foundSources() {
		assert.Equal(t, "seneca.pdf", s.FileName)
	}
}
