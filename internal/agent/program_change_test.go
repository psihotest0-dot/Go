package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/attachments"
	"go-monolith/internal/program"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/userfiles"
)

// programChanger is a runner that also knows the programs of the person.
type programChanger struct {
	programMaker
	folders []string
	known   map[string]taskrun.Ready
	code    []program.File
	// back are the programs an old version was put back in, noBack what is said instead.
	back   []string
	noBack error
	// crash is the error the program itself kept; kept are the programs made of code of the talk, noKeep is said
	// instead.
	crash  *program.Crash
	kept   []keptProgram
	noKeep error
	// noData: there is nothing of the person in the folder.
	noData bool
}

type keptProgram struct {
	order program.Order
	files []program.File
	went  string
}

func (m *programChanger) ProgramCrash(context.Context, uuid.UUID, string) *program.Crash {
	return m.crash
}

func (m *programChanger) KeepsNothing(context.Context, uuid.UUID, string) bool { return m.noData }

func (m *programChanger) KeepCode(_ context.Context, _ uuid.UUID, order *program.Order, files []program.File, went string) (folder, path, page string, err error) {
	if m.noKeep != nil {
		return "", "", "", m.noKeep
	}
	m.kept, m.folders = append(m.kept, keptProgram{*order, files, went}), append(m.folders, order.Name)
	return order.Name, `C:\Lili\Програми\` + order.Name, order.Name + " - програма.md", nil
}

func (m *programChanger) ProgramFolders(uuid.UUID) ([]string, error) { return m.folders, nil }
func (m *programChanger) ProgramsPath(uuid.UUID) string              { return `C:\Lili\Програми` }

func (m *programChanger) ReadyPrograms(context.Context, uuid.UUID, []string) (map[string]taskrun.Ready, error) {
	return m.known, nil
}

func (m *programChanger) ProgramCode(uuid.UUID, string) ([]program.File, error) {
	if m.code == nil {
		return nil, userfiles.ErrNotFound
	}
	return m.code, nil
}

func (m *programChanger) RestoreProgram(_ context.Context, _ uuid.UUID, folder string) (path, version, aside string, err error) {
	if m.noBack != nil {
		return "", "", "", m.noBack
	}
	m.back = append(m.back, folder)
	return `C:\Lili\Програми\` + folder, `стари версии\2026-12-25 14.05`, `стари версии\2026-12-25 15.00 (отменена)`, nil
}

const traceback = `бесеницата си е добре, но другата ми дава тази грешка:
PS C:\Users\ivan\Lili-files\10bb\Програми\Склад> python main.py sell хляб 2,50
Traceback (most recent call last):
  File "C:\Users\ivan\Lili-files\10bb\Програми\Склад\main.py", line 12, in <module>
ValueError: could not convert string to float: '2,50'`

// changeReadAs is an answer of the reader about a ready program.
func changeReadAs(kind, folder, wants string) string {
	return `{"message": "` + kind + `", "program": "` + folder + `", "wants": [` + wants + `]}`
}

func changeTalk(t *testing.T, folders []string, answers ...string) (*taskRunEnv, *projectReader, *programChanger) {
	t.Helper()
	e, reader := programTalk(t, nil, answers...)
	maker := &programChanger{programMaker: programMaker{ready: true, paid: true}, folders: folders}
	e.o.WithTaskRun(e.plans, maker)
	return e, reader, maker
}

func TestAReadyProgramIsChangedAfterAYes(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад", "Бесеница"}, changeReadAs("change", "Склад", `"отстъпка в проценти при продажба", "печат на фактури"`))
	streamed := len(e.model.Requests)
	out := streamedText(t, e.say(t, "s", "добави в програмата и отстъпка в проценти при продажба"))
	assert.Contains(t, out, "Ето какво ще сменя в „Склад“:\n• отстъпка в проценти при продажба\n\nВсичко друго в нея остава както е.", "the invoices nobody has asked for")
	assert.Contains(t, out, `Папката остава същата, „Програми\Склад“. Пробвам новата версия в затворено място, срещу старата и с копие на данните ти; копието не излиза от компютъра ти, а самите данни не ги пипам.`)
	assert.Contains(t, out, "при него отиват кодът на програмата и тази поръчка, не и данните")
	assert.Contains(t, out, "Да започна ли?")
	assert.Equal(t, streamed, len(e.model.Requests), "the code answers")
	require.Len(t, reader.read, 1)
	assert.Nil(t, e.runningPlan(t))

	out = streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, out, "Започнах")
	assert.Contains(t, out, "и срещу старата")
	running := e.runningPlan(t)
	require.NotNil(t, running)
	assert.Equal(t, "промяна на „Склад“", running.Goal)
	change := taskrun.ProgramOrder(running).Change
	assert.Equal(t, "Склад", change.Folder)
	assert.False(t, change.Fault)
	assert.Equal(t, 1, maker.n)
}

func TestACopiedErrorIsAFaultWithoutTheFoldersOfTheComputer(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Бесеница", "Склад"}, changeReadAs("fault", "Бесеница", ``))
	out := streamedText(t, e.say(t, "s", traceback))
	assert.Contains(t, out, "Ще търся какво не е наред в „Склад“:\n• ValueError: could not convert string to float: '2,50'\n\nПапката", "the path says which program it is")
	assert.NotContains(t, reader.read[0], "ivan")
	change := e.waitingOrder(t).Change
	assert.True(t, change.Fault)
	assert.Contains(t, change.Said[0], `File "main.py", line 12`)
	assert.NotContains(t, change.Said[0], "ivan", "the name of the person's computer goes nowhere")
}

// "Програмата не тръгна": the error stands in its folder, and nobody has to copy it.
func TestTheErrorTheProgramKeptIsUsed(t *testing.T) {
	crash := &program.Crash{At: time.Date(2026, 12, 25, 19, 40, 12, 0, time.Local), Command: "python main.py sell хляб 2,50",
		Text: "Traceback (most recent call last):\n  File \"main.py\", line 12, in <module>\nValueError: could not convert string to float: '2,50'"}
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("fault", "Склад", ``), changeReadAs("answers", "Склад", `"не тръгва", "да приема и запетая"`),
		changeReadAs("fault", "Склад", `"дава грешен остатък"`), changeReadAs("fault", "Склад", `"спря с грешка"`))
	maker.crash = crash
	out := streamedText(t, e.say(t, "s", "програмата не тръгна"))
	assert.Contains(t, out, "Ще търся какво не е наред в „Склад“:\n• ValueError: could not convert string to float: '2,50'")
	assert.Contains(t, out, "Грешката я намерих в папката ѝ, записана на 25.12 в 19:40 след `python main.py sell хляб 2,50`:\n`ValueError: could not convert string to float: '2,50'`")
	assert.NotContains(t, out, "копирай ми го")
	assert.Contains(t, out, "при него отиват кодът на програмата, тази поръчка и записаната грешка, не и данните")
	assert.Contains(t, out, "Да започна ли?")
	assert.Equal(t, crash.Text, e.waitingOrder(t).Change.Crash.Text)

	e.say(t, "s", "и да приема числа със запетая")
	require.NotNil(t, e.waitingOrder(t).Change.Crash, "it is not lost with a correction")

	// A wrong result leaves no error behind: the one from before is about something else.
	out = streamedText(t, e.say(t, "s2", "в програмата остатъкът излиза грешен"))
	assert.Contains(t, out, "Ако на екрана излиза текст на грешка, копирай ми го")

	maker.crash = nil
	out = streamedText(t, e.say(t, "s3", "програмата спря с грешка"))
	assert.Contains(t, out, "нова записана грешка в папката ѝ не намерих", "nothing is kept")
	assert.NotContains(t, out, "Да започна ли?")
}

// "Програмата не тръгна" with no error kept: a repair would be a guess, and a paid one. She asks for one more
// start, and "не тръгна" after it is no refusal.
func TestWithoutAKeptErrorSheAsksForOneMoreStart(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Лихви"}, changeReadAs("fault", "Лихви", `"програмата Лихви пак не тръгна"`), changeReadAs("fault", "Лихви", `"програмата Лихви пак не тръгна"`), changeReadAs("answers", "Лихви", `"не тръгна"`), changeReadAs("fault", "Лихви", `"програмата за лихвите не тръгна"`),
		changeReadAs("fault", "Лихви", `"не тръгва, като въведа 1000 лв"`))
	out := streamedText(t, e.say(t, "s", "програмата Лихви пак не тръгна"))
	assert.Contains(t, out, "Пусни я пак от „Пусни“")
	assert.NotContains(t, out, "DeepSeek")
	again := streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, again, "в папката на „Лихви“ още няма записана грешка, затова не започвам нищо", "there is nothing to begin with")
	assert.NotContains(t, again, "Ще погледна", "nor is the same said again")
	assert.Nil(t, e.runningPlan(t))

	// "Да" after a start that broke: the error is there now.
	maker.crash = &program.Crash{At: time.Now(), Command: "python main.py", Text: "Traceback\n  File \"main.py\", line 1\nKeyError: 'б'"}
	out = streamedText(t, e.say(t, "s", "да"))
	assert.Contains(t, out, "Ще търся какво не е наред в „Лихви“:\n• KeyError: 'б'")
	assert.Contains(t, out, "Да започна ли?")
	assert.Nil(t, e.runningPlan(t), "the repair is paid and has a yes of its own")
	assert.NotNil(t, e.waitingOrder(t).Change.Crash)
	e.say(t, "s", "не")

	maker.crash = nil
	e.say(t, "s", "програмата Лихви пак не тръгна")
	maker.crash = &program.Crash{At: time.Now(), Command: "python main.py", Text: "Traceback\n  File \"main.py\", line 1\nValueError: а"}
	out = streamedText(t, e.say(t, "s", "не тръгна"))
	assert.Contains(t, out, "Грешката я намерих в папката ѝ")
	assert.Contains(t, out, "Да започна ли?")
	assert.Contains(t, streamedText(t, e.say(t, "s", "не")), "Добре, оставям я каквато е.")

	maker.crash = nil
	out = streamedText(t, e.say(t, "s4", "програмата за лихвите не тръгна"))
	assert.Contains(t, out, "Пусни я пак от „Пусни“", "which one it is says nothing of the fault")
	assert.NotContains(t, out, "DeepSeek")

	out = streamedText(t, e.say(t, "s2", "програмата не тръгва, като въведа 1000 лв"))
	assert.Contains(t, out, "• не тръгва, като въведа 1000 лв", "that is something to go by")
	assert.Contains(t, out, "Или пусни програмата пак от „Пусни“")
	assert.Contains(t, out, "Да започна ли?")
}

// "Какво прави?" with code in the message right after the talk about a program is about the code: the reader of the
// changes is not asked, and does not answer for the program.
func TestPastedCodeIsNotTheProgramOfTheTalk(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`), changeReadAs("change", "Склад", `"това за отстъпката"`), changeReadAs("question", "Склад", ``))
	const code = "\n```python\ndef f(n):\n    # добави и промени\n    return n * 2\n```"
	e.say(t, "s", "добави отстъпка в програмата")
	e.say(t, "s", "не")
	for _, m := range []string{"Какво прави?" + code, "Какво прави програмата?" + code, "защо не работи?" + code, "добави проверка за нула" + code} {
		streamed := len(e.model.Requests)
		e.say(t, "s", m)
		assert.Len(t, reader.read, 1, m)
		assert.Greater(t, len(e.model.Requests), streamed, "the model answers")
	}
	out := streamedText(t, e.say(t, "s", "искам програмата да смята отстъпката така:"+code))
	assert.Len(t, reader.read, 2)
	assert.Contains(t, out, "Ето какво ще сменя в „Склад“")
	e.say(t, "s", "не")
	e.say(t, "s", "какво прави склад с това?"+code)
	assert.Len(t, reader.read, 3, "the program is named")
}

// A program the person has written nothing in yet: no copy of data is promised.
func TestAChangeOfAProgramWithoutData(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`))
	maker.noData = true
	out := streamedText(t, e.say(t, "s", "добави отстъпка в програмата"))
	assert.Contains(t, out, "Пробвам новата версия в затворено място, срещу старата. Ако не работи, в папката ти не се сменя нищо. Старите файлове остават в подпапка „стари версии“.")
	assert.Contains(t, out, "отиват кодът на програмата и тази поръчка, не и разговорите и спомените ти")
	assert.NotContains(t, out, "данни")
	out = streamedText(t, e.say(t, "s", "да"))
	assert.NotContains(t, out, "данни")
	running := e.runningPlan(t)
	require.NotNil(t, running)
	assert.Equal(t, "пробвам я в затвореното място, срещу старата версия", running.Steps[1].Text)
}

func TestAFaultWithNoWordsIsAskedAbout(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("fault", "Склад", ``), changeReadAs("answers", "Склад", `"при продажба изписва грешен остатък"`))
	out := streamedText(t, e.say(t, "s", "програмата не работи"))
	assert.Contains(t, out, "Пусни я пак от „Пусни“: ако спре с грешка, тя се записва сама")
	assert.NotContains(t, out, "Да започна ли?")
	assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "напиши ми какво въведе, какво излезе и какво трябваше да излезе")
	assert.Nil(t, e.runningPlan(t), "there is nothing to begin with")
	out = streamedText(t, e.say(t, "s", "при продажба изписва грешен остатък"))
	assert.Contains(t, reader.read[1], "THE ASSISTANT ASKED WHAT EXACTLY")
	assert.Contains(t, out, "• при продажба изписва грешен остатък\n\nАко на екрана излиза текст на грешка, копирай ми го")
	assert.True(t, e.waitingOrder(t).Change.Fault)
	assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "Започнах")
}

func TestAChangeIsCorrectedAndLeft(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Склад", "Склад 2", "Бесеница"}, changeReadAs("change", "Склад", `"отстъпка"`), changeReadAs("answers", "Склад", `"отстъпка", "печат на бележка"`),
		changeReadAs("other", "Склад", ``), changeReadAs("answers", "Склад", `"отстъпка"`))
	e.say(t, "s", "добави отстъпка в програмата")
	out := streamedText(t, e.say(t, "s", "и печат на бележка, но в Склад 2"))
	assert.Contains(t, out, "Ето какво ще сменя в „Склад 2“:\n• отстъпка\n• печат на бележка")
	assert.Contains(t, reader.read[1], "- отстъпка")
	e.say(t, "s", "какво време ще е утре")
	assert.Equal(t, 1, e.waitingOrder(t).Others)
	assert.NotNil(t, e.waitingOrder(t).Change, "it is still a change")
	e.say(t, "s", "само отстъпка, без печат")
	assert.Zero(t, e.waitingOrder(t).Others)
	assert.Contains(t, streamedText(t, e.say(t, "s", "не")), "оставям я каквато е")
	assert.Nil(t, e.waitingOrder(t))
}

func TestWhatIsNoChangeOfAProgramIsTheModels(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад"}, changeReadAs("other", "Склад", ``))
	for _, m := range []string{
		"добави мляко в списъка", "искам да поговорим", "каква хубава идея", "как си", "не работи телевизорът ми", // no program is named
		"File \"C:\\Flet\\app.py\", line 3\nValueError: x", // the program of somebody else
	} {
		e.say(t, "s", m)
	}
	assert.Empty(t, reader.read, "these are not even read")
	streamed := len(e.model.Requests)
	e.say(t, "s", "не разбирам програмата по математика")
	assert.Len(t, reader.read, 1)
	assert.Greater(t, len(e.model.Requests), streamed)
	assert.Nil(t, e.waitingOrder(t))

	maker.folders = nil
	e.say(t, "s", "добави отстъпки в програмата")
	assert.Len(t, reader.read, 1, "a person without programs is not asked")
}

// His words of 2026-12-27: "упдейт на програмата или нова идея към програмата".
func TestANewIdeaForAProgramIsAChangeOfIt(t *testing.T) {
	for _, m := range []string{
		"имам нова идея за програмата", "хрумна ми нещо за програмата", "доразвий програмата с отчет за месеца", "развий програмата още малко",
		"обнови програмата", "една идейка за склад", "ъпдейт на програмата: и печалба", "упдейт на програмата", "ъпгрейдни програмата", "надгради програмата с търсене", "update на програмата",
	} {
		t.Run(m, func(t *testing.T) {
			e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", ``))
			assert.Contains(t, streamedText(t, e.say(t, "s", m)), "Какво точно да сменя в „Склад“?")
			assert.Len(t, reader.read, 1)
		})
	}
}

func TestAnIdeaWithNoWordsIsAskedAbout(t *testing.T) {
	for m, read := range map[string]string{
		"имам нова идея за програмата": changeReadAs("other", "", ``), // so Gemma read it
		"ъпгрейдни склад":              changeReadAs("change", "Склад", `"ъпгрейдни склад"`),
		"искам да подобря програмата":  changeReadAs("change", "Склад", `"програмата да е подобрена"`),
	} {
		t.Run(m, func(t *testing.T) {
			e, reader, _ := changeTalk(t, []string{"Склад"}, read, changeReadAs("answers", "Склад", `"да показва и печалбата"`))
			assert.Equal(t, "Какво точно да сменя в „Склад“?", strings.TrimSpace(streamedText(t, e.say(t, "s", m))))
			assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "Кажи ми с едно изречение какво да е различно")
			assert.Nil(t, e.runningPlan(t), "there is nothing to begin with")
			assert.Contains(t, streamedText(t, e.say(t, "s", "да показва и печалбата")), "Ето какво ще сменя в „Склад“:\n• да показва и печалбата")
			assert.Contains(t, reader.read[1], "THE ASSISTANT ASKED WHAT EXACTLY")
		})
	}
}

func TestAfterTheReportAProgramNeedsNoName(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Бесеница", "Склад"}, storeRead, changeReadAs("change", "", `"отстъпка"`))
	e.say(t, "s", storeAsk)
	e.say(t, "s", "не")
	out := streamedText(t, e.say(t, "s", "добави и отстъпка"))
	require.Len(t, reader.read, 2)
	assert.Contains(t, out, "Ето какво ще сменя в „Склад“")
}

func TestAProgramInWorkIsNotChangedMeanwhile(t *testing.T) {
	e, _, _ := changeTalk(t, nil, storeRead, changeReadAs("change", "Склад", `"отстъпка"`))
	e.say(t, "s", storeAsk)
	e.say(t, "s", "да")
	out := streamedText(t, e.say(t, "s", "добави и отстъпка"))
	assert.Contains(t, out, "Още работя по „Склад“")
	assert.Nil(t, e.waitingOrder(t))
	require.NotNil(t, e.runningPlan(t))
	assert.Nil(t, taskrun.ProgramOrder(e.runningPlan(t)).Change)
}

func TestWithoutTheClosedPlaceNoProgramIsChanged(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`))
	maker.ready = false
	assert.Contains(t, streamedText(t, e.say(t, "s", "добави отстъпка в програмата")), "Пусни Docker и ми кажи пак.")
	assert.Nil(t, e.waitingOrder(t))
}

func TestANewProgramIsStillOrderedByWhoHasOne(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("new_program", "Склад", ``), storeRead)
	assert.Contains(t, streamedText(t, e.say(t, "s", "искам да ми направиш калкулатор, програмата за склада е добра")), "Ето как разбрах „Склад“")
	assert.Len(t, reader.read, 2)
}

func TestAChangeKnowsWhatWasOrdered(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`))
	data := []program.File{{Name: "dumi.txt", Text: "думи"}}
	maker.known = map[string]taskrun.Ready{"Склад": {Order: program.Order{Name: "Склад", What: "програма за магазин", Wants: []string{"нищо да не трие"}}, Data: data}}
	e.say(t, "s", "добави отстъпка в програмата")
	order := e.waitingOrder(t)
	assert.Equal(t, []string{"нищо да не трие"}, order.Wants)
	assert.Equal(t, data, order.Change.Data)
}

var storeCode = []program.File{
	{Name: "main.py", Text: "sub.add_parser('add')\nsub.add_parser('low')\n"}, {Name: "test_main.py", Text: "ПРОВЕРКИ"},
	{Name: "README.txt", Text: "Програма за склад.\nДобавяне: python main.py add хляб 10\n"},
}

func TestAQuestionAboutAProgramIsAnsweredFromItsFiles(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад", "Бесеница"}, changeReadAs("question", "Склад", ``),
		`{"answer": "Пишеш името и броя.", "commands": ["python main.py add хляб 10", "python main.py delete хляб", "rm -rf /"]}`)
	maker.code, maker.ready = storeCode, false
	streamed := len(e.model.Requests)
	out := streamedText(t, e.say(t, "s", "как виждах кое свършва в програмата за склада?"))
	assert.Equal(t, "Пишеш името и броя.\n\n```\npython main.py add хляб 10\n```", out, "a command the program does not have is not said")
	assert.Equal(t, streamed, len(e.model.Requests))
	require.Len(t, reader.read, 2)
	assert.Contains(t, reader.read[1], "sub.add_parser('low')")
	assert.Contains(t, reader.read[1], "как виждах кое свършва")
	assert.NotContains(t, reader.read[1], "ПРОВЕРКИ")
	assert.Nil(t, e.waitingOrder(t))
}

func TestAnAnswerWithAMadeUpCommandIsNotGiven(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("question", "Склад", ``), `{"answer": "Пиши python main.py iztrii хляб.", "commands": []}`)
	maker.code = storeCode
	out := streamedText(t, e.say(t, "s", "как да махна стока от програмата?"))
	assert.Contains(t, out, "Ето какво пише в обяснението на „Склад“:\n\nПрограма за склад.")
	assert.NotContains(t, out, "iztrii")
}

func TestAQuestionWhileAChangeWaitsLeavesItWaiting(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`), changeReadAs("question", "Склад", ``), `{"answer": "С python main.py low.", "commands": []}`)
	maker.code = storeCode
	e.say(t, "s", "добави отстъпка в програмата")
	assert.Equal(t, "С python main.py low.", streamedText(t, e.say(t, "s", "а как виждах кое свършва?")))
	require.NotNil(t, e.waitingOrder(t))
	assert.Equal(t, 1, e.waitingOrder(t).Others)
	e.say(t, "s", "да")
	assert.Nil(t, e.runningPlan(t), "this yes is for the answer before it")
}

func TestTheProgramsAreListed(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад", "Бесеница", "Моя"})
	maker.known = map[string]taskrun.Ready{"Бесеница": {Order: program.Order{Name: "Бесеница", What: "игра на думи."}}}
	maker.code = storeCode
	for _, m := range []string{"какви програми имам?", "Кои програми си ми направила досега", "покажи ми програмите ми", "изброй програмите"} {
		out := streamedText(t, e.say(t, "s", m))
		assert.Contains(t, out, "Програмите ти са в C:\\Lili\\Програми:\n\n• Склад: Програма за склад\n• Бесеница: игра на думи\n• Моя", m)
	}
	maker.folders = nil
	assert.Contains(t, streamedText(t, e.say(t, "s", "какви програми имам")), "Още нямаш програми от мен.")
	assert.Empty(t, reader.read)
	streamed := len(e.model.Requests)
	e.say(t, "s", "какви програми има по телевизията?")
	e.say(t, "s", "какви програми за снимки препоръчваш?")
	assert.NotContains(t, streamedText(t, e.say(t, "s", "какви програми?")), "Още нямаш")
	assert.Greater(t, len(e.model.Requests), streamed)
}

func TestAnOldVersionIsPutBackByWords(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад", "Бесеница"})
	streamed := len(e.model.Requests)
	assert.Contains(t, streamedText(t, e.say(t, "s", "върни старата версия на програмата")), "Коя програма да върна: „Склад“, „Бесеница“?")
	assert.Empty(t, maker.back)
	out := streamedText(t, e.say(t, "s", "върни старата версия на бесеницата"))
	assert.Equal(t, []string{"Бесеница"}, maker.back)
	assert.Contains(t, out, "Върнах „Бесеница“ каквато беше преди промяната на 25.12 в 14:05.\n\nПапката: C:\\Lili\\Програми\\Бесеница")
	assert.Contains(t, out, "са в подпапката ѝ „стари версии\\2026-12-25 15.00 (отменена)“")
	for _, m := range []string{"върни я както беше", "отмени последната промяна", "върни предишната версия"} {
		e.say(t, "s", m)
	}
	assert.Equal(t, []string{"Бесеница", "Бесеница", "Бесеница", "Бесеница"}, maker.back, "the one the talk was about")
	maker.noBack = userfiles.ErrNoOldVersion
	assert.Contains(t, streamedText(t, e.say(t, "s", "върни старата версия на склада")), "„Склад“ няма по-стара версия")
	assert.Empty(t, reader.read)
	assert.Equal(t, streamed, len(e.model.Requests))
}

func TestWhatIsNoOldVersionOfAProgramIsNotPutBack(t *testing.T) {
	e, _, maker := changeTalk(t, []string{"Склад"}, changeReadAs("other", "Склад", ``))
	for _, m := range []string{"върни старата музика", "върни ми парите назад", "искам да върна старата версия на телефона си"} {
		e.say(t, "s", m)
	}
	e.say(t, "s", "върни старата версия на програмата, но с отстъпките")
	assert.Empty(t, maker.back)
	e.say(t, "s", storeAsk)
	assert.Empty(t, maker.back)
}

// "Провери програмата за грешки" with code attached is about that code, not about a program of the folder.
func TestAttachedCodeIsNotAReadyProgram(t *testing.T) {
	const message = "в програмата има грешка, провери я"
	e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("fault", "Склад", ""), changeReadAs("fault", "Склад", ""))
	svc := attachments.NewService(e.db)
	e.o.WithAttachments(svc)
	_, err := svc.Add(context.Background(), e.userID, "s", "main.py", "print(1)")
	require.NoError(t, err)
	programs := func() (n int) {
		for _, read := range reader.read {
			n += strings.Count(read, "NEWEST MESSAGE:")
		}
		return n
	}
	e.say(t, "s", message)
	assert.Zero(t, programs(), "no program of the folder is thought of")
	e.say(t, "s", "в програмата за склада има грешка, провери я")
	assert.Equal(t, 1, programs(), "its name says that it is")
	e.say(t, "other", message)
	assert.Equal(t, 2, programs(), "nothing is attached there")
}

const discountExamples = `{"examples": [{"do": "Продаваш 3 мляко по 2,50 € с 10% отстъпка.", "get": "общо [1] €", "steps": "", "sums": ["3*2.50*(1-10/100)"]},
	{"do": "Продаваш 2 хляба по 1 € с 20% отстъпка", "get": "общо 1,70 €", "steps": "", "sums": ["2*1*(1-20/100)"]}]}`

func TestAChangeIsShownWithExamples(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка в проценти"`), changeReadAs("fault", "Склад", `"не тръгва, като напиша 5"`))
	maker.known = map[string]taskrun.Ready{"Склад": {Order: program.Order{Name: "Склад", What: "програма за магазин", Said: []string{"направи ми програма за магазина"}, Shown: []program.Example{{Do: "старо", Get: "старо"}}}}}
	maker.code = storeCode
	reader.examples = []string{discountExamples}
	out := streamedText(t, e.say(t, "s", "добави отстъпка в проценти в програмата"))
	assert.Contains(t, out, "Всичко друго в нея остава както е.\n\nНапример:\n• Продаваш 3 мляко по 2,50 € с 10% отстъпка → общо 6,75 €\nАко не е така, кажи ми как трябва да е", "of the second the sum does not come out")
	require.Len(t, reader.asked, 1)
	assert.Contains(t, reader.asked[0], "THE PROGRAM THEY HAVE ALREADY:\nпрограма за магазин\nнаправи ми програма за магазина\n\nITS README (")
	assert.Contains(t, reader.asked[0], "Добавяне: python main.py add хляб 10\n\nTHE CHANGE THEY ORDER NOW")
	assert.NotContains(t, reader.asked[0], "ПРОВЕРКИ")
	assert.NotContains(t, reader.asked[0], "старо", "the examples of the first order are over")
	assert.Equal(t, []program.Example{{Do: "Продаваш 3 мляко по 2,50 € с 10% отстъпка", Get: "общо 6,75 €"}}, e.waitingOrder(t).Change.Shown)

	assert.NotContains(t, streamedText(t, e.say(t, "s2", "програмата не тръгва, като напиша 5")), "Например")
	assert.Len(t, reader.asked, 1, "what goes wrong the person has said")
}

// Of a folder put there by hand only the files are known; asked about the change alone, the model gave the examples
// of the sample order back (2026-12-25, the paid trial).
func TestTheExamplesOfAnUnknownProgramAreFromItsFiles(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка в проценти"`))
	maker.code = storeCode[:2]
	reader.examples = []string{`{"examples": [{"do": "Вписваш 60 м², литър покрива 12 м², отстъпка 10%", "get": "трябват [1] л", "steps": "", "sums": ["60/12"]}]}`}
	out := streamedText(t, e.say(t, "s", "добави отстъпка в проценти в програмата"))
	require.Len(t, reader.asked, 1)
	assert.Contains(t, reader.asked[0], "ITS CODE (")
	assert.Contains(t, reader.asked[0], "sub.add_parser('low')")
	assert.NotContains(t, out, "Например", "nobody has said anything of square metres")
	assert.Contains(t, out, "Да започна ли?")
}

// A program put in the folder by hand, with no README: from its bare code no example came out, so it is first said
// in words how it is used.
func TestAProgramWithoutAReadmeIsDescribedForItsExamples(t *testing.T) {
	e, reader, maker := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка в проценти"`),
		`{"name": "Склад", "what": "Води стоки и продажби.", "use": "Пишеш команда и стока.", "commands": ["python main.py low"]}`)
	maker.code = storeCode[:2]
	reader.examples = []string{discountExamples}
	out := streamedText(t, e.say(t, "s", "добави отстъпка в проценти в програмата"))
	require.Len(t, reader.read, 2)
	assert.Contains(t, reader.read[1], "sub.add_parser('low')")
	assert.NotContains(t, reader.read[1], "ПРОВЕРКИ", "the checks are none of what it does")
	require.Len(t, reader.asked, 1)
	assert.Contains(t, reader.asked[0], "ITS README (")
	assert.Contains(t, reader.asked[0], "Води стоки и продажби.\n\nПишеш команда и стока.\n\nTHE CHANGE")
	assert.NotContains(t, reader.asked[0], "add_parser")
	assert.Contains(t, out, "Например:\n• Продаваш 3 мляко")
}
