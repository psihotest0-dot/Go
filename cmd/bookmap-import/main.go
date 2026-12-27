// Command bookmap-import puts the answers of a map made outside the server into the map of the
// library (P146, migration 50): one JSON line a part of a book, as the script of the first map
// wrote them (go-monolith-backups\measurements\p146_map_full_2026-12-11\map_run.py, map_B.jsonl):
//
//	{"book": "<file id>", "part": 3, "of": 17, "rules_asked": true, "answer": "Теми:\n- …"}
//
// The code takes the lines out of each answer (bookmap.Parse), embeds them with the embedding
// service and saves the map part by part, from the first part not yet done; a book whose answers
// do not fit it any more (distilled again, deleted, another category) is left out and reported.
// It can be run again: done parts are not written twice, and a book that had a gap goes on.
//
//	go run ./cmd/bookmap-import -map <path>\map_B.jsonl            # import
//	go run ./cmd/bookmap-import -map <path>\map_B.jsonl -dry       # only count, write nothing
//	go run ./cmd/bookmap-import -map … -migrate                    # apply migrations first (repo root)
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"

	"go-monolith/internal/bookmap"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// run reads the answers about the books from the file of -map, checks them and saves them with their vectors;
// with -dry it only checks.
func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	mapPath := flag.String("map", "", "the JSON lines of the answers (one a part)")
	dry := flag.Bool("dry", false, "read and check the answers, write nothing")
	migrate := flag.Bool("migrate", false, "apply database migrations first (run from the repository root)")
	flag.Parse()
	if *mapPath == "" {
		return errors.New("-map is required")
	}

	f, err := os.Open(*mapPath)
	if err != nil {
		return err
	}
	books, order, err := bookmap.ReadAnswers(bufio.NewReader(f))
	f.Close() //nolint:errcheck // read only
	if err != nil {
		return err
	}
	parts := 0
	for _, b := range books {
		parts += len(b)
	}
	logger.Info("answers read", slog.Int("books", len(books)), slog.Int("parts", parts))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cfg := config.Load()
	if *migrate && !*dry {
		if err := db.RunMigrations(cfg.DatabaseURL); err != nil {
			return err
		}
	}
	database, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer database.Close()

	embedder := llm.NewHTTPEmbedder(database).WithTimeout(cfg.EmbedderTimeout)
	if !*dry {
		// Refuse to write vectors of the wrong model before touching a single row.
		if err := embedder.CheckModel(ctx); err != nil {
			return err
		}
	}

	var imported, saved, left, gaps int
	for _, id := range order {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		file, err := database.Queries.GetIngestedFileByID(ctx, id)
		if err != nil {
			logger.Warn("book not found", slog.String("file_id", id.String()), slog.Any("error", err))
			left++
			continue
		}
		if *dry {
			logger.Info("book", slog.String("file", file.FileName), slog.String("category", file.Category), slog.Int("answers", len(books[id])))
			continue
		}
		got, err := bookmap.ImportBook(ctx, database, embedder, file, books[id])
		if errors.Is(err, bookmap.ErrNotImported) {
			logger.Warn("book left out", slog.String("file", file.FileName), slog.Any("reason", err))
			left++
			continue
		}
		if err != nil {
			return fmt.Errorf("%s: %w", file.FileName, err)
		}
		imported++
		saved += got.Saved
		if got.Gap > 0 {
			gaps++
		}
		logger.Info("book", slog.String("file", file.FileName), slog.Int("parts", got.Parts),
			slog.Int("saved", got.Saved), slog.Int("done", got.Done), slog.Int("gap", got.Gap))
	}
	logger.Info("import done", slog.Int("books", imported), slog.Int("parts_saved", saved),
		slog.Int("books_left_out", left), slog.Int("books_with_a_gap", gaps), slog.Bool("dry", *dry))
	return nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal error", slog.Any("error", err))
		os.Exit(1)
	}
}
