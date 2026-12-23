package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/llm"
)

func TestTheWordsThatAskToRemoveIt(t *testing.T) {
	for _, m := range []string{"махни го", "Изтрий го!", "махни това", "премахни ги.", "моля, изтрий го", "изтрий всичко",
		"Изтрий това, моля те", "Махни ги всичките", "Разкарай го", "Добре, изтрий го", "Премахни тези неща", "Delete it please"} { // "изтривам го веднага" (P190)
		assert.True(t, asksToRemoveIt(m), m)
		assert.True(t, asksToRemoveIt(m+"\n\n"+removeNothingNote), "with the note: %s", m)
	}
	for _, m := range []string{"махни напомнянето за наема", "изтрий файла бележки.txt", "махни го от списъка", "не го махай", "Забрави, че обичам чай"} {
		assert.False(t, asksToRemoveIt(m), m)
	}
	// The note does not make the message one about a file.
	noted := "махни го\n\n" + removeNothingNote
	assert.False(t, asks.ToRemoveFile(noted))
	assert.False(t, claims.MentionsFile(noted))
	assert.Equal(t, "махни го", withoutClosingNote(noted))
}

// "Махни го" with no event noted: the model is told it removes nothing, and its "изтривам го" gets
// the correction (the live check of 2026-12-20).
func TestMahniGoWithNothingToRemove(t *testing.T) {
	e := newFutureEnv(t)
	model := answering("Разбрах те, изтривам го веднага.")
	o := e.orchestrator(model, readerSaying(`{}`))
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "махни го"})
	require.NoError(t, err)
	assert.Contains(t, turn.Answer, "Разбрах те, изтривам го веднага.")
	assert.Contains(t, turn.Answer, claims.RemoveCorrection)
	assert.Contains(t, lastPersonMessage(model.Requests[0]), removeNothingNote)

	var stored string
	require.NoError(t, e.db.SqlDB.QueryRowContext(context.Background(),
		`SELECT content FROM messages WHERE user_id = $1 AND role = 'user'`, e.userID).Scan(&stored))
	assert.Equal(t, "махни го", stored, "the note is not stored")
}

// An honest answer gets no correction.
func TestAnHonestAnswerToMahniGoIsLeft(t *testing.T) {
	e := newFutureEnv(t)
	o := e.orchestrator(answering("Нямам инструмент, който трие нещо. Какво точно имаш предвид?"), readerSaying(`{}`))
	turn, err := o.ProcessChatTurn(context.Background(), e.userID, ChatRequest{SessionID: "tg-1", Content: "изтрий го"})
	require.NoError(t, err)
	assert.NotContains(t, turn.Answer, "⚠️")
}

// answering is a chat model that streams the answer.
func answering(text string) *llm.MockLLM {
	return &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk(text)}}}
}
