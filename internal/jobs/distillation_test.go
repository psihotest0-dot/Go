package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
)

// cancelOnCallLLM behaves like the real client when the process is shutting
// down: the first call cancels the job context and fails with its error.
type cancelOnCallLLM struct {
	mockLLMClient
	cancel context.CancelFunc
	calls  int
}

func (c *cancelOnCallLLM) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	c.calls++
	c.cancel()
	return openai.ChatCompletionResponse{}, ctx.Err()
}

// On Ctrl+C River cancels the job context. The worker used to log one error per
// remaining batch and then return nil, so River recorded the job as completed
// although most of the file was never distilled. It must stop at once and
// return the context error, which River turns into "run again" without using up
// an attempt.
func TestDistillationWorkerStopsWhenContextIsCancelled(t *testing.T) {
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..")

	base := context.Background()
	database, err := db.Connect(base, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)

	user, err := database.Queries.CreateUser(base)
	require.NoError(t, err)
	t.Cleanup(func() {
		dbtest.DeleteUser(t, database.Pool, user.ID)
	})

	file, err := database.Queries.CreateIngestedFile(base, db.CreateIngestedFileParams{
		UserID: user.ID, FileName: "book.txt", FileHash: "hash-" + user.ID.String(),
		MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)

	// 30 raw chunks are 6 batches of 5.
	_, err = database.SqlDB.ExecContext(base,
		`INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata)
		 SELECT $1, $2, g, 'text ' || g, $3, 'raw_text', '{}' FROM generate_series(0, 29) g`,
		file.ID, user.ID, pgvector.NewVector(make([]float32, config.VectorDimension)))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(base)
	defer cancel()
	llmStub := &cancelOnCallLLM{cancel: cancel}
	worker := NewDistillationWorker(database, llmStub, &mockEmbedder{})

	err = worker.Work(ctx, &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: file.ID}})

	require.ErrorIs(t, err, context.Canceled, "River only treats a context error as an interrupted job")
	assert.Equal(t, 1, llmStub.calls, "no further batch may be attempted after the cancellation")

	var concepts int
	require.NoError(t, database.SqlDB.QueryRowContext(base,
		`SELECT count(*) FROM document_chunks WHERE file_id = $1 AND chunk_type = 'concept_summary'`, file.ID).Scan(&concepts))
	assert.Zero(t, concepts)
}

// scriptedLLM answers the n-th ChatWithJSONSchema call with the n-th of its
// replies; a call past the end gets an empty reply (no choices at all).
type scriptedLLM struct {
	mockLLMClient
	replies []openai.ChatCompletionResponse
	calls   int
}

func (s *scriptedLLM) ChatWithJSONSchema(_ context.Context, _ openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	s.calls++
	if s.calls > len(s.replies) {
		return openai.ChatCompletionResponse{}, nil
	}
	return s.replies[s.calls-1], nil
}

func modelReply(content string, finish openai.FinishReason) openai.ChatCompletionResponse {
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{
		Message:      openai.ChatCompletionMessage{Content: content},
		FinishReason: finish,
	}}}
}

const goodSummaryReply = `{"summary": "A short summary of the batch.", "themes": ["one", "two", "three"]}`

// loopedReply is what the model sent on 2026-11-05: a normal start, then a loop
// until max_tokens cut it off in the middle of the string.
var loopedReply = "{\n  \"summary\": \"The text provides traditional Bulgarian culinary instructions for preparing three dishes: stuffed peppers, roasted lamb, and stuffed lamb " +
	strings.Repeat("and-", 60)

func TestParseDistillationReply(t *testing.T) {
	tests := []struct {
		name    string
		resp    openai.ChatCompletionResponse
		summary string
		errPart string
	}{
		{"a good reply", modelReply(goodSummaryReply, openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a reply in a markdown fence", modelReply("```json\n"+goodSummaryReply+"```", openai.FinishReasonStop), "A short summary of the batch.", ""},
		// P80: the fences the old check did not take.
		{"a fence after a new line", modelReply("\n```json\n"+goodSummaryReply+"\n```", openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a fence in capitals", modelReply("```JSON\n"+goodSummaryReply+"```", openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a fence with a new line after it", modelReply("```json\n"+goodSummaryReply+"\n```\n", openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a bare fence", modelReply("```\n"+goodSummaryReply+"\n```", openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a fence without its end", modelReply("```json\n"+goodSummaryReply, openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"no fence, space around", modelReply("  "+goodSummaryReply+"\n", openai.FinishReasonStop), "A short summary of the batch.", ""},
		{"a reply cut off at max_tokens", modelReply(loopedReply, openai.FinishReasonLength), "", "unexpected end of JSON input"},
		{"an empty reply", modelReply("", openai.FinishReasonStop), "", "unexpected end of JSON input"},
		{"an empty summary", modelReply(`{"summary": "  ", "themes": []}`, openai.FinishReasonStop), "", "the summary is empty"},
		{"no choices", openai.ChatCompletionResponse{}, "", "no choices"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseDistillationReply(tt.resp)
			if tt.errPart != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.errPart)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.summary, got.Summary)
		})
	}
}

func TestReplyLogFieldsShowWhyTheReplyEnded(t *testing.T) {
	fields := replyLogFields(modelReply(loopedReply, openai.FinishReasonLength))
	assert.Contains(t, fields, "length", "finish_reason tells a reply cut off at max_tokens from one that ended on its own")
	for _, f := range fields {
		if s, ok := f.(string); ok {
			assert.LessOrEqual(t, len([]rune(s)), maxLoggedModelRunes+3, "the reply is cut for the log")
		}
	}
	assert.Nil(t, replyLogFields(openai.ChatCompletionResponse{}))
}

// distillationFixture is a user with one completed file of rawChunks raw chunks.
func distillationFixture(t *testing.T, rawChunks int) (*db.Database, uuid.UUID) {
	t.Helper()
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..")

	base := context.Background()
	database, err := db.Connect(base, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)

	user, err := database.Queries.CreateUser(base)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })

	file, err := database.Queries.CreateIngestedFile(base, db.CreateIngestedFileParams{
		UserID: user.ID, FileName: "book.txt", FileHash: "hash-" + user.ID.String(),
		MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)

	_, err = database.SqlDB.ExecContext(base,
		`INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata)
		 SELECT $1, $2, g, 'text ' || g, $3, 'raw_text', '{}' FROM generate_series(0, $4 - 1) g`,
		file.ID, user.ID, pgvector.NewVector(make([]float32, config.VectorDimension)), rawChunks)
	require.NoError(t, err)
	return database, file.ID
}

func conceptSummaries(t *testing.T, database *db.Database, fileID uuid.UUID) []string {
	t.Helper()
	rows, err := database.SqlDB.QueryContext(context.Background(),
		`SELECT text FROM document_chunks WHERE file_id = $1 AND chunk_type = 'concept_summary' ORDER BY chunk_index`, fileID)
	require.NoError(t, err)
	defer rows.Close()
	var texts []string
	for rows.Next() {
		var text string
		require.NoError(t, rows.Scan(&text))
		texts = append(texts, text)
	}
	require.NoError(t, rows.Err())
	return texts
}

// A reply that loops until max_tokens leaves unfinished JSON. The same batch asked
// again gives a normal summary, so the batch must not be lost.
func TestDistillationAsksAgainWhenTheReplyIsCutOff(t *testing.T) {
	// Two batches: with a single one the target of summaries is 0 (80 % of 1,
	// rounded down) and the file would not be distilled at all.
	database, fileID := distillationFixture(t, 10)
	llmStub := &scriptedLLM{replies: []openai.ChatCompletionResponse{
		modelReply(loopedReply, openai.FinishReasonLength),
		modelReply(goodSummaryReply, openai.FinishReasonStop),
		modelReply(goodSummaryReply, openai.FinishReasonStop),
	}}
	worker := NewDistillationWorker(database, llmStub, &mockEmbedder{})

	err := worker.Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})

	require.NoError(t, err)
	assert.Equal(t, 3, llmStub.calls, "the first batch was asked for again, the second one needed one call")
	assert.Equal(t,
		[]string{"A short summary of the batch.", "A short summary of the batch."},
		conceptSummaries(t, database, fileID), "no batch was lost")
}

// A batch that fails every attempt is counted as failed and the next batch is
// still done; the attempts are bounded.
func TestDistillationGoesOnAfterABatchThatFailsEveryAttempt(t *testing.T) {
	database, fileID := distillationFixture(t, 10) // two batches
	llmStub := &scriptedLLM{replies: []openai.ChatCompletionResponse{
		modelReply(loopedReply, openai.FinishReasonLength),
		modelReply(loopedReply, openai.FinishReasonLength),
		modelReply(goodSummaryReply, openai.FinishReasonStop),
	}}
	worker := NewDistillationWorker(database, llmStub, &mockEmbedder{})

	err := worker.Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})

	require.NoError(t, err, "one good batch out of two is a partial success")
	assert.Equal(t, distillationAttempts+1, llmStub.calls, "the first batch used all its attempts, the second one needed one")
	assert.Len(t, conceptSummaries(t, database, fileID), 1)
}

// With nothing usable at all the job fails, so River records it and runs it again.
func TestDistillationFailsWhenNoBatchGivesAUsableReply(t *testing.T) {
	database, fileID := distillationFixture(t, 10) // two batches
	llmStub := &scriptedLLM{}                      // every call gets a reply without choices
	worker := NewDistillationWorker(database, llmStub, &mockEmbedder{})

	err := worker.Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "all 2 distillation batches failed")
	assert.Equal(t, 2*distillationAttempts, llmStub.calls)
	assert.Empty(t, conceptSummaries(t, database, fileID), "an empty reply is not stored as an empty concept")
}

// summarise stores a summary for each of the first n batches of the file, as the worker does.
func summarise(t *testing.T, database *db.Database, fileID uuid.UUID, n int) {
	t.Helper()
	_, err := database.SqlDB.ExecContext(context.Background(),
		`INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata)
		 SELECT file_id, user_id, 1000 + min(chunk_index) / 5, 'earlier', $2, 'concept_summary',
		        jsonb_build_object('source_chunk_ids', jsonb_agg(id), 'themes', '[]'::jsonb)
		 FROM document_chunks WHERE file_id = $1 AND chunk_type = 'raw_text' AND chunk_index < 5 * $3::int
		 GROUP BY file_id, user_id, chunk_index / 5`,
		fileID, pgvector.NewVector(make([]float32, config.VectorDimension)), n)
	require.NoError(t, err)
	require.Len(t, conceptSummaries(t, database, fileID), n)
}

// timeoutRecordingLLM keeps the bound on each request for a summary.
type timeoutRecordingLLM struct {
	mockLLMClient
	timeouts   []time.Duration
	background []bool
}

func (r *timeoutRecordingLLM) ChatWithJSONSchema(ctx context.Context, _ openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	r.timeouts = append(r.timeouts, llm.CallTimeout(ctx))
	r.background = append(r.background, llm.IsBackground(ctx))
	return modelReply(goodSummaryReply, openai.FinishReasonStop), nil
}

// P80 (the analysis of 2026-12-03): a server that hangs held a batch for the 90 minutes of the
// job. Each request for a summary is bounded now, from the moment it has its slot.
func TestEachBatchOfTheDistillationHasItsBound(t *testing.T) {
	database, fileID := distillationFixture(t, 15)
	model := &timeoutRecordingLLM{}
	require.NoError(t, distill(database, model, fileID))
	require.Len(t, model.timeouts, 3)
	for i := range model.timeouts {
		assert.Equal(t, distillationCallTimeout, model.timeouts[i])
		assert.True(t, model.background[i], "still background work")
	}
}

// failingLLM fails every call, as a model server that is not up.
type failingLLM struct {
	mockLLMClient
	calls int
}

func (f *failingLLM) ChatWithJSONSchema(context.Context, openai.ChatCompletionRequest, interface{}) (openai.ChatCompletionResponse, error) {
	f.calls++
	return openai.ChatCompletionResponse{}, errors.New("connection refused")
}

func goodReplies(n int) []openai.ChatCompletionResponse {
	out := make([]openai.ChatCompletionResponse, n)
	for i := range out {
		out[i] = modelReply(goodSummaryReply, openai.FinishReasonStop)
	}
	return out
}

func distill(database *db.Database, model llm.LLMClient, fileID uuid.UUID) error {
	return NewDistillationWorker(database, model, &mockEmbedder{}).
		Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})
}

// A job that a shutdown interrupted runs again and does what is missing, also when the file has
// the share of the summaries that the startup scan leaves alone (a book had 796 of 906 for good).
func TestDistillationGoesOnAfterAnInterruptionPastTheTarget(t *testing.T) {
	database, fileID := distillationFixture(t, 99) // 20 batches, the target is 16
	summarise(t, database, fileID, 17)
	require.False(t, distillationNeeded(99, 17))
	model := &scriptedLLM{replies: goodReplies(3)}

	require.NoError(t, distill(database, model, fileID))

	assert.Equal(t, 3, model.calls, "only the batches without a summary")
	assert.Len(t, conceptSummaries(t, database, fileID), 20)

	require.NoError(t, distill(database, model, fileID))
	assert.Equal(t, 3, model.calls, "nothing is missing any more")
}

// An index and the page of the publisher are not read, and a summary that was made of them does not count.
func TestAnIndexIsNotDistilled(t *testing.T) {
	database, fileID := distillationFixture(t, 20)
	ctx := context.Background()
	_, err := database.SqlDB.ExecContext(ctx, `
		UPDATE document_chunks SET metadata = jsonb_build_object('kind', CASE WHEN chunk_index = 19 THEN 'imprint' WHEN chunk_index < 2 THEN 'contents' ELSE 'index' END)
		WHERE file_id = $1 AND (chunk_index >= 10 OR chunk_index < 2)`, fileID)
	require.NoError(t, err)
	model := &scriptedLLM{replies: goodReplies(4)}

	require.NoError(t, distill(database, model, fileID))
	assert.Equal(t, 2, model.calls, "ten passages of the book, the two of its contents too")
	assert.Len(t, conceptSummaries(t, database, fileID), 2)

	_, err = database.SqlDB.ExecContext(ctx, `
		UPDATE document_chunks SET metadata = metadata || '{"kind": "index"}' WHERE file_id = $1 AND chunk_type = 'concept_summary'`, fileID)
	require.NoError(t, err)
	require.NoError(t, distill(database, model, fileID))
	assert.Equal(t, 4, model.calls, "two summaries of an index are none of the text")
	file, err := database.Queries.GetIngestedFileByID(ctx, fileID)
	require.NoError(t, err)
	files, err := DistillationProgress(ctx, database, file.UserID, time.Now())
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, []int{2, 2}, []int{files[0].Parts, files[0].Done})
}

// So little text is not distilled, whoever asks.
func TestDistillationSkipsAFileOfOneBatch(t *testing.T) {
	database, fileID := distillationFixture(t, 5)
	model := &scriptedLLM{replies: goodReplies(1)}
	require.NoError(t, distill(database, model, fileID))
	assert.Zero(t, model.calls)
	assert.Empty(t, conceptSummaries(t, database, fileID))
}

// Past the target, batches the model cannot summarise end the job; a server that is not up does not.
func TestDistillationPastTheTargetIsTriedAgainOnlyWhenTheServerFailed(t *testing.T) {
	database, fileID := distillationFixture(t, 100)
	summarise(t, database, fileID, 18)

	model := &scriptedLLM{} // replies without choices
	require.NoError(t, distill(database, model, fileID), "asked again 25 times it gives nothing either")
	assert.Equal(t, 2*distillationAttempts, model.calls)

	down := &failingLLM{}
	err := distill(database, down, fileID)
	require.Error(t, err, "River runs it again when the server is up")
	assert.Contains(t, err.Error(), "all 2 distillation batches failed")
	assert.Equal(t, 2, down.calls)

	noVectors := NewDistillationWorker(database, &scriptedLLM{replies: goodReplies(2)}, &brokenEmbedder{})
	err = noVectors.Work(context.Background(), &river.Job[DistillationWorkerArgs]{Args: DistillationWorkerArgs{FileID: fileID}})
	require.Error(t, err, "the embedder is down")
	assert.Len(t, conceptSummaries(t, database, fileID), 18)
}

// brokenEmbedder fails every call.
type brokenEmbedder struct{}

func (brokenEmbedder) EmbedTexts(context.Context, []string, bool) ([][]float32, error) {
	return nil, errors.New("connection refused")
}

func TestWorthDistilling(t *testing.T) {
	for _, c := range []struct {
		raw, concepts int
		want          bool
	}{
		{0, 0, false}, {5, 0, false}, {6, 0, true}, {10, 1, true}, {10, 2, false}, {10, 3, false},
		{4527, 796, true}, {4527, 905, true}, {4527, 906, false},
	} {
		assert.Equal(t, c.want, worthDistilling(c.raw, c.concepts), "%d chunks, %d summaries", c.raw, c.concepts)
	}
}
