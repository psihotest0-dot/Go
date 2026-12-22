package places

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// diary has a day a line; what is asked for is on day 350.
func diary() []string {
	var out []string
	for i := 1; i <= 700; i++ {
		text := "ходих на работа, вечерта четох и си легнах навреме"
		if i == 350 {
			text = "купих телескоп от магазина за 240 евро"
		}
		out = append(out, fmt.Sprintf("Ден %d: %s.", i, text))
	}
	return out
}

type ranker struct {
	scores func(docs []string) []float64
	err    error
	query  string
}

func (r *ranker) Rerank(_ context.Context, query string, docs []string) ([]float64, error) {
	r.query = query
	if r.err != nil {
		return nil, r.err
	}
	return r.scores(docs), nil
}

func TestBlocksHoldEveryLineOnce(t *testing.T) {
	lines := diary()
	blocks := Blocks(lines)
	assert.Greater(t, len(blocks), 20)
	next := 1
	for _, b := range blocks {
		assert.Equal(t, next, b.From)
		assert.Equal(t, strings.Join(lines[b.From-1:b.To], "\n"), b.Text)
		assert.LessOrEqual(t, len([]rune(b.Text)), blockRunes)
		next = b.To + 1
	}
	assert.Equal(t, 701, next)

	long := Blocks(PageLines(strings.Repeat("дума ", 100_000)))
	assert.LessOrEqual(t, len(long), maxBlocks+maxBlocks/4, "a very long text has bigger blocks, not more of them")
}

func TestBlocksLeaveOutTheEmpty(t *testing.T) {
	assert.Empty(t, Blocks(nil))
	assert.Empty(t, Blocks([]string{"", "  ", ""}))
	assert.Len(t, Blocks([]string{strings.Repeat("а", 3000), "край"}), 2, "a long line is a block of its own")
}

func TestPageLines(t *testing.T) {
	lines := PageLines("Заглавие\n\n  \n" + strings.Repeat("дълъг абзац ", 400) + "\nкрай")
	assert.Equal(t, "Заглавие", lines[0])
	assert.Equal(t, "край", lines[len(lines)-1])
	assert.Greater(t, len(lines), 4, "a long paragraph is in pieces")
}

func TestLinesFindTheRareWords(t *testing.T) {
	assert.Equal(t, []int{349}, Lines(diary(), "пише кога съм купил телескоп и за колко пари"))
	assert.Empty(t, Lines(diary(), "кога съм ходил на работа"), "it is on every line")
	assert.Empty(t, Lines(diary(), "кога съм бил на зъболекар"))
	assert.Empty(t, Lines(diary(), "прочети го и ми кажи най-важното"))
	assert.Equal(t, []int{2}, Lines([]string{"котката е болна", "кучето лае", "котка и куче", "дъжд"}, "какво пише за котката и кучето?"), "the line with both")
	assert.Equal(t, []int{0, 2}, Lines([]string{"котката е болна", "купих хляб", "нова котка"}, "какво пише за котката?"))
}

func TestNearest(t *testing.T) {
	blocks := []Block{{1, 1, "първо"}, {2, 2, "за котката"}, {3, 3, "трето"}}
	r := &ranker{scores: func([]string) []float64 { return []float64{-3, -9, 2} }}

	order, ranked, err := Nearest(context.Background(), r, "какво пише за котката", blocks)
	require.NoError(t, err)
	assert.True(t, ranked)
	assert.Equal(t, []int{2, 0, 1}, order, "the reranker decides, a score below zero too")
	assert.Equal(t, "какво пише за котката", r.query)

	for name, bad := range map[string]Ranker{
		"none":   nil,
		"failed": &ranker{err: errors.New("down")},
		"short":  &ranker{scores: func([]string) []float64 { return []float64{1} }},
	} {
		order, ranked, err = Nearest(context.Background(), bad, "какво пише за котката", blocks)
		assert.False(t, ranked, name)
		assert.Equal(t, name != "none", err != nil, name)
		assert.Equal(t, []int{1}, order, "%s: the words", name)
	}
	order, _, _ = Nearest(context.Background(), nil, "за кучето", blocks)
	assert.Empty(t, order)
}

func TestSameWord(t *testing.T) {
	for _, p := range [][2]string{{"купил", "купих"}, {"кола", "колата"}, {"телескоп", "телескопа"}, {"котка", "котката"}, {"optimizer", "optimizers"}, {"2024", "2024"}} {
		assert.True(t, SameWord(p[0], p[1]), "%v", p)
		assert.True(t, SameWord(p[1], p[0]), "%v", p)
	}
	for _, p := range [][2]string{{"кола", "колело"}, {"2024", "2025"}, {"185", "1850"}, {"лято", "лекар"}, {"сол", "солидарност"}} {
		assert.False(t, SameWord(p[0], p[1]), "%v", p)
	}
}

func TestWords(t *testing.T) {
	assert.Equal(t, []string{"купил", "телескоп", "пари"}, Words("Във файла пише кога съм купил телескоп и за колко пари. Намери го."))
	assert.Equal(t, []string{"bleu", "8", "карти"}, Words("Какъв BLEU с 8 карти?"))
	for _, m := range []string{"Прочети я ти сега и ми кажи най-важното", "за какво е статията?", "обобщи страницата накратко", "What is this page about?", "вярно ли е това, което твърдят тук:", "Довечера смятам да чета това:"} {
		assert.Empty(t, Words(m), m)
	}
}
