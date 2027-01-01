package agent

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/metrics"
)

// Whole sentences of her own old answer in a new one (P179, package G; a real chat of 2026-12-22).
// To "хубава си 😋😊" she answered with a flirt and then with two paragraphs of the
// answer of that morning, word for word: "И поне да не се затрупаш в детайлите твърде рано…", "Какво е първата
// голяма задача, която ще „нападнаш“ днес?". The old answers stand in the prompt, and the local model
// slips into the tail of one of them; the rule of the prompt ("Do not reuse words, phrases…") does not
// stop it. 5 of the 467 answers of the history hold such sentences.
//
// The code takes them out while the answer is written: a sentence is held back only as long as it goes on
// exactly as one of the old ones, and it is dropped when it is that whole sentence. Only in a talk
// (chatTurn): a fact asked for again has the same answer. When the whole answer is a copy, it stays - a
// repeated answer is better than none.
//
// Code is not compared: a corrected function has most of the lines it had before. Without them the code
// of a live talk of 2026-12-25 lost its loop, and it was run like that.

// copiedMinRunes: a shorter sentence is said again by anyone ("Лека нощ и сладки сънища!").
const copiedMinRunes = 32

// asksToRepeat: the same words again are what he asks for.
var asksToRepeat = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:повтор\p{L}*|пак|отново|още\s+веднъж|again|repeat\p{L}*|цитирай|дословно)(?:[^\p{L}]|$)`)

// ownSentences are the sentences of her replies in history that a new answer must not copy, in the form
// copiedKey gives them; nil when the message is one whose answer may be the same.
func ownSentences(message string, history []openai.ChatCompletionMessage) []string {
	message = strings.TrimSpace(withoutClosingNote(message))
	if asksToRepeat.MatchString(message) || !isLightTalk(message) && (strings.Contains(message, "?") || knowledgeOpening.MatchString(message)) {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range history {
		if m.Role != openai.ChatMessageRoleAssistant {
			continue
		}
		for _, s := range sentencesOf(fence.ReplaceAllString(m.Content, "\n")) {
			if key := copiedKey(s); !seen[key] && utf8.RuneCountInString(key) >= copiedMinRunes {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}

// sentencesOf parts a text into its sentences, each with the space after it.
func sentencesOf(text string) []string {
	var out []string
	from, end := 0, false
	for i, r := range text {
		if sentenceOver(r, end) {
			out = append(out, text[from:i+utf8.RuneLen(r)])
			from = i + utf8.RuneLen(r)
		}
		end = endsSentence(r, end)
	}
	if from < len(text) {
		out = append(out, text[from:])
	}
	return out
}

// endsSentence tells whether a sentence may be over after r: its mark, or a closing quote after it.
func endsSentence(r rune, before bool) bool {
	return strings.ContainsRune(".!?…", r) || before && strings.ContainsRune("“”\"'»)*", r)
}

// sentenceOver tells whether r is the space that ends a sentence whose end came before it, or a new line.
func sentenceOver(r rune, end bool) bool { return r == '\n' || end && unicode.IsSpace(r) }

// copiedKey is a sentence as it is compared: its letters and digits in lower case, one space between the
// words.
func copiedKey(sentence string) string {
	var b strings.Builder
	addCopiedKey(&b, sentence)
	return strings.TrimSuffix(b.String(), " ")
}

func addCopiedKey(b *strings.Builder, text string) {
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		} else if s := b.String(); s != "" && !strings.HasSuffix(s, " ") {
			b.WriteByte(' ')
		}
	}
}

// copyFilter takes the copied sentences out of an answer while it is written.
type copyFilter struct {
	old []string
	// held is the sentence that goes on as an old one so far; key is its form for the comparison, end that
	// its last rune may end it. free: it is a sentence of its own already, and is written as it comes.
	held strings.Builder
	key  strings.Builder
	end  bool
	free bool
	// after: the sentence before was dropped.
	after bool
	// dropped are the copied sentences; said that a sentence of her own was written.
	dropped []string
	said    bool
}

// newCopyFilter is the filter of a turn, nil when there is nothing to compare with.
func newCopyFilter(old []string) *copyFilter {
	if len(old) == 0 {
		return nil
	}
	return &copyFilter{old: old}
}

// push takes the next piece of the answer and returns what may be written of it now.
func (f *copyFilter) push(chunk string) string {
	if f == nil {
		return chunk
	}
	var out strings.Builder
	for _, r := range chunk {
		over := sentenceOver(r, f.end)
		f.end = endsSentence(r, f.end)
		f.held.WriteRune(r)
		if !f.free {
			addCopiedKey(&f.key, string(r))
		}
		switch {
		case over:
			f.close(&out)
		case f.free:
			out.WriteString(f.held.String())
			f.held.Reset()
		case !f.mayBeCopy():
			f.free = true
			out.WriteString(f.held.String())
			f.held.Reset()
			f.said = true
		}
	}
	return out.String()
}

// close ends a sentence: a copied one is dropped.
func (f *copyFilter) close(out *strings.Builder) {
	blank := strings.TrimSpace(f.held.String()) == ""
	if !f.free && (f.isCopy() || blank && f.after) {
		// The empty line after a copied sentence goes with it.
		f.dropped = append(f.dropped, f.held.String())
		f.after = true
	} else {
		f.after = false
		f.said = f.said || strings.TrimSpace(f.key.String()) != ""
		out.WriteString(f.held.String())
	}
	f.held.Reset()
	f.key.Reset()
	f.free, f.end = false, false
}

func (f *copyFilter) mayBeCopy() bool {
	key := f.key.String()
	for _, s := range f.old {
		if strings.HasPrefix(s, key) || strings.TrimSuffix(key, " ") == s {
			return true
		}
	}
	return false
}

func (f *copyFilter) isCopy() bool {
	key := strings.TrimSpace(f.key.String())
	for _, s := range f.old {
		if s == key {
			return true
		}
	}
	return false
}

// finish is what is still to be written when the answer is over: the whole answer, when all of it was a
// copy.
func (f *copyFilter) finish() string {
	if f == nil {
		return ""
	}
	var out strings.Builder
	f.close(&out)
	if !f.said && len(f.dropped) > 0 {
		all := strings.Join(f.dropped, "") + out.String()
		f.dropped = nil
		return all
	}
	return out.String()
}

// report records the sentences that were dropped.
func (f *copyFilter) report(ctx context.Context) {
	if f == nil || len(f.dropped) == 0 {
		return
	}
	n := 0
	for _, s := range f.dropped {
		if strings.TrimSpace(s) != "" {
			n++
		}
	}
	slog.InfoContext(ctx, "sentences of an old answer were taken out of the new one", "sentences", n)
	metrics.CopiedSentences.Add(float64(n))
	passport.From(ctx).Count(passport.StepCopied, n)
}

func (t *turnState) setOwnSentences(old []string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ownSentences = old
}

func (t *turnState) oldSentences() []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ownSentences
}
