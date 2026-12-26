package agent

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// siftModel answers the gate as liftModel does and the sift with sift, whose request it keeps.
type siftModel struct {
	*llm.MockLLM
	sift  string
	err   error
	asked []openai.ChatCompletionMessage
}

func (m *siftModel) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema any) (openai.ChatCompletionResponse, error) {
	if raw, ok := schema.(json.RawMessage); !ok || !strings.Contains(string(raw), "a_need") {
		return m.MockLLM.ChatWithJSONSchema(ctx, req, schema)
	}
	m.asked = req.Messages
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: m.sift}}}}, m.err
}

// readForHim says that the rules of the book are for him.
func readForHim(t *testing.T, e *attachmentEnv, book uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	rows, err := e.db.SqlDB.QueryContext(ctx, `SELECT id FROM book_map_lines WHERE file_id = $1 AND kind = 'rule'`, book)
	require.NoError(t, err)
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Close())
	require.NoError(t, rows.Err())
	require.NotEmpty(t, ids)
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{"тъжно ми е"}, true)
	require.NoError(t, err)
	v := pgvector.NewVector(vectors[0])
	for _, id := range ids {
		arg := db.SaveBookMapMomentParams{LineID: id, ForWhom: "him", Embedding: &v}
		arg.Moment.String, arg.Moment.Valid = "тъжно ми е", true
		arg.EmbeddingModel.String, arg.EmbeddingModel.Valid = config.DefaultEmbedModel, true
		_, err := e.db.Queries.SaveBookMapMoment(ctx, arg)
		require.NoError(t, err)
	}
}

func siftEnv(t *testing.T, sift string, read bool) (*attachmentEnv, *siftModel, *Orchestrator) {
	t.Helper()
	e := newAttachmentEnv(t)
	freud := e.seedBook(t, "Freud.pdf", "psychology", "Loneliness and sadness ease when they are shared with someone who listens.")
	liftMapRule(t, e, freud, "rule", liftRule)
	if read {
		readForHim(t, e, freud)
	}
	model := &siftModel{sift: sift, MockLLM: liftModel(t, booksLiftDecision{Kind: "heavy_feeling", Sections: []string{"psychology"}, BG: "самота и тъга", EN: "loneliness and sadness"})}
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
	o := orchestratorWith(t, e, model.MockLLM).WithBooksLift().WithBooksSift()
	o.llmClient = model
	return e, model, o
}

// The idea the model chose goes next to his message; it was asked with the talk before it.
func TestTheSiftedIdeaGoesNextToTheMessage(t *testing.T) {
	e, model, o := siftEnv(t, `{"a_need": "да не е сам", "fit": "one", "numbers": [1, 1]}`, true)
	before := liftCount(t, booksLiftMap)

	out := liftChat(t, o, e, "sift1", liftSad)

	note := liftLastUser(t, model.MockLLM)
	assert.Contains(t, note, booksLiftMapNote+"\n[1] "+liftRule)
	assert.NotContains(t, note, "[2]")
	assert.Contains(t, out, "Freud", "the book of the idea is a source of the answer")
	assert.Equal(t, before+1, liftCount(t, booksLiftMap))
	require.NotEmpty(t, model.asked)
	assert.Equal(t, booksSiftPrompt, model.asked[0].Content)
	last := model.asked[len(model.asked)-1].Content
	assert.True(t, strings.HasPrefix(last, liftSad+"\n\n[Do not answer him."), last)
	assert.Contains(t, last, "\n1. "+liftRule+"\n")
}

// None fits: no books at all, not the nearest passages in their place. The same when the sift fails.
func TestNoBooksWhenNoIdeaFits(t *testing.T) {
	for name, tc := range map[string]struct {
		answer string
		err    error
		event  string
	}{
		"none":              {`{"a_need": "x", "fit": "none", "numbers": [1]}`, nil, booksLiftUnfit},
		"no number":         {`{"a_need": "x", "fit": "one"}`, nil, booksLiftUnfit},
		"a number too high": {`{"a_need": "x", "fit": "two", "numbers": [7, 0]}`, nil, booksLiftUnfit},
		"a broken answer":   {`да`, nil, booksLiftFailed},
		"the model is down": {``, errors.New("down"), booksLiftFailed},
	} {
		t.Run(name, func(t *testing.T) {
			e, model, o := siftEnv(t, tc.answer, true)
			model.err = tc.err
			before := liftCount(t, tc.event)

			out := liftChat(t, o, e, "sift2", liftSad)

			assert.Contains(t, out, "Тук съм.", "the turn goes on")
			note := liftLastUser(t, model.MockLLM)
			assert.NotContains(t, note, booksLiftMapNote)
			assert.NotContains(t, note, booksLiftNote)
			assert.NotContains(t, out, "Freud")
			assert.Equal(t, before+1, liftCount(t, tc.event))
		})
	}
}

// Until the job has read the ideas they come as before, unsifted.
func TestTheIdeasComeAsBeforeUntilTheyAreRead(t *testing.T) {
	e, model, o := siftEnv(t, `{"a_need": "x", "fit": "none"}`, false)

	liftChat(t, o, e, "sift3", liftSad)

	assert.Contains(t, liftLastUser(t, model.MockLLM), booksLiftMapNote+"\n[1] "+liftRule)
	assert.Empty(t, model.asked, "nothing to sift")
}

// The server writes the fields in the order of their names: what he needs comes before the choice.
func TestTheSiftThinksOfHimBeforeItChooses(t *testing.T) {
	var schema struct {
		Properties map[string]any `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(booksSiftSchema(), &schema))
	fields := slices.Sorted(maps.Keys(schema.Properties))
	assert.Equal(t, []string{"a_need", "fit", "numbers"}, fields)
	for _, f := range fields {
		assert.Contains(t, booksSiftPrompt, `"`+f+`"`)
	}
	assert.NotContains(t, string(booksSiftSchema()), "maxItems")
}
