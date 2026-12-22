package agent

import (
	"context"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

const toneSentence = "Не ми давай съвети, когато съм уморен"

// The words pick the candidates; the local model decides (measured 2026-12-22, see tonePrompt).
func TestToneCandidates(t *testing.T) {
	for _, wish := range []string{
		toneSentence,
		toneSentence + closingNoteStatement, // the closing note is not his
		"Харесва ми, когато ми отговаряш с една история вместо със съвет",
		"Говориш ми прекалено официално напоследък",
		"Когато съм ядосан, само ме слушай",
		"Бъди малко по-закачлива с мен",
		"Мразя да ми казваш „разбирам те“",
		"I like it when you tease me a little",
	} {
		assert.True(t, toneCandidate(wish), wish)
	}
	for _, not := range []string{
		"",
		"Харесва ми, когато вали сняг и е тихо",
		"Предпочитам кафето без захар",
		"Кажи го по-кратко", // this answer only
		"Дъщеря ми казва, че й говоря прекалено строго",
		"Харесва ли ти, когато ми разказваш истории?", // a question
		"Защо говориш толкова официално с мен?",
		"Напомняй ми да пия вода, когато съм уморен", // a reminder
		"Харесва ми, когато ми разказваш за https://example.com/a",
	} {
		assert.False(t, toneCandidate(not), not)
	}
	long := toneSentence
	for len([]rune(long)) <= maxToneRunes {
		long += ", защото денят беше дълъг"
	}
	assert.False(t, toneCandidate(long), "a story")
}

func TestToneTurnLeavesOtherRoadsAlone(t *testing.T) {
	o := &Orchestrator{toneNotes: true}
	tools := o.turnTools()
	_, turn := withTurn(context.Background(), "s", false)

	assert.True(t, o.toneTurn(toneSentence, tools, false, false, turn))
	assert.False(t, (&Orchestrator{}).toneTurn(toneSentence, tools, false, false, turn), "off")
	assert.False(t, o.toneTurn(toneSentence, tools, true, false, turn), "a file of the conversation")
	assert.False(t, o.toneTurn(toneSentence, tools, false, true, turn), "a task")
	assert.False(t, o.toneTurn(toneSentence, onlyTool(tools, ruleTool), false, false, turn), "no such tool")
	assert.False(t, o.toneTurn("Отсега нататък не ми давай съвети, когато съм уморен", tools, false, false, turn), "a rule: no need to ask")

	_, explaining := withTurn(context.Background(), "s", false)
	explaining.setExplain("стоицизъм")
	assert.False(t, o.toneTurn(toneSentence, tools, false, false, explaining), "an explanation")
	_, more := withTurn(context.Background(), "s", false)
	more.setMore(moreNext)
	assert.False(t, o.toneTurn(toneSentence, tools, false, false, more), "more of a book")
}

func TestReadTone(t *testing.T) {
	model := liftModel(t, map[string]any{"how_to_talk": true})
	wish, err := (&Orchestrator{llmClient: model}).readTone(context.Background(), toneSentence)
	require.NoError(t, err)
	assert.True(t, wish)
	assert.Equal(t, tonePrompt, model.LastRequest.Messages[0].Content)
	assert.Equal(t, toneSentence, model.LastRequest.Messages[1].Content)
	assert.Zero(t, model.LastRequest.Temperature, "the same answer for the same message")
	assert.NotNil(t, model.LastSchema)

	no, err := (&Orchestrator{llmClient: liftModel(t, map[string]any{"how_to_talk": false})}).readTone(context.Background(), "x")
	require.NoError(t, err)
	assert.False(t, no)

	broken := &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "да"}}}}}
	for name, o := range map[string]*Orchestrator{
		"no model": {}, "not the JSON asked for": {llmClient: broken}, "no answer": {llmClient: &llm.MockLLM{}},
		"no such field: not a no": {llmClient: liftModel(t, map[string]any{"other": true})},
	} {
		_, err := o.readTone(context.Background(), "x")
		require.Error(t, err, name)
	}
}

// The whole way: a wish for the way she talks, the model says yes, and the first round has only the
// note on how to talk and must call it.
func TestAWishForTheToneMustBeProposed(t *testing.T) {
	for name, tc := range map[string]struct {
		on     bool
		answer any
		event  string
		forced bool
	}{
		"yes":             {true, map[string]any{"how_to_talk": true}, toneYes, true},
		"no":              {true, map[string]any{"how_to_talk": false}, toneNo, false},
		"a broken answer": {true, "да", toneFailed, false},
		"off":             {false, map[string]any{"how_to_talk": true}, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			model := liftModel(t, tc.answer)
			model.StreamScript = [][]openai.ChatCompletionStreamResponse{{textChunk("Добре.")}, {textChunk("Добре.")}}
			o := orchestratorWith(t, e, model)
			if tc.on {
				o.WithToneNotes()
			}
			var before float64
			if tc.event != "" {
				before = eventCount(t, "tone_notes_total", tc.event)
			}

			out := liftChat(t, o, e, "tone1", toneSentence)

			assert.Contains(t, out, "Добре.", "the turn goes on")
			if tc.forced {
				assert.Equal(t, []string{styleNoteTool}, toolNames(model.Requests[0].Tools))
				assert.Equal(t, "required", model.Requests[0].ToolChoice)
			} else {
				assert.Nil(t, model.Requests[0].ToolChoice)
			}
			if tc.event != "" {
				assert.InDelta(t, before+1, eventCount(t, "tone_notes_total", tc.event), 0.01)
			}
		})
	}
}

func TestTheHelpNamesTheToneOnlyWhenItIsOn(t *testing.T) {
	assert.NotContains(t, helpOf(&Orchestrator{}), "бележка как да ти говоря")
	assert.Contains(t, helpOf((&Orchestrator{}).WithToneNotes()), "бележка как да ти говоря")
}
