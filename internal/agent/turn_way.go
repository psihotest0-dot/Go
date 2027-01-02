package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/db"
)

// The side of the passport of an answer (package passport) that belongs to the Orchestrator: which steps are
// switched on, when the passport of a turn is begun and kept, and what one request to the model looks like.

// stepSwitches tell whether a step is switched on; a step that is not here always is.
var stepSwitches = map[passport.StepID]func(o *Orchestrator) bool{
	passport.StepFiles:          func(o *Orchestrator) bool { return o.attachments != nil },
	passport.StepFutureAsk:      func(o *Orchestrator) bool { return o.future != nil },
	passport.StepTaskPlan:       func(o *Orchestrator) bool { return o.plans != nil },
	passport.StepClosing:        func(o *Orchestrator) bool { return !o.curiousReplies },
	passport.StepOfFile:         func(o *Orchestrator) bool { return o.attachments != nil },
	passport.StepAgenda:         func(o *Orchestrator) bool { return o.reminders != nil },
	passport.StepRoute:          func(o *Orchestrator) bool { return o.routeByModel },
	passport.StepRulesLookup:    func(o *Orchestrator) bool { return o.rulesCountry != "" },
	passport.StepCodeRun:        func(o *Orchestrator) bool { return o.codeRuns != nil },
	passport.StepBooksLift:      func(o *Orchestrator) bool { return o.booksLift },
	passport.StepBooksSift:      func(o *Orchestrator) bool { return o.booksLift && o.booksSift },
	passport.StepBooksRerank:    func(o *Orchestrator) bool { return o.booksLift && o.booksRerank != nil },
	passport.StepToneWish:       func(o *Orchestrator) bool { return o.toneNotes },
	passport.StepThinkAhead:     func(o *Orchestrator) bool { return o.thinkAhead },
	passport.StepRaise:          func(o *Orchestrator) bool { return o.memoryRaise },
	passport.StepRelationLevel:  func(o *Orchestrator) bool { return o.relationLevels && !o.relationCharacters },
	passport.StepRelationThinks: func(o *Orchestrator) bool { return o.relationThoughts },
	passport.StepReproach:       func(o *Orchestrator) bool { return o.relationThoughts },
	passport.StepCurious:        func(o *Orchestrator) bool { return o.curiousReplies },
	passport.StepStockPhrases:   func(o *Orchestrator) bool { return o.curiousReplies },
	passport.StepCharacter:      func(o *Orchestrator) bool { return o.relationCharacters },
	passport.StepPaidModel:      func(o *Orchestrator) bool { return o.paid != nil },
	passport.StepOpening:        func(o *Orchestrator) bool { return o.variedOpenings },
	passport.StepMended:         func(o *Orchestrator) bool { return o.codeRuns != nil },
	passport.StepFutureKeep:     func(o *Orchestrator) bool { return o.future != nil && o.futureReader != nil },
}

// mapSwitches are the same for the answers of the code and for what she does by herself, on the map.
var mapSwitches = map[string]map[string]func(o *Orchestrator) bool{
	db.WaysOfCode: {
		"future_remove":     func(o *Orchestrator) bool { return o.future != nil },
		"relation":          func(o *Orchestrator) bool { return o.relationThoughts },
		"bill":              func(o *Orchestrator) bool { return o.bills != nil },
		"bill_edit":         func(o *Orchestrator) bool { return o.bills != nil },
		"reminder":          func(o *Orchestrator) bool { return o.reminders != nil },
		"future_remove_ask": func(o *Orchestrator) bool { return o.future != nil },
	},
	passport.MapJob: {
		"job_reminder":    func(o *Orchestrator) bool { return o.reminders != nil },
		"job_bill_read":   func(o *Orchestrator) bool { return o.bills != nil },
		"job_bill_report": func(o *Orchestrator) bool { return o.bills != nil },
		"job_thoughts":    func(o *Orchestrator) bool { return o.relationThoughts },
	},
}

// stepOn tells whether a step is switched on in this server.
func (o *Orchestrator) stepOn(id passport.StepID) bool {
	on := stepSwitches[id]
	return on == nil || on(o)
}

// entryOn is stepOn for an entry of the map of the tools.
func (o *Orchestrator) entryOn(kind, id string) bool {
	if kind == db.WaysOfStep {
		return o.stepOn(passport.StepID(id))
	}
	on := mapSwitches[kind][id]
	return on == nil || on(o)
}

// wayWriteTimeout bounds the write of a passport: the end of the stream waits for it.
const wayWriteTimeout = 2 * time.Second

// WithPassports keeps the passport of every answer (package passport). settings are the switched-on
// settings of the server (config.SwitchedOn); with the commit of the build they name the version.
func (o *Orchestrator) WithPassports(settings []string) *Orchestrator {
	v := passport.VersionOf(settings)
	o.version = &v
	return o
}

// startWay starts the passport of a turn when they are kept; else the turn has none (nil).
func (o *Orchestrator) startWay(ctx context.Context) (context.Context, *passport.Way) {
	if o.version == nil {
		return ctx, nil
	}
	return passport.Start(ctx)
}

// keepWay writes the passport of a stored answer (uuid.Nil: it was not stored). The person has the
// answer already: a failure is only logged.
func (o *Orchestrator) keepWay(answerID uuid.UUID, way *passport.Way, turn *turnState) {
	if way == nil || o.version == nil || o.db == nil || answerID == uuid.Nil {
		return
	}
	way.Fact(passport.FactAgain, turn.wasAskedAgain())
	ctx, cancel := context.WithTimeout(context.Background(), wayWriteTimeout)
	defer cancel()
	record, err := json.Marshal(way.Finish(turn.codeAnswerName(), o.stepOn))
	if err == nil {
		err = o.db.KeepAnswerWay(ctx, answerID, *o.version, record)
	}
	if err != nil {
		slog.WarnContext(ctx, "the passport of an answer could not be kept", "message_id", answerID, "err", err)
	}
}

// streamSeen watches one request to the model for the passport of the turn.
type streamSeen struct {
	way       *passport.Way
	start     time.Time
	first     time.Time
	firstText time.Time
	model     string
	round     passport.Round
}

// newStreamSeen begins with the request; nil when the turn has no passport.
func newStreamSeen(ctx context.Context, o *Orchestrator, req openai.ChatCompletionRequest) *streamSeen {
	way := passport.From(ctx)
	if way == nil {
		return nil
	}
	way.Notes(req.Messages, o.curiousReplies)
	thinking, _ := req.ChatTemplateKwargs["enable_thinking"].(bool)
	return &streamSeen{way: way, start: time.Now(), round: passport.Round{
		Offered: len(req.Tools), Must: req.ToolChoice == "required", Thinking: thinking,
	}}
}

// chunk looks at a piece of the stream.
func (s *streamSeen) chunk(resp openai.ChatCompletionStreamResponse) {
	if s == nil {
		return
	}
	if resp.Model != "" {
		s.model = resp.Model
	}
	if resp.Usage != nil {
		s.round.TokensIn, s.round.TokensOut = resp.Usage.PromptTokens, resp.Usage.CompletionTokens
	}
	if s.first.IsZero() && bringsProgress(resp) {
		s.first = time.Now()
	}
	if len(resp.Choices) == 0 {
		return
	}
	if s.firstText.IsZero() && strings.TrimSpace(resp.Choices[0].Delta.Content) != "" {
		s.firstText = time.Now()
	}
	if reason := resp.Choices[0].FinishReason; reason != "" {
		s.round.End = string(reason)
	}
}

// done keeps the round.
func (s *streamSeen) done(result streamResult, err error) {
	if s == nil {
		return
	}
	s.round.MS = time.Since(s.start).Milliseconds()
	if !s.first.IsZero() {
		s.round.FirstMS = s.first.Sub(s.start).Milliseconds()
	}
	for _, c := range result.toolCalls {
		s.round.Calls = append(s.round.Calls, toolLabel(c.Function.Name))
	}
	switch {
	case errors.Is(err, errSilentStream):
		s.round.End = "silent"
	case errors.Is(err, errRunawayCall):
		s.round.End = "runaway"
	case errors.Is(err, errLoopedAnswer):
		s.round.End = "looped"
	case errors.Is(err, errWornOpening):
		s.round.End = "opening"
		s.firstText = time.Time{} // nothing of it was shown
	case err != nil:
		s.round.End = "error"
	}
	s.way.Round(s.round, s.model, s.firstText)
}

// noteForced keeps the tool the code forced in the first round of a turn, "" for none.
func noteForced(ctx context.Context, tool string) {
	if tool != "" {
		passport.From(ctx).Forced(toolLabel(tool))
	}
}
