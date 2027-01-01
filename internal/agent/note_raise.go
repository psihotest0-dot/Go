package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/db"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// She raises a light thing of his herself (P155, the owner, 2026-12-20): an interest or a hobby the
// nightly facts keep and the weight job (jobs/memory_emotion.go) weighed light. The owner's rule:
// once, and not again until he mentions it himself, so that it never loops from one conversation
// to the next. Heavy and warm memories get no such note: measured in run 3 of
// go-monolith-backups\measurements\p155_2026-12-20 (the heavy ones came out as ticks, "Мислех за
// теб и за…", the warm ones inverted or parroted his sentence); the light ones passed, on the edge.
// When: at first a talk's first message or one after a pause; since run 6 (the owner's choice,
// 2026-12-20) when his words touch the memory and the local model says a friend would mention it -
// the memory's own words alone were useful 3 times of 18, with the yes/no 3 of 3 and no false one.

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

// raiseNote is the note of run 6Б for memory (natural 10-11 of 12; the owner kept it without the
// sentence "do not assume he did it", 2026-12-20: in real life that happens often).
func raiseNote(memory string) string {
	memory = strings.NewReplacer("[", "(", "]", ")", "„", "", "“", "").Replace(strings.Join(strings.Fields(memory), " "))
	return raiseNoteStart + strings.TrimSuffix(memory, ".") + "“. What he wrote now touches it. First answer what he wrote now. " +
		"Then link it to that thing once, in one short sentence or light question, in your own words, as a friend who remembers. " +
		"Do not start with how you thought of him or that you saw or remembered it. No advice, do not press. " +
		"Never say you were reminded or that you keep notes.]"
}

// raiseSkipWords are the words the nightly facts write every memory with ("Ивайло се интересува
// от…"): they say nothing of the thing, as the measurement found (run 5).
var raiseSkipWords = map[string]bool{"интересува": true, "обича": true, "харесва": true, "занимава": true, "използва": true, "предпочита": true}

// raiseCue is a light memory of his and the stems of its words that may bring it to mind: its themes
// and the words of its text, without its value (a message that names the value already speaks of
// it), the words written with a capital (his name, the subject at the start) and raiseSkipWords.
type raiseCue struct {
	id      uuid.UUID
	content string
	value   []string // the stems of its value
	words   []string // the stems that bring it to mind
}

// raiseCueOf is the cue of the memory m.
func raiseCueOf(m db.GetRaisableMemoriesRow) raiseCue {
	c := raiseCue{id: m.ID, content: m.Content, value: raiseStems(m.Value)}
	var themes []string
	if err := json.Unmarshal([]byte(m.Themes), &themes); err != nil {
		themes = nil
	}
	words := raiseWords(strings.Join(themes, " "))
	for _, w := range strings.Fields(m.Content) {
		if r, _ := utf8.DecodeRuneInString(w); unicode.IsUpper(r) {
			continue
		}
		words = append(words, raiseWords(w)...)
	}
	for _, w := range words {
		if raiseSkipWords[w] || mentionsAny(w, c.value) {
			continue
		}
		c.words = append(c.words, raiseStems(w)...)
	}
	return c
}

// raiseJudgeSystem is judge v2 of run 6 (real history 3 of 3 useful, 0 of 13 random, 42 of 42 the
// same twice; synthetic negatives 1 of 12): words alike are not enough, the model says whether a
// friend could mention the thing now.
const raiseJudgeSystem = "You read one message a man wrote to a friend, and one thing the friend knows about him. " +
	"Answer yes only when the message is about his own free time or his own activity in the same area as that thing " +
	"(for example he plays or will play a computer game, looks at or buys art, codes or builds something of his own for fun), " +
	"so that a friend could naturally mention that thing now. Answer no when the words only look alike " +
	"(a TV game show, 'interesting', 'personal', a work project, a figure of speech), when he already names that very thing, " +
	"or when he is sad, ill or busy with a task. Answer only with the JSON. " +
	"He must be the one doing it himself, for his own pleasure. A show he watches on TV, even a game show, is never a game he plays. " +
	"His work, his trading bot and other tasks are not a hobby."

var raiseJudgeSchema = json.RawMessage(`{"type":"object","properties":{"fits":{"type":"boolean"}},"required":["fits"],"additionalProperties":false}`)

// raiseJudgeTimeout bounds the yes/no; it took 0.43 s in the measurement.
const raiseJudgeTimeout = 10 * time.Second

// raiseFits asks the model whether message touches the thing memory, so that a friend could
// mention it now. An error is no answer.
func (o *Orchestrator) raiseFits(ctx context.Context, memory, message string) (bool, error) {
	if o.llmClient == nil {
		return false, errors.New("no model")
	}
	callCtx, cancel := context.WithTimeout(ctx, raiseJudgeTimeout)
	defer cancel()
	resp, err := o.llmClient.ChatWithJSONSchema(callCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: raiseJudgeSystem},
			{Role: openai.ChatMessageRoleUser, Content: "Thing: " + memory + "\nHis message: " + textutil.Fit(message, 1200)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:          20,
		Temperature:        0,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}, raiseJudgeSchema)
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return false, errors.New("no choice")
	}
	var out struct {
		Fits *bool `json:"fits"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &out); err != nil {
		return false, err
	}
	if out.Fits == nil {
		return false, errors.New("no fits")
	}
	return *out.Fits, nil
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

// raiseTurn tells whether a light thing of his may be raised next to message: a talk no tool, file,
// task or book takes (as the notes of the relationship), and not a sad or angry message.
func (o *Orchestrator) raiseTurn(message string, history []openai.ChatCompletionMessage, tools []openai.Tool, hasFiles, task, hasBook bool, turn *turnState) bool {
	if !o.memoryRaise || o.db == nil || hasFiles || task || hasBook || turn.explaining() || turn.asksMoreOfBook() {
		return false
	}
	message = strings.TrimSpace(withoutClosingNote(message))
	return message != "" && !turn.weighsOnHim(message) && firstToolOf(turn, tools, message) == "" &&
		!searchesWebAgain(tools, history) && !yesToWebOffer(tools, history)
}

// raiseCueFor is the first light memory (raised longest ago, or never) whose words his message
// touches, ok false for none: a message that names the value of a memory already speaks of it, so
// that memory is passed by.
func raiseCueFor(memories []db.GetRaisableMemoriesRow, message string) (raiseCue, bool) {
	for _, m := range memories {
		c := raiseCueOf(m)
		if mentionsAny(message, c.value) {
			continue
		}
		if mentionsAny(message, c.words) {
			return c, true
		}
	}
	return raiseCue{}, false
}

// raiseNoteFor is the note of a light thing of his for message at now, "" for none (run 6 of the
// measurement, the owner chose it over "at the start or after a pause", 2026-12-20): at most one a
// day; the words of message touch a light memory; the local model says a friend could mention it
// now. The memory is kept as raised at once - the note goes only into a turn the model answers -
// and waits until he mentions it (reopenRaised). A failure is only logged: no note.
func (o *Orchestrator) raiseNoteFor(ctx context.Context, userID uuid.UUID, message string, now time.Time) string {
	way, start := passport.From(ctx), time.Now()
	way.No(passport.StepRaise, time.Time{})
	message = strings.TrimSpace(withoutClosingNote(message))
	lastRaise, err := o.db.Queries.GetLastMemoryRaise(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "could not read when a memory was last raised; no note", "err", err)
		way.Failed(passport.StepRaise, start)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	if personDay(lastRaise).Equal(personDay(now)) {
		return ""
	}
	memories, err := o.db.Queries.GetRaisableMemories(ctx, db.GetRaisableMemoriesParams{
		UserID: userID, MaxWeight: raiseMaxWeight, RaisedBefore: now.Add(-raiseCooldown),
	})
	if err != nil {
		slog.WarnContext(ctx, "could not read the light memories to raise; no note", "err", err)
		way.Failed(passport.StepRaise, start)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	c, ok := raiseCueFor(memories, message)
	if !ok {
		return ""
	}
	fits, err := o.raiseFits(ctx, c.content, message)
	if err != nil {
		slog.WarnContext(ctx, "could not ask whether his message touches a thing of his; no note", "memory_id", c.id, "err", err)
		way.Failed(passport.StepRaise, start)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	if !fits {
		metrics.MemoryRaise.WithLabelValues("judged_no").Inc()
		way.Mark(passport.StepRaise, passport.No, "judged_no", 0, start)
		return ""
	}
	if err := o.db.Queries.MarkMemoryRaised(ctx, db.MarkMemoryRaisedParams{RaisedAt: now, ID: c.id, UserID: userID}); err != nil {
		slog.WarnContext(ctx, "could not keep a memory as raised; no note, so that it never loops", "memory_id", c.id, "err", err)
		way.Failed(passport.StepRaise, start)
		metrics.MemoryRaise.WithLabelValues("failed").Inc()
		return ""
	}
	metrics.MemoryRaise.WithLabelValues("noted").Inc()
	way.Mark(passport.StepRaise, passport.Used, "", 0, start)
	slog.InfoContext(ctx, "Lili links his message to a light thing of his (P155)", "memory_id", c.id, "ms", time.Since(start).Milliseconds())
	return raiseNote(c.content)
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
