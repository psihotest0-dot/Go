package agent

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The order of the passages of the library (P181, LIBRARY_RERANK_ENABLED).
//
// The search compares the vectors and the words of a passage with the question; the reranking model
// reads the two together. On 407 questions about single paragraphs of 36 books the first passage held
// the whole answer for 25 % of the Bulgarian and 55 % of the English questions by the order of the
// search, for 51 % and 81 % after the model had read the first fifty (0.4 s more). So the search gives
// a wide pool, more of one book too, and the model chooses which passages the answer is written from.
const (
	// libraryRerankPool is how many passages each of the two searches (Bulgarian, English) gives.
	libraryRerankPool = 50
	// libraryRerankPerBook is how many of them may be of one book: 10 lost a sixth of what the model
	// gains, 20 a twentieth.
	libraryRerankPerBook = 20
	// libraryRerankOfBook is how many of the chosen ones may be of one book while others are there: a
	// question about a subject is answered from more than one.
	libraryRerankOfBook = 4
	// libraryRerankTimeout bounds the wait; the order of the search is kept after it.
	libraryRerankTimeout = 3 * time.Second
	// libraryRerankQueryRunes cuts the question for the model.
	libraryRerankQueryRunes = 600
)

// WithLibraryRerank lets a reranking model choose the passages of search_documents.
func (r *DefaultToolRegistry) WithLibraryRerank(ranker passageReranker) *DefaultToolRegistry {
	r.libraryRerank = ranker
	return r
}

// Events of metrics.LibraryRerank.
const (
	libraryRerankDone   = "reranked"
	libraryRerankFailed = "error"
)

func init() {
	for _, e := range []string{libraryRerankDone, libraryRerankFailed} {
		metrics.LibraryRerank.WithLabelValues(e)
	}
}

// poolSize is how many passages a search has to give for limit of them in the answer, and how many of
// one book.
func (r *DefaultToolRegistry) poolSize(limit int) (size, perBook int) {
	if r.libraryRerank == nil {
		return limit, retrieval.DefaultPerFile
	}
	return max(limit, libraryRerankPool), libraryRerankPerBook
}

// mergeLimit is how many passages of the two searches together stay: all of the pool with a reranker.
func (r *DefaultToolRegistry) mergeLimit(limit int) int {
	if r.libraryRerank == nil {
		return limit
	}
	return 0
}

// bestPassages are the limit passages of pool that answer query best, the best first. Without the
// model, or when it fails or is slow, they are the first of the pool, as the search alone gives them.
// Of one book there are only a few, unless the search was inside it (oneBook).
func (r *DefaultToolRegistry) bestPassages(ctx context.Context, query string, pool []retrieval.SearchResult, names retrieval.BookNames, limit int, oneBook bool) []retrieval.SearchResult {
	if r.libraryRerank == nil {
		return pool[:min(limit, len(pool))]
	}
	if !oneBook {
		pool = withoutListings(pool)
	}
	if len(pool) <= 1 {
		return pool
	}
	start := time.Now()
	docs := make([]string, len(pool))
	for i, p := range pool {
		docs[i] = "Книга: " + names.ForModel(p.FileName) + "\n"
		if p.Place.Chapter != "" {
			docs[i] += "Глава: " + p.Place.Chapter + "\n"
		}
		docs[i] += textutil.Fit(p.Content, maxPassageRunes)
	}
	rctx, cancel := context.WithTimeout(ctx, libraryRerankTimeout)
	defer cancel()
	scores, err := r.libraryRerank.Rerank(rctx, textutil.Fit(query, libraryRerankQueryRunes), docs)
	if err == nil && len(scores) != len(pool) {
		err = fmt.Errorf("the reranker gave %d scores for %d passages", len(scores), len(pool))
	}
	if err != nil {
		slog.WarnContext(ctx, "the passages of the library could not be reranked; the order of the search", "error", err)
		metrics.LibraryRerank.WithLabelValues(libraryRerankFailed).Inc()
		passport.From(ctx).Failed(passport.StepLibraryRerank, start)
		if oneBook {
			return pool[:min(limit, len(pool))]
		}
		return fewOfEach(pool, retrieval.DefaultPerFile, limit)
	}
	order := make([]int, len(pool))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	turnFrom(ctx).noteBestPassage(scores[order[0]])
	if !oneBook && !asksOfTheBook.MatchString(query) {
		// The foreword and what is about the book give way to a passage of the text that surely answers.
		slices.SortStableFunc(order, func(a, b int) int {
			return cmp.Compare(givesWay(pool[a], scores[a]), givesWay(pool[b], scores[b]))
		})
	}
	best := make([]retrieval.SearchResult, len(pool))
	for i, at := range order {
		best[i] = pool[at]
	}
	ofBook := libraryRerankOfBook
	if oneBook {
		ofBook = limit
	}
	metrics.LibraryRerank.WithLabelValues(libraryRerankDone).Inc()
	passport.From(ctx).Mark(passport.StepLibraryRerank, passport.Used, "", len(pool), start)
	slog.InfoContext(ctx, "the passages of the library reranked", "candidates", len(pool), "ms", time.Since(start).Milliseconds())
	return fewOfEach(best, ofBook, limit)
}

// withoutListings leaves out the passages of tables of contents, indexes and the publisher and the lists of
// literature: they hold the words of the question and no answer. A pool of nothing else stays as it is.
func withoutListings(pool []retrieval.SearchResult) []retrieval.SearchResult {
	out := make([]retrieval.SearchResult, 0, len(pool))
	for _, p := range pool {
		if !p.Place.Listing() && !ingest.Literature(p.Content) {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return pool
	}
	return out
}

// asksOfTheBook is a question that a foreword answers: about a book, its author or somebody's life.
var asksOfTheBook = regexp.MustCompile(`(?i)предговор|послеслов|автор|преводач|биограф|живот[аъ]?т? на|(?:кой|коя|кои) (?:е|са|беше|бил|била)(?:$| )|написал|книг|foreword|preface|author|translator|biograph|life of|who (?:is|was|are|were|wrote) |book`)

// givesWay is the group of a passage in the answer: 0 for one of the text itself that is on the subject for certain,
// 1 for the rest, in their order.
func givesWay(p retrieval.SearchResult, score float64) int {
	if p.Place.Kind != ingest.KindFront && score >= booksMissSure {
		return 0
	}
	return 1
}

// fewOfEach are the first limit passages of pool, perBook of a book; when that leaves room, the next ones
// of the same books fill it.
func fewOfEach(pool []retrieval.SearchResult, perBook, limit int) []retrieval.SearchResult {
	var out, more []retrieval.SearchResult
	of := map[string]int{}
	for _, p := range pool {
		if len(out) == limit {
			return out
		}
		if of[p.FileName] == perBook {
			more = append(more, p)
			continue
		}
		of[p.FileName]++
		out = append(out, p)
	}
	return append(out, more[:min(limit-len(out), len(more))]...)
}
