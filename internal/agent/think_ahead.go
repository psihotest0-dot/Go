package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Thinking ahead (P157/P160): when he tells of something concrete he is doing or is about to do,
// Lili pictures him a little later doing it and lets one thing of that picture into her answer -
// the oven left on, a stop on the long road, the drivers of the new card.
//
// Measured on 2026-12-18 (go-monolith-backups\measurements\ahead_2026-12-18, runs 1-10). A note on
// every turn, a note with examples, a thought written by a first call and a line in the system
// prompt all failed; this note ("picture him a little later") won 10 : 2 (11 equal) in a blind
// comparison, on clear plans only - it lost on a complaint and did nothing for the evening routine.
// So the owner asked for it "only where it really works, never on complaints": words of the code
// pick the candidates (about one message in 16), and the local model says yes or no to each (seen
// messages 56 of 60, unseen 20 of 20, a complaint or sadness said yes 0 times, ~0.35 s).

// WithThinkAhead turns thinking ahead on (THINK_AHEAD_ENABLED).
func (o *Orchestrator) WithThinkAhead() *Orchestrator {
	o.thinkAhead = true
	return o
}

// thinkAheadNoteStart opens the note; withoutClosingNote finds it by it.
const thinkAheadNoteStart = "[Note for the answer, not from the user: before you answer, picture him a little later"

// thinkAheadNote goes next to the message the model said yes to.
const thinkAheadNote = thinkAheadNoteStart + ", doing exactly what he has just told you. Let one thing from that picture into your answer, in your own words: how it will likely go, a moment he will enjoy, or a small thing he may need or forget there. Weave it in the way a friend who can see it would, not as a warning or a piece of advice at the end. If he is sad, tired of something or venting, leave this note and just listen.]"

// thinkAheadTimeout bounds the yes or no; past it the turn goes on without the note.
const thinkAheadTimeout = 10 * time.Second

// thinkAheadMinRunes: a shorter message tells no plan worth a thought.
const thinkAheadMinRunes = 12

// thinkAheadWords: words of a plan or of something just set going.
var thinkAheadWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще|утре|довечера|вдругиден|отивам|тръгвам|излизам|смятам\s+да|реших\s+да|мисля\s+да|планирам|каня\s+се|сложих|пуснах|оставих|купих|поръчах|записах\s+се|наех|започвам|напускам|напусна)(?:[^\p{L}]|$)`)

// thinkAheadFeelings: a message about how he feels is listened to, never thought ahead of. The small annoyances
// are here too, which the kind of the message calls a passing mood; the kind is asked next to them
// (thinkAheadTurn).
var thinkAheadFeelings = regexp.MustCompile(`(?i)(?:тъж|тежк|тежи|ядос|нерв|стрес|омръз|неспокой|тормоз|депрес|самот|страх|страшно|притесн|уморен|изморих|изморен|писна|мъчно|боли|плач|разстро|побърк|мразя|гадно|кофти|дразн)`)

// thinkAheadToHer: "ще ти…" is about her, not a plan of his.
var thinkAheadToHer = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще\s+ти|ти\s+ще)(?:[^\p{L}]|$)`)

// thinkAheadTalk: "ще" of the talk itself ("ще се чуем", "ще го имам предвид", "ще проверя",
// "какво ще е времето", "кога ще ми напомниш").
var thinkAheadTalk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще\s+се\s+чуем|предвид|ще\s+(?:го\s+)?(?:проверя|проверим|видим|видя|пробваме|пробвам|разбера|помисля|запазя)|ще\s+ми|ще\s+(?:е|бъде|вали|трябва)|какво\s+ще)(?:[^\p{L}]|$)|^\s*claude\s*:`)

// thinkAheadCandidate tells whether the words of message may tell a plan: the local model decides.
func thinkAheadCandidate(message string) bool {
	return utf8.RuneCountInString(message) >= thinkAheadMinRunes && !strings.Contains(message, "?") &&
		thinkAheadWords.MatchString(message) && !thinkAheadFeelings.MatchString(message) &&
		!thinkAheadToHer.MatchString(message) && !thinkAheadTalk.MatchString(message)
}

// thinkAheadPrompt asks the local model whether the message tells a plan to think ahead of.
const thinkAheadPrompt = `You read one message a man wrote to a close friend. Decide whether he tells of something concrete he is doing, is about to do, or has just set going, from which something could follow - a thing to remember, something that may go well or wrong. Yes: cooking or warming food, a trip, a drive, a purchase, an order, selling something, a job, an appointment, a game or film he is starting, something he left switched on.
No: he complains, is sad, angry, hurt or venting about people; he only jokes, teases or chats about the talk itself; he only rests, lies down or goes to sleep; it is about the past; it is a question.
Answer with the JSON only.`

func thinkAheadSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"plan": map[string]any{"type": "boolean"}},
		"required":             []string{"plan"},
		"additionalProperties": false,
	})
	return raw
}

// Events of metrics.ThinkAhead.
const (
	thinkAheadYes    = "yes"
	thinkAheadNo     = "no"
	thinkAheadFailed = "error"
)

func init() {
	for _, e := range []string{thinkAheadYes, thinkAheadNo, thinkAheadFailed} {
		metrics.ThinkAhead.WithLabelValues(e)
	}
}

// thinkAheadTurn tells whether the message may be thought ahead of: it is on, no other road took
// the message (a file, a task, a book of the conversation, an explanation, more of a book, a tool
// the code forces), it is not light talk and its words may tell a plan.
func (o *Orchestrator) thinkAheadTurn(message string, tools []openai.Tool, hasFiles, task, hasBook bool, turn *turnState) bool {
	if !o.thinkAhead || hasFiles || task || hasBook || turn.explaining() || turn.asksMoreOfBook() {
		return false
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	return !isLightTalk(message) && firstToolOf(turn, tools, message) == "" && thinkAheadCandidate(message) &&
		!slices.Contains(heavyKinds, turn.kindRead())
}

// readPlan asks the local model whether message tells a plan to think ahead of.
func (o *Orchestrator) readPlan(ctx context.Context, message string) (bool, error) {
	if o.llmClient == nil {
		return false, errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(ctx, thinkAheadTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: thinkAheadPrompt},
			{Role: openai.ChatMessageRoleUser, Content: textutil.Fit(message, 1200)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0,
	}, thinkAheadSchema())
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return false, errors.New("the model gave no answer")
	}
	var v struct {
		Plan *bool `json:"plan"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return false, err
	}
	if v.Plan == nil {
		return false, errors.New("the answer has no plan field")
	}
	return *v.Plan, nil
}

// thinkAheadFor is the note for message, or "" when the model says it tells no plan or the call
// fails (the turn goes on without the note).
func (o *Orchestrator) thinkAheadFor(ctx context.Context, message string) string {
	start := time.Now()
	plan, err := o.readPlan(ctx, strings.TrimSpace(withoutClosingNote(message)))
	if err != nil {
		slog.WarnContext(ctx, "could not read whether the message tells a plan; no thought ahead", "err", err)
		metrics.ThinkAhead.WithLabelValues(thinkAheadFailed).Inc()
		passport.From(ctx).Failed(passport.StepThinkAhead, start)
		return ""
	}
	if !plan {
		metrics.ThinkAhead.WithLabelValues(thinkAheadNo).Inc()
		passport.From(ctx).No(passport.StepThinkAhead, start)
		return ""
	}
	metrics.ThinkAhead.WithLabelValues(thinkAheadYes).Inc()
	passport.From(ctx).Mark(passport.StepThinkAhead, passport.Used, "", 0, start)
	slog.InfoContext(ctx, "Lili thinks ahead of his plan (P157)", "ms", time.Since(start).Milliseconds())
	return thinkAheadNote
}

// withoutThinkAheadNote is content without the note (withNoteOnLastUser put it after "\n\n").
func withoutThinkAheadNote(content string) string {
	return strings.Replace(content, "\n\n"+thinkAheadNote, "", 1)
}
