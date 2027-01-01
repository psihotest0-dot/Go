package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/agent/places"
)

// markRanker puts the documents that hold mark first.
type markRanker struct {
	mark  string
	err   error
	calls int
}

func (r *markRanker) Rerank(_ context.Context, _ string, docs []string) ([]float64, error) {
	r.calls++
	if r.err != nil {
		return nil, r.err
	}
	out := make([]float64, len(docs))
	for i, d := range docs {
		out[i] = -5
		if strings.Contains(d, r.mark) {
			out[i] = 1
		}
	}
	return out, nil
}

// longArticle has 200 paragraphs; what is asked for is in the 120th, in English.
func longArticle() string {
	var b strings.Builder
	b.WriteString("Attention\n")
	for i := 1; i <= 200; i++ {
		text := strings.Repeat("filler of the article ", 12)
		if i == 120 {
			text = "Training took 3.5 days on 8 P100 GPUs, \"the base model\" twelve hours. " + text
		}
		fmt.Fprintf(&b, "Paragraph %d. %s\n", i, text)
	}
	b.WriteString("Copyright of the last line")
	return b.String()
}

func fetchedPage(t *testing.T, o *Orchestrator, message string, budget int) (string, *passport.Way) {
	t.Helper()
	ctx, _ := withTurn(WithCurrentQuery(context.Background(), message), "s")
	ctx, way := passport.Start(ctx)
	out := o.executeToolCalls(ctx, []openai.ToolCall{givenCall(0, "web_fetch", map[string]interface{}{"url": pageOne})}, budget)
	require.Len(t, out, 1)
	assert.LessOrEqual(t, estimateTokens(out[0].Content), budget)
	return out[0].Content, way
}

func TestALongPageShowsWhatIsAskedAbout(t *testing.T) {
	page := map[string]interface{}{"source": "web", "notice": "n", "result": map[string]interface{}{"title": "Attention", "content": longArticle()}}
	o := newGenerateOrchestrator(say("x"), &fakeToolRegistry{result: page})
	r := &markRanker{mark: "3.5 days"}
	o.WithPlaceRank(r)

	got, way := fetchedPage(t, o, "Колко време е отнело обучението? "+pageOne, 4000)
	assert.Contains(t, got, "Training took 3.5 days")
	assert.Contains(t, got, "Paragraph 1.", "the beginning stays")
	assert.Contains(t, got, "Paragraph 119.", "with what is around it")
	assert.Contains(t, got, "Paragraph 123.")
	assert.Contains(t, got, `\n[…]\n`)
	assert.True(t, strings.HasSuffix(got, pagePartsNote))
	assert.True(t, isJSONObject(strings.TrimSuffix(got, pagePartsNote)), "the result is whole")
	assert.Contains(t, got, `"title":"Attention"`)
	assert.Greater(t, estimateTokens(got), 3300, "the room is used")
	assert.Equal(t, passport.Used, way.Steps()[passport.StepPlaces].State)

	got, _ = fetchedPage(t, o, "А какво пише в последния раздел на страницата?", 4000)
	assert.Contains(t, got, "Copyright of the last line")
	assert.Contains(t, got, "Paragraph 1.")
	assert.Contains(t, got, "Paragraph 170.", "most of the room is for the end")
	assert.NotContains(t, got, "Paragraph 20.")
	assert.NotContains(t, got, "Training took")
	assert.True(t, strings.HasSuffix(got, pageEndNote))
	assert.Equal(t, 1, r.calls, "the end needs no ranking")

	// All of it: the beginning, as before.
	got, _ = fetchedPage(t, o, "Прочети я ти сега и ми кажи най-важното", 4000)
	assert.True(t, strings.HasSuffix(got, pageCutNote))
	assert.Equal(t, 1, r.calls)

	// A page that fits is given whole.
	got, _ = fetchedPage(t, o, "Колко време е отнело обучението?", 100_000)
	assert.NotContains(t, got, "[…]")
	assert.Equal(t, 1, r.calls)
}

func TestWithoutTheRerankerTheWordsFindThePlace(t *testing.T) {
	page := map[string]interface{}{"result": map[string]interface{}{"content": longArticle()}}
	for name, r := range map[string]places.Ranker{"none": nil, "down": &markRanker{err: errors.New("down")}} {
		o := newGenerateOrchestrator(say("x"), &fakeToolRegistry{result: page})
		o.placeRank = r

		got, way := fetchedPage(t, o, "На колко P100 GPUs е обучен?", 4000)
		assert.Contains(t, got, "Training took 3.5 days", name)
		if r != nil {
			assert.Equal(t, passport.Failed, way.Steps()[passport.StepPlaces].State)
		}
		got, _ = fetchedPage(t, o, "Кой е измислил телефона?", 4000)
		assert.True(t, strings.HasSuffix(got, pageCutNote), "%s: nothing tells where, so the beginning", name)
	}
}

func TestAPageOfAnotherShapeIsCutAsBefore(t *testing.T) {
	o := newGenerateOrchestrator(say("x"), &fakeToolRegistry{result: "text"})
	o.WithPlaceRank(&markRanker{mark: "x"})
	ctx := WithCurrentQuery(context.Background(), "Колко време е отнело обучението?")
	for _, res := range []interface{}{nil, "text", map[string]interface{}{}, map[string]interface{}{"result": "text"}, map[string]interface{}{"result": map[string]interface{}{"title": "t"}}} {
		_, _, ok := o.fitPage(ctx, res, 4000)
		assert.False(t, ok, "%v", res)
	}
	_, _, ok := o.fitPage(ctx, map[string]interface{}{"result": map[string]interface{}{"content": longArticle()}}, 100)
	assert.False(t, ok, "no room for anything")
}

func TestJoinBlocksShowsTheGaps(t *testing.T) {
	b := []places.Block{{Text: "а"}, {Text: "б"}, {Text: "в"}, {Text: "г"}, {Text: "д"}}
	assert.Equal(t, "а\nб\n[…]\nг\n[…]", joinBlocks(b, []int{0, 1, 3}))
	assert.Equal(t, "[…]\nг\nд", joinBlocks(b, []int{3, 4}))
	assert.Equal(t, "а\nб\nв\nг\nд", joinBlocks(b, []int{0, 1, 2, 3, 4}))
	assert.Empty(t, joinBlocks(b, nil))
}

