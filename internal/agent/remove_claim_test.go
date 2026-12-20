package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

func TestTheWordsThatAskToRemoveIt(t *testing.T) {
	for _, m := range []string{"махни го", "Изтрий го!", "махни това", "премахни ги.", "моля, изтрий го", "изтрий всичко"} {
		assert.True(t, asksToRemoveIt(m), m)
		assert.True(t, asksToRemoveIt(m+"\n\n"+removeNothingNote), "with the note: %s", m)
	}
	for _, m := range []string{"махни напомнянето за наема", "изтрий файла бележки.txt", "махни го от списъка", "не го махай", "Забрави, че обичам чай"} {
		assert.False(t, asksToRemoveIt(m), m)
	}
	// The note does not make the message one about a file.
	noted := "махни го\n\n" + removeNothingNote
	assert.False(t, asksToRemoveFile(noted))
	assert.False(t, fileMention.MatchString(noted))
	assert.Equal(t, "махни го", withoutClosingNote(noted))
}

func TestAClaimToRemove(t *testing.T) {
	for _, a := range []string{
		"Разбрах те, изтривам го веднага.",
		"Разбрах те, махам го веднага. И поне да не те разсейва.",
		"Готово, изтрих го.",
		"Кажи ми кой е и веднага ще го изтрия.",
		"Махнах го.",
	} {
		assert.True(t, claimsToRemove(a), a)
	}
	for _, a := range []string{
		"Нямам инструмент, който трие — не го изтрих. Какво имаш предвид?",
		"Искаш ли да го изтрия?",
		"Кажи ми само какво точно искаш да махна.",
		"Не мога да изтрия нищо, но мога да напиша текста отново.",
		"Махнах го. " + strings.Repeat("Ето текста отново, без него. ", 20),
	} {
		assert.False(t, claimsToRemove(a), a)
	}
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
	assert.Contains(t, turn.Answer, removeClaimCorrection)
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
