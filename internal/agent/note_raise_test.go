package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

func TestTheNoteOfALightThingOfHis(t *testing.T) {
	n := raiseNote("Ивайло се интересува от играта [Dune: Awakening].")
	assert.True(t, strings.HasPrefix(n, raiseNoteStart+"Ивайло се интересува от играта (Dune: Awakening)“. What he wrote now touches it. First answer what he wrote now."), n)
	assert.Contains(t, n, "Then link it to that thing once, in one short sentence or light question, in your own words")
	assert.NotContains(t, n, "assume", "the owner kept the note without it")
	assert.True(t, strings.HasSuffix(n, "Never say you were reminded or that you keep notes.]"), n)
	assert.Equal(t, 1, strings.Count(n, "]"), "the note ends at its only ]")

	msg := "Довечера ще играя нещо"
	assert.Equal(t, msg, withoutClosingNote(msg+n), "the note is not his words")
}

func TestTheWordsThatBringAThingOfHisToMind(t *testing.T) {
	dune := db.GetRaisableMemoriesRow{
		Content: "Ивайло се интересува от играта Dune: Awakening.", Value: "Dune: Awakening", Themes: `["игри", "Dune", "гейминг"]`,
	}
	c := raiseCueOf(dune)
	assert.Equal(t, []string{"dune", "awakeni"}, c.value)
	assert.Equal(t, []string{"игри", "гейми", "игра"}, c.words, "themes and words of the text; not his name, not the value, not 'интересува'")

	dune.Themes = "not json"
	assert.Equal(t, []string{"игра"}, raiseCueOf(dune).words, "bad themes: the words of the text only")

	art := db.GetRaisableMemoriesRow{Content: "Ивайло колекционира картини.", Value: "картини", Themes: `["изкуство"]`}
	both := []db.GetRaisableMemoriesRow{dune, art}
	got, ok := raiseCueFor(both, "Довечера ще играя нещо")
	assert.True(t, ok)
	assert.Equal(t, dune.Content, got.content)
	got, ok = raiseCueFor(both, "Довечера ще играя нещо, а после гледам изкуство")
	assert.True(t, ok)
	assert.Equal(t, dune.Content, got.content, "the first one his words touch")
	got, ok = raiseCueFor(both, "Играх Dune, а после гледах изкуството в един музей")
	assert.True(t, ok)
	assert.Equal(t, art.Content, got.content, "a message that names a thing already speaks of it")
	_, ok = raiseCueFor(both, "Здравей, как си?")
	assert.False(t, ok)
	_, ok = raiseCueFor(nil, "Довечера ще играя нещо")
	assert.False(t, ok)
}

func TestTheModelSaysWhetherAFriendWouldMentionIt(t *testing.T) {
	ctx := context.Background()
	model := liftModel(t, map[string]any{"fits": true})
	o := &Orchestrator{llmClient: model}
	fits, err := o.raiseFits(ctx, "Ивайло колекционира картини.", "Гледах една изложба")
	require.NoError(t, err)
	assert.True(t, fits)
	req := model.LastRequest
	require.Len(t, req.Messages, 2)
	assert.Equal(t, raiseJudgeSystem, req.Messages[0].Content)
	assert.Equal(t, "Thing: Ивайло колекционира картини.\nHis message: Гледах една изложба", req.Messages[1].Content)
	//lint:ignore SA1019 llama-server reads max_tokens.
	assert.Equal(t, 20, req.MaxTokens)
	assert.Equal(t, map[string]any{"enable_thinking": false}, req.ChatTemplateKwargs)
	assert.Equal(t, raiseJudgeSchema, model.LastSchema)

	o.llmClient = liftModel(t, map[string]any{"fits": false})
	fits, err = o.raiseFits(ctx, "x", "y")
	require.NoError(t, err)
	assert.False(t, fits)

	for name, m := range map[string]*llm.MockLLM{
		"no field":  liftModel(t, map[string]any{"plan": true}),
		"not json":  {Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "да"}}}}},
		"no choice": {},
		"an error":  {Error: errors.New("down")},
	} {
		o.llmClient = m
		_, err = o.raiseFits(ctx, "x", "y")
		assert.Error(t, err, name)
	}
	_, err = (&Orchestrator{}).raiseFits(ctx, "x", "y")
	assert.Error(t, err, "no model")
}

func TestHisWordsMentionAThingOfHis(t *testing.T) {
	assert.Equal(t, []string{"dune", "awakeni"}, raiseStems("Dune: Awakening"))
	assert.Equal(t, []string{"карти"}, raiseStems("картини"))
	assert.Empty(t, raiseStems("шах"), "a word shorter than four letters never counts")

	dune := raiseStems("Dune: Awakening")
	assert.True(t, mentionsAny("Снощи пак играх DUNE до късно", dune))
	assert.True(t, mentionsAny("Купих нова картина!", raiseStems("картини")))
	assert.False(t, mentionsAny("Здравей, как си?", dune))
	assert.False(t, mentionsAny("Дюната е висока", dune))
	assert.False(t, mentionsAny("каквото и да е", nil))
}

type raiseEnv struct {
	*attachmentEnv
	model *llm.MockLLM
	o     *Orchestrator
	ctx   context.Context
}

func newRaiseEnv(t *testing.T, on bool) *raiseEnv {
	t.Helper()
	e := newAttachmentEnv(t)
	model := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Здравей и на теб.")}}
	o := orchestratorWith(t, e, model)
	if on {
		o.WithMemoryRaise()
	}
	return &raiseEnv{attachmentEnv: e, model: model, o: o, ctx: context.Background()}
}

// memory stores an active memory of the nightly facts with its weight and tone.
func (e *raiseEnv) memory(t *testing.T, content, factKey, value string, weight int16, tone string) uuid.UUID {
	t.Helper()
	return e.memoryWithThemes(t, content, factKey, value, "[]", weight, tone)
}

// memoryWithThemes stores a memory as memory does, with the themes (a JSON list) of the theme job.
func (e *raiseEnv) memoryWithThemes(t *testing.T, content, factKey, value, themes string, weight int16, tone string) uuid.UUID {
	t.Helper()
	vec := make([]float32, config.VectorDimension)
	vec[0] = 1
	m, err := e.db.Queries.CreateMemory(e.ctx, db.CreateMemoryParams{
		UserID: e.userID, Content: content, Status: "active", Embedding: pgvector.NewVector(vec),
		EmbeddingModel: config.DefaultEmbedModel, Importance: 1, ContentHash: db.GenerateHash(content),
		Metadata: pqtype.NullRawMessage{RawMessage: []byte(`{"fact_key": "` + factKey + `", "value": "` + value + `", "themes": ` + themes + `}`), Valid: true},
	})
	require.NoError(t, err)
	if weight > 0 {
		n, err := e.db.Queries.SetMemoryEmotion(e.ctx, db.SetMemoryEmotionParams{
			EmotionWeight: weight, EmotionTone: tone, ID: m.ID, UserID: e.userID, ContentHash: m.ContentHash,
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
	}
	return m.ID
}

func (e *raiseEnv) state(t *testing.T, id uuid.UUID) db.Memory {
	t.Helper()
	m, err := e.db.Queries.GetMemoryByID(e.ctx, db.GetMemoryByIDParams{ID: id, UserID: e.userID})
	require.NoError(t, err)
	return m
}

// raisedDaysAgo moves the raise of a memory back, as if it was days ago.
func (e *raiseEnv) raisedDaysAgo(t *testing.T, id uuid.UUID, days int) {
	t.Helper()
	_, err := e.db.Pool.Exec(e.ctx, "UPDATE memories SET raised_at = raised_at - make_interval(days => $1) WHERE id = $2", days, id)
	require.NoError(t, err)
}

// chat sends a message and gives what went to the model as his last message.
func (e *raiseEnv) chat(t *testing.T, session, message string) string {
	t.Helper()
	e.model.Requests = nil
	e.model.LastSchema = nil
	liftChat(t, e.o, e.attachmentEnv, session, message)
	if len(e.model.Requests) == 0 {
		return ""
	}
	return liftLastUser(t, e.model)
}

// asked tells whether the last chat asked the model whether a thing of his fits.
func (e *raiseEnv) asked() bool {
	s, ok := e.model.LastSchema.(json.RawMessage)
	return ok && string(s) == string(raiseJudgeSchema)
}

// fits sets what the model says to the yes/no.
func (e *raiseEnv) fits(t *testing.T, yes bool) {
	t.Helper()
	e.model.Response = liftModel(t, map[string]any{"fits": yes}).Response
}

// Only a light interest or hobby his words touch, and only when the model says it fits - never a
// heavy or painful one, never food - once a day, and then not again until he mentions it himself.
func TestSheLinksALightThingOfHisOnceUntilHeMentionsIt(t *testing.T) {
	e := newRaiseEnv(t, true)
	e.memory(t, "Ивайло рисува картички за дъщеря си.", "hobby", "картички", 8, "warm")
	e.memory(t, "Ивайло обича печено месо със грах.", "food_preference", "месо със грах", 2, "neutral")
	e.memory(t, "Ивайло се интересува от операциите на сърцето.", "interest", "сърце", 7, "painful")
	e.memory(t, "Ивайло се интересува от шаха.", "interest", "шахмат", 0, "")
	e.memory(t, "Ивайло пуши цигари и се бори с това.", "hobby", "пушене", 3, "painful")
	dune := e.memoryWithThemes(t, "Ивайло се интересува от играта Dune: Awakening.", "interest", "Dune: Awakening", `["игри", "гейминг"]`, 2, "neutral")
	art := e.memory(t, "Ивайло колекционира стари гравюри.", "interests", "гравюри", 2, "warm")
	back := func(days int) {
		e.raisedDaysAgo(t, dune, days)
		e.raisedDaysAgo(t, art, days)
	}
	e.fits(t, true)

	assert.NotContains(t, e.chat(t, "raise-0", "Здравей, как си?"), raiseNoteStart, "his words touch no thing of his")
	assert.False(t, e.asked(), "and the model is not asked")
	for _, msg := range []string{"Днес ще рисувам", "Купих си цигари", "Довечера ще ям печено пиле"} {
		assert.NotContains(t, e.chat(t, "raise-0", msg), raiseNoteStart, "heavy, painful and food are never linked: %s", msg)
		assert.False(t, e.asked(), msg)
	}

	e.fits(t, false)
	assert.NotContains(t, e.chat(t, "raise-1", "Довечера ще играя нещо"), raiseNoteStart, "the model said no")
	assert.True(t, e.asked())
	assert.False(t, e.state(t, dune).RaisedAt.Valid, "a no keeps nothing as raised")

	e.fits(t, true)
	last := e.chat(t, "raise-1", "Довечера ще играя нещо")
	assert.Contains(t, last, raiseNoteStart+"Ивайло се интересува от играта Dune: Awakening“.")
	assert.Equal(t, "Довечера ще играя нещо", strings.TrimSpace(withoutClosingNote(last)))
	m := e.state(t, dune)
	assert.True(t, m.RaisedAt.Valid)
	assert.False(t, m.RaiseOpen, "it waits until he mentions it")

	assert.NotContains(t, e.chat(t, "raise-2", "Днес колекционирах марки"), raiseNoteStart, "at most one a day, though another fits")
	assert.False(t, e.asked(), "the model is not asked once one was linked today")

	// The next day the other one; a theme brings Dune to mind, but it stays closed.
	back(1)
	assert.NotContains(t, e.chat(t, "raise-3", "Уикендът ще е само гейминг"), raiseNoteStart, "closed until he mentions it")
	assert.Contains(t, e.chat(t, "raise-3", "Днес колекционирах марки"), raiseNoteStart+"Ивайло колекционира стари гравюри“.")

	// His answer to her question about it does not reopen it.
	e.model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Как върви Dune напоследък?")}
	e.chat(t, "raise-4", "Добро утро")
	e.model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Радвам се.")}
	last = e.chat(t, "raise-4", "Dune върви добре")
	assert.NotContains(t, last, raiseNoteStart)
	assert.False(t, e.state(t, dune).RaiseOpen, "an answer to her question is not his mentioning it")

	// A week on, he mentions it himself: it may be linked again, but not in the message that names it.
	back(8)
	assert.NotContains(t, e.chat(t, "raise-5", "Уикендът ще е само гейминг"), raiseNoteStart, "past the week, still closed")
	assert.False(t, e.asked())
	last = e.chat(t, "raise-5", "Снощи пак играх игри, Dune до късно")
	assert.NotContains(t, last, raiseNoteStart, "he speaks of it already")
	assert.False(t, e.asked())
	assert.True(t, e.state(t, dune).RaiseOpen)
	assert.Contains(t, e.chat(t, "raise-6", "Уикендът ще е само гейминг"), raiseNoteStart+"Ивайло се интересува от играта Dune")

	// Mentioned again two days after a link: open, but it waits out the week.
	e.chat(t, "raise-7", "Dune е страхотна")
	require.True(t, e.state(t, dune).RaiseOpen)
	back(2)
	assert.NotContains(t, e.chat(t, "raise-8", "Уикендът ще е само гейминг"), raiseNoteStart, "not again within a week")
}

func TestNoRaiseWithTheSwitchOff(t *testing.T) {
	off := newRaiseEnv(t, false)
	off.fits(t, true)
	off.memory(t, "Ивайло колекционира картини.", "interests", "картини", 2, "warm")
	assert.NotContains(t, off.chat(t, "raise-off", "Днес колекционирах марки"), raiseNoteStart, "the switch off")
	assert.False(t, off.asked())
}

func TestNoRaiseOnATaskOrASadMessage(t *testing.T) {
	on := newRaiseEnv(t, true)
	on.fits(t, true)
	id := on.memory(t, "Ивайло колекционира картини.", "interests", "картини", 2, "warm")
	assert.NotContains(t, on.chat(t, "raise-task", "Потърси в интернет как колекционирам марки"), raiseNoteStart, "a task gets no note")
	assert.NotContains(t, on.chat(t, "raise-sad", "Тъжно ми е, колекционирах марки цял живот"), raiseNoteStart, "a sad message gets no note")
	assert.False(t, on.asked())
	assert.False(t, on.state(t, id).RaisedAt.Valid, "nothing was kept as raised")
	on.model.Error = errors.New("down")
	assert.NotContains(t, on.chat(t, "raise-down", "Днес колекционирах марки"), raiseNoteStart, "a failed yes/no gives no note")
	assert.False(t, on.state(t, id).RaisedAt.Valid)
}
