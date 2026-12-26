package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/riverqueue/river"

	"go-monolith/internal/bookmap"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// BookMomentsArgs is the periodic job of P198 (BOOKS_LIFT_SIFT_ENABLED): the local model reads each idea of
// the library map that is for his feelings or his life once and says whom it is for and what he would say
// in its moment (internal/bookmap/moment.go). The conversation then chooses among the ones for him
// (internal/agent/books_sift.go). The map of a new book gets its moments by itself.
type BookMomentsArgs struct{}

func (BookMomentsArgs) Kind() string { return "book_moments" }

const (
	// bookMomentsInterval is how often the job looks for ideas nobody has read.
	bookMomentsInterval = 5 * time.Minute
	// bookMomentsRun is how long one run goes on: the queue is the one of the distillation, and a new
	// book waits no longer than this. The whole library, 6 913 ideas at 0.7 s, takes about an hour and a
	// half once.
	bookMomentsRun = 4 * time.Minute
	// bookMomentsCall bounds one request to the model from the moment it has its slot.
	bookMomentsCall = 2 * time.Minute
	// maxMomentFailures in a row end a run: the model or the embedder is down.
	maxMomentFailures = 2
	// Results of an idea, the labels of the metric book_moments_total.
	momentHim    = "him"
	momentOther  = "other"
	momentGone   = "gone"   // the idea was deleted while the model worked
	momentFailed = "failed" // no answer; the next run tries again
)

func init() {
	for _, r := range []string{momentHim, momentOther, momentGone, momentFailed} {
		metrics.BookMoments.WithLabelValues(r)
	}
}

// BookMomentsWorker reads the ideas; see BookMomentsArgs.
type BookMomentsWorker struct {
	river.WorkerDefaults[BookMomentsArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
	embedder  llm.Embedder
}

func NewBookMomentsWorker(dbClient *db.Database, llmClient llm.LLMClient, embedder llm.Embedder) *BookMomentsWorker {
	return &BookMomentsWorker{dbClient: dbClient, llmClient: llmClient, embedder: embedder}
}

func (w *BookMomentsWorker) Timeout(*river.Job[BookMomentsArgs]) time.Duration {
	return 15 * time.Minute
}

// Work reads the next ideas, a batch at a time, until none is left or its time is over. A batch without an
// answer keeps no trace and is taken again; two in a row end the run, and the job itself succeeds.
func (w *BookMomentsWorker) Work(ctx context.Context, _ *river.Job[BookMomentsArgs]) error {
	// Background work: the chat keeps its slot of the model.
	ctx = llm.WithCallTimeout(llm.WithBackground(ctx), bookMomentsCall)
	start, read := time.Now(), 0
	defer func() {
		if read > 0 {
			slog.Info("ideas of the books read for whom they are", "ideas", read, "ms", time.Since(start).Milliseconds())
		}
	}()
	for failed := 0; ctx.Err() == nil && failed < maxMomentFailures && time.Since(start) < bookMomentsRun; {
		rules, err := w.dbClient.Queries.GetRulesWithoutMoment(ctx, db.GetRulesWithoutMomentParams{
			Categories: bookmap.MomentSections, MatchCount: bookmap.MomentBatch,
		})
		if err != nil {
			return fmt.Errorf("failed to read the ideas without a moment: %w", err)
		}
		if len(rules) == 0 {
			return nil
		}
		if err := w.readBatch(ctx, rules); err != nil {
			if ctx.Err() != nil {
				return nil // the server stops; the ideas wait
			}
			slog.Error("some ideas of the books got no moment; tried again", "ideas", len(rules), "error", err)
			metrics.BookMoments.WithLabelValues(momentFailed).Inc()
			failed++
			continue
		}
		failed = 0
		read += len(rules)
	}
	return nil
}

// readBatch asks the model about the rules and stores what it said, the moments with their vectors. His
// message is compared with them, so both are embedded as queries, as measured.
func (w *BookMomentsWorker) readBatch(ctx context.Context, rules []db.GetRulesWithoutMomentRow) error {
	texts := make([]string, len(rules))
	for i, r := range rules {
		texts[i] = r.Text
	}
	moments, err := bookmap.ReadMoments(ctx, w.llmClient, texts)
	if err != nil {
		return err
	}
	var says []string
	of := map[uuid.UUID]int{} // the rule -> its moment in says
	for i, m := range moments {
		if m.Says != "" {
			of[rules[i].ID] = len(says)
			says = append(says, m.Says)
		}
	}
	var vectors [][]float32
	if len(says) > 0 {
		if vectors, err = w.embedder.EmbedTexts(ctx, says, true); err != nil {
			return fmt.Errorf("embed the moments: %w", err)
		}
		if len(vectors) != len(says) {
			return fmt.Errorf("embed the moments: %d vectors for %d moments", len(vectors), len(says))
		}
	}
	for i, m := range moments {
		row := db.SaveBookMapMomentParams{LineID: rules[i].ID, ForWhom: m.ForWhom}
		if at, ok := of[rules[i].ID]; ok {
			v := pgvector.NewVector(vectors[at])
			row.Moment = sql.NullString{String: m.Says, Valid: true}
			row.Embedding = &v
			row.EmbeddingModel = sql.NullString{String: config.DefaultEmbedModel, Valid: true}
		}
		n, err := w.dbClient.Queries.SaveBookMapMoment(ctx, row)
		switch {
		case err != nil:
			return fmt.Errorf("store the moment of an idea: %w", err)
		case n == 0:
			metrics.BookMoments.WithLabelValues(momentGone).Inc()
		case m.ForWhom == bookmap.ForHim:
			metrics.BookMoments.WithLabelValues(momentHim).Inc()
		default:
			metrics.BookMoments.WithLabelValues(momentOther).Inc()
		}
	}
	return nil
}

// bookMomentsJob is the periodic job (every five minutes).
func bookMomentsJob() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(bookMomentsInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return BookMomentsArgs{}, &river.InsertOpts{
				Queue: "distillation",
				UniqueOpts: river.UniqueOpts{
					ByArgs:  true,
					ByState: uniqueWhileInFlightStates(),
				},
			}
		},
		nil,
	)
}
