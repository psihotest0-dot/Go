package agent

import (
	"strings"
	"unicode"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/textutil"
)

// The conversation itself is a place search_memories looks in (2026-12-13). Live, 40 messages
// after "the keys of the cellar are in the blue box", asked where they were, Lili searched her
// memories and the documents, found nothing there - it was said in the chat, not saved as a
// memory - and answered "I cannot find it", though the summary of the conversation in her prompt
// had it as its first point: in 4 of 16 long runs, with every budget tried
// (measurements\budgets_2026-12-13). An empty search weighs more with the model than its own
// prompt. So the search also reads the points of the summary and the messages that left the
// window and are not in it yet (summaryAndGap), and gives back the lines that share words with
// the question, marked as coming from this conversation.

const (
	// maxConversationRecall is how many lines of the conversation one search adds.
	maxConversationRecall = 3
	// recallStemRunes is how much of a word is compared: Bulgarian endings differ
	// ("ключове" / "ключовете", "мазе" / "мазето"), the start does not.
	recallStemRunes = 5
	// recallMinWordRunes leaves out the short words (prepositions, "е", "и", "за").
	recallMinWordRunes = 4
	// maxRecallLineRunes bounds a line given back (a message of the gap may be long).
	maxRecallLineRunes = 600
	// conversationRecallSource marks a result of search_memories that comes from the
	// conversation, not from a saved memory.
	conversationRecallSource = "this conversation, said earlier"
	// conversationRecallNote goes with a result that has lines of the conversation: the model
	// called them "нашите спомени" and "напомних си" (2026-12-13). A sample sentence, because a
	// rule alone moves a 12B model less (P48).
	conversationRecallNote = "The results with the source \"" + conversationRecallSource + "\" are not saved memories: the user told you this earlier in this chat. " +
		"If you say where you know it from, say that the user told you, e.g. „Каза ми го по-рано.“ - not that you remembered it, reminded yourself or found it in your memories."
)

// recallStopWords are frequent words of four letters or more that say nothing about a topic.
var recallStopWords = map[string]bool{
	"какво": true, "къде": true, "кога": true, "който": true, "която": true, "които": true,
	"това": true, "тази": true, "този": true, "тези": true, "беше": true, "бяха": true,
	"имам": true, "имаш": true, "мене": true, "тебе": true, "моят": true, "моята": true,
	"моите": true, "твоя": true, "казах": true, "кажи": true, "помниш": true, "спомняш": true,
	"потребителят": true, "потребителя": true, "нещо": true, "много": true, "днес": true,
	"вчера": true, "сега": true, "защо": true, "може": true, "трябва": true, "само": true,
	"what": true, "where": true, "when": true, "that": true, "this": true, "with": true,
	"have": true, "user": true, "about": true,
}

// topicWords are the words of a text that can carry its topic.
func topicWords(text string) []string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if utf8.RuneCountInString(w) < recallMinWordRunes || recallStopWords[w] {
			continue
		}
		words = append(words, w)
	}
	return words
}

// sameStem tells whether two words share their start: up to recallStemRunes runes, at least
// recallMinWordRunes of them.
func sameStem(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	n := min(recallStemRunes, len(ra), len(rb))
	if n < recallMinWordRunes {
		return false
	}
	return string(ra[:n]) == string(rb[:n])
}

// conversationMatches are the lines that share the most topic words with the query, the
// best first and, among equals, the later first; at most limit, none without a shared word.
func conversationMatches(lines []string, query string, limit int) []string {
	words := topicWords(query)
	if len(words) == 0 || limit <= 0 {
		return nil
	}
	type hit struct {
		line  string
		score int
		at    int
	}
	var hits []hit
	for i, line := range lines {
		score := 0
		lineWords := topicWords(line)
		for _, w := range words {
			for _, lw := range lineWords {
				if sameStem(w, lw) {
					score++
					break
				}
			}
		}
		if score > 0 {
			hits = append(hits, hit{line: line, score: score, at: i})
		}
	}
	// A stable insertion sort: few lines, and the order of equals must hold.
	for i := 1; i < len(hits); i++ {
		for j := i; j > 0 && (hits[j].score > hits[j-1].score ||
			hits[j].score == hits[j-1].score && hits[j].at > hits[j-1].at); j-- {
			hits[j], hits[j-1] = hits[j-1], hits[j]
		}
	}
	var out []string
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.line)
	}
	return out
}

// conversationLines are what search_memories can find of the conversation outside the
// window: the points of the summary and the messages of the gap, each on one line.
func conversationLines(summary string, gap []db.Message) []string {
	lines := summaryPoints(summary)
	for _, m := range gap {
		who := "Потребителят"
		if m.Role == openai.ChatMessageRoleAssistant {
			who = "Ти"
		}
		text := strings.Join(strings.Fields(m.Content), " ")
		if text != "" {
			lines = append(lines, who+": "+text)
		}
	}
	return lines
}

// conversationRecallCount is how many results of a search_memories call came from the conversation.
func conversationRecallCount(res interface{}) int {
	m, ok := res.(map[string]interface{})
	if !ok {
		return 0
	}
	rows, _ := m["results"].([]map[string]interface{})
	n := 0
	for _, row := range rows {
		if row["source"] == conversationRecallSource {
			n++
		}
	}
	return n
}

// setConversation keeps the lines of the conversation outside the window for the tools of the turn.
func (t *turnState) setConversation(lines []string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.conversation = lines
}

// conversationRecall is what of the conversation outside the window matches the query.
func (t *turnState) conversationRecall(query string) []string {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	lines := t.conversation
	t.mu.Unlock()
	found := conversationMatches(lines, query, maxConversationRecall)
	for i, line := range found {
		found[i] = textutil.Cut(line, maxRecallLineRunes, "…")
	}
	return found
}
