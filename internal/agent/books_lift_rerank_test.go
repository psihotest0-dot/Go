package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/retrieval"
)

// fakeReranker scores each document by the first word of score it contains (the order of score
// from high to low); anything else scores 0.
type fakeReranker struct {
	score    []string
	err      error
	short    bool
	query    string
	docs     []string
	deadline time.Duration
}

func (f *fakeReranker) Rerank(ctx context.Context, query string, docs []string) ([]float64, error) {
	f.query, f.docs = query, docs
	if d, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(d)
	}
	if f.err != nil {
		return nil, f.err
	}
	out := make([]float64, len(docs))
	for i, d := range docs {
		for rank, w := range f.score {
			if strings.Contains(d, w) {
				out[i] = float64(len(f.score) - rank)
				break
			}
		}
	}
	if f.short {
		out = out[1:]
	}
	return out, nil
}

// rerankCount is the counter of the rerankings for event.
func rerankCount(t *testing.T, event string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != "books_lift_rerank_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "event" && l.GetValue() == event {
					return m.GetCounter().GetValue()
				}
			}
		}
	}
	t.Fatalf("no counter for %q", event)
	return 0
}

// The pool is every passage of both searches once, the English first, only of the sections.
func TestLiftPoolTakesEachPassageOnceOfTheSections(t *testing.T) {
	shared := liftResult("b.pdf", "shared")
	en := []retrieval.SearchResult{liftResult("a.pdf", "en1"), shared, liftResult("novel.epub", "en3")}
	bg := []retrieval.SearchResult{shared, liftResult("c.pdf", "bg2")}
	category := map[string]string{"a.pdf": "medicine", "b.pdf": "medicine", "c.pdf": "medicine", "novel.epub": "literature"}

	assert.Equal(t, []string{"a.pdf:en1", "b.pdf:shared", "c.pdf:bg2"}, liftFiles(liftPool(en, bg, []string{"medicine"}, category)))
	assert.Equal(t, []string{"a.pdf:en1", "b.pdf:shared", "novel.epub:en3", "c.pdf:bg2"}, liftFiles(liftPool(en, bg, nil, category)), "without sections every book")
	assert.Empty(t, liftPool(nil, nil, nil, nil))
}

// By score, highest first; two of a book at most; three in all; a tie keeps the order of the pool.
func TestPickRankedTakesTheBestTwoOfABook(t *testing.T) {
	pool := []retrieval.SearchResult{liftResult("a.pdf", "1"), liftResult("a.pdf", "2"), liftResult("a.pdf", "3"), liftResult("b.pdf", "4"), liftResult("c.pdf", "5")}

	assert.Equal(t, []string{"a.pdf:3", "a.pdf:2", "c.pdf:5"}, liftFiles(pickRanked(pool, []float64{7, 8, 9, 1, 2})))
	assert.Equal(t, []string{"a.pdf:1", "a.pdf:2", "b.pdf:4"}, liftFiles(pickRanked(pool, []float64{0, 0, 0, 0, 0})), "a tie: the order of the pool")
	assert.Equal(t, []string{"b.pdf:4"}, liftFiles(pickRanked(pool[3:4], []float64{-3})), "fewer than three")

	// a tie among as many passages as a search gives (en 20 + bg 20): still the order of the pool
	var many []retrieval.SearchResult
	scores := make([]float64, 40)
	for i := range 40 {
		many = append(many, liftResult(fmt.Sprintf("book%02d.pdf", i), "x"))
		scores[i] = float64(i % 2)
	}
	assert.Equal(t, []string{"book01.pdf:x", "book03.pdf:x", "book05.pdf:x"}, liftFiles(pickRanked(many, scores)))
}

// The reranker reads the name of the book with the passage, without the extension.
func TestRerankDocumentNamesTheBook(t *testing.T) {
	assert.Equal(t, "Книга: Смелостта да не те харесват - Кишими\nтекст", rerankDocument(liftResult("Смелостта да не те харесват - Кишими.pdf", "текст")))
	assert.Equal(t, "Книга: notes\nтекст", rerankDocument(liftResult("notes", "текст")))
}

func TestLiftPassagesByTheReranker(t *testing.T) {
	en := []retrieval.SearchResult{liftResult("a.pdf", "first"), liftResult("b.pdf", "second")}
	bg := []retrieval.SearchResult{liftResult("c.pdf", "third"), liftResult("d.pdf", "fourth")}
	long := strings.Repeat("я", booksLiftRerankQueryRunes+100)
	r := &fakeReranker{score: []string{"fourth", "second", "third"}}
	o := (&Orchestrator{}).WithBooksLiftRerank(r)
	before := rerankCount(t, booksRerankDone)

	got := o.liftPassages(context.Background(), long, en, bg, nil, nil)

	assert.Equal(t, []string{"d.pdf:fourth", "b.pdf:second", "c.pdf:third"}, liftFiles(got))
	assert.Equal(t, []string{"Книга: a\nfirst", "Книга: b\nsecond", "Книга: c\nthird", "Книга: d\nfourth"}, r.docs)
	assert.LessOrEqual(t, len([]rune(r.query)), booksLiftRerankQueryRunes+1, "his message, cut")
	assert.True(t, strings.HasPrefix(r.query, "яяя"))
	assert.Positive(t, r.deadline)
	assert.LessOrEqual(t, r.deadline, booksLiftRerankTimeout, "the books never wait long on it")
	assert.Equal(t, before+1, rerankCount(t, booksRerankDone))
}

// Without a reranker, or when it fails, the order of the search, as before; nothing of the
// sections asks it nothing.
func TestLiftPassagesKeepTheOrderOfTheSearchWithoutTheReranker(t *testing.T) {
	en := []retrieval.SearchResult{liftResult("a.pdf", "first"), liftResult("b.pdf", "second")}
	bg := []retrieval.SearchResult{liftResult("c.pdf", "third"), liftResult("d.pdf", "fourth")}
	want := liftFiles(pickLiftPassages(en, bg, nil, nil))

	assert.Equal(t, want, liftFiles((&Orchestrator{}).liftPassages(context.Background(), "x", en, bg, nil, nil)), "no reranker")

	for name, r := range map[string]*fakeReranker{
		"it fails":             {err: errors.New("model_load_error")},
		"a score is missing":   {score: []string{"fourth"}, short: true},
		"it is slower than 2s": {err: context.DeadlineExceeded},
	} {
		t.Run(name, func(t *testing.T) {
			before := rerankCount(t, booksRerankFailed)

			got := (&Orchestrator{}).WithBooksLiftRerank(r).liftPassages(context.Background(), "x", en, bg, nil, nil)

			assert.Equal(t, want, liftFiles(got))
			assert.Equal(t, before+1, rerankCount(t, booksRerankFailed))
		})
	}

	r := &fakeReranker{score: []string{"first"}}
	got := (&Orchestrator{}).WithBooksLiftRerank(r).liftPassages(context.Background(), "x", en, bg, []string{"history"}, map[string]string{"a.pdf": "medicine"})
	assert.Empty(t, got)
	assert.Nil(t, r.docs, "no passage of the sections: the reranker is not asked")
}

// A whole turn: the reranker chooses the three passages next to his message, of the sections.
func TestTheRerankerChoosesThePassagesNextToHisMessage(t *testing.T) {
	e := newAttachmentEnv(t)
	for _, b := range []struct{ name, text string }{
		{"Medline_A.md", "Chronic sinusitis: saline rinses help the nose."},
		{"Medline_B.md", "Chronic sinusitis lasts more than 12 weeks."},
		{"Medline_C.md", "Chronic sinusitis may need a CT scan of the sinuses."},
		{"Medline_D.md", "Chronic sinusitis is not the same as a cold."},
	} {
		e.seedBook(t, b.name, "medicine", b.text)
	}
	e.seedBook(t, "Novel.epub", "literature", "Chronic sinusitis troubled the old captain.")
	model := liftModel(t, booksLiftDecision{Kind: "health", Sections: []string{"medicine"}, BG: "хроничен синузит", EN: "chronic sinusitis"})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Дръж се.")}
	r := &fakeReranker{score: []string{"CT scan", "12 weeks", "saline"}}
	o := orchestratorWith(t, e, model).WithBooksLift().WithBooksLiftRerank(r)
	const message = "Докторът мисли, че имам хроничен синузит, прати ме на скенер"

	out := liftChat(t, o, e, "rerank1", message)

	assert.Contains(t, out, "Дръж се.")
	assert.Equal(t, message, r.query)
	require.Len(t, r.docs, 4, "the passages of the section, the novel left out")
	for _, d := range r.docs {
		assert.True(t, strings.HasPrefix(d, "Книга: Medline_"), d)
	}
	note := liftLastUser(t, model)
	ct, weeks, saline := strings.Index(note, "CT scan"), strings.Index(note, "12 weeks"), strings.Index(note, "saline")
	require.True(t, ct > 0 && weeks > 0 && saline > 0, note)
	assert.Less(t, ct, weeks, "by the score of the reranker")
	assert.Less(t, weeks, saline)
	assert.NotContains(t, note, "not the same as a cold", "the lowest score is left out")
	assert.NotContains(t, note, "Medline", "P159: no title next to the message")
}
