package taskrun

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/taskplan"
)

var errStopped = errors.New("connection refused")

// With the model stopped a task fails nothing: it waits, and goes on from the same step when the model is back.
func TestATaskWaitsForAStoppedModel(t *testing.T) {
	e := newEnv(t, factsAnswer)
	a := e.document(t, "a.pdf", "completed", "Return 1.41, t 1.52, turnover 1.63, costs 1.74.")
	b := e.document(t, "b.pdf", "completed", "Return 1.41, t 1.52, turnover 1.63, costs 1.74.")
	e.start(t, KindKeyFacts, "s", a, b)
	e.llm.err = errStopped

	for range 10 {
		assert.False(t, e.runner.pass(e.ctx), "nothing is done, so the runner looks again after its pause")
	}
	p := e.plan(t, "s")
	assert.Equal(t, taskplan.PlanActive, p.Status)
	assert.Equal(t, []string{taskplan.StepDoing, taskplan.StepPending}, []string{p.Steps[0].Status, p.Steps[1].Status})
	assert.Len(t, e.llm.requests, 1, "the step is not tried again while the model is away")
	assert.Empty(t, e.assistantMessages(t, "s"))

	e.llm.err = nil
	e.walk(t)
	p = e.plan(t, "s")
	assert.Equal(t, taskplan.PlanDone, p.Status)
	assert.Equal(t, []string{taskplan.StepDone, taskplan.StepDone}, []string{p.Steps[0].Status, p.Steps[1].Status})
}

// The parts of a whole document: none is noted as failed and skipped.
func TestAWholeDocumentWaitsForAStoppedModel(t *testing.T) {
	e := newEnv(t, partNotesAnswer)
	doc := e.document(t, "paper.pdf", "completed", threeParts()...)
	e.start(t, KindFull, "full", doc)
	require.True(t, e.runner.pass(e.ctx))
	e.llm.err = errStopped
	e.walk(t)
	p := e.plan(t, "full")
	assert.Equal(t, 1, p.Steps[0].PartsDone)
	assert.Empty(t, p.Steps[0].Note)

	e.llm.err = nil
	e.walk(t)
	p = e.plan(t, "full")
	assert.Equal(t, taskplan.StepDone, p.Steps[0].Status)
	assert.Empty(t, p.Steps[0].Note)
}

// The model stops between the first answer and the second one for its numbers: the first is not written, or the
// step done again would leave a second file.
func TestAStepLeftBeforeItsSecondAnswerWritesNothing(t *testing.T) {
	wrong := "- Доходност 9.99.\n- t 1.52.\n- оборот 1.63.\n- разходи 1.74."
	e := newEnv(t, wrong, factsAnswer)
	a := e.document(t, "a.pdf", "completed", "Return 1.41, t 1.52, turnover 1.63, costs 1.74.")
	e.start(t, KindKeyFacts, "s", a)
	e.llm.onCall = func() {
		if len(e.llm.requests) == 2 {
			e.llm.err = errStopped
		}
	}
	e.walk(t)
	files, _ := os.ReadDir(e.dir)
	assert.Empty(t, files)

	e.llm.onCall, e.llm.err = nil, nil
	e.walk(t)
	assert.Equal(t, taskplan.StepDone, e.plan(t, "s").Steps[0].Status)
	files, err := os.ReadDir(e.dir)
	require.NoError(t, err)
	assert.Len(t, files, 1)
}

// A request that brings the server down each time fails its step in the end.
func TestAStepTheModelAlwaysFallsOnFails(t *testing.T) {
	e := newEnv(t, factsAnswer)
	a := e.document(t, "a.pdf", "completed", "Return 1.41, t 1.52, turnover 1.63, costs 1.74.")
	e.start(t, KindKeyFacts, "s", a)
	e.llm.onCall = func() { e.llm.err = errStopped }
	for range 20 {
		e.runner.pass(e.ctx)
		e.llm.err = nil // up again until the next request
	}
	p := e.plan(t, "s")
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Equal(t, "моделът не отговори", p.Steps[0].Note)
	assert.Len(t, e.llm.requests, maxLeft+1)
}
