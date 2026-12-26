package agent

import (
	"slices"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/llm"
)

// The kind the gate of the books read decides; the words only when it was not asked.
func TestWhatWeighsOnHim(t *testing.T) {
	const sad, rested = "Общото усещане за несигурност не ме напуска", "Починах си, даже и крем карамел забърках"
	var unread *turnState
	assert.False(t, unread.weighsOnHim(sad), "no word of the list")
	assert.True(t, unread.weighsOnHim(rested), "the words take a rest for a death")
	for _, kind := range slices.Concat(booksLiftKinds, booksLiftOther) {
		turn := &turnState{}
		turn.setKind(kind)
		want := kind == "heavy_feeling" || kind == "life_problem" || kind == "health"
		assert.Equal(t, want, turn.weighsOnHim(sad), kind)
		assert.Equal(t, want, turn.weighsOnHim(rested), kind)
	}
	for _, kind := range heavyKinds {
		assert.Contains(t, booksLiftKinds, kind, "a kind the gate knows")
	}
}

// Her last two replies had no question: this one is asked for one, unless something weighs on him.
func TestNoQuestionWhenTheGateReadsThatItWeighsOnHim(t *testing.T) {
	for kind, asked := range map[string]bool{"heavy_feeling": false, "his_day": true} {
		t.Run(kind, func(t *testing.T) {
			e, _, _ := curiousEnv(t, true, "Добре.", "Супер.")
			model := liftModel(t, booksLiftDecision{Kind: kind, Sections: []string{"psychology"}, BG: "несигурност", EN: "uncertainty"})
			model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Тук съм.")}
			o := orchestratorWith(t, e, model).WithCuriousReplies().WithBooksLift()

			liftChat(t, o, e, "curious", "Общото усещане за несигурност не ме напуска")

			note := liftLastUser(t, model)
			assert.Equal(t, asked, strings.Contains(note, strings.TrimSpace(closingNoteQuestion)), note)
		})
	}
}

// A plan is not thought ahead of when the gate read that something weighs on him.
func TestNoThinkingAheadWhenItWeighsOnHim(t *testing.T) {
	o := NewOrchestrator(nil, nil, &llm.MockLLM{}, nil).WithThinkAhead()
	const plan = "Утре отивам при шефа да му кажа, че напускам"
	turn := &turnState{}
	assert.True(t, o.thinkAheadTurn(plan, nil, false, false, false, turn))
	turn.setKind("his_day")
	assert.True(t, o.thinkAheadTurn(plan, nil, false, false, false, turn))
	turn.setKind("life_problem")
	assert.False(t, o.thinkAheadTurn(plan, nil, false, false, false, turn))
}
