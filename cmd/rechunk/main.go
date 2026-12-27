// Command rechunk cuts the books that are already in the library into passages again, the way a new book is
// cut now (P181: whole paragraphs instead of windows of 800, or 400 Cyrillic, characters).
//
//	go run ./cmd/rechunk                       # only counts: what would change
//	go run ./cmd/rechunk -apply                # every finished book
//	go run ./cmd/rechunk -apply -file <id>     # these books
//	go run ./cmd/rechunk -apply -vectors-from <url of a copy of the database where it was done>
//	go run ./cmd/rechunk -clean [-apply] [-file <id>] [-vectors-from <url>]
//
// With -clean nothing is cut: what the pages of the books repeat around their text (the title at the top, the
// stamp of a site) is left out of the passages, which stay where they are, and the summaries made of an index
// alone are hidden.
//
// Make a backup first (scripts\backup.ps1): the old passages are deleted. It needs neither the originals nor the
// backend, which may run meanwhile; a book is replaced at once, in one transaction, and a run that was
// stopped goes on where it was. The embedding service of EMBEDDER_URL makes about 25 passages a second.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/rechunk"
)

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	apply := flag.Bool("apply", false, "write the new passages (without it only count them)")
	fileIDs := flag.String("file", "", "comma separated ids of the books to cut (default: all)")
	batch := flag.Int("batch", 64, "passages per request to the embedding service")
	vectorsFrom := flag.String("vectors-from", "", "URL of a copy of the database where the books were cut already: its vectors are taken")
	clean := flag.Bool("clean", false, "only leave out what the pages of the books repeat around their text")
	flag.Parse()

	var ids []uuid.UUID
	if *fileIDs != "" {
		for _, raw := range strings.Split(*fileIDs, ",") {
			id, err := uuid.Parse(strings.TrimSpace(raw))
			if err != nil {
				return fmt.Errorf("%q is not a file id: %w", raw, err)
			}
			ids = append(ids, id)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	cfg := config.Load()
	database, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("failed to connect to the database: %w", err)
	}
	defer database.Close()

	opts := rechunk.Options{Apply: *apply, Files: ids, BatchSize: *batch, Log: logger}
	if *vectorsFrom != "" {
		copied, err := db.Connect(ctx, *vectorsFrom)
		if err != nil {
			return fmt.Errorf("failed to connect to the copy with the vectors: %w", err)
		}
		defer copied.Close()
		opts.Vectors = rechunk.VectorsOf(copied)
	}
	embedder := llm.NewHTTPEmbedder(database).WithTimeout(cfg.EmbedderTimeout)
	if *apply {
		if err := embedder.CheckModel(ctx); err != nil {
			return err
		}
	}
	if *clean {
		report, err := rechunk.Clean(ctx, database, embedder, opts)
		logger.Info("done", slog.Bool("applied", *apply), slog.Any("report", report))
		return err
	}
	report, err := rechunk.Books(ctx, database, embedder, opts)
	logger.Info("done", slog.Bool("applied", *apply), slog.Any("report", report))
	return err
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal error", slog.Any("error", err))
		os.Exit(1)
	}
}
