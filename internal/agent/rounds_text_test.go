package agent

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// The two answers of 2026-12-25 that were kept twice and three times over (P196; the talk is a composed one).
const (
	jarFirst = "За Албания – събираш в него бакшишите, за да имаш за лятото. Помниш ли колко вече има вътре?"
	jarAgain = "За Албания – нали слагаш там бакшишите, за да събереш за лятото. Каза ми го преди два дни, когато клиентът ти остави онези 20 лева.\n\nКолко вече има вътре?"

	diceFirst = "Дидо явно не се отказва – щом те вика пак, значи или иска реванш, или просто му е приятно да играете заедно. Между другото, в събота си в Ботевград, нали?"
	diceAgain = "Дидо явно не се отказва – щом те вика пак, значи или иска реванш, или просто му е приятно да играете заедно. Обаче в събота ти си в Ботевград, " +
		"така че ще трябва да се разберете за час след връщането. Между другото, намери ли заровете под дивана?"

	foxStory = "Ето една малка приказка за теб:\n\nВ една гора живеела лисица с рижа опашка и таралеж, чиито игли блестели под луната. " +
		"Лисицата искала да го изиграе, а той просто се свил на кълбо и заспал."
)

// textAndCall is a round in which the model writes and calls a tool.
func textAndCall(text, id string) []openai.ChatCompletionStreamResponse {
	return []openai.ChatCompletionStreamResponse{textChunk(text), toolCallChunk(0, id, "echo", `{"q":"`+id+`"}`)}
}

// roundsOf runs one turn over the rounds and returns what is kept, what was shown and the turn.
func roundsOf(t *testing.T, script ...[]openai.ChatCompletionStreamResponse) (string, string, *turnState) {
	t.Helper()
	o := newGenerateOrchestrator(&llm.MockLLM{StreamScript: script}, &fakeToolRegistry{result: "ok"})
	ctx, turn := withTurn(t.Context(), "s")
	var screen strings.Builder
	content, _, err := o.generateResponse(ctx, []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: "здравей"}}, nil,
		func(delta, _ string) error {
			screen.WriteString(delta)
			return nil
		})
	require.NoError(t, err)
	return content, screen.String(), turn
}

func TestAnAnswerGivenAgainAfterItsToolIsKeptOnce(t *testing.T) {
	content, screen, turn := roundsOf(t, textAndCall(jarFirst, "c1"), []openai.ChatCompletionStreamResponse{textChunk(jarAgain[:20]), textChunk(jarAgain[20:])})

	assert.Equal(t, jarAgain, content)
	assert.Equal(t, jarFirst+"\n\n"+jarAgain, screen, "both were shown, an empty line between them")
	assert.True(t, turn.shownOtherwise(), "the client is given what is stored")
	assert.False(t, turn.wasAskedAgain(), "the model answered twice by itself: a false claim in the answer can still be asked again")
}

func TestAnAnswerGivenThreeTimesIsKeptOnce(t *testing.T) {
	content, _, _ := roundsOf(t, textAndCall(diceFirst, "c1"), textAndCall(diceAgain, "c2"), []openai.ChatCompletionStreamResponse{textChunk(diceAgain)})

	assert.Equal(t, diceAgain, content)
}

// A story written next to the call that saves it is the answer; what follows it only says that it is saved.
func TestAStoryBeforeTheCallThatSavesItStays(t *testing.T) {
	saved := "Записах приказката във файла."

	content, screen, turn := roundsOf(t, textAndCall(foxStory, "c1"), []openai.ChatCompletionStreamResponse{textChunk(saved)})

	assert.Equal(t, foxStory+"\n\n"+saved, content)
	assert.Equal(t, content, screen)
	assert.False(t, turn.shownOtherwise(), "what is stored is what was shown")
}

// A client that asked is given the answer that is stored, to show in place of the two.
func TestAClientIsGivenTheAnswerThatWasKeptOfTwo(t *testing.T) {
	f := newSanitizeFixture(t, "x")
	f.local().StreamScript = [][]openai.ChatCompletionStreamResponse{
		{textChunk(jarFirst), toolCallChunk(0, "c1", "search_memories", `{"query":"буркан"}`)},
		{textChunk(jarAgain)},
	}
	rec, req := f.request(t, "/chat/stream", ChatRequest{SessionID: "s-twice", Content: "Здравей, мила", ReplaceEvents: true})

	f.orchestrator.HandleStreamChat(rec, req)

	assert.Equal(t, []string{"user: Здравей, мила", "assistant: " + jarAgain}, f.stored(t, "s-twice"))
	assert.Equal(t, 1, strings.Count(rec.Body.String(), "event: replace"))
}

func TestWhatIsSaidAgain(t *testing.T) {
	for _, c := range []struct {
		name, earlier, later string
		want                 bool
	}{
		{"the same in other words", jarFirst, jarAgain, true},
		{"word for word", diceAgain, diceAgain, true},
		{"the thinking is not compared", "<think>лисица таралеж гора луна</think>" + jarFirst, jarAgain, true},
		{"another thing", foxStory, "Записах приказката във файла.", false},
		{"one word of many", jarFirst, "Албания е красива.", false},
		{"nothing to see", "<think>да видим</think>", jarAgain, false},
		{"only signs", "🙂 …", "🙂 …", false},
	} {
		assert.Equal(t, c.want, saysAgain(c.earlier, c.later), c.name)
	}
}

func TestTheGapBetweenTwoRounds(t *testing.T) {
	assert.Equal(t, "\n\n", gapBetween("Едно.", "Две."))
	assert.Empty(t, gapBetween("", "Две."), "nothing before")
	assert.Empty(t, gapBetween("<think>да видим</think>", "Две."), "nothing to see before")
	assert.Empty(t, gapBetween("Едно.", "<think>да видим</think>"), "nothing to see after")
	assert.Empty(t, gapBetween("Едно.\n", "Две."))
	assert.Empty(t, gapBetween("Едно. ", "Две."), "the model has parted them itself")
	assert.Empty(t, gapBetween("Едно.\n\n<|tool_call>call:x{}<tool_call|>", "Две."), "what is not seen does not hide the gap before it")
	assert.Empty(t, gapBetween("Едно.", "\n\nДве."))
}

// A call written as text is not seen, so nothing is put before it; what follows it is parted once.
func TestTheGapIsPutBeforeTheFirstTextThatIsSeen(t *testing.T) {
	var said roundsText
	said.add(t.Context(), "Едно.")
	var screen strings.Builder
	show := said.spaced(func(content, _ string) error {
		screen.WriteString(content)
		return nil
	})

	for _, chunk := range []string{"", "<|tool_call>", "call:x{}", "<tool_call|>", "Две.", " Три."} {
		require.NoError(t, show(chunk, ""))
	}

	assert.Equal(t, "<|tool_call>call:x{}<tool_call|>\n\nДве. Три.", screen.String())
	assert.Nil(t, said.spaced(nil), "Telegram shows nothing while the answer is made")
}

func TestOutsideATurnNothingIsShownOtherwise(t *testing.T) {
	var none *turnState
	none.markSaidTwice()
	assert.False(t, none.shownOtherwise())
}
