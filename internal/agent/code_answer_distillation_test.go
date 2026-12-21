package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/jobs"
)

// doneBook is a finished file.
func doneBook(name string, done, parts int, last time.Time) jobs.DistillationFile {
	return jobs.DistillationFile{ID: uuid.New(), Name: name, Status: "completed", Added: last, Parts: parts, Done: done, Complete: true, LastSummary: last}
}

// The turn itself: the code answers, about all the files or about the one named, before the answer
// to how far other work is; a failure is said, and without the reader the model answers.
func TestTheTurnAnswersHowFarTheDistillationIs(t *testing.T) {
	e := newAttachmentEnv(t)
	e.book(t, "Handbook of Gardening.pdf", 1)
	garden := e.fileIDOf(t, "Handbook of Gardening.pdf")
	var since time.Time
	var fail error
	read := func(_ context.Context, userID uuid.UUID, recentSince time.Time) ([]jobs.DistillationFile, error) {
		assert.Equal(t, e.userID, userID)
		since = recentSince
		other := doneBook("Друга.pdf", 10, 10, time.Now())
		return []jobs.DistillationFile{
			{ID: garden, Name: "Handbook of Gardening.pdf", Status: "completed", Parts: 529, Done: 312, Job: "running", JobStarted: time.Now(), LastSummary: time.Now()}, other,
		}, fail
	}
	o := orchestratorWith(t, e, answeringModel()).WithDistillationStatus(read)
	n := 0
	ask := func(message, mode string, before ...[2]string) string {
		n++
		session := "d" + string(rune('a'+n))
		storeTurnMessages(t, e, session, append(before, [2]string{"user", message})...)
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: message, Mode: mode}, false)
		require.NoError(t, err)
		return prep.turn.statusAnswerText()
	}

	all := ask("до къде стигна дистилацията на файловете", "",
		[2]string{"user", "запиши бележките във файл бележки.md"}, [2]string{"assistant", "Записах бележките във файла бележки.md."})
	assert.True(t, strings.HasPrefix(all, "Дистилацията на файловете ("), all)
	assert.Contains(t, all, "▶ Сега: „Handbook of Gardening.pdf“ — 312 от 529 части")
	assert.Contains(t, all, "„Друга.pdf“")
	assert.WithinDuration(t, time.Now().Add(-15*time.Minute), since, time.Minute, "the speed is of the last quarter of an hour")

	one := ask("докъде стигна дистилацията на Handbook of Gardening?", "")
	assert.True(t, strings.HasPrefix(one, "Дистилацията на файловете ("), one)
	assert.Contains(t, one, "\n• „Handbook of Gardening.pdf“ — 312 от 529 части")
	assert.NotContains(t, one, "Друга.pdf")

	assert.Contains(t, ask("а сега?", "", [2]string{"user", "докъде стигна дистилацията"}, [2]string{"assistant", all}), "▶ Сега")
	assert.Equal(t, "", ask("какво е дистилация?", ""))

	// P118, 2026-12-05 16:34: "Уведоми ме когато приключат" after the answer is told what the code
	// does on its own; with no Telegram, where to ask instead.
	notify := ask("Уведоми ме когато приключат", "", [2]string{"user", "докъде стигна дистилацията"}, [2]string{"assistant", all})
	assert.Contains(t, notify, "Известието за края на дистилацията идва само в Telegram, а към теб няма свързан Telegram.")
	_, err := e.db.SqlDB.Exec(`INSERT INTO telegram_users (telegram_chat_id, user_id) VALUES ($1, $2)`, 7118000000+time.Now().UnixNano()%100000, e.userID)
	require.NoError(t, err)
	notify = ask("пиши ми щом свърши дистилацията", "")
	assert.Contains(t, notify, "ти идва известие в Telegram")
	assert.Equal(t, "", ask("уведоми ме когато приключиш с превода", "", [2]string{"user", "докъде стигна"}, [2]string{"assistant", "Готово."}),
		"not after another answer")
	assert.Equal(t, "", ask("кажи ми когато дистилацията на ракия е готова", ""), "the distillation of something else")
	assert.Equal(t, "", ask("до къде стигна дистилацията на файловете", ModeBooks), "in a mode the person asked for the road")

	fail = errors.New("the database is away")
	assert.Contains(t, ask("докъде стигна дистилацията", ""), "не успях да прочета")
	o.distillation = nil
	assert.Equal(t, "", ask("докъде стигна дистилацията", ""))
}

func TestHelpSaysHowToAskForTheDistillation(t *testing.T) {
	o := &Orchestrator{}
	assert.NotContains(t, helpOf(o), "дистилацията")
	o.WithDistillationStatus(func(context.Context, uuid.UUID, time.Time) ([]jobs.DistillationFile, error) { return nil, nil })
	assert.Contains(t, helpOf(o), "„До къде стигна дистилацията на файловете?“")
	assert.Contains(t, helpOf(o), "когато файл е готов, ти пиша в Telegram")
}
