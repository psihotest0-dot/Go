package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// "Харесва ми, когато ми отговаряш с една история", "Не ми давай съвети, когато съм уморен": he tells her
// how to talk to him, without the word "правило" or "отсега нататък" (those are rule_force.go). In the
// review of the tools (P176, 2026-12-22) such a message left a note on how to talk 0 times of 15: she
// promised, and the next conversation did not know. The words of the code pick the candidates and the local
// model says whether it is a wish for the way she talks: "Харесва ми, когато вали" is not, nor is a word of
// love. On yes the first round must propose a note (save_style_note), and his "да" keeps it.

// WithToneNotes turns it on (TONE_NOTES_ENABLED).
func (o *Orchestrator) WithToneNotes() *Orchestrator {
	o.toneNotes = true
	return o
}

const (
	// toneTimeout bounds the yes or no; past it the turn goes on as before.
	toneTimeout = 10 * time.Second
	// maxToneRunes: a longer message is a story.
	maxToneRunes = 300
)

const toneVerbs = answerVerbs + `|закачаш|дразниш|слушаш|утешаваш|успокояваш|насърчаваш|подкрепяш|ласкаеш|флиртуваш|четеш|преразказваш|поучаваш|морализираш|критикуваш|поправяш|отваряш|звучиш|прекъсваш|търсиш|викаш`

var (
	// toneWish: what he likes or not in something she does: "харесва ми, когато ми отговаряш…".
	toneWish = regexp.MustCompile(`(?i)(?:^|\P{L})(?:харесва\s+ми|допада\s+ми|обичам|приятно\s+ми\s+е|радвам\s+се|помага\s+ми|предпочитам|бих\s+(?:искал|предпочел)\p{L}*|искам|иска\s+ми\s+се|дразни\s+ме|дразня\s+се|не\s+ми\s+(?:харесва|допада|помага)|не\s+(?:обичам|понасям|искам)|мразя)(?:\P{L}.{0,40}?)?\P{L}(?:когато|като|че|да|ако|щом|как)\s+(?:не\s+)?(?:(?:ми|ме|си|се|го|ги|я)\s+){0,2}(?:` + toneVerbs + `)(?:\P{L}|$)`)
	// toneWhen: "не ми давай съвети, когато съм уморен", "ако съм ядосан, само ме слушай".
	toneWhen = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + answerImperatives + `|слушай|утешавай|успокоявай|закачай|поучавай|морализирай|критикувай)\P{L}.{0,80}?(?:когато|ако|щом|докато)\P{L}|(?:^|\P{L})(?:когато|ако|щом|докато)\P{L}.{0,80}?\P{L}(?:` + answerImperatives + `|слушай|утешавай|успокоявай|закачай|поучавай|морализирай|критикувай)(?:\P{L}|$)`)
	// toneTooMuch: "говориш ми прекалено официално", "пишеш толкова дълго".
	toneTooMuch = regexp.MustCompile(`(?i)(?:^|\P{L})(?:` + toneVerbs + `|ставаш|държиш)\s+(?:(?:ми|ме|си|се|го)\s+)?(?:\p{L}+\s+)?(?:прекалено|твърде|много|доста|толкова|все|пак|непрекъснато|постоянно|като)(?:\P{L}|$)|(?:^|\P{L})(?:прекалено|твърде|толкова|много|доста)\s+(?:\p{L}+\s+)?(?:(?:ми|ме|си|се)\s+)?(?:` + toneVerbs + `)(?:\P{L}|$)`)
	// toneMore: "бъди по-закачлива", "говори ми по-простичко".
	toneMore = regexp.MustCompile(`(?i)(?:^|\P{L})(?:бъди|говори|пиши|отговаряй|дръж\s+се|казвай|звучи)\s+(?:(?:ми|си|се)\s+)?(?:(?:малко|мъничко|доста)\s+)?(?:по-|повече|не\s+толкова)`)
	// toneEnglish: "I like it when you tease me", "you write too long".
	toneEnglish = regexp.MustCompile(`(?i)\b(?:i\s+(?:really\s+)?(?:like|love|enjoy|prefer|hate|dislike|don['’]?t\s+like)\s+(?:it\s+)?(?:when|how|that)\s+you\b|you\s+(?:are|sound|write|talk|speak|answer|ask)\s+(?:\w+\s+){0,2}?(?:too|so|very)\b|don['’]?t\s+\w+.{0,60}\bwhen\s+i\b|be\s+(?:a\s+(?:bit|little)\s+)?(?:more|less)\s+\w+)`)
)

// toneCandidate tells whether the words of a message may be a wish for the way she talks.
func toneCandidate(message string) bool {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > maxToneRunes || strings.Contains(message, "?") || len(linksOf(message)) > 0 || ruleNot.MatchString(message) {
		return false
	}
	return toneWish.MatchString(message) || toneWhen.MatchString(message) || toneTooMuch.MatchString(message) ||
		toneMore.MatchString(message) || toneEnglish.MatchString(message)
}

// tonePrompt asks the local model whether the message is such a wish. Measured on 54 sentences written
// before the run: 23 of 24 wishes, 0 of 30 others (with the words above); of 453 real messages none.
const tonePrompt = `You read one message a man wrote to Lili, his companion in a chat. Decide whether he tells her HOW she should talk or write to him in general, not only now: her tone, how long or how formal her replies are, whether she gives advice, asks questions, jokes, teases, tells stories, or what she should do when he is in some state.
Yes: a wish, a preference or a complaint about the way she talks or writes to him.
No: what he likes in life or in other people; praise or thanks with no wish in it, also praise of how sweetly or well she talks; words of love, desire, flirting or play between the two of them; a request for now or for tonight only ("tell it shorter", "explain it more simply", "talk to me until I fall asleep"); a text, letter or program he wants made; his plans and feelings.
Answer with the JSON only.`

func toneSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"how_to_talk": map[string]any{"type": "boolean"}},
		"required":             []string{"how_to_talk"},
		"additionalProperties": false,
	})
	return raw
}

// Events of metrics.ToneNotes.
const (
	toneYes    = "yes"
	toneNo     = "no"
	toneFailed = "error"
)

func init() {
	for _, e := range []string{toneYes, toneNo, toneFailed} {
		metrics.ToneNotes.WithLabelValues(e)
	}
}

// toneTurn tells whether the local model is asked about the message: it is on, no other road took the
// message, and its words may be such a wish.
func (o *Orchestrator) toneTurn(message string, tools []openai.Tool, hasFiles, task bool, turn *turnState) bool {
	return o.toneNotes && !hasFiles && !task && !turn.explaining() && !turn.asksMoreOfBook() && hasTool(tools, styleNoteTool) &&
		toneCandidate(message) && firstToolOf(turn, tools, message) == ""
}

// readTone asks the local model whether message is a wish for the way she talks.
func (o *Orchestrator) readTone(ctx context.Context, message string) (bool, error) {
	if o.llmClient == nil {
		return false, errors.New("no local model")
	}
	callCtx, cancel := context.WithTimeout(ctx, toneTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: tonePrompt},
			{Role: openai.ChatMessageRoleUser, Content: textutil.Fit(message, 1200)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0,
	}, toneSchema())
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return false, errors.New("the model gave no answer")
	}
	var v struct {
		HowToTalk *bool `json:"how_to_talk"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return false, err
	}
	if v.HowToTalk == nil {
		return false, errors.New("the answer has no how_to_talk field")
	}
	return *v.HowToTalk, nil
}

// readToneWish asks the local model and, on yes, makes the note the first tool of the turn. A failed
// call leaves the turn as it was.
func (o *Orchestrator) readToneWish(ctx context.Context, message string, turn *turnState) {
	start := time.Now()
	wish, err := o.readTone(ctx, strings.TrimSpace(withoutClosingNote(message)))
	if err != nil {
		slog.WarnContext(ctx, "could not read whether the message says how she should talk; no note is proposed", "err", err)
		metrics.ToneNotes.WithLabelValues(toneFailed).Inc()
		passport.From(ctx).Failed(passport.StepToneWish, start)
		return
	}
	if !wish {
		metrics.ToneNotes.WithLabelValues(toneNo).Inc()
		passport.From(ctx).No(passport.StepToneWish, start)
		return
	}
	metrics.ToneNotes.WithLabelValues(toneYes).Inc()
	passport.From(ctx).Mark(passport.StepToneWish, passport.Used, "", 0, start)
	slog.InfoContext(ctx, "the message says how she should talk; a note is proposed", "ms", time.Since(start).Milliseconds())
	turn.setToneWish()
}

func (t *turnState) setToneWish() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.toneWish = true
}

// wantsToneNote tells whether the first round must propose a note on how to talk.
func (t *turnState) wantsToneNote() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.toneWish
}
