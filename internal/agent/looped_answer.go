package agent

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/metrics"
)

// An answer that repeats one word or one digit until the token limit (P192, 2026-12-24): "алергии като
// полноценна полноценна полноценна …" for 141 s, "над 4000000…" for 179 s. The model has no word for what it
// wants to say ("Heuschnupfen") and cannot get out of the one it began. Of 40 replays of the first request 8 did it, all at
// the same place, of the second 1; in 469 answers of the living chat and 5 399 of the measurements nothing but
// these two stands even three times in a row (measurements\p192_loops_2026-12-24).
//
// Such a stream is cut and the same request is sent again with a penalty for what was already written: asked
// again as it was, it would loop as often; with a penalty of 0.3 it did in 3 of 24, with 0.6 in 6, with 1.0 in none,
// and these answers read as the others. The first request goes without one: it changes every answer.

const (
	// A unit of up to loopShortUnit runes is a loop when it stands loopShortTimes in a row and takes at least
	// loopMinRunes ("хахаха" is a laugh), a longer one, a sentence, when it stands loopLongTimes.
	loopShortUnit  = 30
	loopShortTimes = 12
	loopMinRunes   = 60
	loopLongUnit   = 200
	loopLongTimes  = 5
	// loopSignRunes is for a unit with no letter and no digit: the lines of a table are long.
	loopSignRunes = 400

	// loopTries is how many times the answer is asked for again, loopPenalty the penalty of these requests.
	loopTries   = 2
	loopPenalty = 1.0

	// loopNotice is the line the client sees before the next answer.
	loopNotice = "…\n\n⚠️ Заседнах на едно и също. Започвам отговора отначало.\n\n"
)

// errLoopedAnswer is returned by streamOnce when the text of the answer began to repeat itself.
var errLoopedAnswer = errors.New("the answer repeats itself")

// repetitionWanted: he asks for the same thing many times himself ("напиши го 100 пъти").
var repetitionWanted = regexp.MustCompile(`(?i)(?:\d|сто|хиляда|много)\s*(?:пъти|times)|повтаряй|повтори|\brepeat`)

// loopAtEnd is how many bytes at the end of a text are one unit written again and again; 0 when it does not
// end in a loop.
func loopAtEnd(text string) int {
	const most = max(loopLongUnit*loopLongTimes, loopShortUnit*loopShortTimes, loopSignRunes) + loopLongUnit
	start := len(text)
	for n := 0; n < most && start > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	tail := []rune(text[start:])
	for p := 1; p <= min(loopLongUnit, len(tail)/2); p++ {
		run := p
		for run < len(tail) && tail[len(tail)-1-run] == tail[len(tail)-1-run+p] {
			run++
		}
		if !isLoop(tail[len(tail)-p:], run) {
			continue
		}
		return len(string(tail[len(tail)-run:]))
	}
	return 0
}

// isLoop tells whether a unit that fills run runes is a loop.
func isLoop(unit []rune, run int) bool {
	word := false
	for _, r := range unit {
		word = word || unicode.IsLetter(r) || unicode.IsDigit(r)
	}
	switch {
	case !word:
		return run >= loopSignRunes
	case len(unit) <= loopShortUnit:
		return run >= loopMinRunes && run >= loopShortTimes*len(unit)
	default:
		return run >= loopLongTimes*len(unit)
	}
}

// beforeLoop is a text without the loop at its end: up to the last whole sentence, or, with none, up to the
// loop.
func beforeLoop(text string) string {
	loop := loopAtEnd(text)
	if loop == 0 {
		return text
	}
	// The signs the loop begins with end what stood before it ("Да. Не знам. Не знам. …").
	repeated := text[len(text)-loop:]
	signs := strings.IndexFunc(repeated, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
	text = text[:len(text)-loop+max(signs, 0)]
	if at := strings.LastIndexAny(text, ".!?\n"); at >= 0 && strings.TrimSpace(text[:at+1]) != "" {
		text = text[:at+1]
	}
	return strings.TrimSpace(text)
}

// streamWithRescue streams one completion past what can go wrong with it: a silent model, a broken stream, a
// runaway call (streamPastSilence), a worn beginning (worn_opening.go) and an answer that repeats itself. After loopTries more tries that loop too, what stood
// before the loop is the answer, or the error when nothing did.
func (o *Orchestrator) streamWithRescue(ctx context.Context, req openai.ChatCompletionRequest, onDelta deltaFunc) (streamResult, error) {
	result, err := o.streamPastSilence(ctx, req, onDelta)
	if errors.Is(err, errWornOpening) && ctx.Err() == nil {
		// The third answer with the same beginning (worn_opening.go).
		result, err = o.askOtherOpening(ctx, req, result.content, onDelta)
	}
	for try := 1; errors.Is(err, errLoopedAnswer) && ctx.Err() == nil; try++ {
		passport.From(ctx).Used(passport.StepRescue, "looped")
		result.toolCalls = nil
		if try > loopTries {
			slog.WarnContext(ctx, "the answer repeats itself again; what stood before is kept", "bytes", len(result.content))
			metrics.LLMLoopedAnswers.WithLabelValues("cut").Inc()
			if result.content = beforeLoop(result.content); result.content == "" {
				return result, err
			}
			return result, nil
		}
		slog.WarnContext(ctx, "the answer repeats itself; asking again with a penalty for it", "try", try, "bytes", len(result.content))
		metrics.LLMLoopedAnswers.WithLabelValues("retried").Inc()
		if onDelta != nil {
			if cbErr := onDelta(loopNotice, ""); cbErr != nil {
				return result, cbErr
			}
		}
		req.FrequencyPenalty = loopPenalty
		result, err = o.streamPastSilence(ctx, req, onDelta)
	}
	return result, err
}
