package agent

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
)

// programChanger is a runner that also knows the programs of the person.
type programChanger struct {
	programMaker
	folders []string
}

func (m *programChanger) ProgramFolders(uuid.UUID) ([]string, error) { return m.folders, nil }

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
	assert.Contains(t, out, `Папката остава същата, „Програми\Склад“. Файловете с данните ти нито ги чета, нито ги пипам.`)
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

func TestAFaultWithNoWordsIsAskedAbout(t *testing.T) {
	e, reader, _ := changeTalk(t, []string{"Склад"}, changeReadAs("fault", "Склад", ``), changeReadAs("answers", "Склад", `"при продажба изписва грешен остатък"`))
	out := streamedText(t, e.say(t, "s", "програмата не работи"))
	assert.Contains(t, out, "Кажи ми какво пишеш, когато се случва")
	assert.NotContains(t, out, "Да започна ли?")
	assert.Contains(t, streamedText(t, e.say(t, "s", "да")), "Кажи ми какво пишеш")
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
	e, reader, maker := changeTalk(t, []string{"Склад"}, changeReadAs("question", "Склад", ``))
	for _, m := range []string{
		"добави мляко в списъка", "искам да поговорим", "как си", "не работи телевизорът ми", // no program is named
		"File \"C:\\Flet\\app.py\", line 3\nValueError: x", // the program of somebody else
	} {
		e.say(t, "s", m)
	}
	assert.Empty(t, reader.read, "these are not even read")
	streamed := len(e.model.Requests)
	e.say(t, "s", "не разбирам как се пуска програмата")
	assert.Len(t, reader.read, 1)
	assert.Greater(t, len(e.model.Requests), streamed)
	assert.Nil(t, e.waitingOrder(t))

	maker.folders = nil
	e.say(t, "s", "добави отстъпки в програмата")
	assert.Len(t, reader.read, 1, "a person without programs is not asked")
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

func TestAChangeKnowsWhatWasOrderedInAnotherConversation(t *testing.T) {
	e, _, _ := changeTalk(t, []string{"Склад"}, changeReadAs("change", "Склад", `"отстъпка"`))
	old := program.Order{Name: "Склад", What: "програма за магазин", Wants: []string{"нищо да не трие"}, Said: []string{"направи ми"}}
	steps := taskrun.ProgramSteps(&old)
	p, err := e.plans.Propose(t.Context(), e.userID, "друг", taskrun.KindProgram, "програма", steps)
	require.NoError(t, err)
	p, err = e.plans.Start(t.Context(), e.userID, p.ID)
	require.NoError(t, err)
	p.Steps[0].Program.Folder, p.Steps[0].Program.Files = "C:/x/Програми/Склад", []program.File{{Name: "main.py", Text: "1"}, {Name: "dumi.txt", Text: "думи"}}
	p.Status = taskplan.PlanDone
	_, err = e.plans.SaveRun(t.Context(), e.userID, p)
	require.NoError(t, err)

	e.say(t, "s", "добави отстъпка в програмата")
	order := e.waitingOrder(t)
	assert.Equal(t, []string{"нищо да не трие"}, order.Wants)
	assert.Equal(t, []program.File{{Name: "dumi.txt", Text: "думи"}}, order.Change.Data)
}
