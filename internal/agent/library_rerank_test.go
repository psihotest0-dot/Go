package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/metrics"
)

// pooled is a pool of passages: "book text", the best one of the search first.
func pooled(passages ...string) []retrieval.SearchResult {
	out := make([]retrieval.SearchResult, len(passages))
	for i, s := range passages {
		book, text, _ := strings.Cut(s, " ")
		out[i] = retrieval.SearchResult{ID: uuid.New(), FileName: book, Content: text, Score: 1 - float64(i)/100}
	}
	return out
}

func texts(rs []retrieval.SearchResult) []string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Content)
	}
	return out
}

// The order of the model, not of the search; what it scores the same stays in the order of the search.
func TestTheModelChoosesThePassagesOfTheLibrary(t *testing.T) {
	pool := pooled("a.pdf първи", "a.pdf втори", "b.pdf трети", "b.pdf четвърти", "c.pdf пети")
	rank := &fakeReranker{score: []string{"пети", "втори"}}
	r := (&DefaultToolRegistry{}).WithLibraryRerank(rank)
	done := counterValue(t, metrics.LibraryRerank.WithLabelValues(libraryRerankDone))
	ctx, way := passport.Start(context.Background())

	got := r.bestPassages(ctx, strings.Repeat("в", 700), pool, retrieval.BookNames{}, 4, false)
	assert.Equal(t, []string{"пети", "втори", "първи", "трети"}, texts(got))
	assert.InDelta(t, 1, counterValue(t, metrics.LibraryRerank.WithLabelValues(libraryRerankDone))-done, 0)
	assert.Equal(t, passport.Used, way.Steps()[passport.StepLibraryRerank].State)
	assert.Equal(t, len(pool), way.Steps()[passport.StepLibraryRerank].N)
	// It reads the name of the book with the passage, and a question that is not too long.
	assert.Equal(t, "Книга: a.pdf\nпърви", rank.docs[0])
	assert.Len(t, []rune(rank.query), libraryRerankQueryRunes)
	assert.LessOrEqual(t, rank.deadline, libraryRerankTimeout)
	assert.Positive(t, rank.deadline)

	// It chooses from many more than are read, also of one book; without it the search gives what is read.
	size, perBook := r.poolSize(8)
	assert.Equal(t, []int{libraryRerankPool, libraryRerankPerBook}, []int{size, perBook})
	size, perBook = (&DefaultToolRegistry{}).poolSize(8)
	assert.Equal(t, []int{8, retrieval.DefaultPerFile}, []int{size, perBook})

	// One passage needs no order, and without the model the order is that of the search.
	rank.docs = nil
	assert.Len(t, r.bestPassages(ctx, "в", pool[:1], retrieval.BookNames{}, 4, false), 1)
	assert.Nil(t, rank.docs)
	assert.Equal(t, []string{"първи", "втори"}, texts((&DefaultToolRegistry{}).bestPassages(ctx, "в", pool, retrieval.BookNames{}, 2, false)))
}

// fixedScores are the scores of the passages in their order.
type fixedScores []float64

func (f fixedScores) Rerank(context.Context, string, []string) ([]float64, error) { return f, nil }

// The check whether the books have anything on the subject (books_miss.go) hears of the best score, not of
// the first or the last.
func TestTheBestScoreIsHeardByTheCheckOfTheBooks(t *testing.T) {
	pool := pooled("a.pdf първи", "a.pdf втори", "b.pdf трети")
	for name, c := range map[string]struct {
		rank passageReranker
		sure bool
	}{
		"sure of the second": {fixedScores{-4, 1, -2}, true},
		"sure of none":       {fixedScores{-4, -1, -2}, false},
		"failed":             {&fakeReranker{err: errors.New("down")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, turn := withTurn(context.Background(), "s")
			turn.watchBookSearch()
			(&DefaultToolRegistry{}).WithLibraryRerank(c.rank).bestPassages(ctx, "в", pool, retrieval.BookNames{}, 2, false)
			assert.Equal(t, c.sure, turn.sureOfBooks())
		})
	}
}

// A subject is answered from more than one book when there is one; inside a book all are of it.
func TestAFewPassagesOfEachBook(t *testing.T) {
	var many []string
	for i := range 10 {
		many = append(many, fmt.Sprintf("a.pdf a%d", i))
	}
	pool := pooled(append(many, "b.pdf b0", "b.pdf b1", "c.pdf c0", "c.pdf c1", "c.pdf c2")...)
	r := (&DefaultToolRegistry{}).WithLibraryRerank(&fakeReranker{})
	assert.Equal(t, []string{"a0", "a1", "a2", "a3", "b0", "b1", "c0", "c1"}, texts(r.bestPassages(context.Background(), "в", pool, retrieval.BookNames{}, 8, false)))
	assert.Equal(t, []string{"a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7"}, texts(r.bestPassages(context.Background(), "в", pool, retrieval.BookNames{}, 8, true)))
	// Where the other books have too few, the rest is of the first one.
	assert.Equal(t, []string{"a0", "a1", "a2", "a3", "b0", "a4", "a5", "a6"}, texts(r.bestPassages(context.Background(), "в", pool[:11], retrieval.BookNames{}, 8, false)))
	assert.Equal(t, []string{"a0", "a1", "a2"}, texts(fewOfEach(pool[:3], 2, 8)))
}

// A foreword gives way to the text of a book that surely answers, not to one that may not, and not when the
// question is about a book or a person.
func TestAForewordGivesWayToTheText(t *testing.T) {
	pool := pooled("a.pdf предговор", "a.pdf текст", "b.pdf друг", "c.pdf слаб")
	pool[0].Place.Kind = ingest.KindFront
	for name, c := range map[string]struct {
		query   string
		scores  fixedScores
		oneBook bool
		want    []string
	}{
		"the text answers":        {"спокойствие на ума", fixedScores{4, 1, 2, -3}, false, []string{"друг", "текст", "предговор", "слаб"}},
		"only the foreword does":  {"спокойствие на ума", fixedScores{4, -1, -2, -3}, false, []string{"предговор", "текст", "друг", "слаб"}},
		"it is the better of two": {"спокойствие на ума", fixedScores{-1, -2, -3, -4}, false, []string{"предговор", "текст", "друг", "слаб"}},
		"about a person":          {"Кой е Марк Аврелий", fixedScores{4, 1, 2, -3}, false, []string{"предговор", "друг", "текст", "слаб"}},
		"about the author":        {"author of the Meditations", fixedScores{4, 1, 2, -3}, false, []string{"предговор", "друг", "текст", "слаб"}},
		"inside the book":         {"спокойствие на ума", fixedScores{4, 1, 2, -3}, true, []string{"предговор", "друг", "текст", "слаб"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := (&DefaultToolRegistry{}).WithLibraryRerank(c.scores)
			assert.Equal(t, c.want, texts(r.bestPassages(context.Background(), c.query, pool, retrieval.BookNames{}, 8, c.oneBook)))
		})
	}
}

// A table of contents, an index and the page of the publisher hold the words of the question and no answer
// (P181): they are not chosen, unless the search is inside the book or there is nothing else. The model
// reads the chapter with the passage.
func TestAListOfTheContentsIsNoAnswer(t *testing.T) {
	pool := pooled("a.pdf съдържание", "a.pdf показалец", "a.pdf предговор", "b.pdf издател", "b.pdf текст")
	for i, kind := range []string{ingest.KindContents, ingest.KindIndex, ingest.KindFront, ingest.KindImprint, ""} {
		pool[i].Place.Kind = kind
	}
	pool[4].Place.Chapter = "Глава 2. Лозите"
	rank := &fakeReranker{}
	r := (&DefaultToolRegistry{}).WithLibraryRerank(rank)
	ctx := context.Background()
	assert.Equal(t, []string{"текст", "предговор"}, texts(r.bestPassages(ctx, "в", pool, retrieval.BookNames{}, 8, false)))
	assert.Equal(t, []string{"Книга: a.pdf\nпредговор", "Книга: b.pdf\nГлава: Глава 2. Лозите\nтекст"}, rank.docs)
	assert.Len(t, r.bestPassages(ctx, "в", pool, retrieval.BookNames{}, 8, true), 5, "a question about the contents of a book")
	assert.Len(t, r.bestPassages(ctx, "в", pool[:2], retrieval.BookNames{}, 8, false), 2)

	// Nor do they come next to a message or into an explanation.
	assert.Equal(t, []string{"предговор", "текст"}, texts((&Orchestrator{}).liftPassages(ctx, "в", pool, nil, nil, nil)))

	// A list of literature has no mark of its own: it is told from its words, whatever chapter it stands under.
	pool = pooled("a.pdf Smith, J. A. (2008). Sleep and memory. Journal of Sleep, 12, 31-40. https://doi.org/10.1/x Cook, J. M. (2001). Sleep. Wiley.", "b.pdf текст")
	pool[0].Place.Chapter = "Глава 3. Сънят"
	assert.Equal(t, []string{"текст"}, texts(r.bestPassages(ctx, "в", pool, retrieval.BookNames{}, 8, false)))
	assert.Equal(t, []string{"текст"}, texts((&Orchestrator{}).liftPassages(ctx, "в", pool, nil, nil, nil)))
	assert.Len(t, r.bestPassages(ctx, "в", pool, retrieval.BookNames{}, 8, true), 2, "a question inside the book may be about its literature")
}

// Without an answer of the model the passages are those of the search alone: two of a book.
func TestTheOrderOfTheSearchStaysWhenTheModelFails(t *testing.T) {
	pool := pooled("a.pdf първи", "a.pdf втори", "a.pdf трети", "b.pdf четвърти")
	for name, rank := range map[string]*fakeReranker{"down": {err: errors.New("down")}, "short": {short: true}} {
		t.Run(name, func(t *testing.T) {
			failed := counterValue(t, metrics.LibraryRerank.WithLabelValues(libraryRerankFailed))
			r := (&DefaultToolRegistry{}).WithLibraryRerank(rank)
			ctx, way := passport.Start(context.Background())
			assert.Equal(t, []string{"първи", "втори", "четвърти"}, texts(r.bestPassages(ctx, "в", pool, retrieval.BookNames{}, 3, false)))
			assert.Equal(t, []string{"първи", "втори", "трети"}, texts(r.bestPassages(context.Background(), "в", pool, retrieval.BookNames{}, 3, true)))
			assert.Equal(t, passport.Failed, way.Steps()[passport.StepLibraryRerank].State)
			assert.InDelta(t, 2, counterValue(t, metrics.LibraryRerank.WithLabelValues(libraryRerankFailed))-failed, 0)
		})
	}
}

// The whole way: the search gives a wide pool with more than two passages of a book, and the answer is
// written from the ones the model chose. In a file that the message names all the passages are of it.
func TestSearchDocumentsGivesThePassagesTheModelChose(t *testing.T) {
	e := newToolEnv(t)
	const question = "как се грижим за лозите"
	scopeLibrary(t, e, question)
	ctx, turn := e.turn("s")
	ctx = WithCurrentQuery(ctx, question)
	rank := &fakeReranker{score: []string{question + " 5", question + " 4", question + " 3"}}
	e.reg.WithLibraryRerank(rank)

	res, err := e.reg.ExecuteTool(ctx, "search_documents", map[string]interface{}{"query": question, "query_en": "how to look after vines", "limit": 3.0})
	require.NoError(t, err)
	var got []string
	for _, p := range resultMap(t, res)["results"].([]map[string]interface{}) {
		got = append(got, p["content"].(string))
	}
	assert.Equal(t, []string{question + " 5", question + " 4", question + " 3"}, got)
	assert.Len(t, turn.foundSources(), 3)
	assert.GreaterOrEqual(t, len(rank.docs), 6, "all six passages of the book were in the pool")

	ctx, _ = e.turn("s2")
	ctx = WithCurrentQuery(ctx, "какво пише във файла CLBSV2")
	rank.score = []string{"пет", "три"}
	res, err = e.reg.ExecuteTool(ctx, "search_documents", map[string]interface{}{"query": "какво пише във файла CLBSV2"})
	require.NoError(t, err)
	results := resultMap(t, res)["results"].([]map[string]interface{})
	require.Len(t, results, 5)
	assert.Equal(t, "clbs фаза пет", results[0]["content"])
	assert.Equal(t, "clbs фаза три", results[1]["content"])
}
