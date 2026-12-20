package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Lili's diary (P112, the owner on 2026-12-05): what she learns about HERSELF from how the person
// reacts to her work - "Ивайло харесва как се справих днес със задачата" - never facts about him
// (those are the memories). The model does not decide to write it: asked nothing, it proposed
// nothing after a praise (P42), so the code finds the moment. Every few minutes the job reads the
// person's messages it has not looked at, in conversations that have been quiet for diaryQuiet
// (the window of the memories), each with Lili's reply just before it:
//
//  1. the judge (the local model, one word) says whether the message rates her work: a praise, a
//     correction - or nothing (a new request, a fix of data, a story);
//     A praise or a correction then goes to the rude judge (diaryRudePrompt, the owner on
//     2026-12-21): a message rude to HER - an insult, mockery, contempt, a threat, also a
//     correction with a jab ("how many times must I explain") - is no lesson and gets no entry,
//     whatever the switch of her reproaches says (an insult taken as a lesson taught her "for him I
//     am code, not a being with feelings");
//  2. the writer writes the entry in her words: "Случка" (what she did and what he said) and
//     "Извод за мен" (what to keep or do better), or НИЩО;
//  3. the code checks the entry (length, no digits or addresses, first person) and a second short
//     call checks that the conclusion does not say the opposite of his words;
//  4. the entry is stored with HIS WORDS as he wrote them, so that it can always be read next to
//     what was really said; the same lesson as a recent entry is not stored again.
//
// A reply of hers that read an outside source (the web, a file, an attachment) is skipped: text
// the person did not write must not become a lesson of hers (as the proposals guard it). All of it
// runs on the local model in the background slot; the person's words never leave the machine.

const (
	// diaryInterval is how often the job looks for new messages.
	diaryInterval = 5 * time.Minute
	// diaryQuiet: a conversation is read when its newest message is this old (as the memories).
	diaryQuiet = windowQuiet
	// diaryPendingRows is how many unread messages of a person one run reads from the database, and
	// diaryJudgedPerRun how many of them it gives to the model (about 3 calls each at most).
	diaryPendingRows  = 50
	diaryJudgedPerRun = 10
	// diaryMaxMessageRunes: a longer message (a pasted text) is no reaction to her work.
	diaryMaxMessageRunes = 1200
	// diaryReplyHead and diaryReplyTail are the parts of a long reply of hers the model reads.
	diaryReplyHead = 700
	diaryReplyTail = 500
	// diaryWordsRunes, diaryEventRunes and diaryLessonRunes bound what is stored (the checks of
	// migration 48); diaryMinRunes is the shortest event or lesson that says something.
	diaryWordsRunes  = 400
	diaryEventRunes  = 400
	diaryLessonRunes = 300
	diaryMinRunes    = 10
	// diaryRecentLessons is how many recent lessons a new one is compared with.
	diaryRecentLessons = 20
	// diaryRepeatOverlap is the share of common words that makes a lesson a repeat.
	diaryRepeatOverlap = 0.8
	// diaryCallTimeout bounds one call to the model.
	diaryCallTimeout = 2 * time.Minute

	diaryKindPraise     = "praise"
	diaryKindCorrection = "correction"
)

// Results of a message, the labels of the metric lili_diary_total.
const (
	diaryWritten    = "written"
	diaryNotMoment  = "not_a_moment"
	diaryNothing    = "nothing"
	diaryInvalid    = "invalid"
	diaryReversed   = "reversed"
	diaryRepeat     = "repeat"
	diarySkipped    = "skipped"
	diaryFailedCall = "failed"
	diaryRude       = "rude"
)

// diaryOutsideTools are the tools whose text the person did not write; a reply of hers that used
// one is not read (the lines of messages.tool_log start with the name of the tool).
var diaryOutsideTools = []string{"web_search", "web_fetch", "save_page", "add_to_library", "read_file", "read_attachment"}

// DiaryArgs is the periodic job of the diary (only while DIARY_ENABLED is on).
type DiaryArgs struct{}

func (DiaryArgs) Kind() string { return "lili_diary" }

// DiaryWorker writes Lili's diary.
type DiaryWorker struct {
	river.WorkerDefaults[DiaryArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
	// now is the clock that tells whether a conversation is quiet; nil is time.Now.
	now func() time.Time
}

func NewDiaryWorker(dbClient *db.Database, llmClient llm.LLMClient) *DiaryWorker {
	return &DiaryWorker{dbClient: dbClient, llmClient: llmClient}
}

func (w *DiaryWorker) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *DiaryWorker) Timeout(*river.Job[DiaryArgs]) time.Duration { return 15 * time.Minute }

// diaryJob is the periodic job, registered only while DIARY_ENABLED is on.
func diaryJob() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(diaryInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return DiaryArgs{}, &river.InsertOpts{
				Queue: "memory",
				UniqueOpts: river.UniqueOpts{
					ByArgs:  true,
					ByState: uniqueWhileInFlightStates(),
				},
			}
		},
		nil,
	)
}

func (w *DiaryWorker) Work(ctx context.Context, _ *river.Job[DiaryArgs]) error {
	// Every call below is background work and must leave a slot to the chat.
	ctx = llm.WithBackground(ctx)
	users, err := w.dbClient.Queries.GetUsersWithDiaryPending(ctx)
	if err != nil {
		return fmt.Errorf("diary: the users with unread messages: %w", err)
	}
	for _, userID := range users {
		if ctx.Err() != nil {
			return nil
		}
		w.readUser(ctx, userID)
	}
	return nil
}

// readUser reads the unread messages of one person. A failed call to the model ends the run for
// this person: the message stays unread and the next run tries it again.
func (w *DiaryWorker) readUser(ctx context.Context, userID uuid.UUID) {
	rows, err := w.dbClient.Queries.GetDiaryPending(ctx, db.GetDiaryPendingParams{UserID: userID, MaxRows: diaryPendingRows})
	if err != nil {
		slog.Error("diary: could not read the unread messages", "user_id", userID, "error", err)
		return
	}
	now := w.clock()
	person := newDiaryPerson(personName(ctx, w.dbClient, userID))
	var recent []string
	recentRead := false
	judged := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if now.Sub(row.SessionLast) < diaryQuiet {
			continue // the conversation goes on: read it when it is quiet
		}
		if why := diarySkipReason(row); why != "" {
			slog.Debug("diary: message skipped", "msg_id", row.ID, "reason", why)
			w.done(ctx, userID, row.ID, diarySkipped)
			continue
		}
		if judged >= diaryJudgedPerRun {
			return
		}
		judged++
		if !recentRead {
			recent, err = w.recentLessons(ctx, userID)
			if err != nil {
				slog.Error("diary: could not read the recent entries", "user_id", userID, "error", err)
				return
			}
			recentRead = true
		}
		result, lesson, err := w.readMoment(ctx, userID, person, row, recent)
		if err != nil {
			metrics.LiliDiary.WithLabelValues(diaryFailedCall).Inc()
			slog.Warn("diary: the model failed; the message is read again next time", "msg_id", row.ID, "error", err)
			return
		}
		if result == diaryWritten {
			recent = append(recent, lesson)
		}
		w.done(ctx, userID, row.ID, result)
	}
}

// done marks a message as read and counts its result. When the mark cannot be written the message
// is read again next time; the unique message_id keeps a second entry out.
func (w *DiaryWorker) done(ctx context.Context, userID, msgID uuid.UUID, result string) {
	metrics.LiliDiary.WithLabelValues(result).Inc()
	if err := w.dbClient.Queries.MarkDiaryChecked(ctx, db.MarkDiaryCheckedParams{ID: msgID, UserID: userID}); err != nil {
		slog.Error("diary: could not mark a message as read; it is read again next time", "msg_id", msgID, "error", err)
	}
}

func (w *DiaryWorker) recentLessons(ctx context.Context, userID uuid.UUID) ([]string, error) {
	entries, err := w.dbClient.Queries.ListDiaryEntries(ctx, db.ListDiaryEntriesParams{UserID: userID, MaxRows: diaryRecentLessons})
	if err != nil {
		return nil, err
	}
	lessons := make([]string, 0, len(entries))
	for _, e := range entries {
		lessons = append(lessons, e.Lesson)
	}
	return lessons, nil
}

// readMoment runs the judge, the writer and the check on one message and stores the entry. It
// returns the result of the message, the stored lesson and an error only when the model failed.
func (w *DiaryWorker) readMoment(ctx context.Context, userID uuid.UUID, person diaryPerson, row db.GetDiaryPendingRow, recent []string) (string, string, error) {
	reply := diaryReply(row.BeforeContent)
	msg := strings.TrimSpace(row.Content)

	answer, err := w.ask(ctx, person.fill(diaryJudgePrompt, reply, msg, ""), 8, 0.01)
	if err != nil {
		return "", "", fmt.Errorf("judge: %w", err)
	}
	kind := diaryKind(answer)
	if kind == "" {
		return diaryNotMoment, "", nil
	}
	rude, err := w.judgeRude(ctx, reply, msg)
	if err != nil {
		return "", "", fmt.Errorf("rude judge: %w", err)
	}
	if rude {
		slog.Info("diary: a message rude to her is no lesson; not stored", "msg_id", row.ID)
		return diaryRude, "", nil
	}

	written, err := w.ask(ctx, person.fill(diaryWriterPrompt, reply, msg, ""), 220, 0.7)
	if err != nil {
		return "", "", fmt.Errorf("writer: %w", err)
	}
	event, lesson, ok := parseDiaryEntry(written)
	if !ok {
		return diaryNothing, "", nil
	}
	if problem := diaryEntryProblem(event, lesson); problem != "" {
		slog.Info("diary: the entry broke a rule and is not stored", "msg_id", row.ID, "problem", problem)
		return diaryInvalid, "", nil
	}

	verdict, err := w.ask(ctx, person.fill(diaryCheckPrompt, "", msg, lesson), 8, 0.01)
	if err != nil {
		return "", "", fmt.Errorf("check: %w", err)
	}
	if !diaryCheckPassed(verdict) {
		slog.Info("diary: the check found the conclusion against his words; not stored", "msg_id", row.ID)
		return diaryReversed, "", nil
	}
	if isRepeatLesson(lesson, recent) {
		return diaryRepeat, "", nil
	}

	n, err := w.dbClient.Queries.CreateDiaryEntry(ctx, db.CreateDiaryEntryParams{
		UserID:    userID,
		SessionID: row.SessionID,
		MessageID: row.ID,
		Kind:      kind,
		HisWords:  textutil.Fit(strings.Join(strings.Fields(msg), " "), diaryWordsRunes),
		Event:     event,
		Lesson:    lesson,
	})
	if err != nil {
		// Not the model: a failure of the database is logged and the message is not read again
		// (the entry would cost three calls each time).
		slog.Error("diary: could not store the entry", "msg_id", row.ID, "error", err)
		return diaryInvalid, "", nil
	}
	if n == 0 {
		return diaryRepeat, "", nil // an entry for this message is already there
	}
	slog.Info("diary: entry written", "user_id", userID, "kind", kind)
	return diaryWritten, lesson, nil
}

// ask sends one prompt as a user message and returns the answer.
func (w *DiaryWorker) ask(ctx context.Context, prompt string, maxTokens int, temperature float32) (string, error) {
	req := openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: prompt}},
		//lint:ignore SA1019 llama-server and DeepSeek read max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens: maxTokens,
		// A temperature of 0 would be left out of the request (and the server's own taken); the
		// judge and the check were measured at 0.
		Temperature: temperature,
		TopP:        0.8,
		// Without it Lemonade lets Gemma think first, and a short answer comes back empty (B0).
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}
	resp, err := w.llmClient.Chat(llm.WithCallTimeout(ctx, diaryCallTimeout), req)
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("the model gave no answer")
	}
	return strings.TrimSpace(resp.Choices[0].Message.Content), nil
}

// judgeRude asks the local model whether his message is rude to her, with her reply before it (as
// measured: system prompt, JSON schema, temperature ~0). An error is a failed call (the message is
// read again next time); an answer the code cannot read counts as rude, so it keeps the entry out.
func (w *DiaryWorker) judgeRude(ctx context.Context, reply, msg string) (bool, error) {
	resp, err := w.llmClient.ChatWithJSONSchema(llm.WithCallTimeout(ctx, diaryCallTimeout), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: diaryRudePrompt},
			{Role: openai.ChatMessageRoleUser, Content: diaryRudeInput(reply, msg)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0.01, // go-openai drops a 0
	}, relationHurtSchema())
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return true, nil
	}
	var v struct {
		Hurt *bool `json:"hurt"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil || v.Hurt == nil {
		return true, nil
	}
	return *v.Hurt, nil
}

// diaryRudeInput is her reply and his message as the rude judge reads them.
func diaryRudeInput(reply, msg string) string {
	return "Lili's reply:\n<<<\n" + reply + "\n>>>\n\nHis message:\n<<<\n" + msg + "\n>>>"
}

// diarySkipReason is why a message is not given to the model, or "".
func diarySkipReason(row db.GetDiaryPendingRow) string {
	msg := strings.TrimSpace(row.Content)
	switch {
	case msg == "":
		return "empty"
	case row.BeforeRole != "assistant" || strings.TrimSpace(row.BeforeContent) == "":
		return "no reply of hers before it"
	case utf8.RuneCountInString(msg) > diaryMaxMessageRunes:
		return "too long to be a reaction"
	case readOutside(row.BeforeToolLog):
		return "her reply read an outside source"
	}
	if _, forget := ForgetRequest(msg); forget {
		return "a request to forget"
	}
	return ""
}

// readOutside tells whether a tool log has a line of a tool that reads text the person did not write.
func readOutside(toolLog string) bool {
	for _, line := range strings.Split(toolLog, "\n") {
		line = strings.TrimSpace(line)
		for _, tool := range diaryOutsideTools {
			if line == tool || strings.HasPrefix(line, tool+" ") || strings.HasPrefix(line, tool+":") {
				return true
			}
		}
	}
	return false
}

// diaryReply is her reply as the model reads it: the start and the end of a long one.
func diaryReply(reply string) string {
	reply = strings.TrimSpace(reply)
	runes := []rune(reply)
	if len(runes) <= diaryReplyHead+diaryReplyTail+20 {
		return reply
	}
	return string(runes[:diaryReplyHead]) + " […] " + string(runes[len(runes)-diaryReplyTail:])
}

// diaryKind reads the judge's word: praise, correction, or "" (not a moment; also for an answer it
// cannot read).
func diaryKind(answer string) string {
	a := strings.ToUpper(answer)
	switch {
	case strings.Contains(a, "ПОПРАВКА"):
		return diaryKindCorrection
	case strings.Contains(a, "ПОХВАЛА"):
		return diaryKindPraise
	}
	return ""
}

// diaryEntryRe finds the two lines of an entry; the labels may be in bold.
var diaryEntryRe = regexp.MustCompile(`(?s)\**Случка:\**\s*(.+?)\s*\n+\s*\**Извод за мен:\**\s*(.+)`)

// parseDiaryEntry reads "Случка: …" and "Извод за мен: …" (its first line); false for НИЩО or text
// without them.
func parseDiaryEntry(text string) (event, lesson string, ok bool) {
	m := diaryEntryRe.FindStringSubmatch(text)
	if m == nil {
		return "", "", false
	}
	event = strings.Join(strings.Fields(m[1]), " ")
	lesson = strings.TrimSpace(strings.SplitN(strings.TrimSpace(m[2]), "\n", 2)[0])
	lesson = strings.Join(strings.Fields(lesson), " ")
	if event == "" || lesson == "" {
		return "", "", false
	}
	return event, lesson, true
}

// diaryEntryProblem is the rule of the code an entry breaks, or "": the length; no digits (an
// amount, a date, a number of a bill); no addresses; first person (she does not write about "Лили").
func diaryEntryProblem(event, lesson string) string {
	e, l := utf8.RuneCountInString(event), utf8.RuneCountInString(lesson)
	switch {
	case e < diaryMinRunes || e > diaryEventRunes || l < diaryMinRunes || l > diaryLessonRunes:
		return "length"
	case strings.IndexFunc(event+lesson, unicode.IsDigit) >= 0:
		return "digits"
	}
	both := strings.ToLower(event + " " + lesson)
	for _, address := range []string{"http", "www.", "@"} {
		if strings.Contains(both, address) {
			return "address"
		}
	}
	if strings.Contains(both, "лили") {
		return "third person"
	}
	return ""
}

// diaryCheckPassed reads the check: НЕ (the conclusion does not say the opposite) passes; ДА and an
// answer it cannot read do not.
func diaryCheckPassed(verdict string) bool {
	words := strings.FieldsFunc(strings.ToUpper(verdict), func(r rune) bool { return !unicode.IsLetter(r) })
	return len(words) > 0 && words[0] == "НЕ"
}

// isRepeatLesson tells whether a lesson says what a recent one said: most of its words are the same.
func isRepeatLesson(lesson string, recent []string) bool {
	words := lessonWords(lesson)
	if len(words) == 0 {
		return false
	}
	for _, old := range recent {
		other := lessonWords(old)
		common := 0
		for w := range words {
			if other[w] {
				common++
			}
		}
		union := len(words) + len(other) - common
		if union > 0 && float64(common)/float64(union) >= diaryRepeatOverlap {
			return true
		}
	}
	return false
}

// lessonWords are the words of a lesson longer than two letters, in lower case.
func lessonWords(lesson string) map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(lesson), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if utf8.RuneCountInString(w) > 2 {
			words[w] = true
		}
	}
	return words
}
