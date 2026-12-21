package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

func TestTheHelpListsTheDiaryOnlyWhenItIsWritten(t *testing.T) {
	assert.NotContains(t, helpOf(&Orchestrator{}), "дневника си")
	text := helpOf((&Orchestrator{}).WithDiary())
	assert.Contains(t, text, "„Какво си записала в дневника си?“")
	assert.Contains(t, text, "/diary")
}

// The whole turn: the code reads the table and answers, the model is not asked, the answer is
// stored; the entries of another person are not in it.
func TestAQuestionAboutHerDiaryIsAnsweredByTheCode(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model).WithDiary()
	ctx := context.Background()
	for userID, lesson := range map[uuid.UUID]string{e.userID: "МОЯТ-ИЗВОД за мен", e.newUserForTest(t): "ЧУЖД-ИЗВОД за мен"} {
		_, err := e.db.Queries.CreateDiaryEntry(ctx, db.CreateDiaryEntryParams{
			UserID: userID, SessionID: "s-diary", MessageID: uuid.New(), Kind: "correction",
			HisWords: "не така", Event: "Отговорих дълго.", Lesson: lesson,
		})
		require.NoError(t, err)
	}

	body, _ := json.Marshal(ChatRequest{SessionID: "diary-1", Content: "Какво си записала в дневника си?"})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Contains(t, rec.Body.String(), "data: [DONE]")
	assert.Empty(t, model.Requests, "the model was not asked")
	stored, err := e.db.Queries.GetMessagesBySession(ctx, db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "diary-1", Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, stored)
	assert.Equal(t, "assistant", stored[0].Role)
	assert.Contains(t, stored[0].Content, "Извод за мен: МОЯТ-ИЗВОД за мен")
	assert.NotContains(t, stored[0].Content, "ЧУЖД-ИЗВОД")
}

// A mode button sends the words down its own road: "Книги" with the same words searches the books.
// A message about his own diary goes to the model.
func TestADiaryQuestionInAModeIsNotAnsweredByTheCode(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel()).WithDiary()
	for _, req := range []ChatRequest{
		{SessionID: "diary-2", Content: "Какво си записала в дневника си?", Mode: ModeBooks},
		{SessionID: "diary-3", Content: "водя си дневник на тренировките"},
	} {
		prep, err := o.prepareTurn(context.Background(), e.userID, req, false)
		require.NoError(t, err)
		assert.Empty(t, prep.turn.statusAnswerText(), req.Content)
	}
}
