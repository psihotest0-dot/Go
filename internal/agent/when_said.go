package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/jobs"
	"go-monolith/internal/pastday"
	"go-monolith/metrics"
)

// "Кога ти казах, че обичам месо с грах?" (P179, package G). The memories stand in the prompt without
// a day and the messages of the history carry none, so the model named one: "на 12 декември" (it was
// the 13th), 3 times of 3, and for a dog he never spoke of "в архива от 12…". Now the code looks for
// the words of the question in his own messages and in the memories of him, and gives what it found
// with the day of each.

const (
	// whenSaidListed is the most messages the note lists: the first ones and the last.
	whenSaidListed = 5
	// whenSaidMemories is the most memories it lists.
	whenSaidMemories = 3
	// whenSaidNoteStart begins as every note about an earlier conversation does (archiveNoteStart).
	whenSaidNoteStart = "[Note for the answer: the person asks about an earlier conversation: when something was said. "
	// whenSaidRunes cuts a message around the word it was found by.
	whenSaidRunes = 220
)

// whenSaid: a question on which day, or since when, something was said or is known.
var whenSaid = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
	`(?:кога|откога|от\s+кога|на\s+коя\s+дата|кой\s+ден|в\s+кой\s+ден|коя\s+дата)\s+(?:\p{L}+\s+){0,3}?` +
	`(?:казах|казвах|споменах|споменавах|споделих|споделях|разказах|разказвах|писах|обясних|похвалих|оплаках|говорихме|обсъждахме|обсъдихме|научи|разбра|запомни|каза|спомена)` +
	`|(?:откога|от\s+кога)\s+(?:го\s+|я\s+|ги\s+|ме\s+|това\s+)?(?:знаеш|помниш|познаваш)` +
	`|(?:when|on\s+what\s+day|what\s+day)\s+(?:did|have)\s+(?:i|we|you)\s+(?:first\s+|last\s+)?(?:tell|told|mention|mentioned|say|said|talk|talked|write|learn|learned)` +
	`|(?:since\s+when|how\s+long)\s+(?:do|have)\s+you\s+(?:know|known|remember)` +
	`)(?:[^\p{L}]|$)`)

// bothSaid: the question is about a talk of the two, not about words of his alone.
var bothSaid = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:говорихме|обсъждахме|обсъдихме|(?:ми|ти\s+ми)\s+(?:каза|спомена)|we|did\s+you)(?:[^\p{L}]|$)`)

// asksWhenSaid tells whether a message asks when something was said, or since when she knows it.
func asksWhenSaid(message string) bool { return whenSaid.MatchString(message) }

// whenSaidNote is what the code found for the subject of such a question, each with its day.
func (o *Orchestrator) whenSaidNote(ctx context.Context, ask pastAsk) string {
	memories, err := o.db.Queries.ListMemoriesSaidAt(ctx, ask.userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the days of the memories", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
		return ""
	}
	words := pastTalkWords(ask.message)
	if len(words) == 0 {
		words = whenSaidSubject(ask.earlier, memories)
	}
	if len(words) == 0 {
		return ""
	}
	rows, err := o.searchSpoken(ctx, ask, words, !bothSaid.MatchString(ask.message))
	if err != nil {
		return ""
	}
	said := bestSaid(rows, words)
	kept := bestMemories(memories, words)
	if len(said) == 0 && len(kept) == 0 {
		metrics.ArchiveRecall.WithLabelValues("not_found").Inc()
		return whenSaidNoteStart + "The code looked through all his messages and all the memories of him for " + quotedWords(words) +
			": nothing holds these words. Tell him that you do not find that he has told you this, and name no day and no conversation." +
			archiveSearchDone + "]"
	}
	metrics.ArchiveRecall.WithLabelValues("found").Inc()
	var b strings.Builder
	b.WriteString(whenSaidNoteStart)
	fmt.Fprintf(&b, "Today is %s. The code looked through all his messages and all the memories of him "+
		"for %s and found, the oldest first:\n", pastday.Name(ask.now, ask.now, ask.loc), quotedWords(words))
	for _, r := range said {
		fmt.Fprintf(&b, "- %s, %s, %s: %s\n", pastday.Date(r.CreatedAt, ask.now, ask.loc), talkTitle(r.SessionID, r.Name, ask.session),
			map[bool]string{true: "he wrote", false: "you wrote"}[r.Role == openai.ChatMessageRoleUser], aroundWords(r.Content, words, whenSaidRunes))
	}
	for _, m := range kept {
		fmt.Fprintf(&b, "- your memory „%s“ is from %s\n", archiveLine(m.Content, whenSaidRunes), pastday.Date(m.SaidAt, ask.now, ask.loc))
	}
	b.WriteString("Every day above is exact: name the day of the line that says what he asks about (the first time he said it, unless he asks " +
		"for the last) by its date, as it is written, never by how long ago it was. A line that only shares a word with the question is not an answer to it; when none of them " +
		"says it, tell him that you do not find that he has told you, and name no day." + archiveSearchDone + "]")
	return b.String()
}

// whenSaidSubject are the words of the memory the talk just before was about: "А кога ти го казах?"
// after "Каква храна обичам?" - "Месо с грах". Two shared words at least, or nothing.
func whenSaidSubject(earlier []openai.ChatCompletionMessage, memories []db.ListMemoriesSaidAtRow) []string {
	if len(earlier) < 2 {
		return nil
	}
	var before strings.Builder
	for _, m := range earlier[len(earlier)-2:] {
		before.WriteString(archiveLine(withoutClosingNote(m.Content), archiveHitRunes) + " ")
	}
	best, words := 1, []string(nil)
	for _, m := range memories {
		own := memoryWords(m.Content)
		if n := sharedWords(before.String(), own); n > best {
			best, words = n, own
		}
	}
	return words
}

// memoryWords are the words of a memory that tell what it is about: without his name, which begins
// nearly every one ("Ивайло обича месо със грах").
func memoryWords(content string) []string {
	words := jobs.ForgetWords(content)
	if len(words) > 1 && startsWithName(content) {
		words = words[1:]
	}
	var out []string
	for _, w := range words {
		if !archiveStopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

var nameFirst = regexp.MustCompile(`^\p{Lu}\p{Ll}+\s+\p{Ll}`)

func startsWithName(content string) bool { return nameFirst.MatchString(strings.TrimSpace(content)) }

// bestSaid are the messages that share the most words with the question, at least half of them,
// the oldest first: at most whenSaidListed, the last of them the newest.
func bestSaid(rows []db.SearchSpokenMessagesRow, words []string) []db.SearchSpokenMessagesRow {
	best := (len(words) + 1) / 2
	var out []db.SearchSpokenMessagesRow
	for i := len(rows) - 1; i >= 0; i-- { // the newest first, as the database gives them
		if asksWhenSaid(rows[i].Content) {
			continue // the same question asked before is no answer to it
		}
		n := sharedWords(rows[i].Content, words)
		if n > best {
			best, out = n, nil
		}
		if n == best {
			out = append(out, rows[i])
		}
	}
	if len(out) > whenSaidListed {
		out = append(out[:whenSaidListed-1:whenSaidListed-1], out[len(out)-1])
	}
	return out
}

// bestMemories are the memories that share the most words with the question, at least half of them.
func bestMemories(memories []db.ListMemoriesSaidAtRow, words []string) []db.ListMemoriesSaidAtRow {
	best := (len(words) + 1) / 2
	var out []db.ListMemoriesSaidAtRow
	for _, m := range memories {
		n := sharedWords(m.Content, words)
		if n > best {
			best, out = n, nil
		}
		if n == best && len(out) < whenSaidMemories {
			out = append(out, m)
		}
	}
	return out
}

// aroundWords is the part of a long message around the first word it was found by.
func aroundWords(content string, words []string, n int) string {
	line := strings.Join(strings.Fields(content), " ")
	r := []rune(line)
	if len(r) <= n {
		return line
	}
	lower, at := strings.ToLower(line), len(line)
	for _, w := range words {
		if i := strings.Index(lower, archiveStem(w)); i >= 0 && i < at {
			at = i
		}
	}
	if at == len(line) {
		at = 0
	}
	from := max(0, len([]rune(lower[:at]))-n/3)
	to := min(len(r), from+n)
	out := strings.TrimSpace(string(r[from:to]))
	if from > 0 {
		out = "…" + out
	}
	if to < len(r) {
		out += "…"
	}
	return out
}
