package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

func TestTheNoteOfTryAgainComesOffWhole(t *testing.T) {
	user := func(text string) chatContext {
		return chatContext{History: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: text}}}
	}
	const message = "Измисли име за котка."

	got := withAgainNote(user(message), " Може „Луна“ или «Мисти»» тогава. ").History[0].Content
	assert.Contains(t, got, "Your reply was: «Може „Луна“ или „Мисти““ тогава.» That reply is used up")
	assert.Equal(t, message, withoutClosingNote(got), "the end of the note is not found inside the reply")
	assert.Equal(t, message+closingNoteQuestion, withoutAgainNote(withAgainNote(user(message+closingNoteQuestion), "Луна").History[0].Content), "the other notes stay")

	long := withAgainNote(user(message), strings.Repeat("я", againShown)+"КРАЙ").History[0].Content
	assert.NotContains(t, long, "КРАЙ")
	assert.Contains(t, long, "я…» That")

	assert.Equal(t, message, withAgainNote(user(message), " \n").History[0].Content, "a turn that had no answer yet")
	answer := chatContext{History: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: "Луна"}}}
	assert.Equal(t, "Луна", withAgainNote(answer, "Мисти").History[0].Content, "only next to the words of the person")
	assert.Empty(t, withAgainNote(chatContext{}, "Мисти").History)
}

// "Опитай отново" gave the same again, for the model did not know what it had said (2026-12-23).
func TestTryAgainTellsTheModelWhatItSaidAlready(t *testing.T) {
	e := newAttachmentEnv(t)
	again := func(session string) string {
		model := answeringModel()
		body, err := json.Marshal(RegenerateRequest{SessionID: session})
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/chat/regenerate", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		orchestratorWith(t, e, model).HandleRegenerate(rec, req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID)))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotEmpty(t, model.Requests)
		messages := model.Requests[0].Messages
		require.Equal(t, openai.ChatMessageRoleUser, messages[len(messages)-1].Role, "the replaced answer is no message of the conversation")
		return messages[len(messages)-1].Content
	}
	storeTurnMessages(t, e, "again-1",
		[2]string{"user", "здравей"}, [2]string{"assistant", "ПЪРВИЯТ ОТГОВОР"},
		[2]string{"user", "измисли име за котка"}, [2]string{"assistant", "Може „Луна“."})

	got := again("again-1")
	assert.True(t, strings.HasPrefix(got, "измисли име за котка"), got)
	assert.Contains(t, got, againNoteStart+"Може „Луна“."+againNoteEnd)
	assert.NotContains(t, got, "ПЪРВИЯТ", "the answer to an earlier message is not the one replaced")
	assert.Contains(t, again("again-1"), againNoteStart+"Видях го."+againNoteEnd, "the next time it is the answer before it")

	storeTurnMessages(t, e, "again-2", [2]string{"user", "здравей"}, [2]string{"assistant", "ПЪРВИЯТ ОТГОВОР"}, [2]string{"user", "измисли име за котка"})
	assert.NotContains(t, again("again-2"), againNoteStart, "a stopped turn has no answer to be another than")

	storeTurnMessages(t, e, "again-3", [2]string{"user", "измисли име"}, [2]string{"assistant", "СТАРИЯТ"}, [2]string{"assistant", "НОВИЯТ"})
	got = again("again-3")
	assert.Contains(t, got, againNoteStart+"НОВИЯТ"+againNoteEnd, "of two answers the last one is what he read")

	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "again-1", Limit: 10})
	require.NoError(t, err)
	for _, m := range stored {
		assert.NotContains(t, m.Content, "Note for the answer", "the note is never stored")
	}
}
