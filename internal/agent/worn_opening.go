package agent

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/llm"
	"go-monolith/metrics"
)

// The same beginning for the third time (number 10, VARIED_OPENINGS_ENABLED, 2026-12-24): in one evening of
// the living chat six of ten answers began with "Напълно те разбирам" or "Напълно си прав". It is a habit of
// the model, not of the history: she reads her old answers without these words (note_curious.go).
//
// When two of her last five answers begin the same way, the first words of the new one are held back until they
// can be compared; when they are that beginning again, the stream is cut and the turn is asked once more with a
// note that names the beginnings. He sees only the second answer. Once or twice is left alone on purpose: of
// the pairs he compared blind he chose the old answer 4 times of 6, each time where he shared a feeling and she
// said that she understood him. A note next to every message made her dry.
//
// Measured on his real messages (measurements\openings_2026-12-24, variant retry4): a third time in 6 of 18
// answers before and in none of 36 after, to complaints 4 of 13 and 3 of 26; 11 of 62 were asked again.

const (
	// wornWindow is how many of her last answers are looked at, wornTimes how many of them must begin the same way.
	wornWindow = 5
	wornTimes  = 2
	// wornWords are the words of a beginning, wornHeldWords the most that is held back: a laugh and an "о" may
	// stand before it.
	wornWords     = 3
	wornHeldWords = 6

	wornNoteStart = "[Note for the answer, not from the user: your last replies began with "
	wornNoteEnd   = ". Begin this one differently: not with these words and not with another way to say the same. " +
		"Start straight with the concrete thing you have to say. Speak to him and about him from the first sentence, " +
		"not with a general remark about life or people. Do not mention this note.]"
)

// errWornOpening is returned by streamOnce when the answer begins as too many before it. Nothing of it was shown.
var errWornOpening = errors.New("the answer begins as the ones before it")

var (
	wordOf = regexp.MustCompile(`[\p{L}\p{N}_]+`)
	// openingLaugh is a word before the beginning itself: "Хаха, това е…", "О, така ли…".
	openingLaugh = regexp.MustCompile(`^(?:(?:ха)+х?|хех.*|о+|ох|ах|е+|ей|уау|мм+|да)$`)
	// openingGreets: a greeting is answered with a greeting.
	openingGreets = regexp.MustCompile(`^(?:здравей|здрасти|добро|добър|добра|привет|лека)(?: |$)`)
	// openingAgrees are the ways to say "I understand you": one beginning to him.
	openingAgrees = regexp.MustCompile(`^(?:напълно (?:те|си|е)|разбирам|разбрах те|чувам те|тебе е напълно|прав си)(?: |$)`)
)

// WithVariedOpenings asks for another beginning when the same one comes for the third time (VARIED_OPENINGS_ENABLED).
func (o *Orchestrator) WithVariedOpenings() *Orchestrator {
	o.variedOpenings = true
	return o
}

// openingOf is the beginning of an answer as it is compared, "" for a greeting or no words; known tells
// that more text would not change it.
func openingOf(text string) (opening string, known bool) {
	at := wordOf.FindAllStringIndex(text, wornHeldWords+1)
	whole := len(at)
	if whole > 0 && at[whole-1][1] == len(text) {
		whole-- // the last word may go on
	}
	words := make([]string, 0, wornHeldWords)
	for _, w := range at[:min(len(at), wornHeldWords)] {
		words = append(words, strings.ToLower(text[w[0]:w[1]]))
	}
	skipped := 0
	for len(words) > 2 && openingLaugh.MatchString(words[0]) {
		words = words[1:]
		skipped++
	}
	known = whole >= wornHeldWords || whole-skipped >= wornWords
	joined := strings.Join(words, " ")
	switch {
	case joined == "" || openingGreets.MatchString(joined):
		return "", known
	case openingAgrees.MatchString(joined):
		return "разбирам те", known
	}
	return strings.Join(words[:min(len(words), 2)], " "), known
}

// firstWords are the first words of an answer as she wrote them, for the note.
func firstWords(text string) string {
	at := wordOf.FindAllStringIndex(text, wornWords)
	if len(at) == 0 {
		return ""
	}
	return text[at[0][0]:at[len(at)-1][1]]
}

// wornOpenings are the beginnings of her last answers when a new one must not begin as some of them.
type wornOpenings struct {
	// worn are the beginnings that stand wornTimes already, as openingOf gives them.
	worn []string
	// shown are the first words of the last answers, the newest first.
	shown []string
}

// wornIn looks at her last answers in history; nil when no beginning is worn.
func wornIn(history []openai.ChatCompletionMessage) *wornOpenings {
	var w wornOpenings
	times := map[string]int{}
	for i, seen := len(history)-1, 0; i >= 0 && seen < wornWindow; i-- {
		if history[i].Role != openai.ChatMessageRoleAssistant {
			continue
		}
		seen++
		opening, _ := openingOf(history[i].Content)
		if opening == "" {
			continue
		}
		if times[opening]++; times[opening] == wornTimes {
			w.worn = append(w.worn, opening)
		}
		w.shown = append(w.shown, firstWords(history[i].Content))
	}
	if len(w.worn) == 0 {
		return nil
	}
	return &w
}

// note is the note for the second try; again is the beginning that was cut.
func (w *wornOpenings) note(again string) string {
	var names []string
	for _, s := range append([]string{firstWords(again)}, w.shown...) {
		if s = "„" + s + "“"; !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	return wornNoteStart + strings.Join(names, ", ") + wornNoteEnd
}

// openingGate holds the first words of an answer back until its beginning is known.
type openingGate struct {
	worn []string
	held strings.Builder
}

// newOpeningGate is the gate of a request, nil when nothing is worn. The paid model is not asked twice for
// a beginning, and a round that must call a tool writes no answer.
func newOpeningGate(ctx context.Context, req openai.ChatCompletionRequest) *openingGate {
	w := turnFrom(ctx).wornOpenings()
	if _, paid := ctx.Value(llmClientKey{}).(llm.LLMClient); w == nil || paid || req.ToolChoice == "required" {
		return nil
	}
	return &openingGate{worn: w.worn}
}

// push takes the next piece of the answer and returns what may be written of it now, and whether the answer
// begins with a worn beginning.
func (g *openingGate) push(chunk string) (out string, worn bool) {
	if g == nil || g.worn == nil {
		return chunk, false
	}
	g.held.WriteString(chunk)
	opening, known := openingOf(g.held.String())
	if !known {
		return "", false
	}
	if slices.Contains(g.worn, opening) {
		return "", true
	}
	g.worn = nil
	return g.held.String(), false
}

// finish is what is still held when the answer is over: a few words are the whole of it, and stay.
func (g *openingGate) finish() string {
	if g == nil || g.worn == nil {
		return ""
	}
	return g.held.String()
}

// askOtherOpening asks once more, with the note next to his message. began is what the first answer began with.
func (o *Orchestrator) askOtherOpening(ctx context.Context, req openai.ChatCompletionRequest, began string, onDelta deltaFunc) (streamResult, error) {
	w := turnFrom(ctx).wornOpenings()
	turnFrom(ctx).setWornOpenings(nil) // the second answer stays, whatever it begins with
	req.Messages = withNoteOnLastUser(req.Messages, w.note(began))
	slog.InfoContext(ctx, "the answer began as too many before it; asking for another beginning")
	metrics.WornOpenings.WithLabelValues("asked_again").Inc()
	result, err := o.streamPastSilence(ctx, req, onDelta)
	if opening, _ := openingOf(result.content); err == nil && slices.Contains(w.worn, opening) {
		metrics.WornOpenings.WithLabelValues("same_again").Inc()
	}
	return result, err
}

func (t *turnState) setWornOpenings(w *wornOpenings) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.worn = w
}

func (t *turnState) wornOpenings() *wornOpenings {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.worn
}
