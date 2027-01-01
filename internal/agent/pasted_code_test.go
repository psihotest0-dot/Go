package agent

import (
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/passport"
)

// Which part of a message is the code, and whether its words command a run.
func TestCodeAndTheWordsAroundIt(t *testing.T) {
	for name, c := range map[string]struct {
		message, code, other string
		run                  bool
	}{
		"the command above":             {message: "пусни този код:\nimport math\n\nprint(math.pi)", code: "import math\n\nprint(math.pi)\n", run: true},
		"the command below":             {message: "def f(n):\n    return 1 / n\n\nf(0)\n\nтествай го и ми кажи какво излиза", code: "def f(n):\n    return 1 / n\n\nf(0)\n", run: true},
		"right after the code":          {message: "def f(n):\n    return 1 / n\nf(0) пусни го", code: "def f(n):\n    return 1 / n\nf(0)\n", run: true},
		"after an indented line":        {message: "for i in range(3):\n    print(i / 2) моля те, пусни го.", code: "for i in range(3):\n    print(i / 2)\n", run: true},
		"after the word return":         {message: "def f(a, b):\n    return a / b пусни го", code: "def f(a, b):\n    return a / b\n", run: true},
		"in front of the first line":    {message: "пусни import math\nprint(math.pi)", code: "import math\nprint(math.pi)\n", run: true},
		"one line":                      {message: "пусни това: print(sum(range(10)))", code: "print(sum(range(10)))\n", run: true},
		"one line in quotes":            {message: "пусни `print(2 + 2)` и ми кажи", code: "print(2 + 2)", run: true},
		"in a block":                    {message: "ето го:\n```python\n  x = 5\n  print(x)\n```\nизпълни го", code: "x = 5\nprint(x)\n", run: true},
		"a block without a language":    {message: "run it\n```\nx = 5\nprint(x)\n```", code: "x = 5\nprint(x)\n", run: true},
		"a block and what it wrote":     {message: "пробвай го\n```py\nprint(1 / 0)\n```\nдава ми\n```\nZeroDivisionError\n```", code: "print(1 / 0)\n", run: true},
		"a comment above, a text in it": {message: "стартирай го\n# сметка\nТЕКСТ = \"\"\"\nпървият ред\n\"\"\"\nprint(ТЕКСТ)\n", code: "# сметка\nТЕКСТ = \"\"\"\nпървият ред\n\"\"\"\nprint(ТЕКСТ)\n", run: true},
		"a query in it":                 {message: "пусни го\nimport sqlite3\nq = \"\"\"\nSELECT 1\n\"\"\"\nprint(q)", code: "import sqlite3\nq = \"\"\"\nSELECT 1\n\"\"\"\nprint(q)\n", run: true},
		"with its error":                {message: "print(1 / 0)\nTraceback (most recent call last):\n  File \"a.py\", line 1, in <module>\n    print(1 / 0)\nZeroDivisionError: division by zero\nпусни го", code: "print(1 / 0)\n", run: true},
		"can you":                       {message: "x = 5\nprint(x)\nможеш ли да го пуснеш?", code: "x = 5\nprint(x)\n", run: true},

		"only to be checked":           {message: "провери кода за грешки\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n"},
		"a question":                   {message: "работи ли това?\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n"},
		"the command is in the code":   {message: "какво прави\nprint(\"пусни го\")\ntest(run)", code: "print(\"пусни го\")\ntest(run)\n"},
		"a name in the code":           {message: "обясни ми\nasync def f():\n    await run", code: "async def f():\n    await run\n"},
		"the command in a comment":     {message: "обясни ми\nx = 5\nprint(x)  # после пусни го", code: "x = 5\nprint(x)  # после пусни го\n"},
		"not to be run":                {message: "прочети го, но не го пускай\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n"},
		"not to be run, after it":      {message: "x = 5\nprint(x) не го пускай", code: "x = 5\nprint(x)\n"},
		"to be explained before a run": {message: "преди да го пуснеш, кажи ми какво прави\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n"},
		"try to do something else":     {message: "пробвай да ми обясниш\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n"},
		"it does not start for him":    {message: "при мен не стартира, пусни го\nx = 5\nprint(x)", code: "x = 5\nprint(x)\n", run: true},

		"Go":                  {message: "пусни го\npackage main\n\nfunc main() {\n\tprintln(1)\n}", other: "Go", run: true},
		"JavaScript":          {message: "const x = 5;\nconsole.log(x);\nпусни го", other: "JavaScript", run: true},
		"a block of bash":     {message: "изпълни това\n```bash\nls -la\n```", other: "bash", run: true},
		"no code":             {message: "Пусни ми една хубава песен (тиха) за вечерта: нещо спокойно"},
		"a function by name":  {message: "пусни функцията: razdeli(100, 5)"},
		"a list to buy":       {message: "Запомни:\n- мляко (2 бр.)\n- хляб\nпусни и прането"},
		"a sum":               {message: "пробвай да сметнеш 5 * (3 + 2) = колко"},
		"an error by itself":  {message: "Traceback (most recent call last):\n  File \"a.py\", line 1, in <module>\n    print(1 / 0)\nZeroDivisionError: division by zero\nтествай пак"},
		"English about games": {message: "I want to run for president\nif you help me"},
	} {
		t.Run(name, func(t *testing.T) {
			p := pastedCode(c.message)
			if c.code == "" && c.other == "" {
				assert.Nil(t, p, "%+v", p)
				return
			}
			require.NotNil(t, p)
			assert.Equal(t, c.other, p.other)
			if c.other == "" {
				assert.Equal(t, c.code, p.code)
			}
			assert.Equal(t, c.run, commandsRun(p.words), p.words)
		})
	}
}

// "Пусни го" runs what he wrote in one of his last messages.
func TestABareCommandIsAboutTheLastCode(t *testing.T) {
	user := func(text string) openai.ChatCompletionMessage {
		return openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: text}
	}
	hers := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Ето:\n```python\nprint('неин')\n```"}
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	find := func(last string, before ...openai.ChatCompletionMessage) (*pasted, time.Time, bool) {
		history := append(before, user(last))
		times := make([]time.Time, len(history))
		for i := range times {
			times[i] = at.Add(time.Duration(i) * time.Minute)
		}
		return pastedToRun(last, history, times)
	}
	old, code := user("какво прави?\nprint('старо')"), user("а това?\nprint('ново')")
	for _, command := range []string{"пусни го", "Изпълни кода.", "тествай", "добре, пусни пак", "можеш ли да го пуснеш и да ми кажеш какво изписва?", "стартирай програмата"} {
		p, when, seen := find(command, old, hers, code, hers)
		require.NotNil(t, p, command)
		assert.Equal(t, "print('ново')\n", p.code, "the newest of his, and never hers")
		assert.True(t, p.earlier && seen)
		assert.Equal(t, command, p.words)
		assert.Equal(t, at.Add(2*time.Minute), when)
	}
	for _, other := range []string{"Пусни музика", "пусни прикачения файл, не това", "не го пускай", "работи ли?", "пусни ми, моля те, нещо весело и ново", "благодаря"} {
		p, _, seen := find(other, old, hers, code, hers)
		assert.Nil(t, p, other)
		assert.False(t, seen, other)
	}
	_, _, seen := find("има ли грешки в кода?", code, hers)
	assert.True(t, seen, "an answer that says it ran is watched")
	yes := openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: "Да."}
	p, _, _ := find("пусни го", code, hers, user("едно"), yes, user("две"), yes, user("три"))
	assert.Nil(t, p, "too long ago")
	p, _, _ = find("пусни го", user("напиши ми код"), hers)
	require.NotNil(t, p)
	assert.True(t, p.own && p.asked, "the only code of the talk is hers")
}

func TestPastedCodeIsRunOnlyOnACommand(t *testing.T) {
	const code = "def f(n):\n    return 1 / n\nf(0)\n"
	broke := strings.Replace(brokeAtTwo, "smetka.py", pastedFile, 1)
	place := &codePlace{report: broke}
	e, model, o := codeEnv(t, place, "other")
	say := func(session, text string) string {
		model.Requests = nil
		return streamedText(t, sendMessage(t, o, e.userID, session, text))
	}

	out := say("p1", "провери кода за грешки\n"+code)
	assert.Empty(t, place.ran, "only read")
	assert.NotContains(t, out, "▶️")

	// What stands in the code is no question to the server.
	out = say("p1", "пусни го\n"+code+"print('what can you do')")
	require.Equal(t, []string{pastedFile}, place.ran)
	assert.Contains(t, out, "▶️ Пуснах кода ти в затворено място: спря с грешка на ред 2: `ZeroDivisionError: division by zero`")
	note := lastUserOf(t, model)
	assert.Contains(t, note, pastedRunStart+", in a closed place on this computer")
	assert.Contains(t, note, "kod.py is only the name the server gave it")
	assert.Contains(t, note, "(kod.py, line 2: `return 1 / n`)")
	assert.Equal(t, "пусни го\n"+code+"print('what can you do')", withoutClosingNote(note), "the note is none of his words")
	_, rec, _ := passportOf(t, e, "p1")
	assert.Equal(t, "ran", stepOf(t, rec, passport.StepCodeRun).What)

	// The line is not hers to write, and a run that was not is no longer told of.
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Пуснах го и работи.\n\n▶️ Пуснах кода ти в затворено място: свърши без грешка.")}
	say("p2", "какво прави този код?\n"+code)
	assert.Len(t, place.ran, 1)
	assert.Equal(t, "Пуснах го и работи.\n\n"+notRunCorrection, storedAnswer(t, e, "p2"))

	// Now the command alone.
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Дели на нула.")}
	assert.Contains(t, say("p2", "пусни го"), "▶️ Пуснах кода ти")
	assert.Len(t, place.ran, 2)

	assert.Contains(t, say("p3", "пусни го\npackage main\nfunc main() {}"), "ℹ️ Не съм пускала кода ти: тук мога да пускам само Python.")
	assert.Contains(t, lastUserOf(t, model), pastedNotRunStart+": only Python can be run here, and it is Go.")
	assert.Len(t, place.ran, 2)
}

func TestPastedCodeAndAttachedFiles(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, _, o := codeEnv(t, place, "a", [2]string{"danni.csv", "а;б"}, [2]string{"old.py", "print(1)"})
	say := func(text string) string { return streamedText(t, sendMessage(t, o, e.userID, "a", text)) }

	assert.Contains(t, say("пусни го\nprint(open('danni.csv').read())"), "▶️ Пуснах кода ти")
	assert.ElementsMatch(t, []string{"danni.csv", "old.py", pastedFile}, place.files, "it may open what is attached")
	say("пусни го")
	assert.Equal(t, []string{pastedFile, pastedFile}, place.ran, "the code was pasted after the file")

	e.attach(t, e.userID, "a", "new.py", "print(2)")
	assert.Contains(t, say("пусни го"), "▶️ Пуснах „new.py“", "now the file is newer")
	say("не го пускай, само го провери")
	say("само го прегледай за грешки")
	assert.Len(t, place.ran, 3, "an attached file too is only read when he says so")
}

func storedAnswer(t *testing.T, e *attachmentEnv, session string) string {
	t.Helper()
	var stored string
	require.NoError(t, e.db.SqlDB.QueryRowContext(t.Context(), "SELECT content FROM messages WHERE user_id = $1 AND session_id = $2 AND role = 'assistant' ORDER BY created_at DESC LIMIT 1", e.userID, session).Scan(&stored))
	return stored
}
