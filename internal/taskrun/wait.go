package taskrun

import (
	"context"
	"errors"
	"log/slog"

	"go-monolith/internal/llm"
	"go-monolith/internal/taskplan"
)

// A task waits for the local model (the full read of the code, 2026-12-27). With Lemonade stopped every step
// failed within a second, one after another, and a task of 13 documents was over with nothing written. Now the
// step the model was away for is left as it was, the way a step is left when the backend stops, and is done again
// when the model answers. A step the model fails on while it answers other questions fails as before.

// maxLeft is how many times in a row a step is left before it fails after all: a request that brings the server
// down each time must not go round for ever, with what the paid model wrote for it paid again.
const maxLeft = 5

// errModelAway ends the work on a step.
var errModelAway = errors.New("моделът не отговаря, задачата го чака")

// stepKey keeps in the context the step that is being done, so that it can be left when the model goes away.
type stepKey struct{}

// oneStep is the work of one pass on one plan: its context, and what ends it early.
type oneStep struct {
	ctx  context.Context
	stop context.CancelCauseFunc
	left int // how many times the step was left already
}

// step does the next step of p, unless the plan waits for the model.
func (r *Runner) step(ctx context.Context, p taskplan.RunPlan) bool {
	if r.waiting[p.ID] {
		return false
	}
	stepCtx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	worked := r.advance(context.WithValue(stepCtx, stepKey{}, &oneStep{ctx: stepCtx, stop: stop, left: r.left[p.ID]}), p)
	if errors.Is(context.Cause(stepCtx), errModelAway) {
		r.waiting[p.ID] = true
		r.left[p.ID]++
		slog.Warn("a task waits: the local model does not answer", "plan_id", p.ID, "kind", p.Kind)
		return false
	}
	if worked {
		delete(r.left, p.ID)
	}
	return worked
}

// goOnWaiting lets the plans that wait for the model go on when it answers again.
func (r *Runner) goOnWaiting(ctx context.Context) {
	if len(r.waiting) == 0 || !llm.Answers(llm.WithBackground(ctx), r.llm) {
		return
	}
	slog.Info("the local model answers again; the tasks that waited for it go on", "tasks", len(r.waiting))
	clear(r.waiting)
}

// leaveIfAway ends the work on the step of ctx when the local model, which has just failed, does not answer the
// smallest question either.
func (r *Runner) leaveIfAway(ctx context.Context) {
	s, ok := ctx.Value(stepKey{}).(*oneStep)
	if !ok || s.ctx.Err() != nil || s.left >= maxLeft || llm.Answers(llm.WithBackground(s.ctx), r.llm) {
		return
	}
	s.stop(errModelAway)
}

// left tells whether the work on the step of ctx is over before its end: the model is away, or the backend
// stops. It is asked after a request whose failure is passed over, before anything is written to a file: the step
// is done again from its start, and would write it twice.
func left(ctx context.Context) bool {
	s, ok := ctx.Value(stepKey{}).(*oneStep)
	return ok && s.ctx.Err() != nil
}

// waits are the plans that wait for the model and how many times in a row each was left.
type waits struct {
	waiting map[int64]bool
	left    map[int64]int
}

func newWaits() waits {
	return waits{waiting: map[int64]bool{}, left: map[int64]int{}}
}
