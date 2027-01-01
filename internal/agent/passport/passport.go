// Package passport is the passport of an answer (P174 part 3, the owner, 2026-12-21): the way a message went to its
// answer - every step the server has, also those that were not taken, and what each of them did. It
// is kept with the answer (table answer_ways), so "this answer is odd" is looked up instead of
// guessed from backend.log, and it is what the map of the path and the daily curve are drawn from.
//
// Only names and numbers are kept: no word of the person, of a memory, of a book or of the answer.
// The passport never changes a turn: every method does nothing without one (nil), nothing here
// returns an error, and a failed write is only logged.
//
// The steps are listed once, in Steps, in the order a message meets them. So that none is
// forgotten turn_way_test.go reads the source of package agent: a note for the model, a feature of the
// Orchestrator (With…) or a question to the local model that has no step here fails the test.
//
// It knows nothing of the Orchestrator: what is switched on is asked through a function (internal/agent/turn_way.go).
package passport

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// Record is the passport as it is stored.
type Record struct {
	// V is the version of the shape of the record.
	V int `json:"v"`
	// Code names the code that answered, Tool the tool of the first round the code forced.
	Code string `json:"code,omitempty"`
	Tool string `json:"tool,omitempty"`
	// Model is the model of the last round, "" when none was asked.
	Model string `json:"model,omitempty"`
	// Facts are the things of the turn that decide which roads are open (fact…).
	Facts  []string    `json:"facts,omitempty"`
	Steps  []StepState `json:"steps"`
	Rounds []Round     `json:"rounds,omitempty"`
	Tools  []Tool      `json:"tools,omitempty"`
	// PrepareMS is the time before the model was asked, FirstTextMS until its first words, WholeMS
	// until the answer was whole. FirstTextMS is 0 when no model wrote.
	PrepareMS   int64 `json:"prepare_ms"`
	FirstTextMS int64 `json:"first_text_ms,omitempty"`
	WholeMS     int64 `json:"whole_ms"`
}

// StepState is what a step did in a turn.
type StepState struct {
	ID    StepID `json:"id"`
	State string `json:"state"`
	// What names the choice of the step (a tool, an answer of the code, a check), never a text.
	What string `json:"what,omitempty"`
	// N is how many things the step gave (memories, messages, passages).
	N int `json:"n,omitempty"`
	// MS is the time of the step, when it is one that takes time.
	MS int64 `json:"ms,omitempty"`
}

// Round is one request to the model that writes the answer.
type Round struct {
	MS int64 `json:"ms"`
	// FirstMS is until its first word, thought or call.
	FirstMS int64 `json:"first_ms,omitempty"`
	// Offered is how many tools were on offer; Must that one had to be called.
	Offered  int      `json:"offered,omitempty"`
	Must     bool     `json:"must,omitempty"`
	Calls    []string `json:"calls,omitempty"`
	Thinking bool     `json:"thinking,omitempty"`
	// TokensIn are the tokens of the prompt, TokensOut those of the answer.
	TokensIn  int `json:"tokens_in,omitempty"`
	TokensOut int `json:"tokens_out,omitempty"`
	// End is why it ended: the reason of the server, or "silent", "runaway", "looped", "opening", "error".
	End string `json:"end,omitempty"`
}

// Tool is one call of a tool.
type Tool struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	MS     int64  `json:"ms"`
}

// The most rounds and calls a passport keeps: a turn has far fewer.
const maxItems = 60

// Way collects the passport while the turn runs. Its methods may be called on nil and from
// several goroutines.
type Way struct {
	mu       sync.Mutex
	start    time.Time
	prepared time.Time
	first    time.Time
	whole    time.Time
	steps    map[StepID]StepState
	rec      Record
}

// key keeps in the context of a turn the passport that is being collected.
type key struct{}

// Start starts the passport of a turn.
func Start(ctx context.Context) (context.Context, *Way) {
	w := &Way{start: time.Now(), steps: map[StepID]StepState{}, rec: Record{V: 1}}
	return context.WithValue(ctx, key{}, w), w
}

// From is the passport of the turn, nil outside one.
func From(ctx context.Context) *Way {
	w, _ := ctx.Value(key{}).(*Way)
	return w
}

// Mark keeps what a step did. since is when it began (the zero time: not measured). A step that did
// its work stays "used" whatever is marked after it.
func (w *Way) Mark(id StepID, state, what string, n int, since time.Time) {
	if w == nil {
		return
	}
	s := StepState{ID: id, State: state, What: what, N: n}
	if !since.IsZero() {
		s.MS = time.Since(since).Milliseconds()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if old, ok := w.steps[id]; ok {
		if old.State == Used {
			s.State = Used
		}
		if s.What == "" {
			s.What = old.What
		}
		s.N, s.MS = max(s.N, old.N), max(s.MS, old.MS)
	}
	w.steps[id] = s
}

// Used marks a step that did its work, No one that had nothing to do, and Failed one that could not.
func (w *Way) Used(id StepID, what string)       { w.Mark(id, Used, what, 0, time.Time{}) }
func (w *Way) No(id StepID, since time.Time)     { w.Mark(id, No, "", 0, since) }
func (w *Way) Failed(id StepID, since time.Time) { w.Mark(id, Failed, "", 0, since) }

// Count marks a step by how many things it gave: used, or no for none.
func (w *Way) Count(id StepID, n int) {
	state := No
	if n > 0 {
		state = Used
	}
	w.Mark(id, state, "", n, time.Time{})
}

// Fact keeps a thing of the turn that decides which roads are open.
func (w *Way) Fact(name string, is bool) {
	if w == nil || !is {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rec.Facts = append(w.rec.Facts, name)
}

// Ready marks the end of the preparation: the model is asked next.
func (w *Way) Ready() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.prepared = time.Now()
}

// Written marks the end of the answer: it is whole and is kept next.
func (w *Way) Written() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.whole = time.Now()
}

// Forced keeps the tool the code forced in the first round of the turn (a retry has its own step), by its label.
func (w *Way) Forced(tool string) {
	if w == nil || tool == "" {
		return
	}
	w.Used(StepForcedTool, tool)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rec.Tool == "" {
		w.rec.Tool = tool
	}
}

// Notes marks the steps whose notes the request to the model carries: found in the last message of
// the person as it is sent, so a note is known however it came there. With the livelier replies on
// (curious) the notes about the ending are theirs (note_curious.go), without them of note_closing.go.
func (w *Way) Notes(messages []openai.ChatCompletionMessage, curious bool) {
	if w == nil {
		return
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != openai.ChatMessageRoleUser {
			continue
		}
		for _, n := range Notes {
			if !strings.Contains(messages[i].Content, n.Mark) {
				continue
			}
			if n.Step == StepClosing && curious {
				n.Step = StepCurious
			}
			w.Used(n.Step, n.What)
		}
		return
	}
}

// Round keeps one request to the model; firstText is when its first word came (zero: it wrote none).
func (w *Way) Round(r Round, model string, firstText time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.rec.Rounds) < maxItems {
		w.rec.Rounds = append(w.rec.Rounds, r)
	}
	if model != "" {
		w.rec.Model = modelLabel(model)
	}
	if w.first.IsZero() {
		w.first = firstText
	}
}

// Tool keeps one call of a tool, by its label.
func (w *Way) Tool(name, result string, since time.Time) {
	if w == nil {
		return
	}
	w.mu.Lock()
	n := len(w.rec.Tools)
	if n < maxItems {
		w.rec.Tools = append(w.rec.Tools, Tool{Name: name, Result: result, MS: time.Since(since).Milliseconds()})
	}
	w.mu.Unlock()
	w.Mark(StepTools, Used, "", n+1, time.Time{})
}

// modelLabel is the name of a model without the folders of a file: llama-server may name a model by
// its path, which holds the name of the person's computer account.
func modelLabel(model string) string {
	if i := strings.LastIndexAny(model, `/\`); i >= 0 {
		model = model[i+1:]
	}
	if r := []rune(model); len(r) > 80 {
		model = string(r[:80])
	}
	return model
}

// Finish is the passport of the finished turn: every step of the path with its state. code names the code that
// answered; on tells whether a step is switched on.
func (w *Way) Finish(code string, on func(StepID) bool) *Record {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	rec := w.rec
	rec.Code = code
	if !w.whole.IsZero() {
		rec.WholeMS = w.whole.Sub(w.start).Milliseconds()
	}
	if !w.prepared.IsZero() {
		rec.PrepareMS = w.prepared.Sub(w.start).Milliseconds()
	}
	if !w.first.IsZero() {
		rec.FirstTextMS = w.first.Sub(w.start).Milliseconds()
	}
	rec.Steps = make([]StepState, 0, len(Steps))
	for _, step := range Steps {
		s, met := w.steps[step.ID]
		switch {
		case met:
		case !on(step.ID):
			s = StepState{ID: step.ID, State: Off}
		default:
			s = StepState{ID: step.ID, State: Skipped}
		}
		rec.Steps = append(rec.Steps, s)
	}
	return &rec
}

// Steps and Rounds are what was kept so far.
func (w *Way) Steps() map[StepID]StepState {
	w.mu.Lock()
	defer w.mu.Unlock()
	return maps.Clone(w.steps)
}

func (w *Way) Rounds() []Round {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.rec.Rounds)
}
