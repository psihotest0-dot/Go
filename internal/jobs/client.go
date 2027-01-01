package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

// Options turn on the jobs that are behind a flag.
type Options struct {
	// DistillationNotice tells the person when a file has been distilled; nil tells nobody.
	DistillationNotice *DistillationNotice
	// Diary (DIARY_ENABLED) runs the job of Lili's diary (diary.go, P112).
	Diary bool
	// RelationLevels (RELATION_LEVELS_ENABLED) runs the nightly read of the days of the relationship
	// (relation_days.go, P163).
	RelationLevels bool
	// RelationCharacters (RELATION_CHARACTERS_ENABLED, with RelationLevels): she raises the level herself, up to
	// the fourth (relation_closer.go).
	RelationCharacters bool
	// RelationThoughts (RELATION_THOUGHTS_ENABLED, with RelationLevels) writes her thoughts about him,
	// her picture of him, and judges whether he hurt her (relation_thoughts.go, P163).
	RelationThoughts bool
	// CloudOCR (DEEPSEEK_OCR_ENABLED with "library" in DEEPSEEK_OCR_PLACES) reads the pictures and the
	// scanned pages of the library in the cloud too (P172); nil: Tesseract alone.
	CloudOCR *ingest.CloudReading
	// MemoryEmotion (MEMORY_EMOTION_ENABLED) weighs the memories (memory_emotion.go, P155).
	MemoryEmotion bool
	// BookMoments (BOOKS_LIFT_SIFT_ENABLED) reads for whom the ideas of the books are (book_moments.go, P198).
	BookMoments bool
}

// NewRiverClient makes the queue of the background work with all its workers and what is started on a
// schedule.
func NewRiverClient(ctx context.Context, pool *pgxpool.Pool, database *db.Database, llmClient llm.LLMClient, embedder llm.Embedder, catMgr *retrieval.CategoryManager, opts Options) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, NewMemoryConsolidationPeriodicWorker(database))
	river.AddWorker(workers, NewMemoryConsolidationWorker(database, llmClient, embedder))
	river.AddWorker(workers, NewEmbeddingCacheGCWorker(database))
	river.AddWorker(workers, NewIngestFileWorker(database, embedder, catMgr).WithCloudOCR(opts.CloudOCR))
	river.AddWorker(workers, NewDistillationWorker(database, llmClient, embedder).WithNotice(opts.DistillationNotice))
	// The worker is always there, so that a job left in the queue when the flag was turned off
	// still finishes; only the periodic insert follows the flag.
	river.AddWorker(workers, NewMemoryThemesWorker(database, llmClient, embedder))
	river.AddWorker(workers, NewBookCardsWorker(database, llmClient))
	river.AddWorker(workers, NewMemoryEmotionWorker(database, llmClient))
	river.AddWorker(workers, NewBookMomentsWorker(database, llmClient, embedder))
	river.AddWorker(workers, NewDiaryWorker(database, llmClient))
	river.AddWorker(workers, NewRelationDaysWorker(database, llmClient).WithThoughts(opts.RelationThoughts).WithCharacters(opts.RelationCharacters))

	driver := riverpgxv5.New(pool)
	riverClient, err := river.NewClient(driver, &river.Config{
		Queues: map[string]river.QueueConfig{
			"default":      {MaxWorkers: 1},
			"ingest":       {MaxWorkers: 1},
			"distillation": {MaxWorkers: 1}, // background LLM work gets one model slot anyway
			"memory":       {MaxWorkers: 1},
			"maintenance":  {MaxWorkers: 1},
		},
		Workers:      workers,
		PeriodicJobs: periodicJobs(opts),
	})
	if err != nil {
		return nil, err
	}

	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		return nil, err
	}

	if _, err := migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return nil, err
	}

	return riverClient, nil
}

// periodicJobs are the jobs River inserts by itself; the ones behind a flag only while it is on.
func periodicJobs(opts Options) []*river.PeriodicJob {
	periodic := []*river.PeriodicJob{
		river.NewPeriodicJob(
			river.PeriodicInterval(5*time.Minute),
			func() (river.JobArgs, *river.InsertOpts) {
				return MemoryConsolidationPeriodicArgs{}, &river.InsertOpts{
					Queue: "maintenance",
				}
			},
			&river.PeriodicJobOpts{RunOnStart: true},
		),
		river.NewPeriodicJob(
			river.PeriodicInterval(24*time.Hour),
			func() (river.JobArgs, *river.InsertOpts) {
				return EmbeddingCacheGCArgs{}, &river.InsertOpts{
					Queue: "maintenance",
				}
			},
			&river.PeriodicJobOpts{RunOnStart: true},
		),
		memoryThemesJob(),
		bookCardsJob(),
	}
	if opts.Diary {
		periodic = append(periodic, diaryJob())
	}
	if opts.RelationLevels {
		periodic = append(periodic, relationDaysJob())
	}
	if opts.MemoryEmotion {
		periodic = append(periodic, memoryEmotionJob())
	}
	if opts.BookMoments {
		periodic = append(periodic, bookMomentsJob())
	}
	return periodic
}
