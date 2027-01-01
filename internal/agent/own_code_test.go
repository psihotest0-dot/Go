package agent

import (
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/coderun"
)

const (
	factorial = "def fakt(n):\n    return 1 if n < 2 else n * fakt(n - 1)\n"
	herWrote  = "Ето я:\n```python\n" + factorial + "```\nТака се ползва:\n```python\nprint(fakt(5))\n```"
)

// talkOf is a history: his and her messages in turn, the last one is his.
func talkOf(said ...string) ([]openai.ChatCompletionMessage, []time.Time) {
	var h []openai.ChatCompletionMessage
	var times []time.Time
	for i, text := range said {
		role := openai.ChatMessageRoleUser
		if i%2 == 1 {
			role = openai.ChatMessageRoleAssistant
		}
		h = append(h, openai.ChatCompletionMessage{Role: role, Content: text})
		times = append(times, time.Date(2026, 12, 25, 10, i, 0, 0, time.UTC))
	}
	return h, times
}

// "Пусни го" is about the newest code of the talk, his or hers.
func TestWhichCodeOfTheTalkIsRun(t *testing.T) {
	const his, ask = "какво прави?\n" + divides, "напиши ми функция за факториел"
	block := func(code string) string { return "Ето:\n```python\n" + code + "```" }
	guarded := "def fakt(n):\n    if n < 0:\n        return None\n    return 1 if n < 2 else n * fakt(n - 1)\n"
	for name, c := range map[string]struct {
		talk  []string
		want  string // "" for none
		own   bool
		other string
	}{
		"what she was asked to write":        {talk: []string{ask, herWrote, "пусни я"}, want: factorial + "print(fakt(5))\n", own: true},
		"by the word of a function":          {talk: []string{ask, herWrote, "тествай функцията с 6"}, want: factorial + "print(fakt(5))\n", own: true},
		"after his code":                     {talk: []string{his, "Дели.", ask, herWrote, "пусни го"}, want: factorial + "print(fakt(5))\n", own: true},
		"after his code, his is meant":       {talk: []string{his, "Дели.", ask, herWrote, "пусни моя код"}, want: divides},
		"his is newer":                       {talk: []string{ask, herWrote, his, "Дели.", "пусни го"}, want: divides},
		"a correction of his":                {talk: []string{his, saysFixed, "пусни го"}, want: divides},
		"a correction of his, he asked for":  {talk: []string{his, "Дели.", "напиши ми функцията вярно", saysFixed, "пусни го"}, want: divides},
		"an example next to his":             {talk: []string{his, block("print('здравей')\n"), "пусни го"}, want: divides},
		"an example some words later":        {talk: []string{his, "Дели.", "а как се пише на екрана?", block("print('здравей')\n"), "пусни го"}, want: divides},
		"the example, when he says it":       {talk: []string{his, "Дели.", "а как се пише на екрана?", block("print('здравей')\n"), "пусни твоя код"}, want: "print('здравей')\n", own: true},
		"the example she gave to his code":   {talk: []string{his, block("print('здравей')\n"), "пусни твоя код"}, want: "print('здравей')\n", own: true},
		"changed since":                      {talk: []string{ask, herWrote, "а минус?", block(guarded), "изпълни кода"}, want: guarded + "print(fakt(5))\n", own: true},
		"its use shown later":                {talk: []string{ask, block(factorial), "как се ползва?", block("print(fakt(7))\n"), "пусни го"}, want: factorial + "print(fakt(7))\n", own: true},
		"another one since":                  {talk: []string{ask, herWrote, "напиши ми и поздрав", block("print('здравей')\n"), "пусни го"}, want: "print('здравей')\n", own: true},
		"the talk went on for a while":       {talk: []string{ask, herWrote, "мерси", "Моля.", "хубаво", "Да.", "пусни го"}, want: factorial + "print(fakt(5))\n", own: true},
		"another one between":                {talk: []string{ask, herWrote, "напиши ми и поздрав", block("print('здравей')\n"), "а факториелът с минус?", block(guarded), "пусни го"}, want: guarded + "print(fakt(5))\n", own: true},
		"his, and there is only hers":        {talk: []string{ask, herWrote, "пусни моя код"}},
		"long ago, and he says whose":        {talk: []string{ask, herWrote, "мерси", "Моля.", "хубаво", "Да.", "добре", "Да.", "пусни твоя код"}, want: factorial + "print(fakt(5))\n", own: true},
		"his of long ago, when he says it":   {talk: []string{his, "Дели.", ask, herWrote, "мерси", "Моля.", "напиши ми и поздрав", block("print('здравей')\n"), "пусни моя код"}, want: divides},
		"too long ago":                       {talk: []string{ask, herWrote, "мерси", "Моля.", "хубаво", "Да.", "добре", "Да.", "пусни го"}},
		"another language":                   {talk: []string{"напиши ми го на JavaScript, код за поздрав", "```javascript\nconsole.log('здравей')\n```", "пусни го"}, own: true, other: "JavaScript"},
		"a language without signs":           {talk: []string{"напиши ми код на Ruby", "```ruby\nputs 'здравей'\n```", "пусни го"}, own: true, other: "ruby"},
		"no code":                            {talk: []string{"напиши ми код за вратата", "```\n1234\n```", "пусни го"}},
		"no command":                         {talk: []string{ask, herWrote, "благодаря, хубава е"}},
		"not to be run":                      {talk: []string{ask, herWrote, "не я пускай"}},
		"a longer wish and a command":        {talk: []string{ask, herWrote, "направи я да печата и резултата за 9 и за 13, и я пусни"}, want: factorial + "print(fakt(5))\n", own: true},
		"a longer wish, his code":            {talk: []string{his, "Дели.", "направи го да приема и числа със запетая, да не дели на нула и го тествай с 5 и 0"}, want: divides},
		"a long message of something else":   {talk: []string{ask, herWrote, "утре ще ходя при майка ми и после ще трябва да пусни пералнята, защото той кодът на вратата не работи"}},
		"a very long one":                    {talk: []string{ask, herWrote, strings.Repeat("и още нещо ", 14) + "и я пусни"}},
		"something else is to be run":        {talk: []string{ask, herWrote, "пусни ми музика за вечерта"}},
		"new code, to be run when it is one": {talk: []string{ask, herWrote, "напиши ми функция за сбор и я пусни"}},
	} {
		h, times := talkOf(c.talk...)
		p, at, _ := pastedToRun(c.talk[len(c.talk)-1], h, times)
		if c.want == "" && c.other == "" {
			assert.Nil(t, p, name)
			continue
		}
		if !assert.NotNil(t, p, name) {
			continue
		}
		assert.Equal(t, c.own, p.own, name)
		assert.Equal(t, c.other, p.other, name)
		assert.True(t, coderun.Same(c.want, p.code), "%s: %s", name, p.code)
		assert.False(t, at.IsZero(), name)
	}
	h, times := talkOf(ask, herWrote, "какво прави кодът?")
	_, _, seen := pastedToRun("какво прави кодът?", h, times)
	assert.True(t, seen, "an answer that says it ran is watched")
}

func TestWhoWantsNewCodeRun(t *testing.T) {
	for message, want := range map[string]bool{
		"напиши ми функция за факториел и я пусни": true, "напиши ми код за сбор на числа и го тествай": true, "дай ми кратък скрипт на python и пробвай го": true, "напиши кода и го изпълни": true, "write me a small script and run it": true,
		"напиши ми скрипт, който намира файл и да го изпълни": false, "напиши ми функция за факториел": false, "направи промяна в кода и го пусни": false, "поправи го и го пусни": false, "напиши ми функция, но не я пускай": false, "напиши ми функция, но още не я тествай": false, "напиши ми писмо и го пробвай": false,
	} {
		assert.Equal(t, want, wantsItRun(message), message)
	}
}

func TestHerOwnCodeIsRun(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, model, o := codeEnv(t, place, "other")
	say := func(session, text, answer string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(answer)}
		place.codes = nil
		return streamedText(t, sendMessage(t, o, e.userID, session, text))
	}
	say("o1", "напиши ми функция за факториел", herWrote)
	assert.Empty(t, place.codes, "never by itself")

	out := say("o1", "пусни я", "Работи.")
	require.Len(t, place.codes, 1)
	assert.True(t, coderun.Same(factorial+"print(fakt(5))\n", place.codes[0]))
	assert.Contains(t, out, "▶️ Пуснах моя код в затворено място: свърши без грешка.")
	note := lastUserOf(t, model)
	assert.Contains(t, note, ownRunStart+", in a closed place on this computer")
	assert.Contains(t, note, "he knows it as the code of your earlier answer. It ran as you wrote it there. What happened:")
	assert.Equal(t, "пусни я", strings.TrimSpace(withoutClosingNote(note)))

	// What she corrects in it then is run after the answer, as with his.
	place.next = []string{brokePasted()}
	out = say("o1", "пусни я", "Ето по-добра:\n```python\ndef fakt(n):\n    return n\n```")
	assert.Len(t, place.codes, 2)
	assert.Contains(t, out, "▶️ Пуснах и моя код с поправеното в `fakt` в затворено място: свърши без грешка. Изписа `здравей`.")

	say("o2", "напиши ми код на Ruby за поздрав", "```ruby\nputs 1\n```")
	assert.Contains(t, say("o2", "пусни го", "Не мога."), "ℹ️ Не съм пускала моя код: тук мога да пускам само Python.")
	assert.Contains(t, lastUserOf(t, model), ownNotRunStart+": only Python can be run here, and it is ruby.")

	// The lines are not hers to write.
	for _, line := range []string{"▶️ Пуснах моя код в затворено място: свърши без грешка.", "▶️ Пуснах новия си код в затворено място: свърши без грешка.", ownNotThere} {
		say("o3", "какво прави?\n"+divides, "Дели.\n\n"+line)
		assert.Equal(t, "Дели.", storedAnswer(t, e, "o3"))
	}
}

// "Напиши ми … и го пусни": the code of the answer runs after it.
func TestNewCodeIsRunAfterTheAnswer(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, model, o := codeEnv(t, place, "w", [2]string{"danni.csv", "а;б"}, [2]string{"old.py", "print(1)"})
	say := func(session, text, answer string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(answer)}
		place.codes = nil
		return streamedText(t, sendMessage(t, o, e.userID, session, text))
	}
	const ask = "напиши ми функция за факториел и я пусни"
	out := say("w1", ask, herWrote)
	require.Len(t, place.codes, 1)
	assert.True(t, coderun.Same(factorial+"print(fakt(5))\n", place.codes[0]))
	assert.Contains(t, out, "▶️ Пуснах новия си код в затворено място: свърши без грешка. Изписа `здравей`.")
	assert.NotContains(t, out, "⚠️")
	note := lastUserOf(t, model)
	assert.Contains(t, note, ownWillRun)
	assert.Equal(t, ask, strings.TrimSpace(withoutClosingNote(note)))
	_, rec, _ := passportOf(t, e, "w1")
	assert.Equal(t, "will_run", stepOf(t, rec, passport.StepCodeRun).What)
	assert.Equal(t, "ran", stepOf(t, rec, passport.StepMended).What)
	say("w1", "поправи го", "Добре.")
	assert.Contains(t, lastUserOf(t, model), mendedBeforeStart+", and he read this line under it: ▶️ Пуснах новия си код")

	assert.NotContains(t, say("w3", ask, "Пуснах я и работи.\n"+herWrote), "⚠️", "it did run, and the line says how")

	assert.Contains(t, say("w2", ask, "Не знам как."), ownNotThere)
	assert.Empty(t, place.codes)
	place.next = []string{"none"}
	assert.Contains(t, say("w2", ask, herWrote), ownNoPlace)

	// Attached code is not what he wants run now, and stands next to it.
	say("w", ask, herWrote)
	require.Len(t, place.codes, 1)
	assert.Contains(t, place.codes[0], "fakt")
	assert.ElementsMatch(t, []string{"danni.csv", "old.py", pastedFile}, place.files)
}

// With code attached, a command is about hers only when he asked for it after the file.
func TestHerCodeAndAttachedCode(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, model, o := codeEnv(t, place, "f", [2]string{"smetka.py", divides})
	say := func(text, answer string) string {
		model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk(answer)}
		return streamedText(t, sendMessage(t, o, e.userID, "f", text))
	}
	say("какво е това в кода?", "Пример:\n```python\nprint('здравей')\n```")
	assert.Contains(t, say("пусни го", "Да."), "▶️ Пуснах „smetka.py“", "she showed something on the way")
	say("напиши ми функцията вярно", saysFixed)
	assert.Contains(t, say("пусни го", "Да."), "▶️ Пуснах и „smetka.py“ с поправеното по-рано в `f`")
	say("напиши ми функция за факториел", herWrote)
	assert.Contains(t, say("пусни го", "Да."), "▶️ Пуснах моя код")
	e.attach(t, e.userID, "f", "nov.py", "print(2)")
	assert.Contains(t, say("пусни го", "Да."), "▶️ Пуснах „nov.py“", "the newest code is the file")
}
