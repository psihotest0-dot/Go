package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

func TestAsksForDiary(t *testing.T) {
	for _, yes := range []string{
		DiaryQuestion,
		"Какво си записала в дневника си?",
		"покажи ми дневника си",
		"Какво пише в твоя дневник?",
		"какво има в дневника на Лили",
		"Прочети ми личния си дневник",
		"какво записа  в дневника днес?",
		"записах нещо важно, а ти какво пише в твоя дневник?", // her diary named outright
	} {
		assert.True(t, asksForDiary(yes), yes)
	}
	for _, no := range []string{
		"водя си дневник на тренировките",
		"запиши в дневника ми, че бягах 5 км", // his diary, and not what she wrote
		"какво е дневник?",
		"Дневникът на Анне Франк — какво знаеш за него?",
		"",
		"какво си записала в дневника си? " + strings.Repeat("и още нещо ", 30), // a long message asks for more
		// His own diary (P141): the first person of the verb makes "дневника си" his.
		"записах в дневника си, че бягах 5 км",
		"Днес написах в дневника си за срещата.",
		"водя си дневника си всеки ден",
		"записах в дневника колко изтичах",
	} {
		assert.False(t, asksForDiary(no), no)
	}
}

func diaryEntry(kind, words, event, lesson string, at time.Time) db.LiliDiary {
	return db.LiliDiary{ID: uuid.New(), Kind: kind, HisWords: words, Event: event, Lesson: lesson, CreatedAt: at}
}

func TestTheDiaryAnswerListsTheEntriesWithHisWords(t *testing.T) {
	at := time.Date(2026, 12, 5, 12, 0, 0, 0, time.Local)
	text := diaryAnswerText([]db.LiliDiary{
		diaryEntry("correction", "не измисляй книги", "Посочих книга, която я няма.", "Да проверявам дали книгата я има.", at),
		diaryEntry("praise", "браво, точно така", "Отговорих кратко.", "Кратките отговори му харесват.", at.AddDate(0, 0, -1)),
	}, true)

	assert.Contains(t, text, "05.12.2026, ✏️ поправка\nТи: „не измисляй книги“\nСлучка: Посочих книга, която я няма.\nИзвод за мен: Да проверявам дали книгата я има.\n")
	assert.Contains(t, text, "04.12.2026, 👍 похвала\nТи: „браво, точно така“\nСлучка: Отговорих кратко.\nИзвод за мен: Кратките отговори му харесват.\n")
	assert.Less(t, strings.Index(text, "поправка"), strings.Index(text, "похвала"), "in the order given, the newest first")
	assert.Contains(t, text, "„Дневникът на Лили“", "where to delete an entry")
}

func TestAnEmptyDiarySaysWhetherItFills(t *testing.T) {
	on := diaryAnswerText(nil, true)
	assert.Contains(t, on, "още е празен")
	assert.NotContains(t, on, "DIARY_ENABLED")

	off := diaryAnswerText(nil, false)
	assert.Contains(t, off, "празен")
	assert.Contains(t, off, "DIARY_ENABLED", "off on the server: the owner sees which switch")
}

func TestTheHelpListsTheDiaryOnlyWhenItIsWritten(t *testing.T) {
	assert.NotContains(t, (&Orchestrator{}).helpText(), "дневника си")
	text := (&Orchestrator{}).WithDiary().helpText()
	assert.Contains(t, text, "„Какво си записала в дневника си?“")
	assert.Contains(t, text, "/diary")
	assert.True(t, asksForDiary("Какво си записала в дневника си?"), "the words of the help are recognized")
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
