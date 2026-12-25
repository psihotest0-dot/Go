package taskrun

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
)

// What the model gives for a part: main.py and its checks with the number of the part in them.
func partAnswer(n string) string {
	return "=== main.py ===\n```python\nчаст " + n + "\n```\n=== test_main.py ===\n```python\nпроверки " + n + "\n```\n"
}

func bigEnv(t *testing.T, box *fakeBox, answers ...string) (*env, *scriptedLLM) {
	t.Helper()
	paid := &scriptedLLM{answers: answers}
	e := newEnv(t)
	e.runner.WithPrograms(box, paid)
	order := &program.Order{Name: storeFolder, What: "програма за магазин", Said: []string{"голямата ми поръчка"},
		Wants: []string{"стоки", "доставки", "продажби", "отчет", "отстъпки", "фактури", "клиенти", "архив", "графики"}}
	require.Equal(t, 3, ProgramParts(order))
	e.beginChange(t, order)
	return e, paid
}

func TestABigProgramIsMadePartByPart(t *testing.T) {
	compared := []string{greenRun, redRun /* the new checks over the parts before */, greenRun /* the old ones over the new files */}
	box := &fakeBox{outputs: append(append([]string{greenRun}, compared...), compared...)}
	e, paid := bigEnv(t, box, partAnswer("1"), partAnswer("2"), partAnswer("3"))
	steps := e.plan(t, "s").Steps
	require.Len(t, steps, 7)
	assert.Equal(t, "част 2 от 3: добавям я", steps[2].Text)
	e.walk(t)

	require.Len(t, paid.requests, 3)
	first, second, third := paid.requests[0].Messages, paid.requests[1].Messages, paid.requests[2].Messages
	require.Len(t, first, 2)
	assert.Contains(t, first[1].Content, "голямата ми поръчка")
	assert.Contains(t, first[1].Content, "- графики", "the whole order is seen from the beginning")
	assert.Contains(t, first[1].Content, "Сега направи само това:\n- стоки\n- доставки\n- продажби\nОстаналото идва след това")
	assert.NotContains(t, first[1].Content, "Готово и проверено")
	require.Len(t, second, 4)
	assert.Contains(t, second[1].Content, "Готово и проверено е:\n- стоки\n- доставки\n- продажби\n\nСега направи само това:\n- отчет\n- отстъпки\n- фактури\nОстаналото")
	assert.Contains(t, second[2].Content, "част 1")
	assert.Contains(t, second[3].Content, "Добави в нея само новата част")
	assert.True(t, strings.HasSuffix(third[1].Content, "Сега направи само това:\n- клиенти\n- архив\n- графики"), "nothing comes after the last one")

	require.Len(t, box.runs, 7)
	assert.Equal(t, "част 1\n", program.Text(box.runs[2], "main.py"))
	assert.Equal(t, "проверки 2\n", program.Text(box.runs[2], "test_main.py"))
	assert.Equal(t, "част 2\n", program.Text(box.runs[3], "main.py"))
	assert.Equal(t, "проверки 1\n", program.Text(box.runs[3], "test_main.py"), "the earlier parts still work")
	assert.Equal(t, "част 3\n", e.programFiles(t)["main.py"])
	report := e.onlyReport(t)
	assert.Contains(t, report, "Готово: програма „Склад“. Проверена: 2 проверки минаха в затворено място без интернет. Направена е на 3 части, всяка пробвана, преди да започне следващата.")
	assert.NotContains(t, report, "Причина")
	assert.Equal(t, taskplan.PlanDone, e.plan(t, "s").Status)
}

func TestAPartThatDoesNotWorkIsLeftOutAndSaid(t *testing.T) {
	box := &fakeBox{outputs: []string{greenRun, redRun, redRun, redRun, redRun, greenRun, redRun, greenRun}}
	e, paid := bigEnv(t, box, partAnswer("1"), partAnswer("2"), partAnswer("2а"), partAnswer("2б"), partAnswer("2в"), partAnswer("3"))
	e.walk(t)
	require.Len(t, paid.requests, 6)
	last := paid.requests[5].Messages
	assert.Contains(t, last[1].Content, "Готово и проверено е:\n- стоки\n- доставки\n- продажби\n\nСега")
	assert.Contains(t, last[2].Content, "част 1", "the next part is put on what works")
	assert.Equal(t, "част 3\n", e.programFiles(t)["main.py"])
	report := e.onlyReport(t)
	assert.Contains(t, report, "Не стана докрай: програма „Склад“. Проверена: 2 проверки минаха")
	assert.Contains(t, report, "Програмата в папката работи, но без това, което не се получи:\n• отчет\n• отстъпки\n• фактури\n\nКажи ми го отделно")
	assert.NotContains(t, report, "Готово:")
	assert.Equal(t, taskplan.StepFailed, e.plan(t, "s").Steps[3].Status)

	ready, err := e.runner.ReadyPrograms(e.ctx, e.user, []string{storeFolder})
	require.NoError(t, err)
	assert.Equal(t, []string{"стоки", "доставки", "продажби", "клиенти", "архив", "графики"}, ready[storeFolder].Order.Wants, "what it does not do is not said of it")
}

func TestWithoutAFirstPartNoOtherBegins(t *testing.T) {
	e, paid := bigEnv(t, &fakeBox{outputs: []string{redRun}}, partAnswer("1"), partAnswer("1а"), partAnswer("1б"), partAnswer("1в"), partAnswer("2"))
	e.walk(t)
	assert.Len(t, paid.requests, 1+maxFixes)
	assert.Equal(t, "част 1в\n", e.programFiles(t)["main.py"], "it is kept, to be looked at")
	report := e.onlyReport(t)
	assert.Contains(t, report, "Не стана докрай")
	assert.Contains(t, report, "НЕ работи докрай: 1 от 2 проверки не минават (test_b). Това е само първата част; следващите не съм започвала.")
}

func TestAPartThatBrokeAnEarlierOneIsSaid(t *testing.T) {
	broken := []string{greenRun, redRun, otherRed, greenRun}
	box := &fakeBox{outputs: append(append([]string{greenRun}, broken...), greenRun, redRun, greenRun)}
	e, paid := bigEnv(t, box, partAnswer("1"), partAnswer("2"), "няма промяна", partAnswer("3"))
	e.walk(t)
	require.Len(t, paid.requests, 4)
	assert.Contains(t, paid.requests[2].Messages[3].Content, "старите проверки, пуснати срещу новата програма")
	assert.Contains(t, e.onlyReport(t), "От проверките на по-ранните части вече 1 проверка не минава (test_a)")
}

func TestPartsGoOnAfterARestart(t *testing.T) {
	box := &fakeBox{outputs: []string{greenRun, greenRun, redRun, greenRun, greenRun, redRun, greenRun}}
	e, paid := bigEnv(t, box, partAnswer("1"), partAnswer("2"), partAnswer("3"))
	for range 3 {
		require.True(t, e.runner.pass(e.ctx))
	}
	again := New(e.db, e.plans, nil, e.llm, e.files).WithPrograms(box, paid)
	for again.pass(e.ctx) {
	}
	assert.Len(t, paid.requests, 3)
	assert.Equal(t, "част 3\n", e.programFiles(t)["main.py"])
	assert.Contains(t, e.onlyReport(t), "Направена е на 3 части")
}

func TestASmallProgramAndAChangeAreMadeAtOnce(t *testing.T) {
	order := program.Order{Name: "x", Wants: []string{"1", "2", "3", "4", "5", "6"}}
	assert.Equal(t, 1, ProgramParts(&order))
	assert.Len(t, ProgramSteps(&order), 3)
	order.Wants = append(order.Wants, "7", "8", "9")
	change := order.Changed(&program.Change{Folder: "x"})
	assert.Len(t, ProgramSteps(change), 3)
	assert.Equal(t, 1, ProgramParts(change))
	order.Paid = true
	assert.Equal(t, 1, ProgramParts(&order), "the paid model does no better in parts")
	assert.Equal(t, 1, ProgramParts(nil))
}
