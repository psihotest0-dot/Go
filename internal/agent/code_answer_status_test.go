package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/userfiles"
)

func TestACodeAnswerAsksNoModel(t *testing.T) {
	mock := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Да, успях!")}}
	o := newGenerateOrchestrator(mock, &fakeToolRegistry{})
	ctx, turn := withTurn(context.Background(), "s", false)
	turn.setStatusAnswer("Не. Нищо не е записано.")
	var streamed strings.Builder
	content, executed, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: "user", Content: "успя ли?"}}, toolDefinitions(),
		func(c, _ string) error { streamed.WriteString(c); return nil })
	require.NoError(t, err)
	assert.Equal(t, "Не. Нищо не е записано.", content)
	assert.Equal(t, content, streamed.String(), "the client gets it as a stream")
	assert.Empty(t, executed)
	assert.Empty(t, mock.Requests, "the model was not asked")
}

// The whole turn: the request, an answer that promised, the question - the stream carries the code's
// answer, the model is not asked, and the answer is stored.
func TestAStatusQuestionIsAnsweredFromTheFolder(t *testing.T) {
	e := newAttachmentEnv(t)
	dir := filepath.Join(t.TempDir(), "files")
	store, err := userfiles.Open(dir, userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	_, err = store.Create(e.userID, "стар.md", "text")
	require.NoError(t, err)
	old := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, e.userID.String(), "стар.md"), old, old))

	model := answeringModel()
	o := orchestratorWith(t, e, model).WithFileTools()
	storeTurnMessages(t, e, "st-1", [2]string{"user", "запиши цялата статия в статия.md"}, [2]string{"assistant", "Ще започна веднага."})

	body, _ := json.Marshal(ChatRequest{SessionID: "st-1", Content: "успя ли?"})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Contains(t, rec.Body.String(), "нито един файл не е променян")
	assert.Contains(t, rec.Body.String(), "data: [DONE]")
	assert.Empty(t, model.Requests, "the model was not asked")
	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "st-1", Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, stored)
	assert.Equal(t, "assistant", stored[0].Role)
	assert.Contains(t, stored[0].Content, "нито един файл не е променян", "the answer is stored")
}
