package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The list follows what is on: a switch that is off takes its lines out.
// helpOf is the answer to "какво можеш?" of an orchestrator with what is on in it.
func helpOf(o *Orchestrator) string {
	_, text := o.codeAnswers().First(context.Background(), codeanswers.Input{Message: "какво можеш?"})
	return text
}

func TestTheHelpTextSaysOnlyWhatIsOn(t *testing.T) {
	plain := helpOf(&Orchestrator{})
	for _, always := range []string{"Книгите ти", "„Какво казва Сенека за гнева?“", "Интернет", "Паметта", "„Запомни, че …“", "Как да говорим", "Библиотеката", "Не разбирам какво е"} {
		assert.Contains(t, plain, always)
	}
	for _, off := range []string{"Моите файлове", "Успя ли?", "Прикачи файл", "облак / вкъщи"} {
		assert.NotContains(t, plain, off, "off: "+off)
	}

	all := &Orchestrator{paid: &llm.MockLLM{}}
	all.WithFileTools()
	text := helpOf(all)
	for _, on := range []string{"Не разбирам какво е", "под заглавие", "Запиши цялата статия във файл", "Успя ли?", "„Запази го в библиотеката“", "облак / вкъщи"} {
		assert.Contains(t, text, on, "on: "+on)
	}

	assert.NotContains(t, plain, "Връзката ни", "the relationship off")
	levels := helpOf((&Orchestrator{}).WithRelationLevels())
	assert.Contains(t, levels, "💞 Връзката ни")
	assert.NotContains(t, levels, "Включи упреците", "the thoughts off: no switch to tell")
	thoughts := helpOf((&Orchestrator{}).WithRelationLevels().WithRelationThoughts())
	for _, on := range []string{"мои мисли за теб", "„Включи упреците“", "„Изключи упреците“", "/reproach_on", "„Нулирай връзката“", "/relation_reset"} {
		assert.Contains(t, thoughts, on, "on: "+on)
	}

	assert.NotContains(t, plain, "сама се сещам за нещо твое", "the raise off")
	assert.Contains(t, helpOf((&Orchestrator{}).WithMemoryRaise()), "сама се сещам за нещо твое")

	assert.NotContains(t, plain, "Как стигна до този отговор", "no passports are kept")
	assert.Contains(t, helpOf((&Orchestrator{}).WithPassports(nil)), "„Как стигна до този отговор“")

	filesOnly := (&Orchestrator{}).WithFileTools()
	assert.Contains(t, helpOf(filesOnly), "Моите файлове")
	assert.Contains(t, helpOf(filesOnly), "Успя ли?", "the status is about the files")
}

// The whole turn: the code answers, the model is not asked, the answer is stored.
func TestAQuestionAboutWhatSheCanDoIsAnsweredByTheCode(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model).WithFileTools()

	body, _ := json.Marshal(ChatRequest{SessionID: "help-1", Content: "какви инструменти имаш и как да ги извикам?"})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Contains(t, rec.Body.String(), "Ето какво мога сега")
	assert.Contains(t, rec.Body.String(), "data: [DONE]")
	assert.Empty(t, model.Requests, "the model was not asked")
	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "help-1", Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, stored)
	assert.Equal(t, "assistant", stored[0].Role)
	assert.Contains(t, stored[0].Content, "Моите файлове", "the stored answer is the list, with the files that are on")
}
