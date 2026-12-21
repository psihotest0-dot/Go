package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

func TestAsksForHelp(t *testing.T) {
	yes := []string{
		"какви инструменти имаш и как да ги извикам?",
		"напомни ми какво можеш да правиш и какво да ти пиша за всяко нещо",
		"Какво можеш?",
		"какво още умееш",
		"какви са ти възможностите",
		"как да те използвам?",
		"кажи ми какво можеш",
		"с какво можеш да ми помогнеш?",
		"помощ",
		"/help",
		"What can you do?",
		"what tools do you have",
	}
	no := []string{
		"какво можеш да ми кажеш за стоицизма?",
		"можеш ли да ми запишеш това във файл",
		"какво можеш да направиш с този код: func main() {}",
		"какви инструменти има в книгата за Docker?" + strings.Repeat(" и още много думи", 10),
		"помощ ми трябва с кода",
		"Прочети https://example.org и ми кажи какви са възможностите на модела",
		"уморен съм",
		"какво правиш?",
		"",
	}
	for _, m := range yes {
		assert.True(t, asksForHelp(m), m)
	}
	for _, m := range no {
		assert.False(t, asksForHelp(m), m)
	}
	assert.True(t, asksForHelp("какво можеш?"+closingNoteStatement), "the note of the turn does not count")
}

// The list follows what is on: a switch that is off takes its lines out.
func TestTheHelpTextSaysOnlyWhatIsOn(t *testing.T) {
	plain := (&Orchestrator{}).helpText()
	for _, always := range []string{"Книгите ти", "„Какво казва Сенека за гнева?“", "Интернет", "Паметта", "„Запомни, че …“", "Как да говорим", "Библиотеката", "Не разбирам какво е"} {
		assert.Contains(t, plain, always)
	}
	for _, off := range []string{"Моите файлове", "Успя ли?", "Прикачи файл", "облак / вкъщи"} {
		assert.NotContains(t, plain, off, "off: "+off)
	}

	all := &Orchestrator{paid: &llm.MockLLM{}}
	all.WithFileTools()
	text := all.helpText()
	for _, on := range []string{"Не разбирам какво е", "под заглавие", "Запиши цялата статия във файл", "Успя ли?", "„Запази в библиотеката“", "облак / вкъщи"} {
		assert.Contains(t, text, on, "on: "+on)
	}

	assert.NotContains(t, plain, "Връзката ни", "the relationship off")
	levels := (&Orchestrator{}).WithRelationLevels().helpText()
	assert.Contains(t, levels, "💞 Връзката ни")
	assert.NotContains(t, levels, "Включи упреците", "the thoughts off: no switch to tell")
	thoughts := (&Orchestrator{}).WithRelationLevels().WithRelationThoughts().helpText()
	for _, on := range []string{"мои мисли за теб", "„Включи упреците“", "„Изключи упреците“", "/reproach_on", "„Нулирай връзката“", "/relation_reset"} {
		assert.Contains(t, thoughts, on, "on: "+on)
	}

	assert.NotContains(t, plain, "сама се сещам за нещо твое", "the raise off")
	assert.Contains(t, (&Orchestrator{}).WithMemoryRaise().helpText(), "сама се сещам за нещо твое")

	assert.NotContains(t, plain, "Как стигна до този отговор", "no passports are kept")
	assert.Contains(t, (&Orchestrator{}).WithPassports(nil).helpText(), "„Как стигна до този отговор“")

	filesOnly := (&Orchestrator{}).WithFileTools()
	assert.Contains(t, filesOnly.helpText(), "Моите файлове")
	assert.Contains(t, filesOnly.helpText(), "Успя ли?", "the status is about the files")
}

func TestTheHelpAnswerIsCounted(t *testing.T) {
	o := &Orchestrator{}
	before := counterValue(t, metrics.HelpAnswers)
	assert.NotEmpty(t, o.helpAnswerFor("какво можеш?"))
	assert.Empty(t, o.helpAnswerFor("уморен съм"))
	assert.Equal(t, before+1, counterValue(t, metrics.HelpAnswers))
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
