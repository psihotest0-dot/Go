package agent

import (
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func TestAMessageThatGoesOnWithASavedMemory(t *testing.T) {
	const memory = "Ивайло пие кафето си с мед."
	for _, m := range []string{
		"И че мразя мляко в него", "Също и че се прибирам към 15", "и това, че имам куче", "А също че не ям риба", "Освен това и че спя малко",
		"И още че не пия", "And that I hate milk in it", "добави и че обичам чай",
	} {
		follows, fix := followsMemory(m, memory)
		assert.True(t, follows && !fix, m)
	}
	for _, m := range []string{
		"Не, сбърках, без мед го пия", "Грешка, Сеат е", "Всъщност без мед", "Не, без мед е", "Исках да кажа с канела", "не е така, със захар е",
		"Чакай, медът е за чая", "Sorry, I meant sugar", "No, with sugar, not мед",
	} {
		follows, fix := followsMemory(m, memory)
		assert.True(t, follows && fix, m)
	}
	for _, m := range []string{
		"И какво ще правим днес?", "Не, няма нужда да ми напомняш за него", "И мерси", "Не, благодаря", "Всъщност в 7 тръгвам", "Не днес", "Лека нощ",
		"И че мразя мляко в него, нали?", "Запомни и че мразя мляко", "Грешка", "Не, сбърках", "Пия го и без мед понякога", "Не, остави меда",
	} {
		follows, _ := followsMemory(m, memory)
		assert.False(t, follows, m)
	}
	follows, fix := followsMemory("Всъщност в 7 тръгвам", "Ивайло тръгва на работа в 6 часа.")
	assert.True(t, follows && fix, "a word of the memory, in another form")
}

// saves scripts a turn that calls create_memory with content and then answers.
func (e *forgetEnv) saves(t *testing.T, message, content, answer string) {
	t.Helper()
	e.chat.StreamScript = [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call_0", "create_memory", `{"content":"`+content+`"}`)}, {textChunk(answer)},
	}
	for range e.chat.Requests { // the script counts the requests from the first one
		e.chat.StreamScript = append([][]openai.ChatCompletionStreamResponse{{textChunk("-")}}, e.chat.StreamScript...)
	}
	e.tell(t, message)
}

// P179, package G: "И че мразя мляко в него" after "Запомни, че …" was answered with a joke, 3 times of 3,
// and "Не, сбърках, без мед го пия" left the memory "с мед".
func TestWhatComesAfterARequestToRememberIsSaved(t *testing.T) {
	e := newForgetEnv(t, "Ивайло живее в Русе.")
	e.saves(t, "Запомни, че пия кафето с мед", "Ивайло пие кафето си с мед.", "Добре.")
	require.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло пие кафето си с мед."}, e.memories(t))

	e.saves(t, "И че мразя мляко в него", "Ивайло мрази мляко в кафето си.", "Ясно.")
	first := e.chat.Requests[2]
	require.Len(t, first.Tools, 1, "create_memory alone is on offer")
	assert.Equal(t, createMemoryTool, first.Tools[0].Function.Name)
	assert.Equal(t, "required", first.ToolChoice)
	last := first.Messages[len(first.Messages)-1].Content
	assert.Contains(t, last, "И че мразя мляко в него")
	assert.Contains(t, last, memoryFollowNoteStart+"Ивайло пие кафето си с мед.“. With this message he adds one more fact to it.")
	assert.Equal(t, "И че мразя мляко в него", withoutClosingNote(last))
	require.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло пие кафето си с мед.", "Ивайло мрази мляко в кафето си."}, e.memories(t))

	// A correction of the memory saved last takes its place; the others stay.
	e.saves(t, "Не, сбърках, сметана мразя", "Ивайло мрази сметана в кафето си.", "Поправих го.")
	last = e.chat.Requests[4].Messages[len(e.chat.Requests[4].Messages)-1].Content
	assert.Contains(t, last, "„Ивайло мрази мляко в кафето си.“. With this message he corrects it")
	require.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло пие кафето си с мед.", "Ивайло мрази сметана в кафето си."}, e.memories(t))

	// The wrong fact again is refused, and nothing is lost.
	e.saves(t, "Не, сбърках, с канела е", "Ивайло мрази сметана в кафето си.", "Готово.")
	require.ElementsMatch(t, []string{"Ивайло живее в Русе.", "Ивайло пие кафето си с мед.", "Ивайло мрази сметана в кафето си."}, e.memories(t))
	result := e.chat.Requests[7].Messages[len(e.chat.Requests[7].Messages)-1].Content
	assert.Contains(t, result, "this is the fact he said is wrong")
}

func TestOnlyTheTurnRightAfterIsOne(t *testing.T) {
	e := newForgetEnv(t)
	e.saves(t, "Запомни, че пия кафето с мед", "Ивайло пие кафето си с мед.", "Добре.")
	e.chat.StreamScript = nil
	e.tell(t, "Какво ще правим днес?")
	e.tell(t, "Не, сбърках, без мед го пия")
	last := e.chat.Requests[len(e.chat.Requests)-1]
	assert.NotContains(t, last.Messages[len(last.Messages)-1].Content, memoryFollowNoteStart)
	assert.NotEqual(t, "required", last.ToolChoice)
	assert.ElementsMatch(t, []string{"Ивайло пие кафето си с мед."}, e.memories(t))
}

// A memory of the nightly job, or of another turn, is not the one he corrects.
func TestAMemoryThatWasThereBeforeIsNotReplaced(t *testing.T) {
	e := newForgetEnv(t, "Ивайло пие кафето си с мед.")
	_, err := e.db.SqlDB.Exec(`UPDATE memories SET created_at = now() - interval '1 day', content_hash = $2 WHERE user_id = $1`,
		e.userID, db.GenerateHash("Ивайло пие кафето си с мед."))
	require.NoError(t, err)
	e.saves(t, "Запомни, че пия кафето с мед", "Ивайло пие кафето си с мед.", "Това го знам.") // it is there already
	e.chat.StreamScript = nil
	e.tell(t, "Не, сбърках, без мед го пия")
	last := e.chat.Requests[len(e.chat.Requests)-1]
	assert.NotContains(t, last.Messages[len(last.Messages)-1].Content, memoryFollowNoteStart)
}

// In a new conversation "Кога ти казах, че обичам месо с грах?" was saved as one more memory of it
// (the measurement of 2026-12-22). A question of what he told her has nothing to save.
func TestAQuestionOfWhatHeToldHerSavesNothing(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича месо със грах.")
	for _, question := range []string{"Кога ти казах, че обичам месо с грах?", "Къде живея?"} {
		e.saves(t, question, "Ивайло обича месо с грах.", "В неделя.")
		last := e.chat.Requests[len(e.chat.Requests)-1].Messages
		assert.Contains(t, last[len(last)-1].Content, "he only asks what he told you before", question)
	}
	assert.Equal(t, []string{"Ивайло обича месо със грах."}, e.memories(t))

	turn := &turnState{}
	for message, only := range map[string]bool{
		"Кога ти казах, че пия кафе?":                                 true,
		"Кога ти казах, че пия кафе? Запомни, че го спрях, става ли?": false,
		"Как се казва сестра ми? Мария ли беше?":                      true,
		"Къде живея ли? Вече в Берлин.":                               false,
		"Какво правих вчера?":                                         false,
		"Обичам месо с грах, кога ще ми сготвиш?":                     false,
	} {
		turn.setOnlyAsks(message)
		assert.Equal(t, only, turn.onlyAsksOfThePast(), message)
	}
	var none *turnState
	none.setOnlyAsks("Къде живея?")
	assert.False(t, none.onlyAsksOfThePast())
}

// "И че живее в Пловдив" after "сестра ми се казва Мария" was saved as his own home.
func TestAFactOfHisSisterIsNotSavedAsHisOwn(t *testing.T) {
	e := newForgetEnv(t, "Потребителят се казва Ивайло.")
	_, err := e.db.SqlDB.Exec(`UPDATE memories SET metadata = '{"fact_key": "name", "value": "Ивайло"}' WHERE user_id = $1`, e.userID)
	require.NoError(t, err)
	e.saves(t, "Запомни, че сестра ми се казва Мария", "Сестрата на Ивайло се казва Мария.", "Добре.")

	e.chat.StreamScript = append(e.chat.StreamScript[:0],
		[]openai.ChatCompletionStreamResponse{toolCallChunk(0, "c1", createMemoryTool, `{"content": "Ивайло живее в Пловдив."}`)},
		[]openai.ChatCompletionStreamResponse{toolCallChunk(0, "c2", createMemoryTool, `{"content": "Мария, сестрата на Ивайло, живее в Пловдив."}`)},
		[]openai.ChatCompletionStreamResponse{textChunk("Запомних.")})
	for range e.chat.Requests {
		e.chat.StreamScript = append([][]openai.ChatCompletionStreamResponse{{textChunk("-")}}, e.chat.StreamScript...)
	}
	e.tell(t, "И че живее в Пловдив")

	assert.ElementsMatch(t, []string{"Потребителят се казва Ивайло.", "Сестрата на Ивайло се казва Мария.", "Мария, сестрата на Ивайло, живее в Пловдив."}, e.memories(t))

	old := db.Memory{Content: "Сестрата на Ивайло се казва Мария."}
	assert.True(t, (&memoryFollow{old: old, person: "Ивайло"}).strays("Ивайло живее в Пловдив."))
	assert.False(t, (&memoryFollow{old: old, person: "Ивайло"}).strays("Тя, сестрата, живее в Пловдив."))
	assert.False(t, (&memoryFollow{old: old}).strays("Ивайло живее в Пловдив."), "his name is not known")
	turn := &turnState{memoryFollow: &memoryFollow{old: old, person: "Ивайло"}}
	require.Error(t, turn.whose("Ивайло живее в Пловдив."))
	assert.NoError(t, turn.whose("Ивайло живее в Пловдив."), "asked once")

	for message, want := range map[string]bool{
		"И че живее в Пловдив": true, "и че се казва Рекс": true, "Също и че има две деца": true, "И че вече не пуши": true,
		"И че живея в Пловдив": false, "И че мразя мляко в него": false, "Също и че се прибирам към 15": false, "И че пиша книга": false, "И че вече живея там": false,
		"И че жена ми работи в болница": false, "И че съм на 40": false, "И че имам куче": false,
	} {
		assert.Equal(t, want, ofSomeoneElse(message), message)
	}
}
