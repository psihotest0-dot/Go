package taskrun

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
)

const exampleChecks = "=== test_main.py ===\n```python\nclass T:\n    def test_example_1(self):\n        self.assertIn('6,75', run())\n%s```\n"

var storeExamples = []program.Example{{Do: "Продаваш 3 мляко по 2,50 € с 10% отстъпка", Get: "общо 6,75 €"}, {Do: "Продаваш повече, отколкото има", Get: "казва, че няма толкова"}}

func exampleEnv(t *testing.T, box *fakeBox, paid *scriptedLLM) *env {
	t.Helper()
	e := newEnv(t)
	e.runner.WithPrograms(box, paid)
	order := &program.Order{Name: storeFolder, What: "програма за магазин", Wants: []string{"продава"}, Shown: storeExamples, Said: []string{"направи ми програма"}, Paid: true}
	e.beginChange(t, order)
	return e
}

func TestTheExamplesBecomeChecks(t *testing.T) {
	second := "    def test_example_2(self):\n        self.assertIn('няма толкова', run())\n"
	paid := &scriptedLLM{answers: []string{wholeAnswer + strings.Replace(exampleChecks, "%s", second, 1)}}
	e := exampleEnv(t, &fakeBox{outputs: []string{greenRun}}, paid)
	e.walk(t)
	require.Len(t, paid.requests, 1)
	assert.Contains(t, paid.requests[0].Messages[1].Content, "гледа точно този резултат:\n- test_example_1: Продаваш 3 мляко по 2,50 € с 10% отстъпка → общо 6,75 €\n- test_example_2: Продаваш повече, отколкото има → казва, че няма толкова\n")
	assert.Contains(t, e.onlyReport(t), "2 проверки минаха в затворено място без интернет. Примерите, които видя преди „да“, минават.")
}

func TestAnExampleWithoutACheckIsAskedForOnce(t *testing.T) {
	paid := &scriptedLLM{answers: []string{wholeAnswer + strings.Replace(exampleChecks, "%s", "", 1), "няма промяна"}}
	box := &fakeBox{outputs: []string{greenRun}}
	e := exampleEnv(t, box, paid)
	e.walk(t)
	require.Len(t, paid.requests, 2)
	remark := paid.requests[1].Messages[3].Content
	assert.Contains(t, remark, "- test_example_2: Продаваш повече")
	assert.NotContains(t, remark, "test_example_1")
	assert.Len(t, box.runs, 1, "nothing has changed")
	report := e.onlyReport(t)
	assert.Contains(t, report, "Готово: програма „Склад“.")
	assert.Contains(t, report, "Това от примерите няма своя проверка, пробвай го:\n• Продаваш повече, отколкото има → казва, че няма толкова\n")
	assert.NotContains(t, report, "минават")
}

// The check of an example shows that the program does something else, and the model cannot mend it: the program
// that worked is kept, and the example is told of.
func TestAnExampleNeverLosesAProgramThatWorks(t *testing.T) {
	broken := "=== main.py ===\n```python\nprint(%s)\n```\n"
	paid := &scriptedLLM{answers: []string{wholeAnswer}}
	for _, n := range []string{"1", "2", "3", "4"} {
		paid.answers = append(paid.answers, strings.Replace(broken, "%s", n, 1))
	}
	box := &fakeBox{outputs: []string{greenRun, redRun, redRun, redRun, redRun, greenRun}}
	e := exampleEnv(t, box, paid)
	e.walk(t)
	assert.Equal(t, "import os\nos.remove('x')\n", e.programFile(t, "main.py"))
	assert.Contains(t, e.onlyReport(t), "Готово: програма „Склад“.")
	assert.Contains(t, e.onlyReport(t), "пробвай го:\n• Продаваш 3 мляко")
}

func TestTheExamplesOfAProgramInPartsComeWithTheLast(t *testing.T) {
	part := &program.Part{Order: &program.Order{Shown: storeExamples}, Stage: &program.Stage{Parts: [][]string{{"а"}, {"б"}}}}
	assert.Empty(t, examplesText(part))
	part.Stage.N = 1
	part.Stage.Ready = []program.File{{Name: program.CheckFile, Text: "    def test_example_4(self):\n"}}
	assert.Contains(t, examplesText(part), "- test_example_5: Продаваш 3")
}
