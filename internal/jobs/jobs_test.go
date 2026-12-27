package jobs

import (
	"cmp"
	"context"
	"fmt"
	"go-monolith/internal/config"
	"strings"
	"testing"
	"time"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
	"go-monolith/internal/prompts"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockLLMClient struct {
	responses []string
	callCount int
	// requests are the JSON-schema requests it got.
	requests []openai.ChatCompletionRequest
	// relation answers the question how a new fact stands to a kept memory (memory_relation.go);
	// nil is a model without an answer. These questions take no response and are not in requests.
	relation func(kept, statement string) factRelation
	// away is a stopped server: every call fails. unreadable fails the JSON-schema requests alone.
	away, unreadable error
}

func (m *mockLLMClient) Chat(ctx context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	return openai.ChatCompletionResponse{}, m.away
}

func (m *mockLLMClient) ChatStream(ctx context.Context, req openai.ChatCompletionRequest) (llm.Stream, error) {
	return nil, nil
}

func (m *mockLLMClient) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	if err := cmp.Or(m.away, m.unreadable); err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	if req.Messages[0].Content == factRelationPrompt {
		if m.relation == nil {
			return openai.ChatCompletionResponse{}, nil
		}
		kept, statement, _ := strings.Cut(strings.TrimPrefix(req.Messages[1].Content, "OLD: "), "\nNEW: ")
		return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{
			{Message: openai.ChatCompletionMessage{Content: fmt.Sprintf(`{"relation": %q}`, m.relation(kept, statement))}},
		}}, nil
	}
	m.requests = append(m.requests, req)
	if m.callCount >= len(m.responses) {
		return openai.ChatCompletionResponse{}, nil
	}
	resp := m.responses[m.callCount]
	m.callCount++
	return openai.ChatCompletionResponse{
		Choices: []openai.ChatCompletionChoice{
			{Message: openai.ChatCompletionMessage{Content: resp}},
		},
	}, nil
}

type mockEmbedder struct{}

func (m *mockEmbedder) EmbedTexts(ctx context.Context, texts []string, isQuery bool) ([][]float32, error) {
	return [][]float32{make([]float32, config.VectorDimension)}, nil
}

func TestMemoryConsolidationInsertOptsAllowsReenqueueAfterCompletion(t *testing.T) {
	opts := memoryConsolidationInsertOpts()

	require.NotNil(t, opts)
	assert.Equal(t, "memory", opts.Queue)
	assert.True(t, opts.UniqueOpts.ByArgs, "jobs for the same user must still be deduplicated by args")

	// The regression: river's default state set includes JobStateCompleted, so a
	// finished job keeps its unique key and every later insert for the same user
	// is silently dropped. Consolidation then runs once per user, ever.
	assert.NotContains(t, opts.UniqueOpts.ByState, rivertype.JobStateCompleted,
		"a completed job must stop blocking new consolidation jobs")
	assert.NotContains(t, opts.UniqueOpts.ByState, rivertype.JobStateCancelled)
	assert.NotContains(t, opts.UniqueOpts.ByState, rivertype.JobStateDiscarded)

	// Duplicates must still be suppressed while a previous run is in flight.
	assert.Contains(t, opts.UniqueOpts.ByState, rivertype.JobStateAvailable)
	assert.Contains(t, opts.UniqueOpts.ByState, rivertype.JobStateRetryable)

	// River rejects a custom state set that omits a state every job must pass
	// through, so a missing one would break enqueueing at runtime.
	for _, state := range []rivertype.JobState{
		rivertype.JobStatePending,
		rivertype.JobStateRunning,
		rivertype.JobStateScheduled,
	} {
		assert.Contains(t, opts.UniqueOpts.ByState, state)
	}
}

func TestMemoryConsolidationWorker(t *testing.T) {
	dbURL := dbtest.ConnString(t)

	// prompts.GlobalManager is initialised by the application bootstrap, and
	// the worker renders its instructions through it. The template directory is
	// resolved relative to the working directory, which is the package dir when
	// running `go test`, so move to the module root first.
	t.Chdir("../..")
	prompts.Init("prompts")

	ctx := context.Background()
	database, err := db.Connect(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)

	// Delete only the user this test created, so the shared test database
	// keeps whatever the other tests are using.
	defer func() {
		dbtest.DeleteUser(t, database.Pool, user.ID)
	}()

	llmMock := &mockLLMClient{
		responses: []string{
			`[{"evidence": "Живея в София", "fact_key": "location", "value": "Sofia", "statement": "Живея в София", "is_explicit_change": false}]`,
			`[{"evidence": "Преместих се във Варна", "fact_key": "location", "value": "Varna", "statement": "Преместих се във Варна", "is_explicit_change": true}]`,
		},
	}
	embedderMock := &mockEmbedder{}

	worker := quietWorker(NewMemoryConsolidationWorker(database, llmMock, embedderMock))

	// Message 1
	sessionID := "sess-1"
	_, err = database.Queries.CreateMessage(ctx, db.CreateMessageParams{
		UserID:    user.ID,
		SessionID: sessionID,
		Role:      "user",
		Content:   "Живея в София",
	})
	require.NoError(t, err)

	err = worker.Work(ctx, &river.Job[MemoryConsolidationArgs]{
		Args: MemoryConsolidationArgs{UserID: user.ID},
	})
	require.NoError(t, err)

	mems1, err := database.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: user.ID})
	require.NoError(t, err)
	assert.Len(t, mems1, 1)
	// A fact with no conflicting memory is stored as "active"; "candidate" is
	// reserved for a silent change against an existing fact (processFact).
	assert.Equal(t, "active", mems1[0].Status)

	// Message 2
	_, err = database.Queries.CreateMessage(ctx, db.CreateMessageParams{
		UserID:    user.ID,
		SessionID: sessionID,
		Role:      "user",
		Content:   "Преместих се във Варна",
	})
	require.NoError(t, err)

	err = worker.Work(ctx, &river.Job[MemoryConsolidationArgs]{
		Args: MemoryConsolidationArgs{UserID: user.ID},
	})
	require.NoError(t, err)

	// The replaced fact is deleted, not kept as "superseded".
	mems2, err := database.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: user.ID})
	require.NoError(t, err)
	require.Len(t, mems2, 1, "the replaced memory must be gone")
	assert.Equal(t, "Преместих се във Варна", mems2[0].Content)
	assert.Equal(t, "active", mems2[0].Status)
}

// quietWorker reads the messages as if their conversation had been quiet for an hour: a message
// written by the test a moment ago is read at once (see planAnalysis).
func quietWorker(w *MemoryConsolidationWorker) *MemoryConsolidationWorker {
	w.now = func() time.Time { return time.Now().Add(time.Hour) }
	return w
}
