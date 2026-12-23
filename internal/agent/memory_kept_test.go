package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// factModel answers how a new fact stands to a kept memory: by the memory's text, "both" for any other.
type factModel struct {
	llm.MockLLM
	mu     sync.Mutex
	says   map[string]string
	asked  []string
	broken bool
}

func (m *factModel) ChatWithJSONSchema(_ context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept, _, _ := strings.Cut(strings.TrimPrefix(req.Messages[1].Content, "OLD: "), "\nNEW: ")
	m.asked = append(m.asked, kept)
	if m.broken {
		return openai.ChatCompletionResponse{}, errors.New("the model is away")
	}
	relation := m.says[kept]
	if relation == "" {
		relation = "both"
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: fmt.Sprintf(`{"relation": %q}`, relation)}}}}, nil
}

func (e *forgetEnv) compareWith(t *testing.T, says map[string]string) *factModel {
	t.Helper()
	model := &factModel{says: says}
	registry, ok := e.o.tools.(*DefaultToolRegistry)
	require.True(t, ok)
	registry.WithFactModel(model)
	return model
}

func (e *forgetEnv) lastAnswer(t *testing.T) string {
	t.Helper()
	var content string
	require.NoError(t, e.db.SqlDB.QueryRow(`SELECT content FROM messages WHERE user_id = $1 AND role = 'assistant' ORDER BY created_at DESC, id DESC LIMIT 1`, e.userID).Scan(&content))
	return content
}

// lastResult is what the last tool call gave the model.
func (e *forgetEnv) lastResult() string {
	messages := e.chat.Requests[len(e.chat.Requests)-1].Messages
	return messages[len(messages)-1].Content
}

// "Запомни, че обичам боб" next to "обича месо с боб" was a second memory of it, 9 times of 12, and "вече не
// обичам боб" left both in force (P190, 2026-12-23).
func TestWhatIsRememberedAlreadyIsNotSavedTwice(t *testing.T) {
	e := newForgetEnv(t, "Ивайло живее в Русе.", "Ивайло обича месо с боб.")
	model := e.compareWith(t, map[string]string{"Ивайло обича месо с боб.": "same"})

	e.saves(t, "Запомни, че обичам боб", "Ивайло обича боб.", "Това го знам.")
	assert.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло обича месо с боб."}, e.memories(t))
	assert.Contains(t, e.lastResult(), "Memory already exists")
	assert.Contains(t, e.lastResult(), "Ивайло обича месо с боб.", "the model is told what is kept")
	assert.Len(t, model.asked, 2)

	// "И че …" goes on with the one he spoke of, though it is no new row.
	model.says = nil
	e.saves(t, "И че мразя леща", "Ивайло мрази леща.", "Добре.")
	assert.Contains(t, e.chat.Requests[2].Messages[len(e.chat.Requests[2].Messages)-1].Content, memoryFollowNoteStart+"Ивайло обича месо с боб.“")
	assert.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло обича месо с боб.", "Ивайло мрази леща."}, e.memories(t))
}

func TestWhatIsNotTrueAnyMoreGoes(t *testing.T) {
	const peas, town = "Ивайло обича боб", "Ивайло живее в Русе."
	e := newForgetEnv(t, town, peas+".")
	e.compareWith(t, map[string]string{peas + ".": "contradicts"})

	e.saves(t, "Запомни, че вече не обичам боб", "Ивайло вече не обича боб.", "Разбрах.")
	assert.ElementsMatch(t, []string{town, "Ивайло вече не обича боб."}, e.memories(t))
	assert.Contains(t, e.lastResult(), "Removed, since it is not true any more: „"+peas+"“.")
	assert.Contains(t, e.lastAnswer(t), "ℹ️ Вече не помня, че „"+peas+"“. Ако и това е вярно, кажи ми пак да го запомня.", "he sees what went")

	e.saves(t, "Запомни, че имам куче", "Ивайло има куче.", "Добре.")
	assert.NotContains(t, e.lastAnswer(t), "Вече не помня")
}

// What she saves of her own, or after a page, takes nothing away: it may be a guess, or the words of the page.
func TestOnlyHisOwnWordsRemoveAMemory(t *testing.T) {
	const town = "Ивайло живее в Русе."
	e := newForgetEnv(t, town)
	e.compareWith(t, map[string]string{town: "contradicts"})
	e.saves(t, "Този уикенд съм във Варна", "Ивайло живее във Варна.", "Хубаво.")
	assert.ElementsMatch(t, []string{town, "Ивайло живее във Варна."}, e.memories(t))
	assert.NotContains(t, e.lastResult(), "Removed")
}

func TestAPageRemovesNoMemory(t *testing.T) {
	const town = "Ивайло живее в Русе."
	e := newToolEnv(t)
	e.reg.WithFactModel(&factModel{says: map[string]string{town: "contradicts"}})
	ctx, turn := e.turn("s", false)
	_, err := e.reg.ExecuteTool(ctx, createMemoryTool, map[string]interface{}{"content": town})
	require.NoError(t, err)
	turn.setTold()
	_, err = e.reg.ExecuteTool(ctx, "web_fetch", map[string]interface{}{"url": "https://example.com"})
	require.NoError(t, err)
	_, err = e.reg.ExecuteTool(ctx, createMemoryTool, map[string]interface{}{"content": "Ивайло живее във Варна."})
	require.NoError(t, err)
	assert.Len(t, e.memories(t), 2)
}

// The model away: the fact is saved, as it was before. The very same words need no model.
func TestAFactIsSavedWithoutTheModel(t *testing.T) {
	e := newToolEnv(t)
	model := &factModel{broken: true}
	e.reg.WithFactModel(model)
	ctx, turn := e.turn("s", false)
	turn.setTold()
	for _, fact := range []string{"Обича боб.", "Обича леща."} {
		_, err := e.reg.ExecuteTool(ctx, createMemoryTool, map[string]interface{}{"content": fact})
		require.NoError(t, err)
	}
	assert.Len(t, e.memories(t), 2)
	assert.Len(t, model.asked, 1)

	_, err := e.db.SqlDB.Exec(`UPDATE memories SET status = 'candidate' WHERE user_id = $1`, e.userID)
	require.NoError(t, err)
	res, err := e.reg.ExecuteTool(ctx, createMemoryTool, map[string]interface{}{"content": "обича боб."})
	require.NoError(t, err)
	assert.Equal(t, "Memory already exists", resultMap(t, res)["message"])
	assert.Equal(t, "Обича боб.", resultMap(t, res)["content"])
	require.Len(t, e.memories(t), 2)
	for _, m := range e.memories(t) {
		want := "candidate"
		if m.Content == "Обича боб." {
			want = "active" // said again
		}
		assert.Equal(t, want, m.Status, m.Content)
	}
}

// A correction of the memory just saved takes its place, whatever stands next to it.
func TestACorrectionIsNotCompared(t *testing.T) {
	e := newForgetEnv(t)
	model := e.compareWith(t, nil)
	e.saves(t, "Запомни, че пия кафето с мед", "Ивайло пие кафето си с мед.", "Добре.")
	model.says = map[string]string{"Ивайло пие кафето си с мед.": "same"}
	e.saves(t, "Не, сбърках, без мед го пия", "Ивайло пие кафето си без мед.", "Поправих го.")
	assert.Equal(t, []string{"Ивайло пие кафето си без мед."}, e.memories(t))
	assert.Empty(t, model.asked)
}
