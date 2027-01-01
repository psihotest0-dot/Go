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
	dividesFixed = "def f(n):\n    if n == 0:\n        return 0\n    return 1 / n\n"
	saysFixed    = "Дели на нула. Така е добре:\n```python\n" + dividesFixed + "```"
	fixedLine    = "▶️ Пуснах и кода ти с поправеното в `f` в затворено място: свърши без грешка. Изписа `здравей`."
)

func brokePasted() string { return strings.Replace(brokeAtTwo, "smetka.py", pastedFile, 1) }

// What an answer corrects in code that ran for it is run after it; code that was only read is not.
func TestWhatTheAnswerCorrectsIsRun(t *testing.T) {
	place := &codePlace{report: wentWell, next: []string{brokePasted()}}
	e, model, o := codeEnv(t, place, "other")
	say := func(session, text string, answers ...string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(strings.Join(answers, ""))}
		return streamedText(t, sendMessage(t, o, e.userID, session, text))
	}

	out := say("m1", "пусни го\n"+divides, saysFixed)
	assert.Contains(t, out, "спря с грешка на ред 2: `ZeroDivisionError: division by zero`\n\n"+fixedLine)
	require.Len(t, place.codes, 2)
	assert.Equal(t, divides, place.codes[0])
	assert.True(t, coderun.Same(dividesFixed+"print('начало')\nf(0)\n", place.codes[1]), place.codes[1])
	assert.Contains(t, lastUserOf(t, model), "write the whole corrected program in one ```python block")
	assert.True(t, strings.HasSuffix(storedAnswer(t, e, "m1"), fixedLine), "it is kept with the answer")
	_, rec, _ := passportOf(t, e, "m1")
	assert.Equal(t, "ran", stepOf(t, rec, passport.StepMended).What)

	// Nothing corrected, or his own code said again.
	for _, answer := range []string{"Дели на нула.", "Ето го:\n```python\n" + divides + "```", "Виж `f(1)`.\n```\nначало\n```"} {
		place.codes = nil
		assert.NotContains(t, say("m2", "пусни го\n"+divides, answer), "▶️ Пуснах и", answer)
		assert.Len(t, place.codes, 1, answer)
	}
	// The lines are not hers to write.
	for _, line := range []string{"▶️ Пуснах и поправения код в затворено място: свърши без грешка.", "▶️ Пуснах и кода ти с поправеното в `f` в затворено място: свърши без грешка.", "ℹ️ Поправен код не съм пускала: няма."} {
		say("m2", "какво прави?\n"+divides, "Дели.\n\n"+line)
		assert.Equal(t, "Дели.", storedAnswer(t, e, "m2"))
	}
	// Only read.
	place.codes = nil
	assert.NotContains(t, say("m3", "провери кода за грешки\n"+divides, saysFixed), "▶️")
	assert.Empty(t, place.codes)

	// He asked for it to be corrected and run.
	assert.Contains(t, say("m4", "поправи го и го пусни\n"+divides, "Сложи проверка за нула."), mendedNotThere)
	place.next = []string{wentWell, "none"}
	assert.Contains(t, say("m4", "поправи го и го пусни\n"+divides, saysFixed), mendedNoPlace)
	place.next = []string{wentWell, "none"}
	assert.NotContains(t, say("m4", "пусни го\n"+divides, saysFixed), "Поправен код")
}

// Which code a command alone runs: his and hers, or the one he names.
func TestACommandRunsHisCodeAndHers(t *testing.T) {
	place, session := &codePlace{report: wentWell}, "c1"
	e, model, o := codeEnv(t, place, "other")
	say := func(text, answer string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(answer)}
		place.codes = nil
		return streamedText(t, sendMessage(t, o, e.userID, session, text))
	}
	hers, again := dividesFixed+"print('начало')\nf(0)\n", "def f(n):\n    return 1 / n if n else 0\nprint('начало')\nf(0)\n"
	ran := func(want ...string) {
		t.Helper()
		require.Len(t, place.codes, len(want))
		for i := range want {
			assert.True(t, coderun.Same(want[i], place.codes[i]), place.codes[i])
		}
	}
	say("има ли грешки?\n"+divides, saysFixed)
	ran()

	place.next = []string{brokePasted()}
	out := say("пусни го", "Твоят спира при нула, поправеният не.\n```python\n"+dividesFixed+"```")
	ran(divides, hers) // and not once more for the same correction
	assert.NotContains(t, out, "▶️ Пуснах и кода ти с поправеното в")
	assert.Contains(t, out, "▶️ Пуснах кода ти в затворено място: спря с грешка на ред 2")
	assert.Contains(t, out, "\n\n▶️ Пуснах и кода ти с поправеното по-рано в `f` в затворено място: свърши без грешка.")
	note := lastUserOf(t, model)
	assert.Contains(t, note, "It ran as he wrote it, not as you would correct it. What happened:\n1. python kod.py\n   It stopped with an error")
	assert.Contains(t, note, "Then the server ran it as you corrected it in your earlier answers. What happened:\n1. python kod.py\n   It ended without an error.")
	assert.Equal(t, "пусни го", strings.TrimSpace(withoutClosingNote(note)))

	// Written another way it does the same, and the line would only be said twice.
	out = say("пусни го", "Или така:\n```python\ndef f(n):\n    return 1 / n if n else 0\n```")
	assert.Len(t, place.codes, 3)
	assert.Equal(t, 1, strings.Count(out, "▶️ Пуснах и "))

	out = say("пусни поправената версия", "Работи.")
	ran(again)
	assert.Contains(t, out, "▶️ Пуснах кода ти с поправеното в `f` в затворено място: свърши без грешка.")
	assert.Contains(t, lastUserOf(t, model), "It ran as you corrected it in your earlier answers, not as he wrote it.")

	out = say("пусни моя код", saysFixed)
	ran(divides)
	assert.NotContains(t, out, "поправено")

	// A whole program of hers, and one more correction of it in the answer.
	session = "c2"
	whole := strings.Replace(hers, "return 0", "return None", 1)
	say("какво прави?\n"+divides, "Ето:\n```python\n"+whole+"```")
	out = say("тествай твоя вариант", "Може и така:\n```python\ndef f(n):\n    return 1 / (n or 1)\n```")
	ran(whole, "def f(n):\n    return 1 / (n or 1)\nprint('начало')\nf(0)\n")
	assert.Contains(t, out, "▶️ Пуснах поправения код в затворено място: свърши без грешка.\n\n▶️ Пуснах и поправения код в затворено място: свърши без грешка.")

	session = "c3"
	say("какво прави?\n"+divides, "Дели.")
	out = say("пусни поправения код", "Няма такъв.")
	ran()
	assert.Contains(t, out, "ℹ️ Не съм пускала поправения код: в последните ми отговори няма такъв")
	assert.Contains(t, lastUserOf(t, model), pastedNotRunStart+": none of your last answers holds a corrected version")
}

func TestAnAttachedFileIsRunCorrectedToo(t *testing.T) {
	place := &codePlace{report: wentWell, next: []string{brokeAtTwo}}
	e, model, o := codeEnv(t, place, "a", [2]string{"smetka.py", divides})
	say := func(text, answer string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(answer)}
		place.codes = nil
		return streamedText(t, sendMessage(t, o, e.userID, "a", text))
	}
	assert.Contains(t, say("провери кода за грешки", saysFixed), "\n\n▶️ Пуснах и „smetka.py“ с поправеното в `f` в затворено място: свърши без грешка.")
	assert.Len(t, place.codes, 2)

	say("провери кода още веднъж", "Дели на нула.")
	assert.Len(t, place.codes, 1, "a check is of his file")
	out := say("пусни го", "Готово.")
	assert.Len(t, place.codes, 2)
	assert.Contains(t, out, "▶️ Пуснах „smetka.py“ в затворено място: свърши без грешка.\n\n▶️ Пуснах и „smetka.py“ с поправеното по-рано в `f`")
	out = say("тествай сега поправената версия с нула за броя на хората", "Готово.")
	assert.Len(t, place.codes, 1)
	assert.Contains(t, out, "▶️ Пуснах „smetka.py“ с поправеното в `f` в затворено място")

	// The file was changed and attached again: what she corrected in the old one is no longer hers to run.
	e.attach(t, e.userID, "a", "smetka.py", strings.Replace(divides, "начало", "край", 1))
	say("пусни го", "Готово.")
	assert.Len(t, place.codes, 1)
}

// A correction that broke after the answer is told to the model with the next message about it.
func TestTheNextMessageKnowsHowTheCorrectionWent(t *testing.T) {
	place := &codePlace{report: brokePasted()}
	e, model, o := codeEnv(t, place, "other")
	say := func(text, answer string) string {
		model.Requests, model.StreamChunks = nil, []openai.ChatCompletionStreamResponse{textChunk(answer)}
		streamedText(t, sendMessage(t, o, e.userID, "n", text))
		return lastUserOf(t, model)
	}
	say("пусни го\n"+divides, saysFixed)
	assert.NotContains(t, say("благодаря ти, лека вечер", "Лека!"), mendedBeforeStart)
	say("пусни го\n"+divides, saysFixed)
	note := say("поправи го", "Добре.")
	assert.Contains(t, note, mendedBeforeStart+", and he read this line under it: ▶️ Пуснах и кода ти с поправеното в `f` в затворено място: спря с грешка на реда `if n == 0:`: `ZeroDivisionError: division by zero`\n")
	assert.Equal(t, "поправи го", strings.TrimSpace(withoutClosingNote(note)))
	assert.Len(t, place.ran, 4, "a correction alone runs nothing")
	assert.NotContains(t, say("а сега?", "Добре."), mendedBeforeStart)
}

func TestWhoseCodeIsMeant(t *testing.T) {
	for message, want := range map[string]string{
		"пусни поправената версия": "hers", "пусни поправения код": "hers", "пусни твоята": "hers", "тествай твоя код": "hers", "пусни новата версия": "hers", "изпълни втория вариант": "hers", "run the fixed version": "hers", "пусни кода ти": "hers",
		"пусни моя": "his", "пусни моя код": "his", "пусни стария": "his", "пусни първоначалния код": "his", "run my code": "his", "пусни оригинала": "his",
		"пусни моя и твоя": "both", "пусни го": "both", "пусни кода": "both", "пусни го с моя списък": "both", "пусни го с новата цена 5": "both", "пусни го, ако твоята идея е добра за това": "both",
	} {
		c := &codeToTry{}
		c.which(message, nil)
		got := "both"
		if c.onlyHers {
			got = "hers"
		} else if c.onlyHis {
			got = "his"
		}
		assert.Equal(t, want, got, message)
	}
}

// Her code goes on being found while she corrects the same code of his.
func TestTheTalkAboutOneCodeIsLonger(t *testing.T) {
	say := func(role, text string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: role, Content: text}
	}
	user, lili := openai.ChatMessageRoleUser, openai.ChatMessageRoleAssistant
	talk := func(answer string) []openai.ChatCompletionMessage {
		h := []openai.ChatCompletionMessage{say(user, "виж\n"+divides)}
		for range 4 {
			h = append(h, say(lili, answer), say(user, "а още?"))
		}
		return append(h, say(user, "пусни го"))
	}
	p, _, _ := pastedToRun("пусни го", talk(saysFixed), nil)
	require.NotNil(t, p)
	assert.Equal(t, divides, p.code)
	assert.Equal(t, []string{dividesFixed, dividesFixed, dividesFixed, dividesFixed}, p.hers)
	p, _, _ = pastedToRun("пусни го", talk("Ето друго:\n```python\nprint('друго')\n```"), nil)
	require.NotNil(t, p)
	assert.Equal(t, "print('друго')\n", p.code, "his is too long ago, and she wrote something else since")

	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	h, times := talk(saysFixed), []time.Time{}
	for i := range h {
		times = append(times, at.Add(time.Duration(i)*time.Minute))
	}
	assert.Len(t, mendedSince(h, times, at), mendedBack)
	assert.Len(t, mendedSince(h, times, at.Add(6*time.Minute)), 1, "only after the file was attached")
}
