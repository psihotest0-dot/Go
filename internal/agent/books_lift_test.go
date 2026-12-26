package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/bookmap"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

func liftResult(file, text string) retrieval.SearchResult {
	return retrieval.SearchResult{ID: uuid.New(), FileName: file, Content: text}
}

func liftFiles(rs []retrieval.SearchResult) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.FileName+":"+r.Content)
	}
	return out
}

// The passages of the two searches are taken in turn, the English first; one found by both comes
// once; a book gives at most two; three in all.
func TestPickLiftPassagesTakesTheSearchesInTurn(t *testing.T) {
	shared := liftResult("b.pdf", "shared")
	en := []retrieval.SearchResult{liftResult("a.pdf", "en1"), shared, liftResult("a.pdf", "en3")}
	bg := []retrieval.SearchResult{shared, liftResult("c.pdf", "bg2")}

	got := pickLiftPassages(en, bg, nil, nil)

	assert.Equal(t, []string{"a.pdf:en1", "b.pdf:shared", "c.pdf:bg2"}, liftFiles(got))
}

func TestPickLiftPassagesKeepsTwoOfABook(t *testing.T) {
	en := []retrieval.SearchResult{liftResult("a.pdf", "1"), liftResult("a.pdf", "2"), liftResult("a.pdf", "3"), liftResult("b.pdf", "4")}

	got := pickLiftPassages(en, nil, nil, nil)

	assert.Equal(t, []string{"a.pdf:1", "a.pdf:2", "b.pdf:4"}, liftFiles(got))
}

func TestPickLiftPassagesKeepsTheSections(t *testing.T) {
	en := []retrieval.SearchResult{liftResult("novel.epub", "1"), liftResult("freud.pdf", "2")}
	bg := []retrieval.SearchResult{liftResult("unknown.pdf", "3")}
	category := map[string]string{"novel.epub": "literature", "freud.pdf": "psychology"}

	got := pickLiftPassages(en, bg, []string{"psychology"}, category)

	assert.Equal(t, []string{"freud.pdf:2"}, liftFiles(got), "a book of another section, or of none, is left out")
	assert.Len(t, pickLiftPassages(en, bg, nil, category), 3, "without sections every book counts")
	assert.Empty(t, pickLiftPassages(nil, nil, nil, nil))
}

// The two messages before the last, oldest first, without the notes of the server, cut.
func TestEarlierUserTexts(t *testing.T) {
	long := strings.Repeat("я", booksLiftEarlierRunes+50)
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "първо"},
		{Role: openai.ChatMessageRoleAssistant, Content: "отговор"},
		{Role: openai.ChatMessageRoleUser, Content: "второ" + closingNoteStatement},
		{Role: openai.ChatMessageRoleAssistant, Content: "отговор"},
		{Role: openai.ChatMessageRoleUser, Content: long},
		{Role: openai.ChatMessageRoleAssistant, Content: "отговор"},
		{Role: openai.ChatMessageRoleUser, Content: "сегашното"},
	}

	got := earlierUserTexts(history)

	require.Len(t, got, 2)
	assert.Equal(t, "второ", got[0])
	assert.LessOrEqual(t, len([]rune(got[1])), booksLiftEarlierRunes+1)
	assert.Empty(t, earlierUserTexts(history[:1]), "only the message itself")
	assert.Equal(t, []string{"първо"}, earlierUserTexts(history[:3]))
}

// P159: the model does not see the books' titles, so it cannot name them; the sources do.
func TestBooksLiftTextHidesTheBooksTitles(t *testing.T) {
	passages := []retrieval.SearchResult{liftResult("Freud_-_Dreams.pdf", "Dreams   are\n the royal road"+api.OCRMarker+" to the unconscious.")}

	text := booksLiftText(passages, false)

	assert.True(t, strings.HasPrefix(text, booksLiftNote))
	assert.NotContains(t, text, booksLiftHealthNote)
	assert.Contains(t, text, "\n[1] Dreams are the royal road to the unconscious.")
	assert.NotContains(t, text, "Freud")
	assert.NotContains(t, text, textutil.BookTitle("Freud_-_Dreams.pdf"))
	assert.Contains(t, booksLiftNote, "do not mention a book, a title or an author")
	assert.NotContains(t, text, api.OCRMarker)
	assert.Contains(t, booksLiftText(passages, true), "\n"+booksLiftHealthNote+"\n[1]", "health: no diagnosis of her own")
}

func TestBooksLiftTurnLeavesOtherRoadsAlone(t *testing.T) {
	o := &Orchestrator{booksLift: true}
	tools := o.turnTools()
	_, turn := withTurn(context.Background(), "s")
	sad := "Чувствам се самотен и тъжен напоследък, нищо не ми се прави"

	assert.True(t, o.booksLiftTurn(sad, tools, false, false, false, turn))
	assert.True(t, o.booksLiftTurn(sad+closingNoteStatement, tools, false, false, false, turn))
	assert.False(t, (&Orchestrator{}).booksLiftTurn(sad, tools, false, false, false, turn), "off")
	assert.False(t, o.booksLiftTurn(sad, tools, true, false, false, turn), "a file of the conversation")
	assert.False(t, o.booksLiftTurn(sad, tools, false, true, false, turn), "a task")
	assert.False(t, o.booksLiftTurn(sad, tools, false, false, true, turn), "a book of the conversation")
	assert.False(t, o.booksLiftTurn("Здравей, как си?", tools, false, false, false, turn), "light talk")
	assert.False(t, o.booksLiftTurn("  ", tools, false, false, false, turn))
	assert.False(t, o.booksLiftTurn("Запомни, че скенерът ми е на 14 декември", tools, false, false, false, turn), "a forced tool")

	_, explaining := withTurn(context.Background(), "s")
	explaining.setExplain("стоицизъм")
	assert.False(t, o.booksLiftTurn(sad, tools, false, false, false, explaining), "an explanation")
	_, more := withTurn(context.Background(), "s")
	more.setMore(moreNext)
	assert.False(t, o.booksLiftTurn(sad, tools, false, false, false, more), "more of a book")
}

func TestTheHelpNamesTheBooksOfTheConversationOnlyWhenTheyAreOn(t *testing.T) {
	assert.NotContains(t, helpOf(&Orchestrator{}), "сама поглеждам в тях")
	assert.Contains(t, helpOf((&Orchestrator{}).WithBooksLift()), "Без да питаш: когато пишеш как се чувстваш")
}

func liftModel(t *testing.T, d any) *llm.MockLLM {
	t.Helper()
	raw, err := json.Marshal(d)
	require.NoError(t, err)
	return &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(raw)}}}}}
}

func TestReadForBooksKeepsOnlyKnownSections(t *testing.T) {
	model := liftModel(t, map[string]any{"kind": "heavy_feeling", "sections": []string{"psychology", "astrology"}, "subject_bg": "  самота  ", "subject_en": "loneliness"})
	o := &Orchestrator{llmClient: model}

	d, err := o.readForBooks(context.Background(), "Чувствам се самотен", []string{"преди", "после"}, strings.Repeat("я", booksLiftHerRunes)+"\nКак си днес?")

	require.NoError(t, err)
	assert.Equal(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота", EN: "loneliness"}, d)
	talk := model.LastRequest.Messages
	require.Len(t, talk, 4, "the talk as it went, her question right before his words")
	assert.Equal(t, booksLiftPrompt, talk[0].Content)
	assert.Equal(t, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "преди | после"}, talk[1])
	assert.Equal(t, openai.ChatMessageRoleAssistant, talk[2].Role)
	assert.True(t, strings.HasSuffix(talk[2].Content, "я Как си днес?"), talk[2].Content)
	assert.Len(t, []rune(talk[2].Content), booksLiftHerRunes, "only the end of it")
	assert.Equal(t, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Чувствам се самотен" + booksLiftOrder}, talk[3])
	assert.NotNil(t, model.LastSchema)

	_, err = o.readForBooks(context.Background(), "x", nil, "")
	require.NoError(t, err)
	assert.Len(t, model.LastRequest.Messages, 2, "nothing before")
}

func TestReadForBooksFails(t *testing.T) {
	_, err := (&Orchestrator{}).readForBooks(context.Background(), "x", nil, "")
	require.Error(t, err, "no model")

	broken := &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "да"}}}}}
	_, err = (&Orchestrator{llmClient: broken}).readForBooks(context.Background(), "x", nil, "")
	require.Error(t, err, "not the JSON asked for")

	_, err = (&Orchestrator{llmClient: &llm.MockLLM{}}).readForBooks(context.Background(), "x", nil, "")
	require.Error(t, err, "no answer")
}

// liftChat sends an ordinary message and gives the body of the answer.
func liftChat(t *testing.T, o *Orchestrator, e *attachmentEnv, session, message string) string {
	t.Helper()
	body, _ := json.Marshal(ChatRequest{SessionID: session, Content: message})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.String()
}

// liftLastUser is his last message in the first request, without the hour, which is under every one
// (note_hour_test.go).
func liftLastUser(t *testing.T, model *llm.MockLLM) string {
	t.Helper()
	require.NotEmpty(t, model.Requests, "the chat model was asked")
	msgs := model.Requests[0].Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == openai.ChatMessageRoleUser {
			return withoutHourNote(msgs[i].Content)
		}
	}
	t.Fatal("no message of the person")
	return ""
}

const liftSad = "Чувствам се самотен и тъжен напоследък, нищо не ми се прави"

func liftEnv(t *testing.T) *attachmentEnv {
	t.Helper()
	e := newAttachmentEnv(t)
	e.seedBook(t, "Freud.pdf", "psychology", "Loneliness and sadness ease when they are shared with someone who listens.")
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio to run coroutines in an event loop.")
	return e
}

// His mood, with the books on: the passages of the section go next to his message, the books are
// the sources of the answer, the model is not forced to anything.
func TestTheBooksLiftAMessageOfHisMood(t *testing.T) {
	e := liftEnv(t)
	model := liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
	o := orchestratorWith(t, e, model).WithBooksLift()

	out := liftChat(t, o, e, "lift1", liftSad)

	assert.Contains(t, out, "Тук съм.")
	note := liftLastUser(t, model)
	assert.True(t, strings.HasPrefix(note, liftSad), note)
	assert.Contains(t, note, booksLiftNote)
	assert.Contains(t, note, "Loneliness and sadness ease")
	assert.NotContains(t, note, "asyncio", "a book of another section")
	assert.NotContains(t, note, booksLiftHealthNote)
	assert.NotContains(t, note, "Freud", "P159: the model does not see the title, so it cannot name it")
	assert.Contains(t, out, "Freud", "the book is a source of the answer")
	assert.Nil(t, model.Requests[0].ToolChoice)
}

// liftReader keeps what the local model was asked to read.
type liftReader struct {
	*llm.MockLLM
	read []string
}

func (m *liftReader) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema any) (openai.ChatCompletionResponse, error) {
	var talk []string
	for _, said := range req.Messages[1:] {
		talk = append(talk, said.Role+": "+said.Content)
	}
	m.read = append(m.read, strings.Join(talk, "\n"))
	return m.MockLLM.ChatWithJSONSchema(ctx, req, schema)
}

// "Само се информирам" answers her question: the local model reads the two together.
func TestTheBooksReadHisWordsWithHerQuestion(t *testing.T) {
	e := liftEnv(t)
	model := &liftReader{MockLLM: liftModel(t, booksLiftDecision{Kind: "his_day"})}
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Какво обичаш да гледаш?")}
	o := orchestratorWith(t, e, model.MockLLM).WithBooksLift()
	o.llmClient = model
	liftChat(t, o, e, "lift5", liftSad)

	liftChat(t, o, e, "lift5", "само се информирам")

	assert.True(t, slices.ContainsFunc(model.read, func(asked string) bool {
		return strings.HasSuffix(asked, "assistant: Какво обичаш да гледаш?\nuser: само се информирам"+booksLiftOrder)
	}), model.read)
}

// liftCount is the counter of the books of the conversation for event.
func liftCount(t *testing.T, event string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != "books_lift_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "event" && l.GetValue() == event {
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	t.Fatalf("no counter for %q", event)
	return 0
}

func TestTheBooksStayOutWhenTheyHaveNoPlace(t *testing.T) {
	for name, tc := range map[string]struct {
		on       bool
		decision any
		event    string
	}{
		"off":             {false, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, EN: "loneliness"}, ""},
		"a passing mood":  {true, booksLiftDecision{Kind: "passing_mood", Sections: []string{"psychology"}, EN: "loneliness", BG: "самота"}, booksLiftNo},
		"what he does":    {true, booksLiftDecision{Kind: "his_day", Sections: []string{"psychology"}, EN: "loneliness", BG: "самота"}, booksLiftNo},
		"no such kind":    {true, booksLiftDecision{Kind: "books", Sections: []string{"psychology"}, EN: "loneliness", BG: "самота"}, booksLiftFailed},
		"no subject":      {true, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}}, booksLiftNo},
		"no book of it":   {true, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"history"}, EN: "loneliness", BG: "самота"}, booksLiftEmpty},
		"a broken answer": {true, "да", booksLiftFailed},
	} {
		t.Run(name, func(t *testing.T) {
			e := liftEnv(t)
			model := liftModel(t, tc.decision)
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
			o := orchestratorWith(t, e, model)
			if tc.on {
				o.WithBooksLift()
			}
			var before float64
			if tc.event != "" {
				before = liftCount(t, tc.event)
			}

			out := liftChat(t, o, e, "lift2", liftSad)

			assert.Contains(t, out, "Тук съм.", "the turn goes on")
			assert.NotContains(t, liftLastUser(t, model), booksLiftNote)
			assert.NotContains(t, out, "Freud")
			if tc.event != "" {
				assert.Equal(t, before+1, liftCount(t, tc.event), "counted as "+tc.event)
			}
		})
	}
}

// A search that fails: the turn goes on without the books, the failure is counted.
func TestAFailedSearchLeavesTheBooksOut(t *testing.T) {
	for _, broken := range []string{"loneliness and sadness", "самота и тъга"} {
		t.Run(broken, func(t *testing.T) {
			e := liftEnv(t)
			model := liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
			o := orchestratorWith(t, e, model).WithBooksLift()
			o.retrieval = retrieval.NewRetrievalService(e.db, &onceBrokenEmbedder{query: broken})
			before := liftCount(t, booksLiftFailed)

			out := liftChat(t, o, e, "lift4", liftSad)

			assert.Contains(t, out, "Тук съм.")
			assert.NotContains(t, liftLastUser(t, model), booksLiftNote)
			assert.Equal(t, before+1, liftCount(t, booksLiftFailed))
		})
	}
}

// His health: the passages of medicine come with the note that his doctor decides.
func TestTheBooksOfHisHealthComeWithHisDoctor(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "MedlinePlus_S.md", "medicine", "Chronic sinusitis lasts more than 12 weeks.")
	model := liftModel(t, booksLiftDecision{Kind: "health", Sections: []string{"medicine"}, BG: "хроничен синузит", EN: "chronic sinusitis"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Дръж се.")}
	o := orchestratorWith(t, e, model).WithBooksLift()

	liftChat(t, o, e, "lift3", "Докторът по УНГ мисли, че имам хроничен синузит, прати ме на скенер")

	note := liftLastUser(t, model)
	assert.Contains(t, note, booksLiftHealthNote)
	assert.Contains(t, note, "Chronic sinusitis lasts more than 12 weeks.")
}

// P159b: the map only when every section of the message is one of his feelings and his life.
func TestBooksLiftByMapOnlyForFeelingsAndLife(t *testing.T) {
	assert.True(t, booksLiftByMap([]string{"psychology"}))
	assert.True(t, booksLiftByMap([]string{"philosophy", "self_help"}))
	assert.False(t, booksLiftByMap([]string{"psychology", "medicine"}), "his health takes the passages")
	assert.False(t, booksLiftByMap([]string{"history"}))
	assert.False(t, booksLiftByMap(nil))
}

func TestBooksLiftMapTextHidesTheBooks(t *testing.T) {
	text := booksLiftMapText([]bookmap.Candidate{
		{FileName: "Freud.pdf", Text: "Share  the\nsadness."},
		{FileName: "Jung.pdf", Text: "Accept the shadow."},
	})
	assert.Equal(t, booksLiftMapNote+"\n[1] Share the sadness.\n[2] Accept the shadow.", text)
}

// liftMapRule puts a rule of kind kind into the map of the book.
func liftMapRule(t *testing.T, e *attachmentEnv, fileID uuid.UUID, kind, text string) {
	t.Helper()
	require.NoError(t, bookmap.SavePart(context.Background(), e.db, &llm.MockEmbedder{}, fileID, e.userID, 1, []bookmap.Line{{Kind: kind, Text: text}}))
}

const liftRule = "Name the sadness aloud to someone you trust."

// His mood, and his books have a map: the rule goes next to his message instead of the passages,
// without its book; the nearest passage of the rule's book is the source of the answer.
func TestTheMapLiftsAMessageOfHisMood(t *testing.T) {
	e := newAttachmentEnv(t)
	freud := e.seedBook(t, "Freud.pdf", "psychology", "Loneliness and sadness ease when they are shared with someone who listens.")
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio to run coroutines in an event loop.")
	liftMapRule(t, e, freud, "rule", liftRule)
	model := liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
	o := orchestratorWith(t, e, model).WithBooksLift()
	before := liftCount(t, booksLiftMap)

	out := liftChat(t, o, e, "liftmap1", liftSad)

	note := liftLastUser(t, model)
	assert.True(t, strings.HasPrefix(note, liftSad), note)
	assert.Contains(t, note, booksLiftMapNote)
	assert.Contains(t, note, "[1] "+liftRule)
	assert.NotContains(t, note, booksLiftNote, "no passages next to the rules")
	assert.NotContains(t, note, "Loneliness and sadness ease")
	assert.NotContains(t, note, "Freud")
	assert.Contains(t, out, "Freud", "the book of the rule is a source of the answer")
	assert.Contains(t, out, "Loneliness and sadness ease", "its passage is the source, it lives on in the history")
	assert.Equal(t, before+1, liftCount(t, booksLiftMap))
}

// The rules of the map: at most two of a book, no theme, no rule twice, n in all.
func TestMapRulesTakesTwoOfABook(t *testing.T) {
	e := newAttachmentEnv(t)
	freud := e.seedBook(t, "Freud.pdf", "psychology", "x")
	jung := e.seedBook(t, "Jung.pdf", "psychology", "y")
	ctx := context.Background()
	emb := &llm.MockEmbedder{}
	require.NoError(t, bookmap.SavePart(ctx, e.db, emb, freud, e.userID, 1, []bookmap.Line{
		{Kind: "rule", Text: "Love and work heal."}, {Kind: "rule", Text: "Dreams speak in pictures."},
		{Kind: "rule", Text: "The ego is not master in its house."}, {Kind: "theme", Text: "The unconscious."},
	}))
	require.NoError(t, bookmap.SavePart(ctx, e.db, emb, freud, e.userID, 2, []bookmap.Line{{Kind: "rule", Text: "Dreams speak in pictures."}}))
	require.NoError(t, bookmap.SavePart(ctx, e.db, emb, jung, e.userID, 1, []bookmap.Line{{Kind: "rule", Text: "Meet the shadow."}}))
	adler := e.seedBook(t, "Adler.pdf", "psychology", "z")
	require.NoError(t, bookmap.SavePart(ctx, e.db, emb, adler, e.userID, 1, []bookmap.Line{{Kind: "rule", Text: "Grief needs a kind witness."}}))
	rank := e.seedBook(t, "Rank.pdf", "psychology", "w")
	require.NoError(t, bookmap.SavePart(ctx, e.db, emb, rank, e.userID, 1, []bookmap.Line{{Kind: "rule", Text: "Grief needs a witness to heal."}}))
	svc := retrieval.NewRetrievalService(e.db, emb)

	rules, err := svc.MapRules(ctx, e.userID, []string{"loneliness", "самота"}, []string{"psychology"}, 10)

	require.NoError(t, err)
	books := map[string]int{}
	texts := map[string]bool{}
	for _, r := range rules {
		books[r.FileName]++
		assert.Equal(t, "rule", r.Kind)
		assert.False(t, texts[r.Text], "a rule twice: "+r.Text)
		texts[r.Text] = true
	}
	assert.Equal(t, 2, books["Freud.pdf"], "two of a book")
	assert.Equal(t, 1, books["Jung.pdf"])
	assert.Equal(t, 1, books["Adler.pdf"]+books["Rank.pdf"], "the same rule in other words once")
	assert.Len(t, rules, 4)

	rules, err = svc.MapRules(ctx, e.userID, []string{"loneliness"}, []string{"psychology"}, 1)
	require.NoError(t, err)
	assert.Len(t, rules, 1)

	rules, err = svc.MapRules(ctx, e.userID, []string{"loneliness"}, []string{"programming"}, 3)
	require.NoError(t, err)
	assert.Empty(t, rules, "only the sections asked for")
}

// ruleBlindEmbedder cannot embed the query text: its search falls back to words, in the whole library.
type ruleBlindEmbedder struct {
	llm.MockEmbedder
	text string
}

func (m *ruleBlindEmbedder) EmbedTexts(ctx context.Context, texts []string, isQuery bool) ([][]float32, error) {
	if isQuery && len(texts) == 1 && texts[0] == m.text {
		return nil, errors.New("embedder down")
	}
	return m.MockEmbedder.EmbedTexts(ctx, texts, isQuery)
}

// Without the embedder the passage of a rule is searched in the whole library: a passage of another
// book is not the source of the rule, so a rule with none of its own book is left out.
func TestARuleIsNotSourcedFromAnotherBook(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Freud.pdf", "psychology", "Name the sadness aloud: someone you trust listens.")
	jung := e.seedBook(t, "Jung.pdf", "psychology")
	liftMapRule(t, e, jung, "rule", liftRule)
	model := liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
	o := orchestratorWith(t, e, model).WithBooksLift()
	o.retrieval = retrieval.NewRetrievalService(e.db, &ruleBlindEmbedder{text: liftRule})

	liftChat(t, o, e, "liftmap3", liftSad)

	note := liftLastUser(t, model)
	assert.NotContains(t, note, booksLiftMapNote)
	assert.NotContains(t, note, "[1] "+liftRule)
}

// The map is not taken when it has nothing to give: his health among the sections, a map of themes
// only, a rule of a book with no passage to show. The passages come instead.
func TestThePassagesComeWhenTheMapHasNoPlace(t *testing.T) {
	for name, tc := range map[string]struct {
		sections []string
		kind     string
		noText   bool
	}{
		"his health too":         {[]string{"psychology", "medicine"}, "rule", false},
		"themes only":            {[]string{"psychology"}, "theme", false},
		"a book with no passage": {[]string{"psychology"}, "rule", true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			book := e.seedBook(t, "Freud.pdf", "psychology", "Loneliness and sadness ease when they are shared with someone who listens.")
			if tc.noText {
				book = e.seedBook(t, "Jung.pdf", "psychology")
			}
			liftMapRule(t, e, book, tc.kind, liftRule)
			model := liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: tc.sections, BG: "самота и тъга", EN: "loneliness and sadness"})
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
			o := orchestratorWith(t, e, model).WithBooksLift()

			liftChat(t, o, e, "liftmap2", liftSad)

			note := liftLastUser(t, model)
			assert.NotContains(t, note, booksLiftMapNote)
			assert.NotContains(t, note, liftRule)
			assert.Contains(t, note, "Loneliness and sadness ease")
		})
	}
}

// The server of the model writes the fields of a schema in the order of their names, whatever order the
// schema has (P180): with the subject first ("bg") the model said yes to 25 of 83 messages that need no
// book, with the decision first to 15, by the same text.
func TestTheGateDecidesBeforeItNamesTheSubject(t *testing.T) {
	var schema struct {
		Properties map[string]any `json:"properties"`
		Required   []string       `json:"required"`
	}
	require.NoError(t, json.Unmarshal(booksLiftSchema(), &schema))
	assert.Equal(t, "kind", slices.Sorted(maps.Keys(schema.Properties))[0])
	assert.Equal(t, []string{"kind"}, schema.Required, "a message that needs no book ends there")
	for _, kind := range slices.Concat(booksLiftKinds, booksLiftOther) {
		assert.Contains(t, booksLiftPrompt, "\n- \""+kind+"\": ", "every kind is explained")
		assert.Contains(t, string(booksLiftSchema()), `"`+kind+`"`)
	}
	for name := range schema.Properties {
		assert.Contains(t, booksLiftPrompt, `"`+name+`": `, "the examples show the fields of the schema")
	}
}
