package jobs

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func TestParseMemoryEmotion(t *testing.T) {
	a, err := parseMemoryEmotion("```json\n{\"weight\": 8, \"tone\": \"Painful\"}\n```")
	require.NoError(t, err)
	assert.Equal(t, memoryEmotionAnswer{Weight: 8, Tone: "painful"}, a)
	for _, bad := range []string{`{"weight": 0, "tone": "warm"}`, `{"weight": 11, "tone": "warm"}`, `{"weight": 3, "tone": "sad"}`, `not json`} {
		_, err := parseMemoryEmotion(bad)
		assert.Error(t, err, bad)
	}
}

func TestTheMessageOfTheWeightIsTheMeasuredOne(t *testing.T) {
	assert.Equal(t, "Memory: Ивайло обича месо със грах.", memoryEmotionMessage("Ивайло обича\n месо със грах.", "  "))
	assert.Equal(t, "Memory: Ивайло се страхува.\nHis message when it was saved: Страх ме е от скенера.",
		memoryEmotionMessage("Ивайло се страхува.", "Страх ме е\nот скенера."))
	long := memoryEmotionMessage("x", strings.Repeat("а", 5000))
	assert.Less(t, len([]rune(long)), memoryEmotionSourceRunes+60, "his message is bounded")
}

// emotionEnv is the theme env with the weight worker.
func newEmotionEnv(t *testing.T, answer func(msg string) (string, error)) (*themesEnv, *MemoryEmotionWorker) {
	e := newThemesEnv(t, answer)
	return e, NewMemoryEmotionWorker(e.database, e.llm)
}

func emotionOf(t *testing.T, e *themesEnv, user, id uuid.UUID) db.Memory {
	t.Helper()
	m, err := e.database.Queries.GetMemoryByID(e.ctx, db.GetMemoryByIDParams{ID: id, UserID: user})
	require.NoError(t, err)
	return m
}

func TestTheJobWeighsEveryMemoryAndAChangedTextAgain(t *testing.T) {
	e, w := newEmotionEnv(t, func(msg string) (string, error) {
		if strings.Contains(msg, "скенер") {
			return `{"weight": 8, "tone": "painful"}`, nil
		}
		return `{"weight": 2, "tone": "neutral"}`, nil
	})
	user := e.user()
	heavy := e.memory(user, "Ивайло се страхува от скенера на главата.", "")
	light := e.memory(user, "Ивайло обича месо със грах.", "")
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))

	h := emotionOf(t, e, user, heavy)
	assert.EqualValues(t, 8, h.EmotionWeight.Int16)
	assert.Equal(t, "painful", h.EmotionTone.String)
	assert.Equal(t, h.ContentHash, h.EmotionHash.String)
	l := emotionOf(t, e, user, light)
	assert.EqualValues(t, 2, l.EmotionWeight.Int16)
	assert.Equal(t, "neutral", l.EmotionTone.String)
	// The test database is shared: only this test's memories are counted.
	asked := len(requestsWith(e.llm, "скенера на главата")) + len(requestsWith(e.llm, "месо със грах"))
	assert.Equal(t, 2, asked)

	// The profile: the heavy memory first although both have importance 5.
	top, err := e.database.Queries.GetTopMemories(e.ctx, db.GetTopMemoriesParams{UserID: user, Limit: 1})
	require.NoError(t, err)
	require.Len(t, top, 1)
	assert.Equal(t, heavy, top[0].ID)

	// Nothing left: a second run asks nothing about them.
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))
	assert.Equal(t, asked, len(requestsWith(e.llm, "скенера на главата"))+len(requestsWith(e.llm, "месо със грах")))

	// A changed text is weighed again.
	newText := "Ивайло вече не яде месо със скенер."
	_, err = e.database.Queries.UpdateMemory(e.ctx, db.UpdateMemoryParams{ID: light, UserID: user,
		Content: sqlString(newText), ContentHash: sqlString(db.GenerateHash(newText))})
	require.NoError(t, err)
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))
	l = emotionOf(t, e, user, light)
	assert.EqualValues(t, 8, l.EmotionWeight.Int16, "the new text was weighed")
	assert.Equal(t, l.ContentHash, l.EmotionHash.String)
}

func TestAFailedWeightLeavesTheMemoryForTheNextRun(t *testing.T) {
	fail := true
	e, w := newEmotionEnv(t, func(string) (string, error) {
		if fail {
			return "", errors.New("the model is down")
		}
		return `{"weight": 15, "tone": "warm"}`, nil
	})
	user := e.user()
	id := e.memory(user, "Ивайло колекционира картини.", "")
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))
	assert.False(t, emotionOf(t, e, user, id).EmotionWeight.Valid)
	fail = false
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))
	assert.False(t, emotionOf(t, e, user, id).EmotionWeight.Valid, "a weight outside 1-10 is not stored")
}

func TestAWeightOfAnOldTextIsNotStored(t *testing.T) {
	var e *themesEnv
	var user, id uuid.UUID
	e, w := newEmotionEnv(t, func(string) (string, error) {
		changed := "Ивайло играе шах."
		_, err := e.database.Queries.UpdateMemory(e.ctx, db.UpdateMemoryParams{ID: id, UserID: user,
			Content: sqlString(changed), ContentHash: sqlString(db.GenerateHash(changed))})
		return `{"weight": 2, "tone": "neutral"}`, err
	})
	user = e.user()
	id = e.memory(user, "Ивайло играе табла.", "")
	require.NoError(t, w.Work(e.ctx, &river.Job[MemoryEmotionArgs]{}))
	m := emotionOf(t, e, user, id)
	assert.False(t, m.EmotionWeight.Valid, "the text changed while the model worked")
}
