package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func TestTheHourUnderAMessage(t *testing.T) {
	now := time.Date(2026, 12, 26, 9, 47, 0, 0, time.Local)
	const said = "Чувствам се добре"
	noted := withHourNote(said, now)
	assert.Equal(t, said+"\n\n[Time now, not from the user: about 09:00.]", noted)
	assert.Equal(t, said, withoutHourNote(noted))
	assert.Equal(t, said, withoutClosingNote(noted), "the checks of the code read his words alone")
	assert.Equal(t, said+"\n\nоще", withoutHourNote(noted+"\n\nоще"), "a note added after it stays")

	// The note of a pause has the time to the minute.
	gap := said + timeNowNoteStart + "Saturday, 26.12.2026, 09:47.]"
	assert.Equal(t, gap, withHourNote(gap, now))

	for _, his := range []string{"", said, hourNoteStart, hourNoteStart + "09", "x" + hourNoteStart + "now, he said"} {
		assert.Equal(t, his, withoutHourNote(his), "not the note")
	}
}

// What was measured: two turns with an hour between them have the same system prompt, and what the model has
// to read again begins under his last message.
func TestAnotherHourLeavesTheTalkAsItWas(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	storeTurnMessages(t, e, "hour", [2]string{"user", "ще готвя"}, [2]string{"assistant", "Какво?"}, [2]string{"user", "супа"})
	previous := promptClock
	t.Cleanup(func() { promptClock = previous })
	ask := func(clock time.Time) []openai.ChatCompletionMessage {
		promptClock = func() time.Time { return clock }
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "hour", Content: "супа"}, false)
		require.NoError(t, err)
		return prep.messages
	}
	day := time.Now()
	ten := time.Date(day.Year(), day.Month(), day.Day(), 10, 30, 0, 0, time.Local)

	a, b := ask(ten), ask(ten.Add(time.Hour))

	require.Equal(t, len(a), len(b))
	last := len(a) - 1
	assert.Equal(t, a[:last], b[:last], "the prompt and the history are the same")
	assert.Contains(t, a[0].Content, "Current date: "+ten.Format("Monday, 2006-01-02")+" (the time now stands under the user's last message)")
	assert.NotContains(t, a[0].Content, "about 10:00")
	assert.True(t, strings.HasSuffix(a[last].Content, "[Time now, not from the user: about 10:00.]"), a[last].Content)
	assert.True(t, strings.HasSuffix(b[last].Content, "[Time now, not from the user: about 11:00.]"), b[last].Content)
}

func TestTheHourIsNeverStored(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)

	_, err := o.ProcessChat(context.Background(), e.userID, ChatRequest{SessionID: "hour-kept", Content: "Чувствам се добре"})
	require.NoError(t, err)

	require.NotEmpty(t, model.Requests)
	sent := model.Requests[0].Messages
	assert.Contains(t, sent[len(sent)-1].Content, hourNoteStart)
	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "hour-kept", Limit: 50})
	require.NoError(t, err)
	require.NotEmpty(t, stored)
	for _, m := range stored {
		assert.NotContains(t, m.Content, "Time now", "stored %s message", m.Role)
	}
}

// With no message of the person at the end (and in a task for the paid model, which has no talk) the hour
// stays in the prompt.
func TestTheHourStaysInThePromptWithoutAMessageToStandUnder(t *testing.T) {
	assert.False(t, hourGoesBelow(nil))
	assert.False(t, hourGoesBelow([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: "ето"}}))
	assert.True(t, hourGoesBelow([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "а?"}}))
	out := promptAt(t, time.Date(2026, 11, 16, 16, 47, 33, 0, time.Local), chatContext{})
	assert.Contains(t, out, "Current date and approximate time: Monday, 2026-11-16, about 16:00")
	below := promptAt(t, time.Date(2026, 11, 16, 16, 47, 33, 0, time.Local), chatContext{HourBelow: true})
	assert.Contains(t, below, "Current date: Monday, 2026-11-16 (the time now")
	assert.NotContains(t, below, "16:00")
}
