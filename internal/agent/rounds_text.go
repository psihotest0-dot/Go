package agent

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-monolith/internal/jobs"
)

// What the model wrote in the rounds of a turn (P196, 2026-12-25). DeepSeek sometimes writes its whole answer and calls
// a tool in the same round; with the results it answers once more, in nearly the same words, and both stood in the
// history with nothing between them: "Помниш ли колко вече има вътре?За Албания – нали слагаш там бакшишите…" (2 of 88
// answers, one of them three times over; measurements\p195_memory_2026-12-25).
//
// The later answer is the one that knows the results, so the earlier goes when the later says it again. It stays when the
// later says something else: the local model writes a story and calls the tool of the files in the same round (15 turns of
// the recordings), and then only tells that it is saved.

// roundsText is the text of an answer, round by round.
type roundsText struct {
	parts []string
}

// String is the answer so far.
func (t *roundsText) String() string {
	var b strings.Builder
	for i, p := range t.parts {
		if i > 0 {
			b.WriteString(gapBetween(b.String(), p))
		}
		b.WriteString(p)
	}
	return b.String()
}

// add takes the text of one more round. What it says again of the rounds before goes out, and the turn is marked: the
// person has seen both.
func (t *roundsText) add(ctx context.Context, text string) {
	if text == "" {
		return
	}
	before := len(t.parts)
	t.parts = slices.DeleteFunc(t.parts, func(earlier string) bool { return saysAgain(earlier, text) })
	if gone := before - len(t.parts); gone > 0 {
		slog.InfoContext(ctx, "the model answered again after its tools; the later answer is kept",
			"rounds_left_out", gone, "kept_runes", utf8.RuneCountInString(text))
		turnFrom(ctx).markSaidTwice()
	}
	t.parts = append(t.parts, text)
}

// spaced is onDelta for the next round: its first text that is seen is parted from what the rounds before have shown.
func (t *roundsText) spaced(onDelta deltaFunc) deltaFunc {
	if onDelta == nil {
		return nil
	}
	before, begun, filter := t.String(), false, &streamFilter{}
	return func(content, reasoning string) error {
		if !begun && filter.Process(content) != "" {
			begun = true
			content = gapBetween(before, content) + content
		}
		return onDelta(content, reasoning)
	}
}

// gapBetween is what parts the text of a round from the text before it: an empty line, or nothing when the model has parted
// them itself, or when there is nothing to see in one of them.
func gapBetween(before, text string) string {
	filter := &streamFilter{}
	seen := filter.Process(before) + filter.Flush()
	last, _ := utf8.DecodeLastRuneInString(seen)
	first, _ := utf8.DecodeRuneInString(text)
	if strings.TrimSpace(seen) == "" || unicode.IsSpace(last) || unicode.IsSpace(first) || sanitizeAssistantText(text) == "" {
		return ""
	}
	return "\n\n"
}

// saysAgain tells whether later answers what earlier did: it holds at least half of its words. Whole words: by their
// first letters (sharedWords) a short text is found in any long one.
func saysAgain(earlier, later string) bool {
	words := jobs.ForgetWords(sanitizeAssistantText(earlier))
	slices.Sort(words)
	words = slices.Compact(words)
	own, shared := jobs.ForgetWords(sanitizeAssistantText(later)), 0
	for _, w := range words {
		if slices.Contains(own, w) {
			shared++
		}
	}
	return shared > 0 && 2*shared >= len(words)
}

// markSaidTwice records that the person was shown an answer the model gave again: what is stored is not what was shown.
func (t *turnState) markSaidTwice() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saidTwice = true
}

// shownOtherwise reports whether what is stored is not what the person was shown: the turn was asked again, or the model
// answered twice in it.
func (t *turnState) shownOtherwise() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.askedAgain || t.saidTwice
}
