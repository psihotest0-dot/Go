package agent

import (
	"context"
	"strings"
	"testing"
	"time"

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
	n := raiseNote("Ивайло се интересува от играта [Dune: Awakening].", 0)
	assert.True(t, strings.HasPrefix(n, raiseNoteStart+"Ивайло се интересува от играта (Dune: Awakening)“. First answer what he wrote now."), n)
	assert.Contains(t, n, "come back to it once with one short question, in your own words")
	assert.True(t, strings.HasSuffix(n, "Never say you were reminded or that you keep notes.]"), n)
	assert.Equal(t, 1, strings.Count(n, "]"), "the note ends at its only ]")

	forms := map[string]bool{}
	for day := 100; day < 104; day++ {
		for _, f := range raiseForms {
			if strings.Contains(raiseNote("x", day), " once "+f+", ") {
				forms[f] = true
			}
		}
	}
	assert.Len(t, forms, len(raiseForms), "four days in a row, four forms")
	assert.NotPanics(t, func() { raiseNote("x", -3) })

	msg := "Здравей, как си?"
	assert.Equal(t, msg, withoutClosingNote(msg+n), "the note is not his words")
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

func TestARaiseOpensATalk(t *testing.T) {
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	user := func(s string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: s}
	}
	bot := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Здравей."}
	c := func(msgs []openai.ChatCompletionMessage, times ...time.Time) chatContext {
		return chatContext{History: msgs, HistoryAt: times}
	}
	assert.True(t, raiseMoment(c([]openai.ChatCompletionMessage{user("Здравей")}, at)), "the first message of a conversation")
	assert.True(t, raiseMoment(c([]openai.ChatCompletionMessage{bot, user("Здравей")}, at.Add(-timeGapNoteAfter), at)), "after a pause")
	assert.False(t, raiseMoment(c([]openai.ChatCompletionMessage{bot, user("И още")}, at.Add(-2*time.Hour), at)), "in the middle of a talk")
	assert.False(t, raiseMoment(c([]openai.ChatCompletionMessage{user("Здравей"), bot}, at, at)), "the last message is hers")
	assert.False(t, raiseMoment(c([]openai.ChatCompletionMessage{bot, user("Здравей")}, at)), "no times")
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
	vec := make([]float32, config.VectorDimension)
	vec[0] = 1
	m, err := e.db.Queries.CreateMemory(e.ctx, db.CreateMemoryParams{
		UserID: e.userID, Content: content, Status: "active", Embedding: pgvector.NewVector(vec),
		EmbeddingModel: config.DefaultEmbedModel, Importance: 1, ContentHash: db.GenerateHash(content),
		Metadata: pqtype.NullRawMessage{RawMessage: []byte(`{"fact_key": "` + factKey + `", "value": "` + value + `"}`), Valid: true},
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
	liftChat(t, e.o, e.attachmentEnv, session, message)
	if len(e.model.Requests) == 0 {
		return ""
	}
	return liftLastUser(t, e.model)
}

// Only a light interest or hobby is raised - never a heavy or painful one, never food - once a
// day, and then not again until he mentions it himself.
func TestSheRaisesALightThingOfHisOnceUntilHeMentionsIt(t *testing.T) {
	e := newRaiseEnv(t, true)
	e.memory(t, "Ивайло рисува картички за дъщеря си.", "hobby", "картички", 8, "warm")
	e.memory(t, "Ивайло обича месо със грах.", "food_preference", "месо със грах", 2, "neutral")
	e.memory(t, "Ивайло се интересува от операциите на сърцето.", "interest", "сърце", 7, "painful")
	e.memory(t, "Ивайло се интересува от шаха.", "interest", "шахмат", 0, "")
	e.memory(t, "Ивайло пуши и се бори с това.", "hobby", "пушене", 3, "painful")
	dune := e.memory(t, "Ивайло се интересува от играта Dune: Awakening.", "interest", "Dune: Awakening", 2, "neutral")
	art := e.memory(t, "Ивайло колекционира стари гравюри.", "interests", "гравюри", 2, "warm")
	back := func(days int) {
		e.raisedDaysAgo(t, dune, days)
		e.raisedDaysAgo(t, art, days)
	}

	last := e.chat(t, "raise-1", "Здравей")
	assert.Contains(t, last, raiseNoteStart+"Ивайло се интересува от играта Dune: Awakening“.", "the oldest light one; heavy, painful, unweighed and food never")
	assert.Equal(t, "Здравей", strings.TrimSpace(withoutClosingNote(last)))
	m := e.state(t, dune)
	assert.True(t, m.RaisedAt.Valid)
	assert.False(t, m.RaiseOpen, "it waits until he mentions it")

	assert.NotContains(t, e.chat(t, "raise-2", "Здрасти пак"), raiseNoteStart, "at most one a day, though another waits")

	// The next day the other one; Dune stays closed, he has not mentioned it.
	back(1)
	assert.Contains(t, e.chat(t, "raise-3", "Добро утро"), raiseNoteStart+"Ивайло колекционира стари гравюри“.")

	// His answer to her question about it does not reopen it.
	e.model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Как върви Dune напоследък?")}
	e.chat(t, "raise-4", "Добро утро")
	e.model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Радвам се.")}
	last = e.chat(t, "raise-4", "Dune върви добре")
	assert.NotContains(t, last, raiseNoteStart)
	assert.False(t, e.state(t, dune).RaiseOpen, "an answer to her question is not his mentioning it")

	// A week on, he mentions it himself: it may be raised again, but not in the message that speaks of it.
	back(8)
	last = e.chat(t, "raise-5", "Снощи пак играх Dune до късно")
	assert.NotContains(t, last, raiseNoteStart, "he speaks of it already")
	assert.True(t, e.state(t, dune).RaiseOpen)
	assert.Contains(t, e.chat(t, "raise-6", "Здравей"), raiseNoteStart+"Ивайло се интересува от играта Dune")

	// Mentioned again two days after a raise: open, but it waits out the week.
	e.chat(t, "raise-7", "Dune е страхотна игра")
	require.True(t, e.state(t, dune).RaiseOpen)
	back(2)
	assert.NotContains(t, e.chat(t, "raise-8", "Здравей"), raiseNoteStart, "not again within a week")
}

func TestNoRaiseWithTheSwitchOff(t *testing.T) {
	off := newRaiseEnv(t, false)
	off.memory(t, "Ивайло колекционира картини.", "interests", "картини", 2, "warm")
	assert.NotContains(t, off.chat(t, "raise-off", "Здравей"), raiseNoteStart, "the switch off")
}

func TestNoRaiseOnATaskOrASadMessage(t *testing.T) {
	on := newRaiseEnv(t, true)
	id := on.memory(t, "Ивайло колекционира картини.", "interests", "картини", 2, "warm")
	assert.NotContains(t, on.chat(t, "raise-task", "Потърси в интернет кога е мачът"), raiseNoteStart, "a task gets no note")
	assert.NotContains(t, on.chat(t, "raise-task", "Благодаря"), raiseNoteStart, "in the middle of a talk: no note")
	assert.NotContains(t, on.chat(t, "raise-sad", "Тъжно ми е днес"), raiseNoteStart, "a sad message gets no note")
	assert.False(t, on.state(t, id).RaisedAt.Valid, "nothing was kept as raised")
}
