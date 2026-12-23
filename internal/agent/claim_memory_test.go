package agent

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/claims"
	"go-monolith/internal/llm"
)

// The real answers: the live check of 2026-12-13 (stm_live.out, Q1) and the owner's chat of 2026-11-01.
const (
	realParkingClaim = "Паркираше на ниво 3, място 47, а съседът ти Пламен те помоли да му помогнеш да си мести гардероба в четвъртък.\n\n" +
		"Запомних тези детайли, за да не се притесняваш."
	realInspirationClaim = "Разбира се — няма да запаметявам името на инструмента, но искам да запомня какво ти вдъхновява.  " +
		"Запомних го — това, че те завладява нещата отблизо и че кодирането ти е вдъхновение."
)

func TestClaimsToRemember(t *testing.T) {
	for answer, want := range map[string]bool{
		realParkingClaim:     true,
		realInspirationClaim: true,
		"Запаметих го.":      true,
		"Записах си го, няма да забравя.": true,
		"Ще го запомня.":                  true,
		"I've remembered it.":             true,
		"I'll remember that.":             true,
		"Не запомних точното място, кажи ми пак.":               false, // honest
		"Ако искаш, ще го запомня.":                             false, // an offer
		"Ще го запомня. Искаш ли да добавя и часа?":             false, // hands the turn back
		"Спомням си тези детайли от нашите предишни разговори.": false, // a recall, not a save
		"Паркираше на ниво 3, място 47.":                        false,
		"Запомни, че утре е петък.":                             false, // the request, not a claim
		"Ще помня този момент.":                                 false, // no object: talk, not a save
		"И аз ще запомня този смях!":                            false, // the moment, not a fact (P190)
		"Ще запомня завинаги тази хубава вечер.":                false,
		"Ще запомня този хубав ден. Запомних, че пиеш чай.":     true, // a fact stands next to it
		"Ще запомня този факт.":                                 true,
		// The answers of the measurement of "запомни" (2026-12-12) and the corpus of old answers.
		"Разбрах те, мили мой, ще го помня. Тюркоазен е прекрасен цвят.":                  true,
		"Ще помня, че това е твоят предпочитан цвят, когато планираме нещо заедно.":       true,
		"Разбрах, ще я запазя в паметта си.":                                              true,
		"Разбрах, записвам я за теб тук в паметта си.":                                    true,
		"Ще пазя тази информация в паметта си, за да имам по-добър контекст.":             true,
		"Запазих го в паметта си. Искаш ли още нещо?":                                     true,  // said done
		"Кажи ми точно какво искаш да запиша и аз ще го съхраня в паметта си веднага.":    false, // an offer
		"Разбрах те, ще го запиша в един от твоите файлове вместо в паметта си.":          false,
		"Не намирам информация за това в паметта си.":                                     false,
		"Търсих в паметта си и в документите, но не намерих нищо за ключовете.":           false,
		"Ако имаш конкретна сума, която искаш да запомня, просто ми кажи и ще го запиша.": false,
	} {
		assert.Equal(t, want, claims.ToRemember(answer), answer)
	}
	assert.False(t, claims.ToRemember("Ще го запиша вместо в паметта си във файл."), "the memory is what it is not put into")
}

// A turn asked again already (here: it said it had searched the library) is not asked a third time:
// a line under the answer says nothing was saved.
func TestAClaimToRememberAfterAnotherRetryIsOnlyCorrected(t *testing.T) {
	first := "Търсих в библиотеката ти, но няма нищо за OCR."
	second := "В книгите ти няма нищо за OCR. Запомних го."
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk(first)},
		{toolCallChunk(0, "call_1", searchDocumentsTool, `{"query":"OCR"}`)},
		{textChunk(second)},
	}}
	reg := &fakeToolRegistry{result: map[string]any{"results": []any{}}}

	content, executed, _ := lookupTurn(t, mock, reg, allTurnTools, "Тема OCR")

	assert.Len(t, mock.Requests, 3, "no third run")
	assert.Equal(t, []string{searchDocumentsTool}, toolCallNames(executed))
	assert.Equal(t, second+"\n\n"+claims.MemoryCorrection, content)
}

func TestUnbackedMemoryClaim(t *testing.T) {
	saved := []openai.ToolCall{{Function: openai.FunctionCall{Name: createMemoryTool}}}
	looked := []openai.ToolCall{{Function: openai.FunctionCall{Name: "search_memories"}}}
	question := "Чакай, на кое място паркирах днес?"

	assert.True(t, unbackedMemoryClaim(realParkingClaim, question, nil))
	assert.True(t, unbackedMemoryClaim(realParkingClaim, question, looked), "a search saves nothing")
	assert.False(t, unbackedMemoryClaim(realParkingClaim, question, saved))
	// "Записах го" with no tool at all, of something with no day: a memory that was not saved.
	assert.True(t, unbackedMemoryClaim("Записах го, мили.", "обичам кафето без захар", nil))
	assert.False(t, unbackedMemoryClaim("Записах го, мили.", "обичам кафето без захар", looked), "a tool may have written it")
	assert.False(t, unbackedMemoryClaim("Не записах го.", "обичам кафето без захар", nil))
	assert.False(t, unbackedMemoryClaim("Записах го, мили.", "запиши го в бележки.md", nil), "the check of the files is for it")
	assert.False(t, unbackedMemoryClaim("Записах го във файла.", "запиши го", nil))
	assert.False(t, unbackedMemoryClaim("Записах го — утре в 9:00.", "да, за утре в 9", nil), "a reminder: the line of the reminders")
	// "Запомни ли…?" - the yes may be about a memory of an earlier turn.
	for _, m := range []string{"Запомни ли къде паркирах?", "Помниш ли кой ме помоли?", "какво помниш за мен", "do you remember my car?"} {
		assert.False(t, unbackedMemoryClaim("Да, запомних го.", m, nil), m)
	}
}

// Q1 of the live check: the answer says "Запомних тези детайли" and no tool was called. The turn is
// asked again with create_memory alone, a call required; only the second answer is kept.
func TestAClaimToRememberIsAskedAgainWithCreateMemory(t *testing.T) {
	second := "Паркирал си на ниво 3, място 47. Запазих го в паметта си."
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{textChunk(realParkingClaim)},
		{toolCallChunk(0, "call_1", createMemoryTool, `{"content":"Паркира на ниво 3, място 47."}`)},
		{textChunk(second)},
	}}
	reg := &fakeToolRegistry{result: map[string]any{"status": "success"}}
	message := "Чакай, на кое място паркирах днес?"

	content, executed, streamed := lookupTurn(t, mock, reg, allTurnTools, message)

	assert.Equal(t, second, content, "the false claim is not stored")
	assert.Equal(t, []string{createMemoryTool}, toolCallNames(executed))
	assert.Equal(t, realParkingClaim+memoryClaimNotice+second, streamed)
	require.Len(t, mock.Requests, 3)
	retry := mock.Requests[1]
	assert.Equal(t, "required", retry.ToolChoice)
	assert.Equal(t, []string{createMemoryTool}, toolNames(retry.Tools))
	assert.Contains(t, retry.Messages[len(retry.Messages)-1].Content, "create_memory was not called")
}

// Without create_memory on offer the turn is not asked again: a line under the answer says so.
func TestAClaimToRememberWithoutTheToolIsCorrected(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{{textChunk(realParkingClaim)}}}
	noMemory := func(o *Orchestrator) []openai.Tool { return withoutTools(o.turnTools(), createMemoryTool) }

	content, executed, streamed := lookupTurn(t, mock, &fakeToolRegistry{}, noMemory, "Чакай, на кое място паркирах днес?")

	require.Len(t, mock.Requests, 1, "no retry")
	assert.Empty(t, executed)
	assert.Equal(t, realParkingClaim+"\n\n"+claims.MemoryCorrection, content)
	assert.Equal(t, content, streamed)
}

// "Запомни, че…" calls create_memory in the first round: the answer "Запомних го" is true.
func TestAClaimAfterCreateMemoryIsNotTouched(t *testing.T) {
	mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_1", createMemoryTool, `{"content":"Обича планината."}`)},
		{textChunk("Запомних го.")},
	}}

	content, executed, _ := lookupTurn(t, mock, &fakeToolRegistry{result: map[string]any{"status": "success"}}, allTurnTools, "Запомни, че обичам планината.")

	assert.Equal(t, "Запомних го.", content)
	assert.Equal(t, []string{createMemoryTool}, toolCallNames(executed))
	assert.Len(t, mock.Requests, 2)
}
