package retrieval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/sqlc-dev/pqtype"
	"golang.org/x/sync/errgroup"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

const (
	// chunkMaxDistance is the cosine distance beyond which a raw chunk is not a
	// vector match for the question. Measured on 2026-11-01 with E5-small on four
	// books (5 076 chunks): the nearest relevant chunk of 20 questions was at
	// 0.100-0.174 (median 0.129), the nearest chunk of 8 questions that the books
	// do not cover at 0.168-0.236 (median 0.205). 0.20 keeps every relevant one with
	// a margin and drops the four farthest unrelated questions; the old 0.45
	// dropped nothing. Re-measure after a change of model.
	//
	// Measured again on 2026-11-08 with 97 files (131 816 chunks), on 47 questions the
	// books answer and 31 messages they do not: the nearest chunk was at 0.062-0.188
	// (median 0.122) for the first and 0.117-0.199 (median 0.148) for the second, so
	// the limit separates nothing now. Of the five nearest chunks of a question the
	// books answer, none beyond 0.16 came from a right book (0 of 25). Limits from
	// 0.16 to 0.45 find the same books (a right one among the first eight for 43 of
	// 47), because the text half of the search and the 400 candidates decide what is
	// returned; 0.17 returns 0.3-0.5 of a passage less per question. Left at 0.20: a
	// right passage that is dropped costs more than one the model ignores.
	//
	// 2026-12-04, 210 files (258 578 chunks), 93 questions the books answer (40 of them
	// about the new books) and 43 messages they do not (plan item P85): the nearest
	// chunk is at 0.062-0.189 and 0.111-0.199, so the limit still separates nothing,
	// but right passages now lie beyond 0.16 too (17 of 37 at 0.16-0.17, 4 of 10 at
	// 0.19). A right book among the first eight for 84 of 93 (the old 47: 44); limits
	// from 0.16 to 0.25 and margins from 0 to 0.05 move that by 1-3. Kept. The misses
	// are Bulgarian questions to English books; their English wording (query_en of
	// search_documents) finds the right book for 8 of 8.
	chunkMaxDistance = 0.20

	// chunkCrossLanguageMargin is added to chunkMaxDistance for a chunk written in
	// another script than the question (see the SearchHybridChunks query). With eight
	// books, three of them English, the nearest relevant chunk of a Bulgarian question
	// was at 0.105-0.171 in a Bulgarian book and at 0.168-0.212 in an English one;
	// 0.20 dropped the English answers to two of eleven questions, while a plain
	// threshold of 0.22 for every chunk gave the questions the library cannot answer
	// 5.7 results instead of 2.7. The margin widens the threshold only where the
	// language gap is.
	chunkCrossLanguageMargin = 0.03

	// conceptMaxDistance is the same for concept summaries, where the summaries are
	// only a means: their themes widen the text half of a chunk search (SearchAll,
	// SearchRawChunks), which is measured to find the right book 9 times of 11 against
	// 6 without. They are written in English, so a Bulgarian question is farther from
	// them: the nearest summary was at 0.167-0.250 (median 0.200) for the 20 questions
	// the books cover and at 0.236-0.298 (median 0.270) for the 8 they do not. The two
	// ranges overlap a little, so 0.25 cannot separate them cleanly, but it keeps every
	// summary of a covered question and drops most of the rest; the old 0.40 returned
	// three unrelated summaries for a question about the capital of France.
	//
	// 2026-11-08, 97 files: the nearest summary was at 0.102-0.228 for 47 questions the
	// books answer and at 0.174-0.269 for 31 messages they do not, so 0.25 still keeps
	// every right one and still drops only 3 of the 31. The themes now help less: a
	// right book among the first eight passages for 43 of 47 questions with them, 41
	// without (42 and 40 among the first five); limits of 0.22 and 0.30 gave the same
	// 42 and 43, 0.20 one less.
	//
	// 2026-12-04, 210 files: the nearest summary of all 93 questions the books answer is
	// within 0.228; themes help the new questions (34 of 40 with them, 32 without) and
	// not the old ones (50 and 51 of 53). Kept.
	conceptMaxDistance = 0.25

	// contextConceptMaxDistance is the limit for the summaries that go into the chat
	// prompt as "ideas from the books" (SearchForContext), where an unrelated summary
	// is not a harmless miss: the model is told to weave it into its answer. Measured
	// on 2026-11-06 with 56 files (16 211 summaries) on 16 questions the books answer,
	// 4 of the real chat that they answer and 21 that they do not (greetings, thanks,
	// remarks about the day, the weather, football): the nearest summary of the 21 was
	// at 0.174-0.271 (a few books - Dalio, "Chicken Soup", "The Innovators" - are the
	// nearest to almost any short Bulgarian remark), and for the questions the books
	// answer it was the right book only below 0.17 (8 of 9; from 0.18 up 1 of 7). So
	// 0.17 lets in none of the 21 and loses one useful match (0.182), but the margin to
	// the nearest unrelated one is 0.004: re-measure when files are added. The old
	// 0.25, calibrated on 4-8 books, let in 18 of the 21.
	//
	// 2026-11-08, 97 files (26 398 summaries), 47 questions the books answer and 31
	// messages they do not: the nearest summary of the 31 was at 0.174-0.269, none
	// below 0.17 (the margin is the same 0.004 as with 56 files); 27 of the 47 have
	// a summary below 0.17, and 68 % of the summaries below 0.17 come from a right
	// book (between 0.17 and 0.21 it is 24-57 %, the worst bucket 0.18-0.19). Kept. The sample
	// of messages is small; look at it again if an unrelated idea turns up in a reply.
	//
	// 2026-12-04, 210 files (51 790 summaries), plan item P85: the made-up messages were
	// still beyond it (2 of 43 below 0.17), but the owner's real ones were not. Of 341
	// real messages, 58 had a summary below 0.17 and about 2 of those were on topic (the
	// rest: requests about links, files, code and the bot next to a summary of Go file
	// handling, of a book's cover, or one that only says its text was too short - that
	// one was the nearest to 20 of them); 19 stored answers had carried such a summary,
	// 1 on topic. Below 0.14: 2 of the 341, the one on topic among them. Questions the
	// books answer keep a right idea below 0.14 for 26 of 93 (45 below 0.17); their
	// passages come from search_documents in any case. Lowered to 0.14. Re-measure on
	// the real messages, not on made-up ones: they are much nearer to the summaries.
	contextConceptMaxDistance = 0.14

	// conceptMatchCount is how many concept summaries a search may return.
	conceptMatchCount = 3
)

type RetrievalService struct {
	db       *db.Database
	embedder llm.Embedder
}

func NewRetrievalService(database *db.Database, embedder llm.Embedder) *RetrievalService {
	return &RetrievalService{
		db:       database,
		embedder: embedder,
	}
}

func (s *RetrievalService) CreateMemory(ctx context.Context, userID uuid.UUID, content string, importance int, status string, metadata pqtype.NullRawMessage) (db.Memory, error) {
	if strings.TrimSpace(content) == "" {
		slog.ErrorContext(ctx, "cannot create memory with empty content")
		return db.Memory{}, fmt.Errorf("cannot create memory with empty content")
	}

	// Generate embeddings
	vectors, err := s.embedder.EmbedTexts(ctx, []string{content}, false)
	if err != nil {
		slog.ErrorContext(ctx, "failed to generate embedding", slog.Any("error", err))
		return db.Memory{}, fmt.Errorf("failed to generate embedding: %w", err)
	}

	if len(vectors) == 0 {
		slog.ErrorContext(ctx, "no embedding returned")
		return db.Memory{}, fmt.Errorf("no embedding returned")
	}
	if len(vectors[0]) != config.VectorDimension {
		slog.ErrorContext(ctx, "invalid vector dimension", slog.Int("dim", len(vectors[0])))
		return db.Memory{}, fmt.Errorf("invalid vector dimension: %d", len(vectors[0]))
	}

	pgVec := pgvector.NewVector(vectors[0])

	params := db.CreateMemoryParams{
		UserID:         userID,
		Content:        content,
		Status:         status,
		Importance:     int32(importance),
		Metadata:       db.WithoutMemoryThemes(metadata), // only the theme job writes them
		Embedding:      pgVec,
		EmbeddingModel: config.DefaultEmbedModel,
	}

	// Create memory in database with check
	mem, err := s.db.CreateMemoryWithCheck(ctx, params)
	if err != nil {
		if errors.Is(err, db.ErrMemoryExists) {
			return mem, err
		}
		slog.ErrorContext(ctx, "failed to create memory", slog.Any("error", err))
		return db.Memory{}, fmt.Errorf("failed to create memory: %w", err)
	}

	return mem, nil
}

// NearestMemories are the memories in force closest in meaning to a fact about the person, the closest first.
func (s *RetrievalService) NearestMemories(ctx context.Context, userID uuid.UUID, fact string, limit int) ([]db.Memory, error) {
	vectors, err := s.embedder.EmbedTexts(ctx, []string{fact}, false) // a passage, as they were embedded
	if err != nil {
		return nil, fmt.Errorf("failed to generate embedding: %w", err)
	}
	if len(vectors) == 0 || len(vectors[0]) != config.VectorDimension {
		return nil, fmt.Errorf("the embedder returned no vector of %d numbers", config.VectorDimension)
	}
	return s.db.Queries.GetNearestLiveMemories(ctx, db.GetNearestLiveMemoriesParams{
		UserID: userID, Embedding: pgvector.NewVector(vectors[0]), MaxRows: int32(limit), //nolint:gosec // a small constant of the caller
	})
}

// We return unified results now
type SearchResult struct {
	ID         uuid.UUID
	Content    string
	SourceType string
	Score      float64
	// Distance is the cosine distance to the question, set for concept summaries.
	// Score is (1 - Distance) there, which is not a similarity worth showing.
	Distance float64
	FileName string
	// Place is where in the book a passage stands (empty for one cut before P181).
	Place ingest.Place
}

// embedQuery embeds a search query. A nil vector with a nil error means the
// embedder is unavailable and the caller should fall back to text-only search;
// an error means the embedder returned a vector that must not be used.
func (s *RetrievalService) embedQuery(ctx context.Context, query string) ([]float32, error) {
	vectors, err := s.embedder.EmbedTexts(ctx, []string{query}, true)
	if err != nil {
		// A turn that was cancelled (the person went away, the server stops) searches nothing more:
		// the embedder did not fail, and the text-only search would only be thrown away (P71).
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		slog.WarnContext(ctx, "embedder failed, falling back to text-only search", "error", err)
		return nil, nil
	}
	if len(vectors) == 0 {
		slog.ErrorContext(ctx, "embedder returned empty result")
		return nil, nil
	}
	if len(vectors[0]) != config.VectorDimension {
		slog.ErrorContext(ctx, "invalid vector dimension", slog.Int("dim", len(vectors[0])))
		return nil, fmt.Errorf("invalid vector dimension: %d", len(vectors[0]))
	}
	return vectors[0], nil
}

// searchMemories runs the hybrid memory search, or the text-only search when
// queryVec is nil.
func (s *RetrievalService) searchMemories(ctx context.Context, userID uuid.UUID, query string, limit int, queryVec []float32) ([]SearchResult, error) {
	var res []SearchResult

	if queryVec == nil {
		rows, err := s.db.Queries.SearchTextMemories(ctx, db.SearchTextMemoriesParams{
			UserID:     userID,
			QueryText:  query,
			MatchCount: int32(limit),
		})
		if err != nil {
			slog.ErrorContext(ctx, "failed to search text memories during fallback", slog.Any("error", err))
			return nil, fmt.Errorf("failed to search text memories during fallback: %w", err)
		}
		for _, m := range rows {
			res = append(res, SearchResult{ID: m.ID, Content: m.Content, SourceType: "memory", Score: m.Score})
		}
		return res, nil
	}

	rows, err := s.db.Queries.SearchHybridMemories(ctx, db.SearchHybridMemoriesParams{
		UserID:     userID,
		MatchCount: int32(limit),
		Embedding:  pgvector.NewVector(queryVec),
		QueryText:  query,
		MinTextSim: db.SearchMinTextSimilarity,
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to search hybrid memories", slog.Any("error", err))
		return nil, fmt.Errorf("failed to search hybrid memories: %w", err)
	}
	for _, row := range rows {
		res = append(res, SearchResult{ID: row.ID, Content: row.Content, SourceType: "memory", Score: row.Score})
	}
	return res, nil
}

// observeSearch records a finished search in the quality metrics under the label
// search (metrics.RetrievalSearch*; empty for a search that is not measured): how
// many results it returned, and the distance of the nearest one when the vector half
// measured it (measured is false when none of the results came from it).
func observeSearch(search string, results int, nearest float64, measured bool) {
	if search == "" {
		return
	}
	metrics.RetrievalResults.WithLabelValues(search).Observe(float64(results))
	if measured {
		metrics.RetrievalNearestDistance.WithLabelValues(search).Observe(nearest)
	}
}

// searchChunks runs the hybrid chunk search, or the
// text-only search when queryVec is nil. The words of query - and of themes,
// the topics of the concept summaries that matched - are what the lexical half
// looks for in the chunk text. search names the search in the metrics (see
// observeSearch).
func (s *RetrievalService) searchChunks(ctx context.Context, search string, userID uuid.UUID, query string, themes []string, limit, perFile int, queryVec []float32) ([]SearchResult, error) {
	var res []SearchResult
	tsQuery := lexicalQuery(query, themes)

	if queryVec == nil {
		var rows []db.SearchTextChunksRow
		err := s.db.WithSearchSettings(ctx, func(q *db.Queries) (err error) {
			rows, err = q.SearchTextChunks(ctx, db.SearchTextChunksParams{
				UserID:     userID,
				TsQuery:    tsQuery,
				MatchCount: int32(limit),
			})
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "failed to search text chunks during fallback", slog.Any("error", err))
			return nil, fmt.Errorf("failed to search text chunks during fallback: %w", err)
		}
		for _, m := range rows {
			res = append(res, SearchResult{ID: m.ID, Content: m.Content, SourceType: "chunk", Score: m.Score, FileName: m.FileName, Place: ingest.PlaceOf(m.Metadata)})
		}
		observeSearch(search, len(res), 0, false)
		return res, nil
	}

	var rows []db.SearchHybridChunksRow
	err := s.db.WithSearchSettings(ctx, func(q *db.Queries) (err error) {
		rows, err = q.SearchHybridChunks(ctx, db.SearchHybridChunksParams{
			UserID:              userID,
			MatchCount:          int32(limit),
			PerFile:             int32(perFile),
			Embedding:           pgvector.NewVector(queryVec),
			VectorLimit:         db.SearchVectorCandidates,
			MaxDistance:         chunkMaxDistance,
			QueryCyrillic:       queryIsCyrillic(query),
			CrossLanguageMargin: chunkCrossLanguageMargin,
			TsQuery:             tsQuery,
		})
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to search hybrid chunks", slog.Any("error", err))
		return nil, fmt.Errorf("failed to search hybrid chunks: %w", err)
	}
	nearest, measured := 0.0, false
	for _, row := range rows {
		res = append(res, SearchResult{ID: row.ID, Content: row.Content, SourceType: "chunk", Score: row.Score, FileName: row.FileName, Place: ingest.PlaceOf(row.Metadata)})
		if row.VectorMatch && (!measured || row.Distance < nearest) {
			nearest, measured = row.Distance, true
		}
	}
	observeSearch(search, len(res), nearest, measured)
	return res, nil
}

// searchConcepts returns the concept-summary chunks closer to queryVec than
// maxDistance along with the themes recorded in their metadata. search names the
// search in the metrics (see observeSearch).
func (s *RetrievalService) searchConcepts(ctx context.Context, search string, userID uuid.UUID, queryVec []float32, maxDistance float64) ([]SearchResult, []string, error) {
	var rows []db.SearchConceptChunksRow
	err := s.db.WithSearchSettings(ctx, func(q *db.Queries) (err error) {
		rows, err = q.SearchConceptChunks(ctx, db.SearchConceptChunksParams{
			UserID:      userID,
			Embedding:   pgvector.NewVector(queryVec),
			VectorLimit: db.SearchVectorCandidates,
			MaxDistance: maxDistance,
			MatchCount:  conceptMatchCount,
		})
		return err
	})
	if err != nil {
		return nil, nil, err
	}

	var res []SearchResult
	var themes []string
	nearest := 0.0
	for i, row := range rows {
		if i == 0 || row.Distance < nearest {
			nearest = row.Distance
		}
		var meta struct {
			Themes []string `json:"themes"`
		}
		if err := json.Unmarshal(row.Metadata, &meta); err == nil {
			themes = append(themes, meta.Themes...)
		}
		res = append(res, SearchResult{
			ID:         row.ID,
			Content:    row.Content,
			SourceType: "concept",
			Score:      1.0 - row.Distance, // naive conversion
			Distance:   row.Distance,
			FileName:   row.FileName,
		})
	}
	observeSearch(search, len(res), nearest, len(rows) > 0)
	return res, themes, nil
}

func (s *RetrievalService) SearchAll(ctx context.Context, userID uuid.UUID, query string, limit int) ([]SearchResult, []SearchResult, error) {
	start := time.Now()
	defer func() {
		metrics.StageLatency.WithLabelValues("search_all").Observe(time.Since(start).Seconds())
	}()

	queryVec, err := s.embedQuery(ctx, query)
	if err != nil {
		return nil, nil, err
	}

	// Associative search: concept summaries are returned alongside the chunks
	// and their themes widen the text side of the chunk search.
	var concepts []SearchResult
	var themes []string
	if queryVec != nil {
		concepts, themes, err = s.searchConcepts(ctx, "", userID, queryVec, conceptMaxDistance)
		if err != nil {
			slog.WarnContext(ctx, "failed to search concept chunks", "error", err)
		}
	}

	var memories, chunks []SearchResult
	eg, childCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) {
		memories, err = s.searchMemories(childCtx, userID, query, limit, queryVec)
		return err
	})
	eg.Go(func() (err error) {
		chunks, err = s.searchChunks(childCtx, "", userID, query, themes, limit, DefaultPerFile, queryVec)
		return err
	})
	if err := eg.Wait(); err != nil {
		return nil, nil, err
	}

	return memories, mergeConcepts(concepts, chunks), nil
}

// mergeConcepts puts concept results ahead of chunks, dropping chunks that the
// concept search already returned.
func mergeConcepts(concepts, chunks []SearchResult) []SearchResult {
	if len(concepts) == 0 {
		return chunks
	}

	seen := make(map[uuid.UUID]struct{}, len(concepts))
	merged := make([]SearchResult, 0, len(concepts)+len(chunks))
	for _, c := range concepts {
		seen[c.ID] = struct{}{}
		merged = append(merged, c)
	}
	for _, c := range chunks {
		if _, dup := seen[c.ID]; !dup {
			merged = append(merged, c)
		}
	}
	return merged
}

// CosineSimilarity is the cosine of the angle between a and b; 0 when either has
// no length. The shorter of the two decides how many dimensions are compared.
func CosineSimilarity(a, b []float32) float32 {
	var dotProduct, normA, normB float32
	for i := 0; i < len(a) && i < len(b); i++ {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dotProduct / (float32(math.Sqrt(float64(normA))) * float32(math.Sqrt(float64(normB))))
}

// SearchForContext finds what the prompt of a turn holds besides the history: the memories for
// the message (earlier: the person's earlier messages in the conversation, the most recent first,
// used for a short message - see memory_query.go) and the concept summaries close to it.
func (s *RetrievalService) SearchForContext(ctx context.Context, userID uuid.UUID, query string, earlier []string, limit int) (memories []SearchResult, conceptChunks []SearchResult, err error) {
	start := time.Now()
	defer func() {
		metrics.StageLatency.WithLabelValues("search_for_context").Observe(time.Since(start).Seconds())
	}()

	queryVec, err := s.embedQuery(ctx, query)
	if err != nil {
		return nil, nil, err
	}

	if queryVec == nil {
		memories, err = s.searchMemories(ctx, userID, query, limit, nil)
		if err != nil {
			return nil, nil, err
		}
		return memories, nil, nil
	}

	eg, childCtx := errgroup.WithContext(ctx)
	eg.Go(func() (err error) {
		memories, err = s.memoriesInConversation(childCtx, userID, query, earlier, limit, queryVec)
		return err
	})
	eg.Go(func() error {
		var conceptErr error
		conceptChunks, _, conceptErr = s.searchConcepts(childCtx, metrics.RetrievalSearchContext, userID, queryVec, contextConceptMaxDistance)
		if conceptErr != nil {
			slog.WarnContext(ctx, "failed to search concept chunks", "error", conceptErr)
		}
		return nil
	})
	if err := eg.Wait(); err != nil {
		return nil, nil, err
	}

	return memories, conceptChunks, nil
}

// SearchRawChunks is the search behind the search_documents tool: the chunks of
// the books that answer a question. The concept summaries closest to the question
// lend their themes to the text half of the search (as in SearchAll), which is what
// finds an English book from a Bulgarian question: on eleven questions with a known
// answer it put a chunk of the right book into the first five results 9 times,
// against 6 times without the themes. The summaries themselves are not returned.
func (s *RetrievalService) SearchRawChunks(ctx context.Context, userID uuid.UUID, query string, limit int) ([]SearchResult, error) {
	return s.SearchRawPool(ctx, userID, query, limit, DefaultPerFile)
}

// DefaultPerFile is how many passages of one book an answer from the whole library has at most, when
// there are enough books.
const DefaultPerFile = 2

// SearchRawPool is SearchRawChunks with perFile passages of one book instead of DefaultPerFile: a wide
// pool for a reranker to choose from (P181).
func (s *RetrievalService) SearchRawPool(ctx context.Context, userID uuid.UUID, query string, limit, perFile int) ([]SearchResult, error) {
	start := time.Now()
	defer func() {
		metrics.StageLatency.WithLabelValues("search_raw_chunks").Observe(time.Since(start).Seconds())
	}()

	queryVec, err := s.embedQuery(ctx, query)
	if err != nil {
		return nil, err
	}

	var themes []string
	if queryVec != nil {
		// The themes only widen the search; without them it still works.
		if _, themes, err = s.searchConcepts(ctx, "", userID, queryVec, conceptMaxDistance); err != nil {
			slog.WarnContext(ctx, "failed to search concept chunks for themes", "error", err)
			themes = nil
		}
	}
	return s.searchChunks(ctx, metrics.RetrievalSearchChunks, userID, query, themes, limit, perFile, queryVec)
}

// queryIsCyrillic reports whether text is written mostly in Cyrillic, which is
// what the language-aware distance threshold compares the chunks against. Text
// without letters counts as Cyrillic (the language of the owner's questions).
func queryIsCyrillic(text string) bool {
	cyrillic, latin := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Cyrillic, r):
			cyrillic++
		case unicode.Is(unicode.Latin, r):
			latin++
		}
	}
	return cyrillic >= latin
}

func (s *RetrievalService) SearchMemories(ctx context.Context, userID uuid.UUID, query string, limit int) ([]SearchResult, error) {
	start := time.Now()
	defer func() {
		metrics.StageLatency.WithLabelValues("search_memories").Observe(time.Since(start).Seconds())
	}()

	queryVec, err := s.embedQuery(ctx, query)
	if err != nil {
		return nil, err
	}
	return s.searchMemories(ctx, userID, query, limit, queryVec)
}

func (s *RetrievalService) SearchChunks(ctx context.Context, userID uuid.UUID, query string, limit int) ([]SearchResult, error) {
	_, chunks, err := s.SearchAll(ctx, userID, query, limit)
	return chunks, err
}
