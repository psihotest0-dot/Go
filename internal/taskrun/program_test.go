package taskrun

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/program"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/userfiles"
)

const (
	greenRun = "test_a (test_main.T.test_a) ... ok\ntest_b (test_main.T.test_b) ... ok\n\nRan 2 tests in 0.1s\n\nOK\nEXIT 0\n"
	redRun   = "test_a (test_main.T.test_a) ... ok\n\n=====\nFAIL: test_b (test_main.T.test_b)\nAssertionError: няма 15\n\nRan 2 tests in 0.1s\n\nFAILED (failures=1)\nEXIT 1\n"

	wholeAnswer = "=== main.py ===\n```python\nimport os\nos.remove('x')\n```\n=== test_main.py ===\n```python\nimport unittest\n```\n=== README.txt ===\n```\nПуска се с: python main.py list\n```\n"
	mendedMain  = "=== main.py ===\n```python\nprint(15)\n```\n"
	storeFolder = "Склад"
)

// fakeBox answers the n-th run with the n-th output, the last one again after them.
type fakeBox struct {
	outputs []string
	err     error
	off     bool
	runs    [][]program.File
	command string
	limit   time.Duration
	onRun   func()
	// trials are the runs over a copy of the data and trial what they say, the last one again after them.
	trials [][]program.File
	trial  []string
}

func (b *fakeBox) Ready(context.Context) bool { return !b.off }

func (b *fakeBox) Run(_ context.Context, files []program.File, command string, limit time.Duration) (string, error) {
	if command == program.TrialCommand {
		b.trials = append(b.trials, files)
		if len(b.trial) == 0 {
			return dataWell, b.err
		}
		return b.trial[min(len(b.trials), len(b.trial))-1], b.err
	}
	b.runs, b.command, b.limit = append(b.runs, files), command, limit
	if b.onRun != nil {
		b.onRun()
	}
	if b.err != nil {
		return "", b.err
	}
	return b.outputs[min(len(b.runs), len(b.outputs))-1], nil
}

func programEnv(t *testing.T, box *fakeBox, paid *scriptedLLM, local ...string) *env {
	t.Helper()
	e := newEnv(t, local...)
	if paid == nil {
		e.runner.WithPrograms(box, nil)
	} else {
		e.runner.WithPrograms(box, paid)
	}
	order := &program.Order{Name: storeFolder, What: "програма за малък магазин", Wants: []string{"добавя стока", "нищо да не трие"}, Said: []string{"направи ми програма за магазина", "и нищо да не трие"}}
	p, err := e.plans.Propose(e.ctx, e.user, "s", KindProgram, "програма „Склад“", ProgramSteps(order))
	require.NoError(t, err)
	_, err = e.plans.Start(e.ctx, e.user, p.ID)
	require.NoError(t, err)
	return e
}

func (e *env) programFiles(t *testing.T) map[string]string {
	t.Helper()
	dir := filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	out := map[string]string{}
	for _, f := range entries {
		if f.Name() == program.HooksDir {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, f.Name()))
		require.NoError(t, err)
		out[f.Name()] = string(raw)
	}
	require.True(t, program.OurStart(out[program.StartFile]), "every program has its starter")
	delete(out, program.StartFile)
	return out
}

func TestAProgramIsWrittenTriedAndKept(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{wholeAnswer}}
	e := programEnv(t, box, paid, "not asked")
	e.walk(t)

	p := e.plan(t, "s")
	require.Equal(t, taskplan.PlanDone, p.Status)
	require.Len(t, paid.requests, 1)
	assert.Empty(t, e.llm.requests, "the paid one writes")
	asked := paid.requests[0].Messages
	require.Len(t, asked, 2)
	assert.Equal(t, "направи ми програма за магазина\nи нищо да не трие\n\nПотвърденият списък какво прави програмата:\n- добавя стока\n- нищо да не трие", asked[1].Content)
	require.Len(t, box.runs, 1)
	assert.Equal(t, program.CheckCommand, box.command)
	assert.Equal(t, "lili_checks.py", box.runs[0][len(box.runs[0])-1].Name, "the runner of the checks goes in with the files")
	assert.NotContains(t, e.programFiles(t), "lili_checks.py", "and is not kept with them")
	assert.Equal(t, checksLimit, box.limit)

	assert.Equal(t, map[string]string{"main.py": "import os\nos.remove('x')\n", "test_main.py": "import unittest\n", "README.txt": "Пуска се с: python main.py list\n"}, e.programFiles(t))
	page := e.read(t, "Склад - програма.md")
	assert.Contains(t, page, "# Програма: Склад\n\nпрограма за малък магазин")
	assert.Contains(t, page, "Проверена: 2 проверки минаха в затворено място без интернет.")
	assert.Contains(t, page, "## main.py\n\n````\nimport os")

	report := e.assistantMessages(t, "s")
	require.Len(t, report, 1)
	assert.Contains(t, report[0], "Готово: програма „Склад“. Проверена: 2 проверки минаха")
	assert.Contains(t, report[0], "Папката: "+filepath.Join(e.dir, userfiles.ProgramsDir, storeFolder))
	assert.Contains(t, report[0], "във файла: Склад - програма.md")
	assert.Contains(t, report[0], "Пуска се с двоен клик на файла „Пусни“ в папката ѝ.\n\nПуска се с: python main.py list")
	assert.Contains(t, report[0], "Знай, преди да я пуснеш: тя трие файлове.")
	assert.NotContains(t, report[0], "местният")
}

func TestTheMistakesOfAProgramGoBackToTheModel(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{redRun, greenRun}}, &scriptedLLM{answers: []string{wholeAnswer, mendedMain}}
	e := programEnv(t, box, paid)
	e.walk(t)
	require.Len(t, paid.requests, 2)
	fix := paid.requests[1].Messages
	require.Len(t, fix, 4)
	assert.Contains(t, fix[2].Content, "=== main.py ===\n```python\nimport os")
	assert.Contains(t, fix[3].Content, "AssertionError: няма 15")
	assert.Contains(t, fix[3].Content, "Първо кажи")
	assert.NotContains(t, fix[3].Content, "същите файлове")
	files := e.programFiles(t)
	assert.Equal(t, "print(15)\n", files["main.py"])
	assert.Equal(t, "import unittest\n", files["test_main.py"], "what did not come back stays")
	assert.Equal(t, "2 проверки минаха, след 1 поправка", e.plan(t, "s").Steps[1].Evidence)
	assert.NotContains(t, e.assistantMessages(t, "s")[0], "Знай, преди", "the mended one deletes nothing")
}

// The same request would bring the same answer again (P194, 2026-12-25: 11 of 11 with one model).
func TestTheSameFilesBackAreNoMend(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{redRun, redRun, greenRun}}, &scriptedLLM{answers: []string{wholeAnswer, "Няма какво да се промени.\n" + wholeAnswer, mendedMain}}
	e := programEnv(t, box, paid)
	e.walk(t)
	require.Len(t, paid.requests, 3)
	assert.Contains(t, paid.requests[2].Messages[3].Content, "Веднъж вече върна същите файлове")
	assert.Greater(t, paid.requests[2].Temperature, paid.requests[1].Temperature)
	assert.Equal(t, "2 проверки минаха, след 1 поправка", e.plan(t, "s").Steps[1].Evidence, "only a change is a mend")
}

func TestAModelThatFindsNothingToMendIsNotAskedForEver(t *testing.T) {
	box, paid := &fakeBox{outputs: []string{redRun}}, &scriptedLLM{answers: []string{wholeAnswer}}
	e := programEnv(t, box, paid)
	e.walk(t)
	assert.Len(t, paid.requests, maxFixes+1)
	assert.Equal(t, "1 от 2 проверки не минават (test_b), а моделът не намери какво да поправи", e.plan(t, "s").Steps[1].Note)
}

func TestAProgramThatDoesNotWorkIsSaidToBeSo(t *testing.T) {
	second := "=== main.py ===\n```python\nprint(16)\n```\n"
	box, paid := &fakeBox{outputs: []string{redRun}}, &scriptedLLM{answers: []string{wholeAnswer, mendedMain, second, mendedMain}}
	e := programEnv(t, box, paid)
	e.walk(t)
	assert.Len(t, box.runs, maxFixes+1)
	assert.Len(t, paid.requests, maxFixes+1)
	report := e.assistantMessages(t, "s")[0]
	assert.Contains(t, report, "Не стана докрай: програма „Склад“. НЕ работи докрай: 1 от 2 проверки не минават (test_b).")
	assert.Contains(t, e.plan(t, "s").Steps[1].Note, "след 3 поправки")
	assert.NotContains(t, report, "Готово")
	assert.Contains(t, e.read(t, "Склад - програма.md"), "НЕ работи докрай")
	assert.Contains(t, e.programFiles(t), "main.py", "it is kept, to be looked at")
}

func TestAProgramIsNotTriedWithoutTheClosedPlace(t *testing.T) {
	box, paid := &fakeBox{err: errors.New("no docker")}, &scriptedLLM{answers: []string{wholeAnswer}}
	e := programEnv(t, box, paid)
	e.walk(t)
	report := e.assistantMessages(t, "s")[0]
	assert.Contains(t, report, "Не стана докрай")
	assert.Contains(t, report, "НЕ е пробвана")
	assert.Contains(t, report, "затвореното място не тръгна")
}

func TestAnAnswerThatBrokeOffGoesOn(t *testing.T) {
	broken := "=== main.py ===\n```python\nprint(1)\n```\n=== test_main.py ===\n```python\nimport uni"
	rest := "=== test_main.py ===\n```python\nimport unittest\n```\n"
	box, paid := &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{broken, rest}}
	e := programEnv(t, box, paid)
	e.walk(t)
	require.Len(t, paid.requests, 2)
	assert.Contains(t, paid.requests[1].Messages[3].Content, "Напиши само тези, които липсват: test_main.py.")
	assert.Len(t, box.runs, 1, "half a program is not run")
	assert.Len(t, e.programFiles(t), 2)
}

// The model ended its answer without the closing fence of the README: the file is all there, and it is not asked for
// again (P194, seen on 2026-12-25). Cut by the limit it is.
func TestAForgottenFenceCostsNoRequest(t *testing.T) {
	open := strings.TrimSuffix(wholeAnswer, "```\n")
	for ended, requests := range map[openai.FinishReason]int{openai.FinishReasonStop: 1, openai.FinishReasonLength: 2} {
		t.Run("the paid model, "+string(ended), func(t *testing.T) {
			box, paid := &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{open, wholeAnswer}, ended: ended}
			e := programEnv(t, box, paid)
			e.walk(t)
			assert.Len(t, paid.requests, requests)
			assert.Equal(t, "Пуска се с: python main.py list\n", e.programFiles(t)["README.txt"])
		})
	}
	t.Run("the local model", func(t *testing.T) {
		e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, nil, open)
		e.llm.ended = openai.FinishReasonStop
		e.walk(t)
		assert.Len(t, e.llm.requests, 1)
		assert.Contains(t, e.programFiles(t), "README.txt")
	})
}

// A long program fits into an answer of the paid model; the local one, asked when the paid one does not answer,
// keeps the bound its slot has room for.
func TestThePaidModelMayWriteALongerProgram(t *testing.T) {
	t.Run("the paid model", func(t *testing.T) {
		paid := &scriptedLLM{answers: []string{wholeAnswer}}
		e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, paid)
		e.walk(t)
		require.Len(t, paid.requests, 1)
		assert.Equal(t, paidProgramTokens, paid.requests[0].MaxTokens) //nolint:staticcheck // the field the servers read
	})
	t.Run("the local one after it", func(t *testing.T) {
		paid := &scriptedLLM{err: errors.New("the daily limit is reached")}
		e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, paid, wholeAnswer)
		e.walk(t)
		require.Len(t, e.llm.requests, 1)
		assert.Equal(t, programTokens, e.llm.requests[0].MaxTokens) //nolint:staticcheck // the field the servers read
	})
}

func TestAnAnswerThatBreaksOffEveryTimeIsNoReadyProgram(t *testing.T) {
	broken := "=== main.py ===\n```python\nprint(1)\n```\n=== test_main.py ===\n```python\nimport uni"
	box, paid := &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{broken}}
	e := programEnv(t, box, paid)
	e.walk(t)
	assert.Len(t, paid.requests, 1+maxMore)
	assert.Empty(t, box.runs)
	assert.Contains(t, e.assistantMessages(t, "s")[0], "НЕ е пробвана")
}

func TestNoFilesIsNoProgram(t *testing.T) {
	paid := &scriptedLLM{answers: []string{"Това не мога да го напиша."}}
	e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, paid)
	e.walk(t)
	assert.Equal(t, "Не стана: програма „Склад“ — моделът не върна файлове. Нищо не е записано.", e.assistantMessages(t, "s")[0])
	_, err := os.Stat(filepath.Join(e.dir, userfiles.ProgramsDir))
	assert.ErrorIs(t, err, os.ErrNotExist)
}

func TestTheLocalModelWritesTheProgramWhenThePaidOneDoesNot(t *testing.T) {
	e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{err: errors.New("the daily limit is reached")}, wholeAnswer)
	e.walk(t)
	assert.Len(t, e.llm.requests, 1)
	assert.Contains(t, e.assistantMessages(t, "s")[0], "Платеният модел не отговори докрай")
}

func TestWithoutAPaidModelNothingIsSaidOfItForAProgram(t *testing.T) {
	e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, nil, wholeAnswer)
	e.walk(t)
	assert.NotContains(t, e.assistantMessages(t, "s")[0], "Платеният", "there is none")
}

func TestAStopOrARestartComesBetweenTwoTries(t *testing.T) {
	box := &fakeBox{outputs: []string{redRun, greenRun}}
	paid := &scriptedLLM{answers: []string{wholeAnswer, mendedMain}}
	e := programEnv(t, box, paid)
	require.True(t, e.runner.pass(e.ctx), "written")
	require.True(t, e.runner.pass(e.ctx), "tried and mended")
	assert.Equal(t, taskplan.StepDoing, e.plan(t, "s").Steps[1].Status)

	again := New(e.db, e.plans, nil, e.llm, e.files).WithPrograms(box, paid)
	for again.pass(e.ctx) {
	}
	assert.Len(t, paid.requests, 2, "nothing is written twice after the restart")
	assert.Equal(t, "print(15)\n", e.programFiles(t)["main.py"])
}

func TestAStoppedProgramHasNoReport(t *testing.T) {
	box := &fakeBox{outputs: []string{redRun}}
	e := programEnv(t, box, &scriptedLLM{answers: []string{wholeAnswer}})
	box.onRun = func() { _, _ = e.plans.StopRun(e.ctx, e.user, "s") }
	e.walk(t)
	assert.Len(t, box.runs, 1)
	assert.Empty(t, e.assistantMessages(t, "s"), "a stopped one has no report")
}

func TestAProgramTooBigForItsPageIsKeptAll(t *testing.T) {
	big := "=== main.py ===\n```python\n" + strings.Repeat("# дълъг ред\n", 3000) + "```\n=== test_main.py ===\n```python\nx\n```\n=== a.py ===\n```python\n" + strings.Repeat("# дълъг ред\n", 2500) + "```\n"
	e := programEnv(t, &fakeBox{outputs: []string{greenRun}}, &scriptedLLM{answers: []string{big}})
	e.walk(t)
	assert.Contains(t, e.read(t, "Склад - програма.md"), "Кодът е голям за тази страница")
	assert.Len(t, e.programFiles(t), 3)
	assert.Contains(t, e.assistantMessages(t, "s")[0], "в папката ѝ или от нея с: python main.py", "there is no README")
}

func TestProgramsNeedAPlaceToBeTriedIn(t *testing.T) {
	e := newEnv(t, "x")
	ready, _ := e.runner.Programs(e.ctx)
	assert.False(t, ready, "none is given")
	ready, paid := e.runner.WithPrograms(&fakeBox{off: true}, &scriptedLLM{}).Programs(e.ctx)
	assert.False(t, ready)
	assert.True(t, paid)
	ready, paid = e.runner.WithPrograms(&fakeBox{}, nil).Programs(e.ctx)
	assert.True(t, ready)
	assert.False(t, paid)
	assert.Nil(t, ProgramOrder(&taskplan.Plan{Kind: KindProject}))
}
