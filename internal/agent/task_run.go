package agent

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/taskplan"
)

// WithTaskRun lets the server walk tasks itself: plans keeps their plans, runner walks them.
func (o *Orchestrator) WithTaskRun(plans *taskplan.Store, runner codeanswers.TaskRunWaker) *Orchestrator {
	o.runPlans, o.runner = plans, runner
	return o
}

// runningPlan is the plan the server walks in the conversation, for the answer to "докъде стигна?".
func (o *Orchestrator) runningPlan(ctx context.Context, userID uuid.UUID, session string) *taskplan.Plan {
	if o.runPlans == nil {
		return nil
	}
	p, err := o.runPlans.Running(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "could not read the running task", "err", err)
		return nil
	}
	return p
}

func (t *turnState) markTaskRunning() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.taskRunning = true
}

// taskRunningNow: the server walks a task of this conversation, so "работя на заден план" is true.
func (t *turnState) taskRunningNow() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.taskRunning
}
