package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// DistillationWorkerArgs names the file whose summaries are to be made.
type DistillationWorkerArgs struct {
	FileID uuid.UUID `json:"file_id"`
}

func (DistillationWorkerArgs) Kind() string {
	return "distillation_worker"
}

// distillationBatchSize is how many raw chunks are summarised together.
const distillationBatchSize = 5

// distillationAttempts is how many times a batch is sent to the model while its
// reply cannot be used. The model samples, so the same input does not always give
// the same reply: on 2026-11-05 one reply looped ("and-and-and-...") until it was
// cut off at max_tokens, which left unfinished JSON, yet the same batch sent again
// six times, with the same and with other sampler settings, always came back as a
// normal summary of about 170 tokens. One more attempt costs a generation only in
// that rare case (one batch in a couple of thousand); an error of the call itself
// is not repeated here, the client already retries those.
const distillationAttempts = 2

// distillationCallTimeout bounds one request for the summary of a batch, from the moment it has
// its slot (llm.WithCallTimeout; P80): a server that hangs held the batch, and the job, for the 90
// minutes of the job. An answer is at most 800 tokens; it takes well under a minute.
const distillationCallTimeout = 3 * time.Minute

// parseDistillationReply returns the summary in the model's reply, or an error
// that says why the reply is unusable: no choice at all (used to be skipped
// without a trace), JSON that does not parse (a reply cut off by max_tokens), or
// an empty summary (it would be embedded and stored as an empty concept).
func parseDistillationReply(resp openai.ChatCompletionResponse) (DistillationSchema, error) {
	if len(resp.Choices) == 0 {
		return DistillationSchema{}, errors.New("the reply has no choices")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)

	var result DistillationSchema
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		return DistillationSchema{}, err
	}
	if strings.TrimSpace(result.Summary) == "" {
		return DistillationSchema{}, errors.New("the summary is empty")
	}
	return result, nil
}

// replyLogFields describes a reply for the log: why it ended (finish_reason
// "length" means it was cut off at max_tokens), how long it was, and its start.
func replyLogFields(resp openai.ChatCompletionResponse) []any {
	if len(resp.Choices) == 0 {
		return nil
	}
	choice := resp.Choices[0]
	return []any{
		"finish_reason", string(choice.FinishReason),
		"completion_tokens", resp.Usage.CompletionTokens,
		"content", logExcerpt(choice.Message.Content, maxLoggedModelRunes),
	}
}

// distillationTarget is the number of concept summaries a file with rawChunks
// raw chunks must have before the startup scan leaves it alone: 80 % of one
// summary per batch, rounded down, so that a file whose last few batches the model
// cannot summarise is not queued at every start. A file of a single batch (up to 5
// chunks) thus has a target of 0, on purpose: there is nothing worth summarising in
// so little text (TestDistillationThresholdIsOneFunction pins it), and the worker
// skips it too. A job that runs does every batch that is missing, whatever the
// share: see worthDistilling.
func distillationTarget(rawChunks int) int {
	return distillationBatches(rawChunks) * 8 / 10
}

// distillationBatches is how many batches, each of which becomes one summary, a file with
// rawChunks raw chunks has.
func distillationBatches(rawChunks int) int {
	return (rawChunks + distillationBatchSize - 1) / distillationBatchSize
}

// distillationNeeded reports whether a file still has to be distilled: whether the
// startup scan queues it.
func distillationNeeded(rawChunks, conceptChunks int) bool {
	return rawChunks > 0 && conceptChunks < distillationTarget(rawChunks)
}

// worthDistilling reports whether a job that runs has work in the file: a batch without a
// summary, in a file long enough to be distilled. The share of the target must not stop it: a job
// that a shutdown interrupted at 88 % ran again, found the target reached and left the last 110
// batches of a book without a summary for good (2026-12-02). How often the job has run is no sign
// of it, because River takes the attempt of a stopped job back.
func worthDistilling(rawChunks, conceptChunks int) bool {
	return distillationTarget(rawChunks) > 0 && conceptChunks < distillationBatches(rawChunks)
}

// distillationInsertOpts allows one distillation job per file at a time. Two
// concurrent jobs for one file (a restart during ingest, a re-ingest) would
// both summarise the same batches: the list of already processed chunks is read
// once at the start, so neither sees the other's concept chunks.
func distillationInsertOpts() *river.InsertOpts {
	return &river.InsertOpts{
		Queue: "distillation",
		UniqueOpts: river.UniqueOpts{
			ByArgs:  true,
			ByState: uniqueWhileInFlightStates(),
		},
	}
}

// EnqueueIncompleteDistillations queues a distillation job for every completed,
// not deleted file whose summaries are below the target - after a restart that
// interrupted a job, or for files ingested before distillation existed.
// Files that already have a job queued or running are skipped by the unique
// options.
func EnqueueIncompleteDistillations(ctx context.Context, client *river.Client[pgx.Tx], database *db.Database) {
	rows, err := database.SqlDB.QueryContext(ctx, `
		SELECT f.id,
		       COUNT(*) FILTER (WHERE c.chunk_type = 'raw_text' AND COALESCE(c.metadata->>'kind', '') NOT IN ('index', 'imprint')),
		       COUNT(*) FILTER (WHERE c.chunk_type = 'concept_summary' AND c.metadata->>'kind' IS NULL)
		FROM ingested_files f
		JOIN document_chunks c ON c.file_id = f.id
		WHERE f.status = 'completed' AND f.deleted_at IS NULL
		GROUP BY f.id
	`)
	if err != nil {
		slog.Error("startup distillation scan failed", "error", err)
		return
	}
	defer rows.Close()

	var fileIDs []uuid.UUID
	for rows.Next() {
		var fileID uuid.UUID
		var raw, concepts int
		if err := rows.Scan(&fileID, &raw, &concepts); err != nil {
			slog.Error("startup distillation scan failed to read a row", "error", err)
			continue
		}
		if distillationNeeded(raw, concepts) {
			fileIDs = append(fileIDs, fileID)
		}
	}
	if err := rows.Err(); err != nil {
		slog.Error("startup distillation scan failed while iterating rows", "error", err)
	}
	rows.Close()

	enqueued := 0
	for _, fileID := range fileIDs {
		res, err := client.Insert(ctx, DistillationWorkerArgs{FileID: fileID}, distillationInsertOpts())
		if err != nil {
			slog.Error("failed to enqueue distillation", "file_id", fileID, "error", err)
			continue
		}
		if !res.UniqueSkippedAsDuplicate {
			enqueued++
		}
	}
	slog.Info("Startup distillation scan complete", "enqueued", enqueued, "candidates", len(fileIDs))
}

// DistillationWorker makes the summaries of a book, a batch of passages at a time.
type DistillationWorker struct {
	river.WorkerDefaults[DistillationWorkerArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
	embedder  llm.Embedder
	// enabled is ENABLE_DISTILLATION, read once when the worker is built.
	enabled bool
	// notice tells the person when a file has been distilled (distillation_notice.go); nil tells
	// nobody.
	notice *DistillationNotice
}

func NewDistillationWorker(dbClient *db.Database, llmClient llm.LLMClient, embedder llm.Embedder) *DistillationWorker {
	return &DistillationWorker{
		dbClient:  dbClient,
		llmClient: llmClient,
		embedder:  embedder,
		enabled:   config.Load().EnableDistillation,
	}
}

// DistillationSchema is the form of the model's answer: a summary and its themes.
type DistillationSchema struct {
	Summary string   `json:"summary"`
	Themes  []string `json:"themes"`
}

func (w *DistillationWorker) Timeout(job *river.Job[DistillationWorkerArgs]) time.Duration {
	return 90 * time.Minute // Large documents may take time
}

// Work makes the summaries the file does not have yet; those already stored are not made again, so a run that
// was cut goes on where it was.
func (w *DistillationWorker) Work(ctx context.Context, job *river.Job[DistillationWorkerArgs]) error {
	slog.Info("DistillationWorker started", "file_id", job.Args.FileID)

	// Every LLM call below is background work and must leave a slot to the chat.
	ctx = llm.WithBackground(ctx)

	if !w.enabled {
		slog.Info("Distillation skipped because EnableDistillation is false", "file_id", job.Args.FileID)
		return nil
	}

	// Fetch file to ensure it's still there and completed
	file, err := w.dbClient.Queries.GetIngestedFileByID(ctx, job.Args.FileID)
	if err != nil {
		return fmt.Errorf("failed to get ingested file: %w", err)
	}

	// Fetch all raw_text chunks
	chunks, err := w.dbClient.Queries.GetDocumentChunksByFile(ctx, db.GetDocumentChunksByFileParams{
		FileID: job.Args.FileID,
		UserID: file.UserID,
	})
	if err != nil {
		return fmt.Errorf("failed to get document chunks: %w", err)
	}

	// An index and the page of the publisher are not read: 615 summaries told of nothing but them (2026-12-27).
	// Those are not counted either (their metadata has a kind, see cmd/rechunk -clean).
	var rawChunks []db.DocumentChunk
	var conceptChunks []db.DocumentChunk
	for _, c := range chunks {
		place := ingest.PlaceOf(c.Metadata)
		switch {
		case c.ChunkType == ingest.ChunkTypeRaw && place.Retold():
			rawChunks = append(rawChunks, c)
		case c.ChunkType == ingest.ChunkTypeConcept && place.Kind == "":
			conceptChunks = append(conceptChunks, c)
		}
	}

	if len(rawChunks) == 0 {
		return nil
	}

	batchSize := distillationBatchSize
	if !worthDistilling(len(rawChunks), len(conceptChunks)) {
		slog.Info("Distillation skipped (nothing is missing)",
			"file_id", job.Args.FileID,
			"have", len(conceptChunks),
			"parts", distillationBatches(len(rawChunks)))
		return nil
	}

	// Build set of already-processed raw chunk IDs from existing concept metadata
	processedChunkIDs := make(map[uuid.UUID]bool)
	for _, cc := range conceptChunks {
		var meta struct {
			SourceChunkIDs []uuid.UUID `json:"source_chunk_ids"`
		}
		if err := json.Unmarshal(cc.Metadata, &meta); err == nil {
			for _, id := range meta.SourceChunkIDs {
				processedChunkIDs[id] = true
			}
		}
	}

	// Compute max chunk_index for new concept chunks
	var maxChunkIndex int
	err = w.dbClient.SqlDB.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(chunk_index), -1) FROM document_chunks WHERE file_id = $1`,
		file.ID).Scan(&maxChunkIndex)
	if err != nil {
		return fmt.Errorf("failed to get max chunk index: %w", err)
	}
	nextConceptIndex := maxChunkIndex + 1

	successCount := 0
	skipCount := 0
	failCount := 0
	// serviceFails are the failures of the model server and of the embedder, not of a reply.
	serviceFails := 0
	defer func() {
		metrics.DistillationSummaries.WithLabelValues("ok").Add(float64(successCount))
		metrics.DistillationSummaries.WithLabelValues("error").Add(float64(failCount))
	}()

	// A cancelled context (shutdown, job timeout) fails every remaining call, so
	// keep going would log one error per batch and then report a partial success
	// that River records as completed. Returning the context error instead lets
	// River run the job again - on a client stop without using up an attempt -
	// and the batches already stored are skipped (processedChunkIDs).
	interrupted := func(batchStart int) error {
		ctxErr := ctx.Err()
		if ctxErr == nil {
			return nil
		}
		return fmt.Errorf("distillation of file %s interrupted at chunk %d of %d (stored: %d): %w",
			file.ID, batchStart, len(rawChunks), successCount, ctxErr)
	}

	for i := 0; i < len(rawChunks); i += batchSize {
		if err := interrupted(i); err != nil {
			return err
		}

		end := i + batchSize
		if end > len(rawChunks) {
			end = len(rawChunks)
		}

		batch := rawChunks[i:end]

		// Check if all chunks in this batch are already processed
		allProcessed := true
		for _, c := range batch {
			if !processedChunkIDs[c.ID] {
				allProcessed = false
				break
			}
		}

		if allProcessed {
			skipCount++
			continue
		}
		var textContent string
		var sourceChunkIDs []uuid.UUID
		for _, c := range batch {
			textContent += c.Text + "\n\n"
			sourceChunkIDs = append(sourceChunkIDs, c.ID)
		}

		systemPrompt := `You are an expert at extracting core concepts, themes, and summaries from text. Extract the main thesis, themes, and write a high-level summary of the provided text.

Constraints:
- Summary: maximum 500 words
- Themes: 3-5 short phrases (max 5 words each)
- Return ONLY valid JSON matching the provided schema
- No explanations, no markdown, no preamble`

		req := openai.ChatCompletionRequest{
			Messages: []openai.ChatCompletionMessage{
				{Role: openai.ChatMessageRoleSystem, Content: systemPrompt},
				{Role: openai.ChatMessageRoleUser, Content: textContent},
			},
			//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
			MaxTokens:   800,
			Temperature: 0.2,
		}

		var result DistillationSchema
		var callErr, replyErr error
		for attempt := 1; attempt <= distillationAttempts; attempt++ {
			resp, err := w.llmClient.ChatWithJSONSchema(llm.WithCallTimeout(ctx, distillationCallTimeout), req, DistillationSchema{})
			if err != nil {
				callErr = err
				break
			}
			result, replyErr = parseDistillationReply(resp)
			if replyErr == nil {
				break
			}
			fields := append([]any{"batch_start", i, "attempt", attempt, "attempts", distillationAttempts, "error", replyErr}, replyLogFields(resp)...)
			if attempt < distillationAttempts {
				slog.Warn("distillation reply not usable, asking again", fields...)
			} else {
				slog.Error("failed to parse distillation response", fields...)
			}
		}
		if callErr != nil {
			if ctxErr := interrupted(i); ctxErr != nil {
				return ctxErr
			}
			slog.Error("failed to distill batch", "batch_start", i, "error", callErr)
			failCount++
			serviceFails++
			continue
		}
		if replyErr != nil {
			failCount++
			continue
		}

		// Embed the summary
		vectors, err := w.embedder.EmbedTexts(ctx, []string{result.Summary}, false)
		if err != nil || len(vectors) == 0 || len(vectors[0]) != config.VectorDimension {
			if ctxErr := interrupted(i); ctxErr != nil {
				return ctxErr
			}
			slog.Error("failed to embed distillation summary", "batch_start", i, "error", err)
			failCount++
			serviceFails++
			continue
		}
		embedding := pgvector.NewVector(vectors[0])

		// Create metadata
		metaMap := map[string]interface{}{
			"source_chunk_ids": sourceChunkIDs,
			"themes":           result.Themes,
		}
		metaBytes, err := json.Marshal(metaMap)
		if err != nil {
			slog.Error("failed to marshal metadata", "batch_start", i, "error", err)
			failCount++
			continue
		}

		// Store it directly, unless the file was deleted while the job ran: the
		// delete took its chunks, and a summary written now would be left behind.
		// FOR SHARE waits for a delete in progress, as in CreateDocumentChunksBatch.
		res, err := w.dbClient.SqlDB.ExecContext(ctx,
			`INSERT INTO document_chunks (file_id, user_id, chunk_index, text, embedding, chunk_type, metadata, embedding_model)
			SELECT $1, $2, $3, $4, $5, $6, $7, $8
			FROM ingested_files f WHERE f.id = $1 AND f.deleted_at IS NULL
			FOR SHARE OF f`,
			file.ID, file.UserID, nextConceptIndex, result.Summary, embedding, ingest.ChunkTypeConcept, metaBytes, config.DefaultEmbedModel,
		)
		if err != nil {
			slog.Error("failed to insert concept_summary",
				"chunk_index", nextConceptIndex, "error", err)
			return fmt.Errorf("failed to insert concept_summary at index %d: %w", nextConceptIndex, err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return river.JobCancel(fmt.Errorf("ingested file %s was deleted during the distillation", file.ID))
		}
		nextConceptIndex++
		successCount++
	}

	slog.Info("DistillationWorker finished",
		"file_id", job.Args.FileID,
		"success", successCount,
		"skipped", skipCount,
		"failed", failCount,
		"concepts_created", successCount)

	// Nothing was written: River runs the job again later. Not when the file has its share of the
	// summaries and the model answered: the batches that are left are those it cannot summarise,
	// and asking for them 25 times gives nothing.
	if successCount == 0 && failCount > 0 &&
		(serviceFails > 0 || distillationNeeded(len(rawChunks), len(conceptChunks))) {
		return fmt.Errorf("all %d distillation batches failed for file %s", failCount, file.ID)
	}

	if failCount > 0 {
		slog.Warn("Distillation completed with partial failures",
			"file_id", job.Args.FileID,
			"success", successCount, "failed", failCount)
	}

	if distilledNow(len(rawChunks), len(conceptChunks), successCount) {
		w.tellDistilled(ctx, file, len(conceptChunks)+successCount, distillationBatches(len(rawChunks)))
	}
	return nil
}
