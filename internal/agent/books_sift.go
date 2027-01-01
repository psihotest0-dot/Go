package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/bookmap"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The ideas of the books are sifted before they come next to his message (P198, BOOKS_LIFT_SIFT_ENABLED;
// the owner on 2026-12-26: "the books are a little out of place"). For his feelings and his life the three
// ideas nearest to the subject came, and 75 % of them were wrong: for nurses and therapists, theory, wishes
// with no step in them. Now every idea has been read once, before anybody asks: whom it is for and what he
// would say in its moment (internal/bookmap/moment.go, the job book_moments). For a message the code takes
// the ideas for him nearest to it (bookmap.NearMoment), and one short call of the local model says which of
// them, at most two, a friend would really say to him now - most often none, and then no books come.
//
// Measured before the code (go-monolith-backups\measurements\books_sift_2026-12-26): 46 messages, blind:
// a fitting idea for 14 instead of 7, wrong ideas 13 % instead of 75 %, no books for 20 instead of 0; the
// answers of 40 messages, blind: better 24, worse 5, equal 11. About 2 s more, only when the books are
// opened for a feeling.
//
// While no idea of the sections has been read (the job has just been turned on), the nearest ideas come as
// before.

const (
	// booksSiftIdeas is how many ideas the model chooses from.
	booksSiftIdeas = 20
	// booksSiftTimeout bounds the choice; a slower one is given up and the turn goes on without books.
	booksSiftTimeout = 8 * time.Second
	// booksSiftNeedRunes bounds what the model writes that he needs to hear.
	booksSiftNeedRunes = 120
)

// How many ideas fit.
const (
	siftNone = "none"
	siftOne  = "one"
	siftTwo  = "two"
)

// booksSiftPrompt and booksSiftOrder are the words of the measurement (sift_v2.txt).
const booksSiftPrompt = `You help an AI friend answer the owner's chat message. The books of his library gave the numbered ideas below; most of them do not belong in this talk. Pick what a good friend would really say to him NOW.
An idea fits only if all of these are true:
- it is about exactly what he tells in his last message, not only about the same subject;
- it gives him something: a step he can take tonight or tomorrow, or a thought that shows his trouble in another light. "Be balanced", "manage your stress", "use your will", "avoid conflicts" give nothing;
- a friend could say it in one simple sentence over a cup of coffee: nothing for a doctor or a therapist and their patients or clients, no theory, no politics;
- it does not hurt or lecture him: nothing that tells a man in grief to be active, or a man who smokes that smoking is bad.
For most messages none fits: then "fit" is "none". This is a good answer. Never pick the least bad one.
First write in "a_need" what he needs to hear now, in Bulgarian, 5 to 12 words. Then "fit": "none", "one" or "two". Then "numbers": the numbers of the ideas that fit, the best first.
Answer with JSON only.`

const booksSiftOrder = "\n\n[Do not answer him. The ideas of the books:\n%s\nWhich of them fit his last message? JSON only.]"

// WithBooksSift lets the local model choose the ideas of the map next to a message, or none
// (BOOKS_LIFT_SIFT_ENABLED, with WithBooksLift).
func (o *Orchestrator) WithBooksSift() *Orchestrator {
	o.booksSift = true
	return o
}

func booksSiftSchema() json.RawMessage {
	// The server writes the fields in the order of their names: what he needs first, then the choice. No
	// maxItems, as in booksLiftSchema.
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"a_need":  map[string]any{"type": "string", "maxLength": booksSiftNeedRunes},
			"fit":     map[string]any{"type": "string", "enum": []string{siftNone, siftOne, siftTwo}},
			"numbers": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
		},
		"required":             []string{"a_need", "fit"},
		"additionalProperties": false,
	})
	return raw
}

// siftIdeas asks the local model which of the ideas fit his message: at most two, the best first, or none.
func (o *Orchestrator) siftIdeas(ctx context.Context, message string, earlier []string, her string, ideas []bookmap.Candidate) ([]bookmap.Candidate, error) {
	if o.llmClient == nil {
		return nil, errors.New("no local model")
	}
	list := make([]string, len(ideas))
	for i, c := range ideas {
		list[i] = fmt.Sprintf("%d. %s", i+1, strings.Join(strings.Fields(c.Text), " "))
	}
	callCtx, cancel := context.WithTimeout(ctx, booksSiftTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: booksTalk(booksSiftPrompt, message, earlier, her, fmt.Sprintf(booksSiftOrder, strings.Join(list, "\n"))),
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   200,
		Temperature: 0,
	}, booksSiftSchema())
	if err != nil {
		return nil, err
	}
	if len(resp.Choices) == 0 {
		return nil, errors.New("the model gave no answer")
	}
	content := textutil.StripCodeFence(resp.Choices[0].Message.Content)
	var d struct {
		Fit     string `json:"fit"`
		Numbers []int  `json:"numbers"`
	}
	if err := json.Unmarshal([]byte(content), &d); err != nil {
		return nil, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	most := slices.Index([]string{siftNone, siftOne, siftTwo}, d.Fit)
	if most < 0 {
		return nil, errors.New("the answer does not say how many ideas fit")
	}
	var fit []bookmap.Candidate
	taken := map[int]bool{}
	for _, n := range d.Numbers {
		if len(fit) == most {
			break
		}
		if n >= 1 && n <= len(ideas) && !taken[n] {
			taken[n] = true
			fit = append(fit, ideas[n-1])
		}
	}
	return fit, nil
}

// booksSiftFor is the note with the ideas of the map that fit message, or "" when none does. read is false
// when no idea of the sections has been read for whom it is, or they could not be searched: then the ideas
// come the old way.
func (o *Orchestrator) booksSiftFor(ctx context.Context, userID uuid.UUID, message string, earlier []string, her string, d booksLiftDecision, turn *turnState, start time.Time) (note string, read bool) {
	ideas, err := o.retrieval.MomentRules(ctx, userID, message, d.BG, d.EN, d.Sections, booksSiftIdeas)
	if err != nil {
		slog.WarnContext(ctx, "the moments of the ideas could not be searched; the nearest ideas instead", "err", err)
		return "", false
	}
	if len(ideas) == 0 {
		return "", false
	}
	siftStart := time.Now()
	fit, err := o.siftIdeas(ctx, message, earlier, her, ideas)
	if err != nil {
		slog.WarnContext(ctx, "the ideas of the books could not be sifted; no books", "err", err)
		metrics.BooksLift.WithLabelValues(booksLiftFailed).Inc()
		passport.From(ctx).Failed(passport.StepBooksSift, siftStart)
		passport.From(ctx).Failed(passport.StepBooksLift, start)
		return "", true
	}
	slog.InfoContext(ctx, "the ideas of the books sifted", "candidates", len(ideas), "fit", len(fit), "ms", time.Since(siftStart).Milliseconds())
	if len(fit) == 0 {
		metrics.BooksLift.WithLabelValues(booksLiftUnfit).Inc()
		passport.From(ctx).Mark(passport.StepBooksSift, passport.No, "none_fits", len(ideas), siftStart)
		passport.From(ctx).Mark(passport.StepBooksLift, passport.No, "none_fits", 0, start)
		return "", true
	}
	passport.From(ctx).Mark(passport.StepBooksSift, passport.Used, "", len(ideas), siftStart)
	if note = o.liftRules(ctx, userID, fit, d.Sections, turn, start); note == "" {
		metrics.BooksLift.WithLabelValues(booksLiftEmpty).Inc()
		passport.From(ctx).Mark(passport.StepBooksLift, passport.No, "nothing_found", 0, start)
	}
	return note, true
}
