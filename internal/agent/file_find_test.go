package agent

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
)

// diaryText is a file of 700 lines, too long for one reading.
func diaryText() string {
	var b strings.Builder
	for i := 1; i <= 700; i++ {
		text := "ходих на работа и вечерта четох"
		switch i {
		case 350:
			text = "купих телескоп от магазина за 240 евро"
		case 500:
			text = "гледах Сатурн, пръстените се виждат"
		}
		fmt.Fprintf(&b, "Ден %d: %s.\n", i, text)
	}
	return b.String()
}

func TestReadFileFindsThePlace(t *testing.T) {
	e, store := newFilesToolEnv(t)
	_, err := store.Create(e.userID, "дневник.md", diaryText())
	require.NoError(t, err)
	_, err = store.Create(e.userID, "малък.md", "ключът е у Петър")
	require.NoError(t, err)
	ctx, turn := e.turn("s")
	ctx, way := passport.Start(ctx)
	find := func(name, what string) map[string]interface{} {
		t.Helper()
		res, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": name, "find": what})
		require.NoError(t, err)
		return res
	}
	contents := func(res map[string]interface{}) string {
		var out []string
		for _, p := range res["parts"].([]map[string]interface{}) {
			out = append(out, p["content"].(string))
			assert.LessOrEqual(t, p["start_line"].(int), p["end_line"].(int))
		}
		return strings.Join(out, "\n")
	}

	// The words, without a reranker.
	res := find("дневник.md", "кога съм купил телескоп и за колко пари")
	assert.Equal(t, "success", res["status"])
	assert.Equal(t, 1, res["total_lines_found"])
	assert.Equal(t, []map[string]interface{}{{"line": 350, "text": "Ден 350: купих телескоп от магазина за 240 евро."}}, res["lines_with_the_words"])
	assert.Contains(t, contents(res), "240 евро")
	assert.Contains(t, contents(res), "Ден 349:", "with what is around it")
	assert.NotContains(t, contents(res), "Ден 1:", "only the parts: he knows his own file")
	assert.Equal(t, "file", way.Steps()[passport.StepPlaces].What)
	assert.Contains(t, res["message"], "NOT the whole file")
	assert.True(t, turn.has(sourceUserFiles))
	assert.LessOrEqual(t, len(contents(res)), 2*maxFilePartsBytes)

	res = find("дневник.md", "кога съм ходил на зъболекар")
	assert.Empty(t, res["parts"])
	assert.Contains(t, res["message"], "No line of the file has these words")

	// The reranker knows that a planet with rings is Saturn; the line with the word stays.
	e.reg.WithPlaceRank(&markRanker{mark: "Сатурн"})
	res = find("дневник.md", "видях ли планета с пръстен след като купих телескоп")
	assert.Contains(t, contents(res), "Сатурн")
	assert.Contains(t, contents(res), "240 евро")
	assert.LessOrEqual(t, len(res["parts"].([]map[string]interface{})), maxFileParts)

	// Every part fits the question: no more than maxFileParts of them.
	_, err = store.Create(e.userID, "log.txt", strings.Repeat("rings of ice\n", 4000))
	require.NoError(t, err)
	e.reg.WithPlaceRank(&markRanker{mark: "rings"})
	assert.LessOrEqual(t, len(contents(find("log.txt", "rings"))), maxFileParts*900)

	// The model's server is down: the words.
	e.reg.WithPlaceRank(&markRanker{err: errors.New("down")})
	assert.Contains(t, contents(find("дневник.md", "телескоп")), "240 евро")

	// Read on from a line: the words still in the call do not bring the same parts again.
	for _, start := range []float64{400, -3} {
		more, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "дневник.md", "find": "телескоп", "start_line": start})
		require.NoError(t, err)
		assert.NotContains(t, more, "parts")
		assert.NotContains(t, more["content"], "240 евро")
	}
	again, err := e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "дневник.md", "find": "телескоп", "start_line": 1.0})
	require.NoError(t, err)
	assert.Contains(t, contents(again), "240 евро", "the default line of the model is no wish")

	// A short file is read whole.
	res = find("малък.md", "ключ")
	assert.Equal(t, "ключът е у Петър", res["content"])
	assert.NotContains(t, res, "parts")
	res = find("няма.md", "ключ")
	assert.Equal(t, statusNotFound, res["status"])
	_, err = e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "../a.md", "find": "x"})
	require.Error(t, err)
}
