package jobs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// attempts are the counted attempts of the messages that wait to be read, by their text.
func (e *consolidationEnv) attempts() map[string]int32 {
	e.t.Helper()
	left, err := e.database.Queries.GetUnanalyzedMessages(e.ctx, e.user.ID)
	require.NoError(e.t, err)
	out := map[string]int32{}
	for _, m := range left {
		out[m.Content] = m.AnalysisAttempts
	}
	return out
}

func (e *consolidationEnv) run(times int) {
	e.t.Helper()
	for range times {
		require.NoError(e.t, e.worker.Work(e.ctx, &river.Job[MemoryConsolidationArgs]{Args: MemoryConsolidationArgs{UserID: e.user.ID}}))
	}
}

// With the model stopped for longer than three runs nothing is given up: the message is read when the model is
// back (2026-12-27: it was marked read after three and its fact was lost).
func TestAStoppedModelLosesNoMemory(t *testing.T) {
	e := newConsolidationEnv(t, factJSON("location", "София", inSofia, false))
	e.llm.away = errors.New("connection refused")
	e.say(inSofia)
	e.run(4)
	assert.Equal(t, map[string]int32{inSofia: 0}, e.attempts())

	e.llm.away = nil
	e.run(1)
	assert.Equal(t, map[string]string{inSofia: "active"}, e.statuses())
	assert.Empty(t, e.attempts())
}

// The same for a conversation read as a whole.
func TestAStoppedModelLosesNoWindow(t *testing.T) {
	e := newConsolidationEnv(t, `[]`)
	for _, m := range talk("f", 5, 0) {
		_, err := e.database.Queries.CreateMessage(e.ctx, db.CreateMessageParams{UserID: e.user.ID, SessionID: "f", Role: m.Role, Content: m.Content})
		require.NoError(t, err)
	}
	e.llm.away = errors.New("connection refused")
	e.run(4)
	for text, n := range e.attempts() {
		assert.Zero(t, n, text)
	}

	e.llm.away = nil
	e.run(1)
	assert.Empty(t, e.attempts())
	assert.Len(t, e.llm.requests, 1, "still read as a window")
}

// A message the model fails on while it answers other questions is given up after three attempts, as before.
func TestAMessageTheModelFailsOnIsGivenUp(t *testing.T) {
	e := newConsolidationEnv(t)
	e.llm.unreadable = errors.New("server 500")
	e.say(inSofia)
	assert.Equal(t, map[string]int32{inSofia: 1}, e.attempts())
	e.run(3)
	assert.Empty(t, e.attempts(), "marked read")
}

// stoppedEmbedder fails with err while it is set.
type stoppedEmbedder struct {
	mockEmbedder
	err error
}

func (b *stoppedEmbedder) EmbedTexts(ctx context.Context, texts []string, isQuery bool) ([][]float32, error) {
	if b.err != nil {
		return nil, b.err
	}
	return b.mockEmbedder.EmbedTexts(ctx, texts, isQuery)
}

// A stopped embedder: the fact was found and could not be kept, so the message waits too.
func TestAStoppedEmbedderLosesNoMemory(t *testing.T) {
	fact := factJSON("location", "София", inSofia, false)
	e := newConsolidationEnv(t, fact, fact, fact, fact)
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	t.Setenv("EMBEDDER_URL", srv.URL)
	_, down := llm.NewHTTPEmbedder(e.database).EmbedTexts(e.ctx, []string{"нещо, което го няма в кеша 7e57"}, false)
	require.Error(t, down)
	broken := &stoppedEmbedder{err: down}
	e.worker.embedder = broken
	e.say(inSofia)
	e.run(2)
	assert.Equal(t, map[string]int32{inSofia: 0}, e.attempts())

	broken.err = nil
	e.run(1)
	assert.Equal(t, map[string]string{inSofia: "active"}, e.statuses())
}
