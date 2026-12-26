package agent

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/coderun"
	"go-monolith/internal/program"
	"go-monolith/internal/userfiles"
)

func TestWhichWordsKeepCodeAsAProgram(t *testing.T) {
	for message, want := range map[string]bool{
		"запази го като програма": true, "Запази кода като програма „Сметало“": true, "запиши го в програмите": true, "сложи я в папка Програми": true, "можеш ли да го запазиш като отделна програма?": true,
		"запази поправения код като програма с име Лихви": true, "направи го на програма": true, "направи от него програма": true, "превърни този код в програма": true, "save it as a program": true, "запази моя код като програма": true,
		"не го запазвай като програма": false, "не искам да го запазиш като програма": false, "запази ли го като програма?": false, "запази програмата": false, "запази рецептата в програмите за готвене": false,
		"направи ми програма за склад": false, "запази го като програма за тренировки": false, "какви програми имам?": false, "запази го като файл": false, "добави отстъпка в програмата": false, "добави това в програмата": true,
	} {
		assert.Equal(t, want, codeanswers.KeepsCode(message), message)
	}
}

// "Добави това в програмата" made a new program of the code, next to the one it was meant for (2026-12-26).
func TestCodeIsPutIntoTheProgramThatIsThere(t *testing.T) {
	const discount = "\n```python\ndef otstupka(cena, procent):\n    return cena * (1 - procent / 100)\n```"
	place := &codePlace{report: wentWell}
	e, reader, maker := keepTalk(t, place, changeReadAs("change", "Лихви", `"да смята отстъпка"`), changeReadAs("change", "Склад", ``),
		changeReadAs("change", "Лихви", `"функцията за отстъпка"`), changeReadAs("change", "Склад", `"да смята с otstupka"`), `{"name": "Друго", "what": "Смята.", "use": "", "commands": []}`)
	maker.folders = []string{"Склад", "Лихви"}

	// The code stands in the message.
	out := streamedText(t, e.say(t, "s", "добави това в програмата:"+discount))
	assert.Contains(t, out, "Ето какво ще сменя в „Склад“:\n• да смята отстъпка\n• да има и кода от разговора: `otstupka`\n")
	assert.Contains(t, out, "Да започна ли?")
	assert.Contains(t, e.waitingOrder(t).Change.Said[0], "return cena * (1 - procent / 100)", "the code goes with the order")
	e.say(t, "s", "не")

	// It was written earlier, and the reader found nothing to say of it.
	e.answers(t, "s", "напиши ми функция на python за отстъпка", "Ето:"+discount)
	out = streamedText(t, e.say(t, "s", "добави я в програмата"))
	assert.Contains(t, out, "Ето какво ще сменя в „Склад“:\n• да има и кода от разговора: `otstupka`")
	assert.Contains(t, reader.read[1], "return cena * (1 - procent / 100)")
	assert.NotContains(t, reader.read[1], "new_program", "that it is a change is known")
	assert.Contains(t, e.waitingOrder(t).Change.Said[0], "return cena * (1 - procent / 100)")
	e.say(t, "s", "не")

	// By its name, and with a verb that alone opens no door.
	for _, m := range []string{"запиши го в Лихви", "вмъкни го към програмата Лихви"} {
		e.answers(t, m, "напиши ми функция на python за отстъпка", "Ето:"+discount)
		out = streamedText(t, e.say(t, m, m))
		assert.Contains(t, out, "Ето какво ще сменя в „Лихви“", m)
		assert.NotContains(t, out, "кода от разговора", "the list has it")
	}
	assert.Empty(t, maker.kept)
	assert.Empty(t, place.ran, "it is tried in the program, not alone")

	// Among the programs, or under a name none of them has, it is a new one.
	e.answers(t, "new", "напиши ми функция на python за отстъпка", "Ето:"+discount)
	e.say(t, "new", "сложи го в програмите")
	require.Len(t, maker.kept, 1)
	e.say(t, "new", "сложи го в програмата „Отстъпки“")
	require.Len(t, maker.kept, 2)
	assert.Equal(t, "Отстъпки", maker.kept[1].order.Name)
}

// While a proposal waits, the code goes into it; the list says so also when the reader does not.
func TestCodeIsPutIntoTheProposalThatWaits(t *testing.T) {
	const discount = ":\n```python\ndef otstupka(cena, procent):\n    return cena * (1 - procent / 100)\n```"
	e, _, maker := keepTalk(t, &codePlace{report: wentWell}, `{"message": "program", "name": "Сметало", "what": "Сметало.", "wants": ["да събира"]}`, `{"message": "answers", "name": "Сметало", "what": "Сметало.", "wants": ["да събира"]}`,
		changeReadAs("change", "Склад", `"печат на етикети"`), changeReadAs("answers", "Склад", `"печат на етикети", "да смята крайна цена"`), changeReadAs("answers", "Склад", `"печат на етикети", "да смята крайна цена", "до 50 процента"`))
	maker.folders = []string{"Склад"}
	e.say(t, "s", "направи ми програма сметало, която да събира")
	assert.Contains(t, streamedText(t, e.say(t, "s", "добави и това в програмата"+discount)), "• да събира\n• да има и кода от разговора: `otstupka`")
	assert.Contains(t, strings.Join(e.waitingOrder(t).Said, "\n"), "return cena * (1 - procent / 100)")
	e.say(t, "s", "не")

	e.say(t, "s", "добави в програмата печат на етикети")
	assert.Contains(t, streamedText(t, e.say(t, "s", "добави това в програмата"+discount)), "• печат на етикети\n• да смята крайна цена\n")
	assert.Contains(t, streamedText(t, e.say(t, "s", "но до 50 процента")), "• печат на етикети\n• да смята крайна цена\n• до 50 процента\n", "what the code does is not lost with a correction")
	assert.Empty(t, maker.kept)
}

func TestCodeThatIsNotPutIn(t *testing.T) {
	const discount = "\n```python\ndef otstupka(cena, procent):\n    return cena * (1 - procent / 100)\n```"
	e, reader, maker := keepTalk(t, &codePlace{report: wentWell}, `{"name": "Отстъпка", "what": "Смята отстъпка.", "use": "", "commands": []}`, changeReadAs("change", "Отстъпка", `"да смята отстъпка"`))

	// With no program yet there is nothing to put it in.
	e.say(t, "none", "добави това в програмата:"+discount)
	require.Len(t, maker.kept, 1)
	read := len(reader.read)

	long := "добави това в програмата:\n```python\n" + strings.Repeat("print('много дълъг ред с код')\n", 160) + "```"
	assert.Contains(t, streamedText(t, e.say(t, "long", long)), "Сложи го като отделен файл, например „dobavka.py“, в папката на програмата")

	e.answers(t, "ruby", "напиши ми код на Ruby за поздрав", "```ruby\nputs 1\n```")
	assert.Contains(t, streamedText(t, e.say(t, "ruby", "добави го в програмата")), "последният код в разговора е на ruby, а програмите ти са на Python")

	// Code next to an attached program: that is the program he means.
	e.attach(t, e.userID, "file", "sklad.py", "print(1)\n")
	assert.Contains(t, e.answers(t, "file", "добави това в програмата:"+discount, "Ето я цялата."), "Ето я цялата.")
	assert.Len(t, maker.kept, 1)
	assert.Len(t, reader.read, read, "nothing of these is read")

	// The attached file itself is what is put in.
	e.attach(t, e.userID, "file2", "dobavka.py", "print(1)\n")
	assert.Contains(t, streamedText(t, e.say(t, "file2", "добави го в програмата")), "Ето какво ще сменя в „Отстъпка“")
	require.Len(t, reader.read, read+1)
	assert.Contains(t, reader.read[read], "print(1)")
}

func keepTalk(t *testing.T, place *codePlace, answers ...string) (e *taskRunEnv, reader *projectReader, maker *programChanger) {
	t.Helper()
	e, reader, maker = changeTalk(t, nil, answers...)
	e.o.WithCodeRuns(coderun.New(place, analysisModel(t, docTopic{})))
	return e, reader, maker
}

func (e *taskRunEnv) answers(t *testing.T, session, message, answer string) string {
	t.Helper()
	e.model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk(answer)}
	return streamedText(t, e.say(t, session, message))
}

func TestCodeOfTheTalkIsKeptAsAProgram(t *testing.T) {
	place := &codePlace{report: `{"runs": [{"out": "120"}]}`}
	e, reader, maker := keepTalk(t, place, `{"name": "Факториел", "what": "Смята факториел.", "use": "Показва факториела на 5.", "commands": ["python main.py 5"]}`)
	e.answers(t, "k", "напиши ми функция за факториел", herWrote)
	asked := len(e.model.Requests)

	out := streamedText(t, e.say(t, "k", "запази го като програма"))
	require.Len(t, maker.kept, 1, out)
	kept := maker.kept[0]
	assert.Equal(t, "Факториел", kept.order.Name)
	require.Len(t, kept.files, 2)
	assert.Equal(t, program.MainFile, kept.files[0].Name)
	assert.True(t, coderun.Same(factorial+"print(fakt(5))\n", kept.files[0].Text), kept.files[0].Text)
	assert.Equal(t, "Смята факториел.\n\nПуска се с двоен клик на „Пусни“ в тази папка, или от нея с: python main.py\n\nПоказва факториела на 5.\n", program.Text(kept.files, program.ReadmeFile), "the code reads no command")
	assert.Equal(t, []string{program.MainFile}, place.ran, "it is tried as it is kept")
	assert.Equal(t, "Пробвах я в затворено място: свърши без грешка. Изписа `120`.", kept.went)
	assert.Contains(t, reader.read[0], "It printed:\n<<<\n120")
	assert.Contains(t, out, "Готово: запазих моя код като програма „Факториел“: Смята факториел.\n\nПробвах я в затворено място: свърши без грешка. Изписа `120`.\n\nПапката: C:\\Lili\\Програми\\Факториел")
	assert.Contains(t, out, "Кодът се вижда и тук, във файла: Факториел - програма.md")
	assert.Contains(t, out, "двоен клик на файла „Пусни“ в папката ѝ. Показва факториела на 5.")
	assert.NotContains(t, out, "▶️", "that line is of the answers of the model")
	assert.Equal(t, asked, len(e.model.Requests), "the code answers")

	// His code is newer now, and he gives the name.
	e.answers(t, "k", "какво прави?\n"+divides, "Дели.")
	place.report, reader.answers = brokeAtTwo, []string{`{"name": "Друго", "what": "Дели.", "use": "", "commands": []}`}
	out = streamedText(t, e.say(t, "k", "запази кода като програма „Деление на две“"))
	require.Len(t, maker.kept, 2, out)
	assert.Equal(t, "Деление на две", maker.kept[1].order.Name)
	assert.True(t, coderun.Same(divides, maker.kept[1].files[0].Text))
	assert.Contains(t, out, "запазих кода ти като програма „Деление на две“: Дели.\n\nПробвах я в затворено място: спря с грешка")

	// The program is what the talk is about now.
	reader.answers = []string{changeReadAs("change", "Деление на две", `"да пита за число"`)}
	assert.Contains(t, streamedText(t, e.say(t, "k", "добави да пита за число")), "Ето какво ще сменя в „Деление на две“:")
}

func TestTheCorrectedCodeIsKept(t *testing.T) {
	const answer = `{"name": "Деление", "what": "Дели.", "use": "", "commands": []}`
	place := &codePlace{report: `{"runs": [{}]}`}
	e, _, maker := keepTalk(t, place, answer, answer)
	e.answers(t, "k", "какво прави?\n"+divides, saysFixed)
	out := streamedText(t, e.say(t, "k", "запази го като програма"))
	require.Len(t, maker.kept, 1, out)
	assert.False(t, coderun.Same(divides, maker.kept[0].files[0].Text), "with what she corrected")
	assert.Contains(t, out, "запазих кода ти с поправеното в `")
	assert.Contains(t, out, "като я пуснеш, няма да покаже нищо")

	e.say(t, "k", "запази моя код като програма")
	require.Len(t, maker.kept, 2)
	assert.True(t, coderun.Same(divides, maker.kept[1].files[0].Text))
}

func TestAttachedCodeIsKeptWithWhatItUses(t *testing.T) {
	place := &codePlace{report: wentWell}
	e, _, maker := keepTalk(t, place, `{"name": "Склад", "what": "Брои стока.", "use": "", "commands": []}`)
	e.attach(t, e.userID, "k", "ceni.py", "HLQB = 2\n")
	e.attach(t, e.userID, "k", "бележки.csv", "а;1\n")
	e.attach(t, e.userID, "k", "drugo.csv", "а;1\n")
	e.attach(t, e.userID, "k", "sklad.py", "import ceni\nprint(ceni.HLQB, open('бележки.csv').read())\n")
	out := streamedText(t, e.say(t, "k", "запази го като програма"))
	require.Len(t, maker.kept, 1, out)
	var names []string
	for _, f := range maker.kept[0].files {
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{"main.py", "ceni.py", "README.txt"}, names)
	assert.ElementsMatch(t, []string{"main.py", "ceni.py", "бележки.csv"}, place.files, "it is tried with all it uses")
	assert.Contains(t, out, "запазих „sklad.py“ като програма „Склад“")
	assert.Contains(t, out, "Кодът ползва и „бележки.csv“: сложи го в папката ѝ")
}

func TestCodeThatIsNotKept(t *testing.T) {
	place := &codePlace{report: `{"broken": [{"file": "main.py", "line": 1, "error": "SyntaxError: invalid syntax"}], "runs": []}`}
	e, _, maker := keepTalk(t, place)
	assert.Contains(t, streamedText(t, e.say(t, "none", "запази го като програма")), "Не намирам код в последните ни съобщения.")

	e.answers(t, "broken", "какво прави?\n"+divides, "Дели.")
	assert.Contains(t, streamedText(t, e.say(t, "broken", "запази го като програма")), "Не съм го запазила: Python не може да прочете кода ти — грешка в писането на ред 1: `SyntaxError: invalid syntax`. Кажи „поправи го“")

	e.answers(t, "ruby", "напиши ми код на Ruby за поздрав", "```ruby\nputs 1\n```")
	assert.Contains(t, streamedText(t, e.say(t, "ruby", "запази го като програма")), "Не съм го запазила: това е ruby")
	assert.Empty(t, maker.kept)

	// The place is down and the model does not answer: the code is kept all the same, and it is said.
	place.down = true
	e.answers(t, "down", "какво прави?\n"+divides, "Дели.")
	out := streamedText(t, e.say(t, "down", "запази го като програма с име Моето деление"))
	require.Len(t, maker.kept, 1, out)
	assert.Equal(t, "Моето деление", maker.kept[0].order.Name)
	assert.Contains(t, out, "Не съм я пробвала")
	assert.True(t, strings.HasPrefix(maker.kept[0].went, "Не е пробвана"))

	maker.noKeep = userfiles.ErrTooManyPrograms
	assert.Contains(t, streamedText(t, e.say(t, "down", "запази го като програма")), "папката с програмите е пълна (100)")
}
