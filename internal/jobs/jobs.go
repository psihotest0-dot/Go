package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/prompts"
	"go-monolith/internal/textutil"

	"github.com/google/uuid"
	pgx "github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	openai "github.com/sashabaranov/go-openai"
)

// MemoryConsolidationPeriodicArgs asks for a look at whose messages have not been read for facts yet.
type MemoryConsolidationPeriodicArgs struct{}

func (MemoryConsolidationPeriodicArgs) Kind() string { return "memory_consolidation_periodic" }

// MemoryConsolidationPeriodicWorker queues the reading of new messages for every person who has some.
type MemoryConsolidationPeriodicWorker struct {
	river.WorkerDefaults[MemoryConsolidationPeriodicArgs]
	dbClient *db.Database
}

func NewMemoryConsolidationPeriodicWorker(dbClient *db.Database) *MemoryConsolidationPeriodicWorker {
	return &MemoryConsolidationPeriodicWorker{dbClient: dbClient}
}

// Work queues one job for each such person and removes the messages of deleted chats that have been read
// since.
func (w *MemoryConsolidationPeriodicWorker) Work(ctx context.Context, job *river.Job[MemoryConsolidationPeriodicArgs]) error {
	slog.Info("MemoryConsolidationPeriodicWorker started")

	users, err := w.dbClient.Queries.GetUsersWithUnanalyzedMessages(ctx)
	if err != nil {
		return fmt.Errorf("failed to get users with unanalyzed messages: %w", err)
	}

	client, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return fmt.Errorf("failed to get river client from context: %w", err)
	}

	for _, u := range users {
		res, err := client.Insert(ctx, MemoryConsolidationArgs{
			UserID: u,
		}, memoryConsolidationInsertOpts())
		if err != nil {
			slog.Error("failed to enqueue memory consolidation job for user", "user_id", u, "error", err)
			continue
		}
		if res.UniqueSkippedAsDuplicate {
			slog.Debug("memory consolidation job already queued for user", "user_id", u, "job_id", res.Job.ID)
		}
	}

	w.purgeRetired(ctx)

	return nil
}

// purgeRetired removes the messages of deleted chats that were waiting to be read for
// memories (see db.Database.DeleteSession) and have been read since. A failure is only
// logged: the next run tries again, and the messages are already out of every chat.
func (w *MemoryConsolidationPeriodicWorker) purgeRetired(ctx context.Context) {
	n, err := w.dbClient.Queries.PurgeRetiredMessages(ctx)
	if err != nil {
		slog.Error("failed to purge the messages of deleted chats", "error", err)
		return
	}
	if n > 0 {
		slog.Info("purged the messages of deleted chats after the memory analysis", "messages", n)
	}
}

// uniqueWhileInFlightStates is the set of job states in which an already
// existing job suppresses a new one with the same args (a memory_consolidation
// job for the same user, a distillation_worker job for the same file).
//
// JobStateCompleted is deliberately absent. River's default state set
// (rivertype.UniqueOptsByStateDefault) includes it, and the partial unique
// index only stops blocking once the stored job leaves every state in its
// unique_states mask. A job that completes while `completed` is part of that
// mask therefore keeps its unique key forever, so every later insert with the
// same args is silently skipped as a duplicate. That turned consolidation into
// a one-shot per user: the first run happened while there was nothing worth
// remembering and no run ever followed it, leaving the memory table empty.
// Dropping `completed` keeps the deduplication that actually matters (never
// more than one queued/running job per user) without locking the user out of
// all future runs.
func uniqueWhileInFlightStates() []rivertype.JobState {
	return []rivertype.JobState{
		rivertype.JobStateAvailable,
		rivertype.JobStatePending,
		rivertype.JobStateRunning,
		rivertype.JobStateRetryable,
		rivertype.JobStateScheduled,
	}
}

// memoryConsolidationInsertOpts deduplicates consolidation jobs per user while
// the previous one is still in flight.
func memoryConsolidationInsertOpts() *river.InsertOpts {
	return &river.InsertOpts{
		Queue: "memory",
		UniqueOpts: river.UniqueOpts{
			ByArgs:  true,
			ByState: uniqueWhileInFlightStates(),
		},
	}
}

// MemoryConsolidationArgs names the person whose new messages are read for facts.
type MemoryConsolidationArgs struct {
	UserID uuid.UUID `json:"user_id"`
}

func (MemoryConsolidationArgs) Kind() string { return "memory_consolidation" }

// consolidationMessagesPerRun is how many messages of one user are analysed per
// job. The job is queued again every five minutes while messages are waiting.
const consolidationMessagesPerRun = 20

// MemoryConsolidationWorker finds the facts in a person's new messages and keeps them as memories.
type MemoryConsolidationWorker struct {
	river.WorkerDefaults[MemoryConsolidationArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
	embedder  llm.Embedder
	// now is the clock that tells whether a conversation is quiet (planAnalysis); nil is time.Now.
	now func() time.Time
}

// clock is the time of the worker's clock.
func (w *MemoryConsolidationWorker) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *MemoryConsolidationWorker) Timeout(job *river.Job[MemoryConsolidationArgs]) time.Duration {
	return 15 * time.Minute
}

func NewMemoryConsolidationWorker(dbClient *db.Database, llmClient llm.LLMClient, embedder llm.Embedder) *MemoryConsolidationWorker {
	return &MemoryConsolidationWorker{
		dbClient:  dbClient,
		llmClient: llmClient,
		embedder:  embedder,
	}
}

// Fact is one fact the reflector found in a message. Evidence comes first in the schema, so
// that the model copies the person's words before it writes the fact; groundedFacts keeps only
// the facts whose evidence is in the message word for word.
type Fact struct {
	Evidence         string `json:"evidence"`
	FactKey          string `json:"fact_key"`
	Value            string `json:"value"`
	Statement        string `json:"statement"`
	IsExplicitChange bool   `json:"is_explicit_change"`
}

// Work reads the quiet conversations of a person, a window at a time, and keeps the facts found; a lock lets
// one such job run for a person.
func (w *MemoryConsolidationWorker) Work(ctx context.Context, job *river.Job[MemoryConsolidationArgs]) error {
	slog.Info("MemoryConsolidationWorker started", "user_id", job.Args.UserID)

	// Every LLM call below is background work and must leave a slot to the chat.
	ctx = llm.WithBackground(ctx)

	// A candidate (a silent change that contradicts an active fact) is promoted
	// only when the same fact is stated again or changed explicitly: see
	// decideFact. Promoting every candidate on each run made contradicting facts
	// active at the same time.
	conn, err := w.dbClient.SqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("failed to acquire connection for advisory lock: %w", err)
	}
	defer conn.Close()

	// Use crc32 to convert the UUID string to a safe 32-bit integer lock key
	lockKey := int64(crc32.ChecksumIEEE([]byte(job.Args.UserID.String())))

	var locked bool
	err = conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", lockKey).Scan(&locked)
	if err != nil {
		return fmt.Errorf("failed to get advisory lock: %w", err)
	}
	if !locked {
		slog.Info("MemoryConsolidationWorker skipped (already running for this user)", "user_id", job.Args.UserID)
		return nil
	}

	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, unlockErr := conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", lockKey)
		if unlockErr != nil {
			slog.Error("failed to release advisory lock", "error", unlockErr)
		}
	}()

	messages, err := w.dbClient.Queries.GetUnanalyzedMessages(ctx, job.Args.UserID)
	if err != nil {
		return fmt.Errorf("failed to get unanalyzed messages: %w", err)
	}

	// "Забрави, че …" is no fact to learn (P103, forget.go): it is read without one.
	type forgotten struct {
		words []string
		at    time.Time
	}
	var forgets []forgotten
	messages = slices.DeleteFunc(messages, func(msg db.Message) bool {
		if what, forget := ForgetRequest(msg.Content); forget && msg.Role == "user" {
			w.markAnalyzed(ctx, msg.ID, msg.UserID)
			forgets = append(forgets, forgotten{words: ForgetWords(what), at: msg.CreatedAt.Time})
			return true
		}
		return false
	})
	// What it names, said before it and not read yet, is no fact either: with the request taken out
	// of the window, "пуша по кутия на ден" was kept two minutes after "забрави, че пуша" (review
	// 2026-12-19, #9). The chat found no memory to forget then, as none was kept yet.
	if len(forgets) > 0 {
		messages = slices.DeleteFunc(messages, func(msg db.Message) bool {
			if msg.Role != "user" {
				return false
			}
			for _, f := range forgets {
				if !msg.CreatedAt.Time.After(f.at) && Retracts(f.words, msg.Content) {
					slog.InfoContext(ctx, "a message is not read for facts: the person asked to forget it after", "msg_id", msg.ID)
					w.markAnalyzed(ctx, msg.ID, msg.UserID)
					return true
				}
			}
			return false
		})
	}
	if len(messages) == 0 {
		return nil
	}

	// A conversation is read when it is quiet, a long one in windows (memory_window.go).
	plan := planAnalysis(messages, w.clock())
	if plan.waiting > 0 {
		slog.Info("messages wait for their conversation to become quiet", "user_id", job.Args.UserID, "messages", plan.waiting)
	}

	processedCount := 0
	for _, window := range plan.windows {
		if ctx.Err() != nil || processedCount >= consolidationMessagesPerRun {
			return nil
		}
		if !w.readWindow(ctx, job.Args.UserID, window) {
			return nil
		}
		processedCount += personLines(window)
	}

	for _, msg := range plan.single {
		if ctx.Err() != nil {
			break
		}

		if msg.Role != "user" || strings.TrimSpace(msg.Content) == "" {
			w.markAnalyzed(ctx, msg.ID, msg.UserID)
			continue
		}

		if msg.AnalysisAttempts >= 3 {
			slog.Warn("skipping permanently failed message",
				"msg_id", msg.ID,
				"attempts", msg.AnalysisAttempts)
			w.markAnalyzed(ctx, msg.ID, msg.UserID)
			continue
		}

		// From the moment it has its slot: the wait behind the chat is not the message's fault.
		facts, err := w.analyzeMessage(llm.WithCallTimeout(ctx, 120*time.Second), msg.UserID, msg.Content)
		if err != nil {
			slog.Error("failed to analyze message", "msg_id", msg.ID, "error", err)
			if w.servicesAway(ctx, err) {
				return nil
			}
			w.countFailedAnalysis(ctx, msg.ID)
			continue
		}
		facts = groundedFacts(msg.Content, facts)

		var failed error
		for _, fact := range facts {
			processCtx, processCancel := context.WithTimeout(ctx, processFactTimeout)
			err = w.processFact(processCtx, msg, fact)
			processCancel()
			if err != nil {
				slog.Error("failed to process fact", "error", err)
				failed = errors.Join(failed, err)
			}
		}

		if failed != nil {
			if w.servicesAway(ctx, failed) {
				return nil
			}
			w.countFailedAnalysis(ctx, msg.ID)
			continue
		}

		w.markAnalyzed(ctx, msg.ID, msg.UserID)

		processedCount++
		if processedCount >= consolidationMessagesPerRun {
			break
		}
	}
	return nil
}

// servicesAway tells whether a failed analysis says nothing of the message: the embedder was not reached, or the
// local model does not answer the smallest question either. No attempt is counted then and the run ends; the next
// one, in five minutes, begins with the same message. Every failure counted before, and after a quarter of an
// hour of a stopped model the messages were marked read and their facts lost (2026-12-27).
func (w *MemoryConsolidationWorker) servicesAway(ctx context.Context, err error) bool {
	if !llm.EmbedderAway(err) && llm.Answers(ctx, w.llmClient) {
		return false
	}
	slog.Warn("the memory analysis stops until the next run: the model or the embedder does not answer; no attempt is counted")
	return true
}

// markAnalyzed records that a message needs no further analysis. When this write
// fails the message is picked up and analysed again on the next run, which costs
// model time, so the failure is logged instead of dropped.
func (w *MemoryConsolidationWorker) markAnalyzed(ctx context.Context, msgID, userID uuid.UUID) {
	if err := w.dbClient.Queries.MarkMessageAnalyzed(ctx, db.MarkMessageAnalyzedParams{
		ID:     msgID,
		UserID: userID,
	}); err != nil {
		slog.Error("failed to mark a message as analysed; it will be analysed again", "msg_id", msgID, "error", err)
	}
}

// countFailedAnalysis counts one failed attempt. If the counter cannot be
// written the message never reaches the attempt limit and is retried on every
// run, so the failure is logged.
func (w *MemoryConsolidationWorker) countFailedAnalysis(ctx context.Context, msgID uuid.UUID) {
	if err := w.dbClient.Queries.IncrementAnalysisAttempts(ctx, msgID); err != nil {
		slog.Error("failed to count a failed analysis attempt", "msg_id", msgID, "error", err)
	}
}

// maxNameRunes bounds the name put in the prompt of the reflector: it is a value the model wrote.
const maxNameRunes = 40

// knownName is the person's name, when a fact of the kind "name" is remembered, or "". The
// reflector writes a fact about the person in the third person, with the name when there is one
// ("Ивайло живее в Бремен"); before, it copied the person's own words ("от 6-7 години живея в
// Бремен"), and the memories read as if he had written them himself (2026-11-22).
func (w *MemoryConsolidationWorker) knownName(ctx context.Context, userID uuid.UUID) string {
	return personName(ctx, w.dbClient, userID)
}

// PersonName is personName for the chat (memory_follow.go of the agent).
func PersonName(ctx context.Context, database *db.Database, userID uuid.UUID) string {
	return personName(ctx, database, userID)
}

// personName is the name of the person from the remembered fact "name", or "" (the reflector and
// the diary job, diary.go).
func personName(ctx context.Context, database *db.Database, userID uuid.UUID) string {
	rows, err := database.Queries.GetLiveMemoriesByFactKey(ctx, db.GetLiveMemoriesByFactKeyParams{UserID: userID, FactKey: "name"})
	if err != nil {
		slog.Warn("could not read the name of the person; the prompt goes without it", "error", err)
		return ""
	}
	for _, row := range rows {
		if !row.Metadata.Valid {
			continue
		}
		var meta struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(row.Metadata.RawMessage, &meta) != nil {
			continue
		}
		if name := strings.Join(strings.Fields(meta.Value), " "); name != "" && utf8.RuneCountInString(name) <= maxNameRunes {
			return name
		}
	}
	return ""
}

// analyzeMessage asks the model for the facts in one message.
func (w *MemoryConsolidationWorker) analyzeMessage(ctx context.Context, userID uuid.UUID, content string) ([]Fact, error) {
	systemPrompt, err := prompts.GlobalManager.Render("memory_reflector.tmpl", map[string]any{"Name": w.knownName(ctx, userID)})
	if err != nil {
		slog.Error("failed to render memory_reflector prompt", "err", err)
		systemPrompt = "Extract facts about the user. Return an array of JSON objects with keys: fact_key, value, statement, is_explicit_change."
	}

	req := openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{
				Role:    openai.ChatMessageRoleSystem,
				Content: systemPrompt,
			},
			{
				Role:    openai.ChatMessageRoleUser,
				Content: content,
			},
		},
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   500,
		Temperature: 0.1,
	}

	resp, err := w.llmClient.ChatWithJSONSchema(ctx, req, []Fact{})
	if err != nil {
		return nil, err
	}

	return parseFacts(resp)
}

// parseFacts reads the facts of the model's answer (a JSON array, maybe in a code fence).
func parseFacts(resp openai.ChatCompletionResponse) ([]Fact, error) {
	var facts []Fact
	if len(resp.Choices) > 0 {
		cleaned := textutil.StripCodeFence(resp.Choices[0].Message.Content)

		if err := json.Unmarshal([]byte(cleaned), &facts); err != nil {
			return nil, fmt.Errorf("failed to unmarshal facts: %w", err)
		}
	}
	return facts, nil
}

// EmbeddingCacheGCArgs asks for the cleaning of the cache of vectors.
type EmbeddingCacheGCArgs struct{}

func (EmbeddingCacheGCArgs) Kind() string { return "embedding_cache_gc" }

// EmbeddingCacheGCWorker removes from the cache the vectors not used for long.
type EmbeddingCacheGCWorker struct {
	river.WorkerDefaults[EmbeddingCacheGCArgs]
	dbClient *db.Database
}

func NewEmbeddingCacheGCWorker(dbClient *db.Database) *EmbeddingCacheGCWorker {
	return &EmbeddingCacheGCWorker{dbClient: dbClient}
}

// Work deletes the old vectors in portions until none is left.
func (w *EmbeddingCacheGCWorker) Work(ctx context.Context, job *river.Job[EmbeddingCacheGCArgs]) error {
	slog.Info("EmbeddingCacheGCWorker started")

	for {
		rowsDeleted, err := w.dbClient.Queries.DeleteOldEmbeddingCache(ctx)
		if err != nil {
			return fmt.Errorf("failed to delete old embedding cache: %w", err)
		}
		if rowsDeleted == 0 {
			break
		}
	}

	slog.Info("EmbeddingCacheGCWorker finished")
	return nil
}
