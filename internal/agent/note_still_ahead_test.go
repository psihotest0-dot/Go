package agent

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
)

// "Здрасти" two days before the interview he told of: she does not ask how it went (P176, group 3).
func TestAGreetingBeforeTheEventSaysItIsAhead(t *testing.T) {
	e, o, _, day := offEnv(t, readerSaying(`{}`))
	ctx, now := context.Background(), time.Now()
	_, _, err := e.store.Note(ctx, e.userID, "tg-1", uuid.Nil, future.Event{What: "полет за Мадрид", Day: day.AddDays(1)})
	require.NoError(t, err)
	talk := func(message string, after time.Duration) chatContext {
		return withTimeGapNote(chatContext{
			History: []openai.ChatCompletionMessage{{Role: "user", Content: "Скоро имам интервю за работа"}, {Role: "assistant", Content: "Успех! А полетът за Мадрид?"},
				{Role: "user", Content: message}},
			HistoryAt: []time.Time{now.Add(-after - time.Minute), now.Add(-after), now},
		}, now)
	}
	last := func(c chatContext) string { return c.History[2].Content }

	got := last(o.withStillAhead(ctx, e.userID, talk("Здрасти", 30*time.Hour), now))
	assert.Contains(t, got, "has not happened yet: „интервю за работа“ on "+day.Time(720, e.store.Location()).Format("Monday, 02.01")+", at 11:00. Do not ask how that went.]")
	assert.NotContains(t, got, "Мадрид", "he did not speak of it here")
	assert.Equal(t, "Здрасти", withoutClosingNote(got), "the whole note is taken out")

	assert.Equal(t, last(talk("Здрасти", time.Minute)), last(o.withStillAhead(ctx, e.userID, talk("Здрасти", time.Minute), now)), "no time has passed")
	news := talk("Утре съм на зъболекар", 30*time.Hour)
	assert.Equal(t, last(news), last(o.withStillAhead(ctx, e.userID, talk("Утре съм на зъболекар", 30*time.Hour), now)), "news gets the hour alone")
	later := day.AddDays(1).Time(12*60, reminders.Location())
	assert.NotContains(t, last(o.withStillAhead(ctx, e.userID, talk("Здрасти", 30*time.Hour), later)), "still ahead", "it has passed")
}

// "Записах го" of an event the code keeps after the answer is true: the line under it says so.
func TestAnEventSaidToBeNotedIsKeptByTheCode(t *testing.T) {
	const scan = `{"is_event":true,"what":"скенер","date":"2020-01-01","time":"15:30","heavy":true}`
	for _, c := range []struct {
		message, answer string
		corrected       bool
	}{
		{"утре в 15:30 съм на скенер", "Записах го – утре в 15:30.", false},
		{"утре в 15:30 съм на скенер", "Записах го – утре в 15:30. Ще ти напомня час по-рано.", true},
		{"утре в 15:30 ще гледам мача", "Записах го – утре в 15:30.", true},
	} {
		t.Run(c.message+" / "+c.answer, func(t *testing.T) {
			e := newFutureEnv(t)
			o := e.orchestrator(answering(c.answer), readerSaying(scan))
			turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: c.message})
			require.NoError(t, err)
			if c.corrected {
				assert.Contains(t, turn.Answer, claims.BillCorrection, c.answer)
				return
			}
			assert.Equal(t, c.answer, turn.Answer)
			assert.Contains(t, turn.Noted, "📅 Запомних: скенер")
		})
	}
}

func TestTheTurnSaysWhatIsStillAhead(t *testing.T) {
	e, o, model, _ := offEnv(t, readerSaying(`{}`), "Успех!", "Здравей!")
	ctx := context.Background()
	_, err := o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Готвя се за едно интервю"})
	require.NoError(t, err)
	_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE messages SET created_at = created_at - interval '30 hours' WHERE user_id = $1`, e.userID)
	require.NoError(t, err)
	_, err = o.ProcessChatTurn(ctx, e.userID, ChatRequest{SessionID: "tg-1", Content: "Здрасти"})
	require.NoError(t, err)
	assert.Contains(t, model.LastRequest.Messages[len(model.LastRequest.Messages)-1].Content, "still ahead of him and has not happened yet: „интервю за работа“")
}
