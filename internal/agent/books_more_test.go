package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

func TestARequestForMoreOfTheBook(t *testing.T) {
	for _, m := range []string{
		"още", "Още!", "и още", "още моля", "Няма ли повече подробности ?", "продължи", "изкарай всичко",
		"Изкарай ми от там цялата информация за Франция", "по-подробно", "дай ми всичко", "А какво още има в нея?",
		"more details?", "go on", "continue", "more", "what else does it say", "tell me more", "is there more?", "show me the rest",
		// A part by its subject (2026-11-30, 21:32; the live check of P147 answered it from what the model knew).
		"Добре ,започни с географията", "мини на икономиката", "давай със населението", "start with the history", "move on to the economy",
	} {
		assert.True(t, asksForMoreOfBook(m), m)
	}
	for _, m := range []string{
		"започни", "давай", "започни отначало", "Започнах", "мини мисъл",
		"още ли спиш", "още не съм решил", "благодаря за всичко", "Изтрий всичко", "Какво казва Марк Аврелий за смъртта?",
		"Добре се справяш", "more or less", "everything is fine", "I don't need anything more", "",
		"Разкажи ми още за това как се прави баница, но този път с повече подробности за тестото, плънката, фурната и времето за печене",
		// A new question with "подробно" in it is no request for more of the book (review 2026-12-19, #2).
		"Обясни ми подробно какво е инфлацията", "Разкажи детайлно за Римската империя", "explain inflation in detail",
	} {
		assert.False(t, asksForMoreOfBook(m), m)
	}
	for _, m := range []string{"Разкажи по-подробно", "подробно, моля", "Обясни ми го детайлно", "в детайли", "tell me in more detail"} {
		assert.True(t, asksForMoreOfBook(m), m)
	}
}

func TestARequestForMoreWithASubjectIsSearched(t *testing.T) {
	for _, m := range []string{"още", "Няма ли повече подробности ?", "продължи", "изкарай всичко", "more details?", "go on", "continue", "what else does it say", "А какво още има в нея?",
		"Добре, започни с нея", "премини към него", "start with it"} {
		assert.True(t, moreWithoutSubject(m), m)
	}
	for _, m := range []string{"още за смъртта", "Изкарай ми цялата информация за Франция", "tell me more about the economy",
		"Добре ,започни с географията", "move on to the economy"} {
		assert.False(t, moreWithoutSubject(m), m)
	}
}

func TestOnlyTheAnswerRightBeforeFromASearchIsReadOn(t *testing.T) {
	ids := []uuid.UUID{uuid.New()}
	searched := codeanswers.EarlierAnswer{ChunkIDs: ids, Newest: true, Searched: true}
	assert.Equal(t, moreNext, moreOf("още", searched))
	assert.Equal(t, moreSearched, moreOf("още за смъртта", searched))
	assert.Equal(t, moreNone, moreOf("Как се прави баница?", searched))
	assert.Equal(t, moreNone, moreOf("още", codeanswers.EarlierAnswer{ChunkIDs: ids, Newest: false, Searched: true}), "an answer in between")
	assert.Equal(t, moreNone, moreOf("още", codeanswers.EarlierAnswer{ChunkIDs: ids, Newest: true}), "sources without a search (memories)")
	assert.Equal(t, moreNone, moreOf("още", codeanswers.EarlierAnswer{Newest: true, Searched: true}), "no passages")
}

func TestTheEarlierAnswerSaysWhetherItSearchedTheLibrary(t *testing.T) {
	a := uuid.New()
	user := func(s string) db.Message { return db.Message{Role: "user", Content: s} }
	searchedAnswer := answerWith("Германия…", a)
	searchedAnswer.ToolLog.String, searchedAnswer.ToolLog.Valid = `search_documents "Германия": 8 passages`, true

	got := earlierAnswerOf([]db.Message{user("още"), searchedAnswer, user("Какво пише за Германия?")})
	assert.True(t, got.Newest)
	assert.True(t, got.Searched)

	got = earlierAnswerOf([]db.Message{user("още"), answerWith("Добре съм."), user("как си"), searchedAnswer, user("Какво пише за Германия?")})
	assert.False(t, got.Newest, "the answer with sources is not the last one")
	assert.True(t, got.Searched)

	b, c, d := uuid.New(), uuid.New(), uuid.New()
	got = earlierAnswerOf([]db.Message{user("още"), searchedAnswer, user("q4"), answerWith("3", b), user("q3"),
		answerWith("2"), user("q2"), answerWith("1", c), user("q1"), answerWith("0", d), user("q0")})
	assert.Equal(t, []uuid.UUID{b, c}, got.OlderIDs, "the sources of the answers before it, four answers back")

	got = earlierAnswerOf([]db.Message{user("още"), answerWith("Помня, че…", a), user("какво помниш")})
	assert.True(t, got.Newest)
	assert.False(t, got.Searched, "sources without a search of the library")
}

// askNext runs search_documents for a request for more, with earlier as the answer right before it.
func (e *toolEnv) askNext(t *testing.T, message string, earlier codeanswers.EarlierAnswer) ([]searchedPassage, *turnState, map[string]interface{}) {
	t.Helper()
	earlier.Newest, earlier.Searched = true, true
	ctx, turn := e.turn("s", false)
	turn.setEarlierAnswer(earlier)
	turn.setMore(moreOf(message, earlier))
	res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, message), searchDocumentsTool, map[string]interface{}{"query": message})
	require.NoError(t, err)
	out := res.(map[string]interface{})
	var got []searchedPassage
	if rows, ok := out["results"].([]map[string]interface{}); ok {
		for _, r := range rows {
			got = append(got, searchedPassage{id: r["id"].(uuid.UUID), file: r["file_name"].(string), earlier: r["from_earlier_answer"] == true})
		}
	}
	return got, turn, out
}

func passageIDs(ps []searchedPassage) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, p.id)
	}
	return ids
}

// "Още" after an answer from a book: the passages that come right after the two places of the book
// the answer showed, in the order of the book; of the other book nothing; they are the sources.
func TestARequestForMoreReadsOnFromBothPlacesOfTheBook(t *testing.T) {
	e := newToolEnv(t)
	factbook := e.book(t, "Factbook_europe.md", 40)
	other := e.book(t, "Factbook_africa.md", 10)

	got, turn, out := e.askNext(t, "още", codeanswers.EarlierAnswer{Question: "Какво пише за Франция?",
		ChunkIDs: []uuid.UUID{factbook[30], other[0], factbook[3], other[1]}})

	want := []uuid.UUID{factbook[4], factbook[5], factbook[6], factbook[7], factbook[31], factbook[32], factbook[33], factbook[34]}
	assert.Equal(t, want, passageIDs(got), "four after each place, in the order of the book")
	for _, p := range got {
		assert.Equal(t, "Factbook_europe.md", p.file)
		assert.False(t, p.earlier)
	}
	assert.Equal(t, nextPassagesNote("Factbook_europe.md", false), out["note"])
	assert.Equal(t, "Factbook_europe.md", out["continues_file"])
	var sources []uuid.UUID
	for _, s := range turn.foundSources() {
		sources = append(sources, s.ChunkID)
	}
	assert.Equal(t, want, sources, "the next \"още\" goes on from these")
	assert.False(t, turn.takesNextPassages(), "a second search of the turn searches inside the book")
}

// The book is told by its card, not by the name of its file.
func TestMoreOfABookTellsItsTitle(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Bjagashtata_s_vyltsi_-_8877-b.pdf", 40)
	library, err := e.db.Queries.GetLibrary(context.Background(), e.userID)
	require.NoError(t, err)
	require.Len(t, library, 1)
	e.card(t, library[0].ID, "Бягащата с вълци", "Бягащата с вълци", "Clarissa Pinkola Estes", "Клариса Пинкола Естес", "bulgarian")

	got, _, out := e.askNext(t, "още", codeanswers.EarlierAnswer{Question: "Какво пише за вълците?", ChunkIDs: []uuid.UUID{book[3]}})

	const title = "Бягащата с вълци — Клариса Пинкола Естес"
	require.NotEmpty(t, got)
	for _, p := range got {
		assert.Equal(t, title, p.file)
	}
	assert.Equal(t, title, out["continues_file"])
	assert.Equal(t, nextPassagesNote(title, false), out["note"])
}

// "Още", "още", "още": each goes on from the last; the end of the book is said, and then that there
// is nothing more.
func TestEachRequestForMoreGoesOnUntilTheEndOfTheBook(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Марк Аврелий - Към себе си.pdf", 18)

	first, _, out := e.askNext(t, "още", codeanswers.EarlierAnswer{ChunkIDs: []uuid.UUID{book[3]}})
	assert.Equal(t, book[4:12], passageIDs(first))
	assert.NotContains(t, out["note"], "ends")

	second, _, out := e.askNext(t, "продължи", codeanswers.EarlierAnswer{ChunkIDs: passageIDs(first)})
	assert.Equal(t, book[12:18], passageIDs(second), "the six that are left")
	assert.Equal(t, nextPassagesNote("Марк Аврелий - Към себе си.pdf", true), out["note"], "the end of the book is said")

	third, turn, out := e.askNext(t, "още", codeanswers.EarlierAnswer{ChunkIDs: passageIDs(second)})
	assert.Empty(t, third)
	assert.Equal(t, endOfDocumentNote("Марк Аврелий - Към себе си.pdf"), out["note"])
	assert.Empty(t, turn.foundSources())
}

// A table with its columns apart is one passage of up to 2300 characters (ingest.Passages): it is given whole.
func TestMoreOfABookGivesAWholeTable(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Отчети.pdf", 10)
	table := strings.Repeat("Паричен поток 700 ", 125) + "Общо"
	_, err := e.db.SqlDB.ExecContext(context.Background(), `UPDATE document_chunks SET text = $1 WHERE id = $2`, table, book[4])
	require.NoError(t, err)

	_, _, out := e.askNext(t, "още", codeanswers.EarlierAnswer{ChunkIDs: []uuid.UUID{book[3]}})

	assert.Equal(t, table, out["results"].([]map[string]interface{})[0]["content"])
}

// A search inside the book gives single passages of other countries and several of the one asked
// about (2026-12-10, the Factbook): that place is read on, from its start, the passages between
// those shown included; a passage an older answer showed is not given again.
func TestThePlaceWithTheMostPassagesIsReadOnFromItsStart(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Factbook_europe.md", 120)

	got, _, out := e.askNext(t, "Няма ли повече подробности ?", codeanswers.EarlierAnswer{
		ChunkIDs: []uuid.UUID{book[10], book[100], book[41], book[30], book[44], book[70]},
		OlderIDs: []uuid.UUID{book[35]},
	})
	assert.Equal(t, []uuid.UUID{book[31], book[32], book[33], book[34], book[36], book[37], book[38], book[39]}, passageIDs(got),
		"the place of 30, 41 and 44; 35 was shown before")
	assert.Equal(t, nextPassagesNote("Factbook_europe.md", false), out["note"])
}

// A passage the earlier answer showed is not given again; a request with a subject is a search
// inside the book (withEarlierAnswer), not the next passages.
func TestThePassagesShownAreNotGivenAgainAndASubjectIsSearched(t *testing.T) {
	e := newToolEnv(t)
	book := e.book(t, "Марк Аврелий - Към себе си.pdf", 12)

	got, _, out := e.askNext(t, "още", codeanswers.EarlierAnswer{ChunkIDs: []uuid.UUID{book[2], book[5], book[3]}})
	assert.Equal(t, []uuid.UUID{book[4], book[6], book[7], book[8], book[9], book[10], book[11]}, passageIDs(got),
		"after the place of 2-3 comes 4; 5 was shown")
	assert.Equal(t, nextPassagesNote("Марк Аврелий - Към себе си.pdf", true), out["note"], "11 is the last passage")

	searched, _, out := e.askNext(t, "още за смъртта", codeanswers.EarlierAnswer{Question: "Какво казва за гнева?", ChunkIDs: []uuid.UUID{book[2], book[3]}})
	assert.NotContains(t, out, "continues_file")
	assert.NotContains(t, passageIDs(searched), book[2])
	assert.NotContains(t, passageIDs(searched), book[3])
}

// Right after an answer from a search of the books, "още" must search: the first round offers
// search_documents alone and requires a call; a books-miss check does not judge the passages.
func TestARequestForMoreForcesTheSearch(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", searchDocumentsTool, `{"query":"Франция"}`)},
		{textChunk("Нататък пише…")},
	}}
	o := newGroupOrchestrator(mock, &fakeToolRegistry{result: map[string]any{"status": "success", "results": []any{}}})
	ctx, turn := withTurn(t.Context(), "s", false)
	turn.setMore(moreNext)

	_, executed, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "още"}}, o.turnTools(), nil)

	require.NoError(t, err)
	assert.Equal(t, []string{searchDocumentsTool}, toolCallNames(executed))
	require.NotEmpty(t, mock.Requests)
	assert.Equal(t, "required", mock.Requests[0].ToolChoice)
	assert.Equal(t, []string{searchDocumentsTool}, toolNames(mock.Requests[0].Tools))
	turn.setMode(ModeBooks)
	assert.False(t, booksMissTurn(turn, o.turnTools(), "още"), "not even with the button of the books")
	turn.setMore(moreNone)
	assert.True(t, booksMissTurn(turn, o.turnTools(), "още"), "the button of the books checks any other turn")
}

// The stored conversation decides: "още" right after an answer whose record shows a search reads
// on; after an answer that searched nothing it does not.
func TestTheStoredAnswerDecidesWhetherMoreReadsOn(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, &llm.MockLLM{})
	sources, err := json.Marshal([]api.DBChunkInfo{{ChunkID: uuid.New()}})
	require.NoError(t, err)
	store := func(session, role, content string, at time.Time, toolLog any, src any) {
		_, err := e.db.SqlDB.ExecContext(context.Background(), `INSERT INTO messages (user_id, session_id, role, content, created_at, source_chunk_ids, tool_log, is_analyzed)
			VALUES ($1, $2, $3, $4, $5, $6, $7, true)`, e.userID, session, role, content, at, src, toolLog)
		require.NoError(t, err)
	}
	now := time.Now()
	for _, c := range []struct {
		session string
		toolLog any
		want    bool
	}{
		{"searched", `search_documents "Франция": 8 passages`, true},
		{"not-searched", nil, false},
	} {
		store(c.session, "user", "Какво пише за Франция?", now.Add(-3*time.Minute), nil, nil)
		store(c.session, "assistant", "Франция е…", now.Add(-2*time.Minute), c.toolLog, string(sources))
		store(c.session, "user", "още", now.Add(-time.Minute), nil, nil)
		p, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: c.session, Content: "още"}, false)
		require.NoError(t, err)
		assert.Equal(t, c.want, p.turn.takesNextPassages(), c.session)
	}
}
