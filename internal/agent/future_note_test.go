package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/future"
	"go-monolith/internal/llm"
	"go-monolith/internal/prompts"
	"go-monolith/internal/reminders"
	"go-monolith/internal/retrieval"
)

// readerSaying is the local model of the reading of an event, answering json.
func readerSaying(json string) *llm.MockLLM {
	return &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{
		{Message: openai.ChatCompletionMessage{Content: json}},
	}}}
}

type futureEnv struct {
	*toolEnv
	store *future.Store
}

func newFutureEnv(t *testing.T) *futureEnv {
	t.Helper()
	e := newToolEnv(t)
	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })
	return &futureEnv{toolEnv: e, store: future.NewStore(e.db)}
}

func (e *futureEnv) orchestrator(model *llm.MockLLM, reader *llm.MockLLM) *Orchestrator {
	o := NewOrchestrator(e.db, retrieval.NewRetrievalService(e.db, &llm.MockEmbedder{}), model, e.reg)
	return o.WithFuture(e.store, future.NewReader(reader))
}

func (e *futureEnv) status(t *testing.T, what string) string {
	t.Helper()
	var s string
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(),
		`SELECT status FROM future_events WHERE user_id = $1 AND what = $2`, e.userID, what).Scan(&s))
	return s
}

// A message that tells an event with its day: the answer is not changed, the event is kept from
// the person's stored message, with the day the code read, and the line goes under the answer.
func TestATurnKeepsTheEventItsMessageTells(t *testing.T) {
	e := newFutureEnv(t)
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Успех утре!")}}}
	// The model's date is wrong on purpose: the code's "утре" wins.
	reader := readerSaying(`{"is_event":true,"what":"скенер за синузит","date":"2020-01-01","time":"16:00","heavy":true}`)
	o := e.orchestrator(model, reader)
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "утре от 16:00 съм на скенер за синузит"})
	require.NoError(t, err)
	assert.Equal(t, "Успех утре!", turn.Answer)
	assert.Contains(t, turn.Noted, "📅 Запомних: скенер за синузит — ")
	assert.Contains(t, turn.Noted, "в 16:00")

	loc := e.store.Location()
	tomorrow := reminders.DayOf(time.Now(), loc).AddDays(1)
	day, err := e.store.OfDay(context.Background(), e.userID, tomorrow)
	require.NoError(t, err)
	require.Len(t, day, 1)
	assert.True(t, day[0].Heavy)
	var fromMessage bool
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(),
		`SELECT f.message_id = m.id FROM future_events f JOIN messages m ON m.id = f.message_id WHERE f.user_id = $1 AND m.role = 'user'`,
		e.userID).Scan(&fromMessage))
	assert.True(t, fromMessage)
}

// A message the code's filter does not let through never asks the reading model.
func TestAMessageWithNoEventAsksNoModel(t *testing.T) {
	e := newFutureEnv(t)
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Добре.")}}}
	reader := readerSaying(`{"is_event":true,"what":"работа","date":"2026-12-19","time":"","heavy":false}`)
	o := e.orchestrator(model, reader)
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "утре съм на работа до 6"})
	require.NoError(t, err)
	assert.Empty(t, turn.Noted)
	assert.Empty(t, reader.LastRequest.Messages, "the reading model was not asked")
}

// After the event: the first message carries the note, once; the stored message stays his.
func TestTheTurnAfterTheEventAsksHowItWent(t *testing.T) {
	e := newFutureEnv(t)
	ctx := context.Background()
	loc := e.store.Location()
	ten := 10 * 60
	yesterday := reminders.DayOf(time.Now(), loc).AddDays(-1)
	_, _, err := e.store.Note(ctx, e.userID, "tg-1", uuid.Nil, future.Event{What: "скенер за синузит", Day: yesterday, Minute: &ten, Heavy: true})
	require.NoError(t, err)

	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Здравей! Как мина скенерът?")}}}
	o := e.orchestrator(model, readerSaying(`{}`))
	_, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Здравей"})
	require.NoError(t, err)
	last := lastPersonMessage(model.Requests[len(model.Requests)-1])
	assert.Contains(t, last, "„скенер за синузит“")
	assert.Contains(t, last, "gently", "a heavy event is asked about gently")
	assert.Equal(t, "asked", e.status(t, "скенер за синузит"))
	assert.Equal(t, "Здравей", strings.TrimSpace(withoutClosingNote(last)), "the note is not the person's")
	var stored string
	require.NoError(t, e.db.SqlDB.QueryRowContext(ctx, `SELECT content FROM messages WHERE user_id = $1 AND role = 'user' ORDER BY created_at DESC LIMIT 1`, e.userID).Scan(&stored))
	assert.Equal(t, "Здравей", stored)

	_, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Добре е"})
	require.NoError(t, err)
	assert.NotContains(t, lastPersonMessage(model.Requests[len(model.Requests)-1]), futureNoteStart, "never twice")
}

// "Махни го" right after the line: the code answers and the event goes.
func TestMahniGoRemovesTheEventJustNoted(t *testing.T) {
	e := newFutureEnv(t)
	ctx := context.Background()
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Успех!")}}}
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"","heavy":false}`))
	turn, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "утре имам интервю за работа"})
	require.NoError(t, err)
	require.NotEmpty(t, turn.Noted)

	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Махни го"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "Махнах го")
	assert.Contains(t, turn.Answer, "интервю за работа")
	assert.Equal(t, "removed", e.status(t, "интервю за работа"))
}

// An event taken back and told again is kept again; one that waits is still kept once (the live
// check of 2026-12-20: told again in another conversation, it was never kept).
func TestAnEventTakenBackAndToldAgainIsKeptAgain(t *testing.T) {
	e := newFutureEnv(t)
	ctx := context.Background()
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk("Успех!")}, {textChunk("Успех!")}, {textChunk("Пак успех!")}}}
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"11:00","heavy":false}`))
	turn, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "утре в 11:00 имам интервю за работа"})
	require.NoError(t, err)
	require.NotEmpty(t, turn.Noted)
	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "махни го"})
	require.NoError(t, err)
	require.Contains(t, turn.Answer, "Махнах го")
	require.Equal(t, "removed", e.status(t, "интервю за работа"))

	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-2", Content: "утре в 11:00 имам интервю за работа"})
	require.NoError(t, err)
	assert.Contains(t, turn.Noted, "📅 Запомних: интервю за работа")
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
	var session string
	require.NoError(t, e.db.SqlDB.QueryRowContext(ctx, `SELECT session_id FROM future_events WHERE user_id = $1`, e.userID).Scan(&session))
	assert.Equal(t, "tg-2", session, "the event is of the conversation it was told in now")

	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-2", Content: "утре в 11:00 имам интервю за работа"})
	require.NoError(t, err)
	assert.Empty(t, turn.Noted, "an event that waits is kept once")
}

// "Изтрий го" a turn later, to another question, is not for the event: the line was under an older
// answer (review 2026-12-19, #3).
func TestMahniGoAfterAnotherAnswerLeavesTheEvent(t *testing.T) {
	e := newFutureEnv(t)
	ctx := context.Background()
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Успех!")}, {textChunk("Кое да изтрия?")}, {textChunk("Добре.")},
	}}
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"","heavy":false}`))
	turn, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "утре имам интервю за работа"})
	require.NoError(t, err)
	require.NotEmpty(t, turn.Noted)
	_, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Имам един файл с бележки, който не ми трябва"})
	require.NoError(t, err)

	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "изтрий го"})
	require.NoError(t, err)
	assert.NotContains(t, turn.Answer, "Махнах го")
	assert.NotContains(t, turn.Answer, futureRemoveAskHead, "the answer was about a file")
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
}

// mahniGoAfterSmallTalk notes the event, then an answer of the model speaks of it, then "махни го":
// the live check of 2026-12-20, where the model said "Разбрах те, изтривам го" with nothing removed.
// It returns the answer to "махни го".
func mahniGoAfterSmallTalk(t *testing.T, e *futureEnv, o *Orchestrator, model *llm.MockLLM) string {
	t.Helper()
	ctx := context.Background()
	turn, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "утре имам интервю за работа"})
	require.NoError(t, err)
	require.NotEmpty(t, turn.Noted)
	_, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "А ти как си днес?"})
	require.NoError(t, err)
	asked := len(model.Requests)
	turn, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "махни го"})
	require.NoError(t, err)
	assert.Len(t, model.Requests, asked, "the code answers, not the model")
	assert.Equal(t, "pending", e.status(t, "интервю за работа"), "nothing goes before the yes")
	return turn.Answer
}

func smallTalkModel() *llm.MockLLM {
	return &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk("Успех!")},
		{textChunk("Днес съм чудесно. Мислих как ще се почувстваш, след като приключиш с интервюто утре.")},
	}}
}

func TestMahniGoUnderAnAnswerAboutTheEventAsksFirst(t *testing.T) {
	e := newFutureEnv(t)
	model := smallTalkModel()
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"","heavy":false}`))
	answer := mahniGoAfterSmallTalk(t, e, o, model)
	assert.Contains(t, answer, futureRemoveAskHead+"интервю за работа“ (")
	assert.NotContains(t, answer, "Махнах го")

	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "да"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "Махнах го — няма да питам за „интервю за работа“")
	assert.Equal(t, "removed", e.status(t, "интервю за работа"))
}

func TestANoToTheQuestionKeepsTheEvent(t *testing.T) {
	e := newFutureEnv(t)
	model := smallTalkModel()
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"","heavy":false}`))
	require.Contains(t, mahniGoAfterSmallTalk(t, e, o, model), futureRemoveAskHead)

	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "не"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "остава")
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
}

// A yes to the question when the event shown is gone (asked about meanwhile): nothing else goes.
func TestAYesToTheQuestionOfAnEventGoneRemovesNothing(t *testing.T) {
	e := newFutureEnv(t)
	model := smallTalkModel()
	o := e.orchestrator(model, readerSaying(`{"is_event":true,"what":"интервю за работа","date":"","time":"","heavy":false}`))
	require.Contains(t, mahniGoAfterSmallTalk(t, e, o, model), futureRemoveAskHead)
	_, err := e.db.SqlDB.ExecContext(context.Background(), `UPDATE future_events SET status = 'asked' WHERE user_id = $1`, e.userID)
	require.NoError(t, err)

	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "да"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "вече го нямаше")
	assert.Equal(t, "asked", e.status(t, "интервю за работа"))
}

func TestTheQuestionIsReadBack(t *testing.T) {
	what, when, ok := futureRemoveQuestion(futureRemoveAskHead + "час (при) зъболекаря“ (понеделник, 21.12, в 10:00), което запомних преди малко? Кажи „да“ или „не“.")
	require.True(t, ok)
	assert.Equal(t, "час (при) зъболекаря", what)
	assert.Equal(t, "понеделник, 21.12, в 10:00", when)
	_, _, ok = futureRemoveQuestion("Махнах го — няма да питам за „интервю“ (понеделник, 21.12).")
	assert.False(t, ok)
}

// lastPersonMessage is the last message of the person in a request, with the notes next to it.
func lastPersonMessage(req openai.ChatCompletionRequest) string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == openai.ChatMessageRoleUser {
			return req.Messages[i].Content
		}
	}
	return ""
}

func TestTheNoteAboutAPastEvent(t *testing.T) {
	loc := reminders.Location()
	four := 16 * 60
	e := future.Event{What: "скенер [за] синузит", Day: reminders.Day{Year: 2026, Month: time.December, Day: 14}, Minute: &four}
	note := futureNote(e, loc)
	assert.Contains(t, note, "on Monday, 14.12, at 16:00")
	assert.Contains(t, note, "„скенер за синузит“", "no bracket of the model's text ends the note early")
	assert.NotContains(t, note, "gently")
	e.Heavy = true
	assert.Contains(t, futureNote(e, loc), "gently")
	assert.Equal(t, "Здравей", withoutClosingNote("Здравей"+futureNote(e, loc)))
	assert.Equal(t, "Здравей", withoutFutureNote("Здравей"+futureNote(e, loc)))
}

func TestTheWordsThatRemoveTheEvent(t *testing.T) {
	for _, m := range []string{"Махни го", "махни го!", "изтрий го", "не е така", "Не е вярно.", "не го запомняй"} {
		assert.True(t, removeNotedWords.MatchString(m), m)
	}
	for _, m := range []string{"махни го от списъка за пазаруване", "не е така, мисля, че грешиш", "махни напомнянето", "кажи му, че не е така"} {
		assert.False(t, removeNotedWords.MatchString(m), m)
	}
}

func TestTheNotedFrameOnlyForAClientThatAsked(t *testing.T) {
	turn := &turnState{}
	turn.setNoted("📅 Запомних: x")
	assert.Empty(t, turn.notedFrame())
	turn.setNotedEvents(true)
	assert.Equal(t, "event: noted\ndata: {\"noted\":\"📅 Запомних: x\"}\n\n", turn.notedFrame())
	turn.setNoted("")
	assert.Empty(t, turn.notedFrame())
}
