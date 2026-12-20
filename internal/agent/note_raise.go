package agent

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// She raises a light thing of his herself (P155, the owner, 2026-12-20): an interest or a hobby the
// nightly facts keep and the weight job (jobs/memory_emotion.go) weighed light. The owner's rule:
// once, and not again until he mentions it himself, so that it never loops from one conversation
// to the next. Heavy and warm memories get no such note: measured in run 3 of
// go-monolith-backups\measurements\p155_2026-12-20 (the heavy ones came out as ticks, "Мислех за
// теб и за…", the warm ones inverted or parroted his sentence); the light ones passed, on the edge.

// WithMemoryRaise turns the raising of light memories on (MEMORY_RAISE_ENABLED).
func (o *Orchestrator) WithMemoryRaise() *Orchestrator {
	o.memoryRaise = true
	return o
}

const (
	// raiseMaxWeight is the heaviest weight a memory she raises may have: light, as measured.
	raiseMaxWeight = 3
	// raiseCooldown is how long a memory she raised waits at least, even after he mentioned it.
	raiseCooldown = 7 * 24 * time.Hour
	// raiseStemMinRunes is the shortest word of a memory that counts when he mentions it.
	raiseStemMinRunes = 4
)

// raiseNoteStart opens the note; withoutClosingNote finds it by it.
const raiseNoteStart = "\n\n[Note for the answer, not from the user: one of his things that you remember: „"

// raiseForms are the ways she comes back to it, one a day in turn: with the same form every time
// the answers became a tick ("успя ли да…" 4 of 14, run "light"); in turn the light ones passed.
var raiseForms = []string{
	"with one short question",
	"with one light, playful remark",
	"with one short sentence of your own - no question",
	"by linking it to something in what he wrote now, or else with one short remark",
}

// raiseNote is the note of run 3 for memory, with the form of day.
func raiseNote(memory string, day int) string {
	memory = strings.NewReplacer("[", "(", "]", ")", "„", "", "“", "").Replace(strings.Join(strings.Fields(memory), " "))
	form := raiseForms[((day%len(raiseForms))+len(raiseForms))%len(raiseForms)]
	return raiseNoteStart + strings.TrimSuffix(memory, ".") + "“. First answer what he wrote now. Then, if it fits the moment, come back to it once " +
		form + ", in your own words, as a friend who remembers. Do not open it with how you thought of him. " +
		"No advice, no judgement and do not press; if he does not want to talk about it, let it go. " +
		"Never say you were reminded or that you keep notes.]"
}

// raiseNoteSpan is where the note is in content, ok false when it has none.
func raiseNoteSpan(content string) (from, to int, ok bool) {
	i := strings.LastIndex(content, raiseNoteStart)
	if i < 0 {
		return 0, 0, false
	}
	end := strings.Index(content[i:], "]")
	if end < 0 {
		return 0, 0, false
	}
	return i, i + end + 1, true
}

// withoutRaiseNote is content without the note of a thing to raise.
func withoutRaiseNote(content string) string {
	if from, to, ok := raiseNoteSpan(content); ok {
		return content[:from] + content[to:]
	}
	return content
}

// raiseStems are the stems of the words of a memory's value ("Dune: Awakening" -> dune, awakeni;
// "картини" -> карти) by which a message of his mentions it: a word of at least raiseStemMinRunes
// runes, without its last two (an ending), never shorter than raiseStemMinRunes.
func raiseStems(value string) []string {
	var stems []string
	for _, w := range raiseWords(value) {
		n := utf8.RuneCountInString(w)
		if n < raiseStemMinRunes {
			continue
		}
		stems = append(stems, string([]rune(w)[:max(raiseStemMinRunes, n-2)]))
	}
	return stems
}

// raiseWords are the lower-case words of text, letters and digits only.
func raiseWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// mentionsAny tells whether a word of text starts with one of stems.
func mentionsAny(text string, stems []string) bool {
	if len(stems) == 0 {
		return false
	}
	for _, w := range raiseWords(text) {
		for _, s := range stems {
			if strings.HasPrefix(w, s) {
				return true
			}
		}
	}
	return false
}

// raiseMoment tells whether the last message of c opens a talk: the first of a conversation, or the
// first after a pause of timeGapNoteAfter, as in the measurement.
func raiseMoment(c chatContext) bool {
	last := len(c.History) - 1
	if last < 0 || c.History[last].Role != openai.ChatMessageRoleUser || len(c.HistoryAt) != len(c.History) {
		return false
	}
	if last == 0 {
		return true
	}
	at, before := c.HistoryAt[last], c.HistoryAt[last-1]
	return !at.IsZero() && !before.IsZero() && at.Sub(before) >= timeGapNoteAfter
}

// raiseTurn tells whether a light thing of his may be raised next to message: a talk no tool, file,
// task or book takes (as the notes of the relationship), and not a sad or angry message.
func (o *Orchestrator) raiseTurn(message string, history []openai.ChatCompletionMessage, tools []openai.Tool, hasFiles, task, hasBook bool, turn *turnState) bool {
	if !o.memoryRaise || o.db == nil || hasFiles || task || hasBook || turn.explaining() || turn.asksMoreOfBook() {
		return false
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && !heavyWords.MatchString(message) && firstToolOf(turn, tools, message) == "" &&
		!searchesWebAgain(tools, history) && !yesToWebOffer(tools, history)
}

// raiseNoteFor is the note of a light thing of his for message at now, "" for none: at most one a
// day, the one raised longest ago (or never), and none when message already speaks of it. The
// memory is kept as raised at once - the note goes only into a turn the model answers - and waits
// until he mentions it (reopenRaised). A failure is only logged: no note.
func (o *Orchestrator) raiseNoteFor(ctx context.Context, userID uuid.UUID, message string, now time.Time) string {
	lastRaise, err := o.db.Queries.GetLastMemoryRaise(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read when a memory was last raised; no note", "err", err)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	if personDay(lastRaise).Equal(personDay(now)) {
		return ""
	}
	m, err := o.db.Queries.GetRaisableMemory(ctx, db.GetRaisableMemoryParams{
		UserID: userID, MaxWeight: raiseMaxWeight, RaisedBefore: now.Add(-raiseCooldown),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		slog.WarnContext(ctx, "could not read a light memory to raise; no note", "err", err)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	if mentionsAny(withoutClosingNote(message), raiseStems(m.Value)) {
		return ""
	}
	if err := o.db.Queries.MarkMemoryRaised(ctx, db.MarkMemoryRaisedParams{RaisedAt: now, ID: m.ID, UserID: userID}); err != nil {
		slog.WarnContext(ctx, "could not keep a memory as raised; no note, so that it never loops", "memory_id", m.ID, "err", err)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	metrics.MemoryRaise.WithLabelValues("noted").Inc()
	slog.InfoContext(ctx, "Lili raises a light thing of his (P155)", "memory_id", m.ID)
	return raiseNote(m.Content, dayNumber(personDay(now)))
}

// reopenRaised lets her raise again a thing she raised once he mentions it himself: a word of his
// message starts with a stem of its value, and her answer before it did not have it (an answer to
// her question about it is not his mentioning it). A failure is only logged.
func (o *Orchestrator) reopenRaised(ctx context.Context, userID uuid.UUID, message, lastAnswer string) {
	if !o.memoryRaise || o.db == nil {
		return
	}
	message = withoutClosingNote(message)
	if strings.TrimSpace(message) == "" {
		return
	}
	closed, err := o.db.Queries.GetClosedRaisedMemories(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read the raised memories", "err", err)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return
	}
	for _, m := range closed {
		stems := raiseStems(m.Value)
		if !mentionsAny(message, stems) || mentionsAny(lastAnswer, stems) {
			continue
		}
		if err := o.db.Queries.ReopenMemoryRaise(ctx, db.ReopenMemoryRaiseParams{ID: m.ID, UserID: userID}); err != nil {
			slog.WarnContext(ctx, "could not reopen a raised memory", "memory_id", m.ID, "err", err)
			metrics.MemoryRaise.WithLabelValues("failed").Inc()
			continue
		}
		metrics.MemoryRaise.WithLabelValues("reopened").Inc()
		slog.InfoContext(ctx, "he mentioned a thing she raised; she may raise it again (P155)", "memory_id", m.ID)
	}
}
