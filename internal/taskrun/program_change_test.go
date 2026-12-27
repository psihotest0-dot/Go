package taskrun

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/userfiles"
)

const (
	changedStore = "Добавям намаление в проценти.\n=== main.py ===\n```python\nимаме отстъпки\n```\n=== test_main.py ===\n```python\nстари и нови проверки\n```\n"
	mendedStore  = "=== main.py ===\n```python\nотстъпки и старото\n```\n"
	// otherRed is a run in which a check that passed before does not.
	otherRed = "Ran 2 tests in 0.1s\n\nFAIL: test_a (test_main.T.test_a)\nAssertionError: няма склад\n\nFAILED (failures=1)\nEXIT 1\n"
)

var oldStore = []program.File{{Name: "main.py", Text: "старият код\n"}, {Name: "test_main.py", Text: "стари проверки\n"}, {Name: "README.txt", Text: "Склад за малък магазин\nПуска се с: python main.py\n"}}

// changeEnv is a person with a ready program, a file of their data in it, and a change they said yes to.
func changeEnv(t *testing.T, box *fakeBox, paid *scriptedLLM, change program.Change) *env {
	t.Helper()
	e := newEnv(t)
	e.runner.WithPrograms(box, paid)
	_, dir, err := e.files.SaveProgram(e.user, storeFolder, oldStore)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stoki.json"), []byte("ТАЙНИ ДАННИ"), 0o600))
	change.Folder = storeFolder
	if change.Said == nil {
		change.Said = []string{"добави и отстъпки"}
	}
	order := program.Order{Name: storeFolder, What: "програма за малък магазин", Wants: []string{"добавя стока"}, Said: []string{"направи ми програма"}}
	e.beginChange(t, order.Changed(&change))
	return e
}

func (e *env) beginChange(t *testing.T, order *program.Order) {
	t.Helper()
	p, err := e.plans.Propose(e.ctx, e.user, "s", KindProgram, ProgramGoal(order), ProgramSteps(order))
	require.NoError(t, err)
	_, err = e.plans.Start(e.ctx, e.user, p.ID)
	require.NoError(t, err)
}

func (e *env) programFile(t *testing.T, name ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(append([]string{e.dir, userfiles.ProgramsDir, storeFolder}, name...)...))
	require.NoError(t, err)
	return string(raw)
}

func (e *env) onlyReport(t *testing.T) string {
	t.Helper()
	reports := e.assistantMessages(t, "s")
	require.Len(t, reports, 1)
	return reports[0]
}

func (e *env) untouched(t *testing.T) {
	t.Helper()
	assert.Equal(t, "старият код\n", e.programFile(t, "main.py"))
	assert.NoDirExists(t, filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder, userfiles.OldVersionsDir))
	assert.Contains(t, e.onlyReport(t), "нищо в папката ѝ не е сменено")
	assert.NotContains(t, e.onlyReport(t), "Готово")
}

func TestAReadyProgramIsChangedInItsFolder(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{greenRun, redRun, greenRun}}, &scriptedLLM{answers: []string{changedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка в проценти"}})
	_, err := e.files.Create(e.user, "Склад - програма.md", "# Програма: Склад\n\nстарата страница")
	require.NoError(t, err)
	e.walk(t)

	require.Len(t, paid.requests, 1)
	asked := paid.requests[0].Messages
	require.Len(t, asked, 4)
	assert.Equal(t, "Програмата е готова. Поръчана беше така:\nнаправи ми програма\n\nПотвърденият списък какво прави програмата:\n- добавя стока\n\n"+
		"Сега човекът иска в нея промяна. Неговите думи:\nдобави и отстъпки\n\nПотвърденият списък какво се сменя:\n- отстъпка в проценти", asked[1].Content)
	assert.Contains(t, asked[2].Content, "=== main.py ===\n```python\nстарият код\n```")
	assert.Contains(t, asked[3].Content, "Добави проверка за всяко ново нещо.")
	for _, m := range asked {
		assert.NotContains(t, m.Content, "ТАЙНИ", "the data of the person stay on the computer")
	}

	require.Len(t, box.runs, 3)
	texts := func(n int) [2]string {
		return [2]string{program.Text(box.runs[n], "main.py"), program.Text(box.runs[n], "test_main.py")}
	}
	assert.Equal(t, [2]string{"имаме отстъпки\n", "стари и нови проверки\n"}, texts(0))
	assert.Equal(t, [2]string{"старият код\n", "стари и нови проверки\n"}, texts(1), "the new checks over the old program")
	assert.Equal(t, [2]string{"имаме отстъпки\n", "стари проверки\n"}, texts(2), "the old checks over the new one")

	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"))
	assert.Equal(t, "ТАЙНИ ДАННИ", e.programFile(t, "stoki.json"))
	version := programOf(e.plan(t, "s")).Tried.Version
	assert.Equal(t, "старият код\n", e.programFile(t, version, "main.py"))
	page := e.read(t, "Склад - програма.md")
	assert.Contains(t, page, "имаме отстъпки", "the page it had is written anew")
	assert.NotContains(t, page, "старата страница")

	report := e.onlyReport(t)
	assert.Contains(t, report, "Готово: промяна на „Склад“. Проверена: 2 проверки минаха в затворено място без интернет. Със старата версия 1 проверка не минава: те гледат точно новото. Предишните проверки също минават. Пробвах я и с копие на данните ти: показва всичко записано, което показваше старата.")
	assert.Contains(t, report, "са в подпапката ѝ „"+version+"“; ако новото не ти хареса, кажи „върни старата версия“.")
	assert.Contains(t, report, "Пуска се както досега.")
	assert.NotContains(t, report, "Причината")
	assert.NotContains(t, report, "Знай")
	assert.Equal(t, "сменени: main.py, test_main.py", e.plan(t, "s").Steps[0].Evidence)
}

func TestAChangeThatDoesNotWorkLeavesTheProgramAsItWas(t *testing.T) {
	second, third := strings.Replace(mendedStore, "старото", "2", 1), strings.Replace(mendedStore, "старото", "3", 1)
	box, paid := &fakeBox{outputs: []string{redRun}}, &scriptedLLM{answers: []string{changedStore, mendedStore, second, third}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Len(t, box.runs, maxFixes+1, "what is red is not tried against the old one")
	assert.Contains(t, paid.requests[1].Messages[1].Content, "добави и отстъпки", "the change is in every request")
	assert.Contains(t, e.onlyReport(t), "Не стана: промяна на „Склад“ — 1 от 2 проверки не минават (test_b) след 3 поправки.")
	e.untouched(t)
}

// Of a change that does not work nothing is kept, so nothing is said of a better try.
func TestAChangeThatGotWorseIsNotSaidToBeKept(t *testing.T) {
	second, third := strings.Replace(mendedStore, "старото", "2", 1), strings.Replace(mendedStore, "старото", "3", 1)
	worse := "\nRan 2 tests in 0.1s\n\n" + redNames(2) + "FAILED (failures=2)\nEXIT 1\n"
	e := changeEnv(t, &fakeBox{outputs: []string{redRun, worse}}, &scriptedLLM{answers: []string{changedStore, mendedStore, second, third}}, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Contains(t, e.onlyReport(t), "2 от 2 проверки не минават")
	assert.NotContains(t, e.onlyReport(t), "записан е")
	e.untouched(t)
}

// The answer of a change broke off in main.py, and above it the old one stands (2026-12-27).
func TestAChangeThatBrokeOffIsNotToldThatItsFilesAreReady(t *testing.T) {
	broken := "Добавям намаление.\n=== main.py ===\n```python\nимаме отст"
	t.Run("the old file is said to be old", func(t *testing.T) {
		box, paid := &fakeBox{outputs: []string{greenRun, redRun, greenRun}}, &scriptedLLM{answers: []string{broken, changedStore}}
		e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
		e.walk(t)
		require.Len(t, paid.requests, 2)
		remark := paid.requests[1].Messages[3].Content
		assert.True(t, strings.HasPrefix(remark, paid.requests[0].Messages[3].Content), "the rules of the change are in it")
		assert.Contains(t, remark, "прекъсна насред main.py. main.py горе е още старият, без промяната. Напиши сега main.py, а след това")
		assert.NotContains(t, remark, "Готовите файлове")
		assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"))
		assert.Contains(t, e.onlyReport(t), "Готово: промяна")
	})
	t.Run("a new file is not there yet", func(t *testing.T) {
		paid := &scriptedLLM{answers: []string{strings.Replace(changedStore, "=== test_main.py ===", "=== otchet.py ===", 1) + "=== otstapki.py ===\n```python\nx", changedStore}}
		e := changeEnv(t, &fakeBox{outputs: []string{greenRun, redRun, greenRun}}, paid, program.Change{Wants: []string{"отстъпка"}})
		e.walk(t)
		assert.Contains(t, paid.requests[1].Messages[3].Content, "насред otstapki.py. Горе с новия си текст вече са: main.py, otchet.py. otstapki.py още го няма горе. Напиши сега otstapki.py")
	})
	t.Run("nothing came after that", func(t *testing.T) {
		box, paid := &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{broken, "няма промяна"}}
		e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
		e.walk(t)
		assert.Empty(t, box.runs)
		assert.Contains(t, e.onlyReport(t), "моделът не намери какво да смени")
		e.untouched(t)
	})
}

func TestWhatAChangeBrokeGoesBackToTheModelOnce(t *testing.T) {
	box := &fakeBox{outputs: []string{greenRun, redRun, otherRed, greenRun /* the old over the old */, greenRun, redRun, greenRun}}
	paid := &scriptedLLM{answers: []string{changedStore, mendedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	require.Len(t, paid.requests, 2)
	remark := paid.requests[1].Messages[3].Content
	assert.Contains(t, remark, "старите проверки, пуснати срещу новата програма, дадоха това:")
	assert.Contains(t, remark, "AssertionError: няма склад")
	assert.NotContains(t, remark, "никоя от тях не вижда")
	assert.Len(t, box.runs, 7)
	assert.Equal(t, "отстъпки и старото\n", e.programFile(t, "main.py"))
	assert.Contains(t, e.onlyReport(t), "Предишните проверки също минават.")
}

func TestASecondLookNeverLosesWhatWorked(t *testing.T) {
	other := strings.Replace(mendedStore, "старото", "развалено", 1)
	compared := []string{greenRun, redRun, otherRed, greenRun}
	box := &fakeBox{outputs: slices.Concat(compared, []string{redRun, redRun, redRun, redRun}, compared)}
	paid := &scriptedLLM{answers: []string{changedStore, mendedStore, other, mendedStore, other}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Len(t, paid.requests, 2+maxFixes)
	assert.Len(t, box.runs, 12)
	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"), "the files that were green")
	assert.Contains(t, e.onlyReport(t), "От предишните проверки вече 1 проверка не минава (test_a): виж дали")
}

func TestAFaultNobodySawIsSaidToBeAGuess(t *testing.T) {
	box := &fakeBox{outputs: []string{greenRun}}
	paid := &scriptedLLM{answers: []string{"**Причината:** Забравил съм **запетаята** в цената.\n" + changedStore, "няма промяна"}}
	e := changeEnv(t, box, paid, program.Change{Fault: true, Wants: []string{"гърми при 2,50"}, Said: []string{"гърми при 2,50"}})
	e.walk(t)
	require.Len(t, paid.requests, 2)
	assert.Contains(t, paid.requests[0].Messages[1].Content, "нещо в нея не е наред. Неговите думи:\nгърми при 2,50")
	assert.Contains(t, paid.requests[0].Messages[3].Content, "хваща грешката")
	assert.Contains(t, paid.requests[1].Messages[3].Content, "никоя от тях не вижда промяната")
	assert.Len(t, box.runs, 3, "nothing has changed, so nothing is run again")
	report := e.onlyReport(t)
	assert.Contains(t, report, "Готово: поправка на „Склад“.")
	assert.Contains(t, report, "поправката е по предположение")
	assert.Contains(t, report, "Причината, както я обяснява моделът: Забравил съм запетаята в цената. Добавям намаление в проценти.")
	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, "main.py"))
}

func TestAModelThatFindsNothingToChangeSaysWhy(t *testing.T) {
	paid := &scriptedLLM{answers: []string{"Python не е инсталиран на компютъра."}}
	e := changeEnv(t, &fakeBox{outputs: []string{greenRun}}, paid, program.Change{Fault: true, Wants: []string{"не тръгва"}})
	e.walk(t)
	assert.Len(t, paid.requests, 1)
	assert.Contains(t, e.onlyReport(t), "моделът не намери какво да смени.\n\nКакво казва моделът: Python не е инсталиран на компютъра.")
	assert.Contains(t, e.onlyReport(t), "копираш какво пишеш")
	e.untouched(t)
}

func TestACheckThatWasRedBeforeIsNotBrokenByTheChange(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{greenRun, redRun, otherRed, otherRed}}, &scriptedLLM{answers: []string{changedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	assert.Len(t, paid.requests, 1)
	assert.NotContains(t, e.onlyReport(t), "редишните проверки")
	assert.Contains(t, e.onlyReport(t), "Готово")
}

func TestAProgramThatIsNotThereIsNotChanged(t *testing.T) {
	paid := &scriptedLLM{answers: []string{changedStore}}
	e := changeEnv(t, &fakeBox{outputs: []string{greenRun}}, paid, program.Change{Wants: []string{"отстъпка"}})
	require.NoError(t, os.RemoveAll(filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder)))
	e.walk(t)
	assert.Empty(t, paid.requests)
	assert.Contains(t, e.onlyReport(t), "папката „Склад“ вече я няма")
}

func TestAChangeGoesOnAfterARestart(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{redRun, greenRun, redRun, greenRun}}, &scriptedLLM{answers: []string{changedStore, mendedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	require.True(t, e.runner.pass(e.ctx), "written")
	require.True(t, e.runner.pass(e.ctx), "tried and mended")
	again := New(e.db, e.plans, nil, e.llm, e.files).WithPrograms(box, paid)
	for again.pass(e.ctx) {
	}
	assert.Len(t, paid.requests, 2)
	assert.Equal(t, "отстъпки и старото\n", e.programFile(t, "main.py"))
}

func TestAProgramIsKnownByThePlanThatKeptIt(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{greenRun, redRun, greenRun}}, &scriptedLLM{answers: []string{changedStore}}
	e := changeEnv(t, box, paid, program.Change{Wants: []string{"отстъпка"}})
	e.walk(t)
	plans, err := e.plans.DoneRuns(e.ctx, e.user, KindProgram)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	part := programOf(plans[0])
	part.Files = append(part.Files, program.File{Name: "vaprosi.json", Text: "[1]"})

	order, _ := ReadyProgram(plans, storeFolder, []string{part.Tried.Version})
	assert.Equal(t, program.Order{Name: storeFolder}, order, "a change that was undone tells nothing")
	order, data := ReadyProgram(plans, storeFolder, nil)
	assert.Equal(t, []program.File{{Name: "vaprosi.json", Text: "[1]"}}, data)
	assert.Equal(t, []string{"добавя стока", "отстъпка"}, order.Changed(&program.Change{}).Wants)
	order, data = ReadyProgram(plans, "Склад 2", nil)
	assert.Equal(t, program.Order{Name: "Склад 2"}, order)
	assert.Empty(t, data)

	// Nothing is known of the order: its README says what it is.
	require.NoError(t, os.Rename(filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder), filepath.Join(e.dir, userfiles.ProgramsDir, "Склад 2")))
	e.beginChange(t, order.Changed(&program.Change{Folder: "Склад 2", Wants: []string{"да печата"}, Said: []string{"да печата"}}))
	paid.answers = []string{mendedStore}
	for e.runner.pass(e.ctx) {
	}
	last := paid.requests[len(paid.requests)-1].Messages
	assert.True(t, strings.HasPrefix(last[1].Content, "Програмата „Склад 2“ е готова; какво прави, пише в README.txt.\n\nСега"))
	assert.Equal(t, "Склад за малък магазин", programOf(e.plan(t, "s")).Order.What)
	assert.Equal(t, taskplan.PlanDone, e.plan(t, "s").Status)
}

func TestAnOldVersionIsPutBackWithItsPage(t *testing.T) {
	first := &fakeBox{outputs: []string{greenRun}}
	e := programEnv(t, first, &scriptedLLM{answers: []string{wholeAnswer}})
	e.walk(t)
	e.runner.WithPrograms(&fakeBox{outputs: []string{greenRun, redRun, greenRun}}, &scriptedLLM{answers: []string{changedStore}})
	ready, err := e.runner.ReadyPrograms(e.ctx, e.user, []string{storeFolder})
	require.NoError(t, err)
	order := ready[storeFolder].Order
	e.beginChange(t, order.Changed(&program.Change{Folder: storeFolder, Wants: []string{"отстъпка"}, Said: []string{"добави отстъпка"}}))
	for e.runner.pass(e.ctx) {
	}
	ready, err = e.runner.ReadyPrograms(e.ctx, e.user, []string{storeFolder})
	require.NoError(t, err)
	order = ready[storeFolder].Order
	assert.Contains(t, order.Changed(nil).Wants, "отстъпка")
	assert.Contains(t, e.read(t, "Склад - програма.md"), "имаме отстъпки")

	path, version, aside, err := e.runner.RestoreProgram(e.ctx, e.user, storeFolder)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(e.runner.ProgramsPath(e.user), storeFolder), path)
	assert.Equal(t, "имаме отстъпки\n", e.programFile(t, aside, "main.py"))
	code, err := e.runner.ProgramCode(e.user, storeFolder)
	require.NoError(t, err)
	assert.Equal(t, "import os\nos.remove('x')\n", program.Text(code, "main.py"))
	page := e.read(t, "Склад - програма.md")
	assert.Contains(t, page, "os.remove")
	assert.NotContains(t, page, "имаме отстъпки")
	assert.Contains(t, page, "Върната е по-стара версия: тази отпреди промяната на "+filepath.Base(version)+".")

	ready, err = e.runner.ReadyPrograms(e.ctx, e.user, []string{storeFolder})
	require.NoError(t, err)
	order = ready[storeFolder].Order
	assert.NotContains(t, order.Changed(nil).Wants, "отстъпка", "it is not in the program any more")
	assert.Contains(t, order.Wants, "добавя стока")
	_, _, _, err = e.runner.RestoreProgram(e.ctx, e.user, storeFolder)
	assert.ErrorIs(t, err, userfiles.ErrNoOldVersion)
}

// Code kept from a conversation has no order: what it is stands in its README, and it is changed as any other.
func TestKeptCodeIsAProgramLikeTheOthers(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{greenRun, redRun}}, &scriptedLLM{answers: []string{changedStore}}
	e := newEnv(t)
	e.runner.WithPrograms(box, paid)
	files := []program.File{{Name: "main.py", Text: "print(6)\n"}, {Name: "README.txt", Text: "Смята склада.\n\nПуска се\n"}}
	folder, path, page, err := e.runner.KeepCode(e.ctx, e.user, &program.Order{Name: storeFolder, What: "Смята склада"}, files, "Пробвах я.")
	require.NoError(t, err)
	assert.Equal(t, storeFolder, folder)
	assert.Equal(t, filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder), path)
	assert.Contains(t, e.read(t, page), "# Програма: Склад\n\nСмята склада\n\nПапката: "+path+"\n\nПробвах я.")

	ready, err := e.runner.ReadyPrograms(e.ctx, e.user, []string{folder})
	require.NoError(t, err)
	assert.Equal(t, "Смята склада.", ready[folder].Order.What)
	assert.Nil(t, e.runner.ProgramCrash(e.ctx, e.user, folder))

	assert.True(t, e.runner.KeepsNothing(e.ctx, e.user, folder), "the code, the README and what starts it are no data")
	assert.False(t, e.runner.KeepsNothing(e.ctx, e.user, "Няма такава"), "it is not known")
	require.NoError(t, os.WriteFile(filepath.Join(path, "stoki.json"), []byte("{}"), 0o600))
	assert.False(t, e.runner.KeepsNothing(e.ctx, e.user, folder))

	crash := &program.Crash{Command: "python main.py add", Text: "Traceback\nValueError: а"}
	order := ready[folder].Order
	e.beginChange(t, order.Changed(&program.Change{Folder: folder, Fault: true, Said: []string{"не тръгна"}, Crash: crash}))
	e.walk(t)
	assert.Contains(t, paid.requests[0].Messages[1].Content, "При него програмата е записала тази грешка, след командата `python main.py add` (какво е въвеждал после, не е записано):\nTraceback\nValueError: а")
	assert.Contains(t, e.onlyReport(t), "Готово: поправка на „Склад“")
	assert.NotEqual(t, "print(6)\n", e.programFile(t, "main.py"))
}
