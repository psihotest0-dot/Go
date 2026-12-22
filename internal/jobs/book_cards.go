package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"go-monolith/internal/bookcard"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// BookCardsArgs is the periodic job that gives every new file of the library its card: the title and
// the author as people say them (internal/bookcard, P179 В, 2026-12-22). The owner: "кода сканира за
// нови записи". No path waits for the model: until the job comes, a file is known by its name.
type BookCardsArgs struct{}

func (BookCardsArgs) Kind() string { return "book_cards" }

const (
	// bookCardsInterval is how often the job looks for finished files without a card.
	bookCardsInterval = 5 * time.Minute
	// bookCardsPerRun bounds the files of one run, one request to the model each (about 2 s on the
	// local Gemma, measured).
	bookCardsPerRun = 20
	// maxCardFailures in a row end a run.
	maxCardFailures = 2
	// Results of a file, the labels of the metric book_cards_total.
	cardRead   = "read"   // the card the model read
	cardByName = "name"   // the model gave no card: the title made from the name of the file
	cardGone   = "gone"   // the file was deleted while the model worked
	cardFailed = "failed" // the model did not answer; the next run tries again
)

// BookCardsWorker gives the files their cards; see BookCardsArgs.
type BookCardsWorker struct {
	river.WorkerDefaults[BookCardsArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
}

func NewBookCardsWorker(dbClient *db.Database, llmClient llm.LLMClient) *BookCardsWorker {
	return &BookCardsWorker{dbClient: dbClient, llmClient: llmClient}
}

func (w *BookCardsWorker) Timeout(*river.Job[BookCardsArgs]) time.Duration {
	return 10 * time.Minute
}

// Work reads the cards of the next files. A file the model does not answer for is left for the next
// run, and two in a row end this one (the model is down); the job itself succeeds.
func (w *BookCardsWorker) Work(ctx context.Context, _ *river.Job[BookCardsArgs]) error {
	// Background work: the chat keeps its slot of the model.
	ctx = llm.WithBackground(ctx)
	files, err := w.dbClient.Queries.GetFilesWithoutCard(ctx, bookCardsPerRun)
	if err != nil {
		return fmt.Errorf("failed to read the files without a card: %w", err)
	}
	failed := 0
	for _, f := range files {
		if ctx.Err() != nil || failed == maxCardFailures {
			return nil
		}
		card, err := bookcard.Read(ctx, w.llmClient, f.FileName, f.FirstPages, f.Cyrillic)
		if err != nil {
			slog.Error("the model read no card of a file; the next run tries again", "file_id", f.ID, "error", err)
			metrics.BookCards.WithLabelValues(cardFailed).Inc()
			failed++
			continue
		}
		failed = 0
		n, err := w.dbClient.Queries.SaveBookCard(ctx, db.SaveBookCardParams{
			FileID: f.ID, Title: card.Title, TitleBg: card.TitleBG, Author: card.Author, AuthorBg: card.AuthorBG,
			Language: card.Language, Source: card.Source,
		})
		switch {
		case err != nil:
			slog.Error("could not store the card of a file", "file_id", f.ID, "error", err)
			metrics.BookCards.WithLabelValues(cardFailed).Inc()
			return nil
		case n == 0:
			metrics.BookCards.WithLabelValues(cardGone).Inc()
		case card.Source == bookcard.FromName:
			metrics.BookCards.WithLabelValues(cardByName).Inc()
		default:
			metrics.BookCards.WithLabelValues(cardRead).Inc()
		}
	}
	if len(files) > 0 {
		slog.Info("cards of the books", "files", len(files))
	}
	return nil
}

// bookCardsJob is the periodic job (every five minutes).
func bookCardsJob() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(bookCardsInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return BookCardsArgs{}, &river.InsertOpts{
				Queue: "memory",
				UniqueOpts: river.UniqueOpts{
					ByArgs:  true,
					ByState: uniqueWhileInFlightStates(),
				},
			}
		},
		nil,
	)
}
