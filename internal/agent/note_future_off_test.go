package agent

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/future"
	"go-monolith/internal/llm"
	"go-monolith/internal/reminders"
)

// offEnv is a conversation with an interview kept for the day after tomorrow at 11.
func offEnv(t *testing.T, reader *llm.MockLLM, answers ...string) (*futureEnv, *Orchestrator, *llm.MockLLM, reminders.Day) {
	t.Helper()
	e := newFutureEnv(t)
	model := &llm.MockLLM{}
	for _, a := range answers {
		model.StreamScript = append(model.StreamScript, []openai.ChatCompletionStreamResponse{textChunk(a)})
	}
	eleven := 11 * 60
	day := reminders.DayOf(time.Now(), e.store.Location()).AddDays(2)
	_, _, err := e.store.Note(context.Background(), e.userID, "tg-1", uuid.Nil, future.Event{What: "интервю за работа", Day: day, Minute: &eleven})
	require.NoError(t, err)
	return e, e.orchestrator(model, reader), model, day
}

// An event called off is let go, and nothing is asked about it after its day (P176).
func TestAnEventCalledOffIsLetGo(t *testing.T) {
	for _, msg := range []string{"Отмениха интервюто", "Отмениха го"} {
		t.Run(msg, func(t *testing.T) {
			e, o, _, _ := offEnv(t, readerSaying(`{"off":true}`), "Ох, жалко за интервюто.")
			turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: msg})
			require.NoError(t, err)
			assert.Equal(t, "Ох, жалко за интервюто.", turn.Answer, "the answer is not changed")
			assert.Contains(t, turn.Noted, "📅 Махнах „интервю за работа“")
			assert.Equal(t, "removed", e.status(t, "интервю за работа"))
		})
	}
}

// An event that moves is kept once, on its new day.
func TestAnEventMovedIsKeptOnItsNewDay(t *testing.T) {
	e, o, _, day := offEnv(t, readerSaying(`{"off":true}`), "Добре, значи по-късно.")
	to := day.AddDays(1)
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "Преместиха интервюто за " + reminders.WeekdayName(to.Weekday()) + " в 15"})
	require.NoError(t, err)
	assert.Contains(t, turn.Noted, "📅 Запомних: интервю за работа")
	assert.Contains(t, turn.Noted, "15:00")
	events, err := e.store.Ahead(context.Background(), e.userID, time.Now())
	require.NoError(t, err)
	require.Len(t, events, 1, "the old day is gone")
	assert.Equal(t, to, events[0].Day)
	assert.Equal(t, 15*60, *events[0].Minute)

	// "Махни го" right after is for the one on the new day.
	turn, err = o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "махни го"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "Махнах го")
	events, err = e.store.Ahead(context.Background(), e.userID, time.Now())
	require.NoError(t, err)
	assert.Empty(t, events)
}

// The model decides whether the words are about the event; when they are not, it stays.
func TestAnotherThingCalledOffLeavesTheEvent(t *testing.T) {
	e, o, _, _ := offEnv(t, readerSaying(`{"off":false}`), "Разбирам.")
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "Отмених почивката заради интервюто"})
	require.NoError(t, err)
	assert.Empty(t, turn.Noted)
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
}

// Something with no event of that name asks no model and lets nothing go.
func TestSomethingElseCalledOffAsksNoModel(t *testing.T) {
	reader := readerSaying(`{"off":true}`)
	e, o, _, _ := offEnv(t, reader, "Жалко.")
	for _, msg := range []string{"Отмениха мача", "Отмениха го"} {
		_, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: msg})
		require.NoError(t, err)
	}
	assert.Empty(t, reader.Requests)
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
}

// A reminder of an appointment is his: it stays, the line says how it goes, and she does not ask how
// the appointment went that was not.
func TestTheReminderOfAnAppointmentCalledOffStaysAndIsSaid(t *testing.T) {
	e, o, model, _ := offEnv(t, readerSaying(`{"off":true}`), "Ясно.")
	ctx := context.Background()
	store := reminders.NewStore(e.db)
	o.WithReminders(store, nil, nil)
	loc := e.store.Location()
	day := reminders.DayOf(time.Now(), loc).AddDays(1)
	_, err := store.CreateAt(ctx, e.userID, "tg-1", "да платя тока", day.Time(9*60, loc), loc) // the first of the list
	require.NoError(t, err)
	_, err = store.CreateAt(ctx, e.userID, "tg-1", "час за зъболекар", day.Time(14*60, loc), loc)
	require.NoError(t, err)

	turn, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Отмениха ми часа при зъболекаря"})
	require.NoError(t, err)
	assert.Contains(t, turn.Noted, "⏰ Напомнянето „час за зъболекар“")
	assert.Contains(t, turn.Noted, "махни напомнянето за час за зъболекар")
	told := "Отмениха ми часа при зъболекаря\n\n" + offReminderNote
	assert.Equal(t, "Отмениха ми часа при зъболекаря", withoutClosingNote(told))
	assert.Contains(t, model.LastRequest.Messages[len(model.LastRequest.Messages)-1].Content, offReminderNote, "she does not say that she removes it")
	active, err := store.Active(ctx, e.userID)
	require.NoError(t, err)
	assert.Len(t, active, 2, "his reminder is not taken away")
	_, ask, err := e.store.ToAsk(ctx, e.userID, day.Time(18*60, loc))
	require.NoError(t, err)
	assert.False(t, ask)
	assert.Equal(t, "pending", e.status(t, "интервю за работа"))
}
