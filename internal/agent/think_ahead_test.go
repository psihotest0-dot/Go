package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// The words pick the candidates (measured 2026-12-18: the made-up plans 16 of 16, complaints and
// sadness 0 of 10); the local model decides.
func TestThinkAheadCandidates(t *testing.T) {
	for _, plan := range []string{
		"Сложих пилето във фурната и отивам да се изкъпя",
		"Утре ще карам до Пловдив за работа",
		"Реших да боядисам хола този уикенд",
		"Поръчах си нова видеокарта, идва в петък",
		"Тази вечер ще пека пица за първи път",
		"Ще си притоплям яденето и ще вечерям след това ще си лягам",
	} {
		assert.True(t, thinkAheadCandidate(plan), plan)
	}
	for _, not := range []string{
		"Утре пак на работа, писна ми от тези хора", // a complaint
		"Тъжно ми е днес, не знам защо",
		"Нервен съм, утре имам изпит",
		"Какво ще правиш довечера?", // a question
		"Утре отивам на кино, идваш ли с мен?",
		"Ще ти кажа после", // about her
		"Ще се чуем утре",  // the talk itself
		"Вчера ходих на кино с един приятел",
		"Ще ходя", // too short
	} {
		assert.False(t, thinkAheadCandidate(not), not)
	}
}

func TestThinkAheadTurnLeavesOtherRoadsAlone(t *testing.T) {
	o := &Orchestrator{thinkAhead: true}
	tools := o.turnTools()
	_, turn := withTurn(context.Background(), "s", false)
	plan := "Сложих пилето във фурната и отивам да се изкъпя"

	assert.True(t, o.thinkAheadTurn(plan, tools, false, false, false, turn))
	assert.True(t, o.thinkAheadTurn(plan+closingNoteStatement, tools, false, false, false, turn), "the closing note is not his")
	assert.False(t, (&Orchestrator{}).thinkAheadTurn(plan, tools, false, false, false, turn), "off")
	assert.False(t, o.thinkAheadTurn(plan, tools, true, false, false, turn), "a file of the conversation")
	assert.False(t, o.thinkAheadTurn(plan, tools, false, true, false, turn), "a task")
	assert.False(t, o.thinkAheadTurn(plan, tools, false, false, true, turn), "a book of the conversation")
	assert.False(t, o.thinkAheadTurn("Запомни, че утре ще ходя на зъболекар", tools, false, false, false, turn), "a forced tool")

	_, explaining := withTurn(context.Background(), "s", false)
	explaining.setExplain("стоицизъм")
	assert.False(t, o.thinkAheadTurn(plan, tools, false, false, false, explaining), "an explanation")
	_, more := withTurn(context.Background(), "s", false)
	more.setMore(moreNext)
	assert.False(t, o.thinkAheadTurn(plan, tools, false, false, false, more), "more of a book")
}

func TestTheHelpSaysSheThinksAheadOnlyWhenItIsOn(t *testing.T) {
	assert.NotContains(t, helpOf(&Orchestrator{}), "си те представям след малко")
	assert.Contains(t, helpOf((&Orchestrator{}).WithThinkAhead()), "си те представям след малко")
}

func TestReadPlan(t *testing.T) {
	model := liftModel(t, map[string]any{"plan": true})
	o := &Orchestrator{llmClient: model}

	plan, err := o.readPlan(context.Background(), "Сложих пилето във фурната")

	require.NoError(t, err)
	assert.True(t, plan)
	assert.Equal(t, thinkAheadPrompt, model.LastRequest.Messages[0].Content)
	assert.Equal(t, "Сложих пилето във фурната", model.LastRequest.Messages[1].Content)
	assert.Zero(t, model.LastRequest.Temperature, "the same answer for the same message")
	assert.NotNil(t, model.LastSchema)

	no, err := (&Orchestrator{llmClient: liftModel(t, map[string]any{"plan": false})}).readPlan(context.Background(), "x")
	require.NoError(t, err)
	assert.False(t, no)
}

func TestReadPlanFails(t *testing.T) {
	_, err := (&Orchestrator{}).readPlan(context.Background(), "x")
	require.Error(t, err, "no model")
	broken := &llm.MockLLM{Response: openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: "да"}}}}}
	_, err = (&Orchestrator{llmClient: broken}).readPlan(context.Background(), "x")
	require.Error(t, err, "not the JSON asked for")
	_, err = (&Orchestrator{llmClient: liftModel(t, map[string]any{"other": true})}).readPlan(context.Background(), "x")
	require.Error(t, err, "no plan field: not a no")
	_, err = (&Orchestrator{llmClient: &llm.MockLLM{}}).readPlan(context.Background(), "x")
	require.Error(t, err, "no answer")
}

func TestTheNoteOfThinkingAheadIsNotHisWords(t *testing.T) {
	plan := "Сложих пилето във фурната"
	with := withNoteOnLastUser([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: plan}}, thinkAheadNote)
	assert.Equal(t, plan, withoutClosingNote(with[0].Content))
	assert.True(t, strings.HasPrefix(thinkAheadNote, thinkAheadNoteStart))
}

// aheadCount is the counter of thinking ahead for event.
func aheadCount(t *testing.T, event string) float64 {
	t.Helper()
	return eventCount(t, "think_ahead_total", event)
}

// eventCount is what the counter name has for event.
func eventCount(t *testing.T, name, event string) float64 {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != name {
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
	t.Fatalf("no counter %s for %q", name, event)
	return 0
}

// The whole way: a plan he tells, the model says yes, the note goes next to his message (the copy
// for the model only) and the turn is answered.
func TestAPlanHeTellsIsThoughtAhead(t *testing.T) {
	e := newAttachmentEnv(t)
	model := liftModel(t, map[string]any{"plan": true})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Приятно къпане!")}
	o := orchestratorWith(t, e, model).WithThinkAhead()
	before := aheadCount(t, thinkAheadYes)
	plan := "Сложих пилето във фурната и отивам да се изкъпя"

	out := liftChat(t, o, e, "ahead1", plan)

	assert.Contains(t, out, "Приятно къпане!")
	last := liftLastUser(t, model)
	assert.True(t, strings.HasPrefix(last, plan+"\n\n"), last)
	assert.True(t, strings.HasSuffix(last, "\n\n"+thinkAheadNote), last)
	assert.Equal(t, plan, withoutClosingNote(last), "the notes are not his words")
	assert.Equal(t, before+1, aheadCount(t, thinkAheadYes))
	assert.Nil(t, model.Requests[0].ToolChoice, "nothing forced")
}

func TestNoThoughtAheadWhenTheModelSaysNoOrFails(t *testing.T) {
	for name, tc := range map[string]struct {
		on      bool
		answer  any
		message string
		event   string
	}{
		"off":               {false, map[string]any{"plan": true}, "Сложих пилето във фурната и отивам да се изкъпя", ""},
		"the model says no": {true, map[string]any{"plan": false}, "Ще ги поправяме в движение няма проблем", thinkAheadNo},
		"a broken answer":   {true, "да", "Сложих пилето във фурната и отивам да се изкъпя", thinkAheadFailed},
		"a complaint":       {true, map[string]any{"plan": true}, "Утре пак на работа, писна ми от тези хора", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			model := liftModel(t, tc.answer)
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Добре.")}
			o := orchestratorWith(t, e, model)
			if tc.on {
				o.WithThinkAhead()
			}
			var before float64
			if tc.event != "" {
				before = aheadCount(t, tc.event)
			}

			out := liftChat(t, o, e, "ahead2", tc.message)

			assert.Contains(t, out, "Добре.", "the turn goes on")
			assert.NotContains(t, liftLastUser(t, model), thinkAheadNoteStart)
			if tc.event != "" {
				assert.Equal(t, before+1, aheadCount(t, tc.event), "counted as "+tc.event)
			}
		})
	}
}
