package agent

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
	"go-monolith/internal/prompts"
	"go-monolith/internal/reminders"
	"go-monolith/internal/retrieval"
)

// summaryLLM is the model of the summarising pass: it records what it was asked
// and answers with a canned text. Streaming (the chat itself) is delegated to
// the embedded mock.
type summaryLLM struct {
	*llm.MockLLM

	mu     sync.Mutex
	answer string
	err    error
	gate   chan struct{} // when set, Chat waits for it to be closed
	// respond, when set, answers instead of answer: by the instructions (the system
	// message), so a pass and the fold of the summary can answer differently.
	respond    func(system string) (string, openai.FinishReason)
	prompts    []string
	requests   []openai.ChatCompletionRequest
	background []bool
}

func (s *summaryLLM) Chat(ctx context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	s.mu.Lock()
	// "The prompt" is everything the model was shown: the instructions (system)
	// and the conversation to digest (user).
	var shown []string
	for _, m := range req.Messages {
		shown = append(shown, m.Content)
	}
	s.prompts = append(s.prompts, strings.Join(shown, "\n"))
	s.requests = append(s.requests, req)
	s.background = append(s.background, llm.IsBackground(ctx))
	gate, failure := s.gate, s.err
	s.mu.Unlock()

	if gate != nil {
		<-gate
	}
	if failure != nil {
		return openai.ChatCompletionResponse{}, failure
	}
	s.mu.Lock()
	answer, respond := s.answer, s.respond
	s.mu.Unlock()
	finish := openai.FinishReasonStop
	if respond != nil {
		answer, finish = respond(req.Messages[0].Content)
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{
		Message:      openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: answer},
		FinishReason: finish,
	}}}, nil
}

func (s *summaryLLM) setRespond(respond func(system string) (string, openai.FinishReason)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.respond = respond
}

func (s *summaryLLM) setGate(gate chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gate = gate
}

func (s *summaryLLM) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.prompts)
}

func (s *summaryLLM) prompt(i int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.prompts[i]
}

func (s *summaryLLM) setFailure(err error, answer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err, s.answer = err, answer
}

// summaryEnv is a disposable user with a real database behind the orchestrator.
type summaryEnv struct {
	o      *Orchestrator
	db     *db.Database
	model  *summaryLLM
	userID uuid.UUID
	base   time.Time
	ctx    context.Context
}

func newSummaryEnv(t *testing.T) *summaryEnv {
	t.Helper()

	connString := dbtest.ConnString(t)
	// db.RunMigrations resolves "migrations" relative to the working directory.
	t.Chdir("../..")

	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })

	ctx := context.Background()
	require.NoError(t, db.RunMigrations(connString))
	database, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(database.Close)

	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	// Only this test's own user is removed; the cascade takes its messages and
	// summaries with it.
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })

	model := &summaryLLM{
		MockLLM: &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Отговор")}},
		answer:  "резюме-текст",
	}
	retrievalService := retrieval.NewRetrievalService(database, &llm.MockEmbedder{})

	return &summaryEnv{
		o:      NewOrchestrator(database, retrievalService, model, &MockToolRegistry{}),
		db:     database,
		model:  model,
		userID: user.ID,
		base:   reminders.DayOf(time.Now(), reminders.Location()).AddDays(-1).Time(12*60, reminders.Location()).UTC(), // all on one day
		ctx:    ctx,
	}
}

// at is the creation time of message number i.
func (e *summaryEnv) at(i int) time.Time { return e.base.Add(time.Duration(i) * time.Second) }

// addMessages stores the messages from..to-1 of a session, alternating user and
// assistant, each marked "[#i]" so a test can tell which ones a prompt contains.
func (e *summaryEnv) addMessages(t *testing.T, userID uuid.UUID, session string, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		role := openai.ChatMessageRoleUser
		if i%2 == 1 {
			role = openai.ChatMessageRoleAssistant
		}
		_, err := e.db.SqlDB.ExecContext(e.ctx,
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, $5)`,
			userID, session, role, fmt.Sprintf("съобщение [#%d]", i), e.at(i))
		require.NoError(t, err)
	}
}

// saidMarks are the days the code writes at the points (summary_days.go); the tests of the days have
// their own file, here they are taken out.
var saidMarks = regexp.MustCompile(`(?m)^(- )?\(казано (?:на|до) [^)]*\) `)

// summarise asks for the summary the way a chat turn does and waits for any
// pass that turn started.
func (e *summaryEnv) summarise(session string, promptStart time.Time) string {
	summary, _ := e.o.summaryAndGap(e.ctx, e.userID, session, promptStart, time.Time{})
	e.o.summaryWG.Wait()
	return saidMarks.ReplaceAllString(summary, "$1")
}

func (e *summaryEnv) stored(t *testing.T, userID uuid.UUID, session string) (db.SessionSummary, bool) {
	t.Helper()
	row, err := e.db.Queries.GetSessionSummary(e.ctx, db.GetSessionSummaryParams{UserID: userID, SessionID: session})
	if err == sql.ErrNoRows {
		return db.SessionSummary{}, false
	}
	require.NoError(t, err)
	row.Summary = saidMarks.ReplaceAllString(row.Summary, "$1")
	return row, true
}

func (e *summaryEnv) messageID(t *testing.T, session string, i int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, e.db.SqlDB.QueryRowContext(e.ctx,
		`SELECT id FROM messages WHERE user_id = $1 AND session_id = $2 AND content = $3`,
		e.userID, session, fmt.Sprintf("съобщение [#%d]", i)).Scan(&id))
	return id
}

func requireSameInstant(t *testing.T, want, got time.Time, msg string) {
	t.Helper()
	require.True(t, want.Equal(got), "%s: want %s, got %s", msg, want, got)
}

// TestRollingSummaryCoversTheOldMessagesOnce is the scenario of the task: after
// 40 messages, with the prompt holding the last 10, the summary covers the first
// 30 - and asking again does not summarise them a second time.
func TestRollingSummaryCoversTheOldMessagesOnce(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)

	require.Equal(t, "", e.summarise("sess", e.at(30)), "nothing is summarised yet when the turn starts")

	require.Equal(t, 1, e.model.calls())
	first := e.model.prompt(0)
	assert.Contains(t, first, "[#0]")
	assert.Contains(t, first, "[#29]")
	assert.NotContains(t, first, "[#30]", "the messages of the prompt are not summarised")

	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	assert.Equal(t, "резюме-текст", row.Summary)
	requireSameInstant(t, e.at(29), row.CoveredUntilAt, "covered until")
	assert.Equal(t, e.messageID(t, "sess", 29), row.CoveredUntilMessageID)

	// The next turn reads the stored summary and finds nothing new to summarise.
	assert.Equal(t, "резюме-текст", e.summarise("sess", e.at(30)))
	assert.Equal(t, 1, e.model.calls(), "the same messages are not summarised twice")
}

func TestRollingSummaryRunsAsBackgroundWorkWithoutThinking(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)

	e.summarise("sess", e.at(10))

	require.Equal(t, 1, e.model.calls())
	assert.True(t, e.model.background[0], "a summary must not take a chat slot")
	req := e.model.requests[0]
	assert.Equal(t, map[string]any{"enable_thinking": false}, req.ChatTemplateKwargs)
	assert.Positive(t, req.MaxTokens)

	// The instructions are a system message and the conversation a user message:
	// a chat template without a user turn has nothing to answer.
	require.Len(t, req.Messages, 2)
	assert.Equal(t, openai.ChatMessageRoleSystem, req.Messages[0].Role)
	assert.Equal(t, openai.ChatMessageRoleUser, req.Messages[1].Role)
	assert.NotContains(t, req.Messages[0].Content, "[#", "the conversation is not part of the instructions")
	assert.Contains(t, req.Messages[1].Content, "[#0]")
}

func TestRollingSummarySurvivesARestart(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)
	e.summarise("sess", e.at(30))
	require.Equal(t, 1, e.model.calls())

	// A new process: nothing in memory, only the database.
	restarted := NewOrchestrator(e.db, nil, e.model, nil)
	summary, _ := restarted.summaryAndGap(e.ctx, e.userID, "sess", e.at(30), time.Time{})
	restarted.summaryWG.Wait()

	assert.Equal(t, "резюме-текст", saidMarks.ReplaceAllString(summary, ""), "the summary is there from the first turn after the restart")
	assert.Equal(t, 1, e.model.calls(), "and nothing is summarised again")
}

func TestRollingSummaryContinuesWhereItStopped(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)
	e.summarise("sess", e.at(30))

	// Ten more messages: the prompt now starts at #40 and #30-#39 have left it.
	e.addMessages(t, e.userID, "sess", 40, 50)
	e.model.setFailure(nil, "резюме-две")
	assert.Equal(t, "резюме-текст", e.summarise("sess", e.at(40)), "the turn that starts the pass still sees the old summary")

	require.Equal(t, 2, e.model.calls())
	second := e.model.prompt(1)
	assert.Contains(t, second, "резюме-текст", "the previous summary is carried into the next one")
	assert.Contains(t, second, "[#30]")
	assert.Contains(t, second, "[#39]")
	assert.NotContains(t, second, "[#29]", "what the summary already covers is not read again")
	assert.NotContains(t, second, "[#40]")

	row, _ := e.stored(t, e.userID, "sess")
	assert.Equal(t, "резюме-текст\nрезюме-две", row.Summary, "the pass writes only the new points and the code adds them")
	requireSameInstant(t, e.at(39), row.CoveredUntilAt, "covered until")
}

// TestRollingSummaryStartsOnePassPerSession: two turns of the same session in
// quick succession must not both summarise the same messages.
func TestRollingSummaryStartsOnePassPerSession(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)

	gate := make(chan struct{})
	e.model.setGate(gate)
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
		e.o.summaryWG.Wait()
	})

	e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(10), time.Time{})
	require.Eventually(t, func() bool { return e.model.calls() == 1 }, 3*time.Second, time.Millisecond)

	// The first pass is still running, held at the gate.
	e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(10), time.Time{})
	require.Never(t, func() bool { return e.model.calls() > 1 }, 200*time.Millisecond, 5*time.Millisecond,
		"a second pass for the same session started while the first one was running")

	close(gate)
	e.o.summaryWG.Wait()
	assert.Equal(t, 1, e.model.calls())
}

// Any message that has left the prompt starts a pass: the window is cut in steps, so
// messages leave it only at a cut, and until the summary has them they are nowhere else.
func TestRollingSummaryStartsForAnyMessageThatLeftThePrompt(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 8)

	// Nothing is outside the prompt: no pass.
	require.Equal(t, "", e.summarise("sess", e.at(0)))
	assert.Zero(t, e.model.calls())
	_, ok := e.stored(t, e.userID, "sess")
	assert.False(t, ok)

	// One message has left it.
	e.summarise("sess", e.at(1))
	assert.Equal(t, 1, e.model.calls())
	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	requireSameInstant(t, e.at(0), row.CoveredUntilAt, "covered until")
}

// The gap: the messages that left the prompt while the pass that folds them in is still
// running are given next to the summary.
func TestTheGapIsGivenUntilTheSummaryHasIt(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)
	gate := make(chan struct{})
	e.model.setGate(gate)
	t.Cleanup(func() {
		select {
		case <-gate:
		default:
			close(gate)
		}
		e.o.summaryWG.Wait()
	})

	summary, gap := e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(10), time.Time{})

	assert.Equal(t, "", summary)
	require.Len(t, gap, 10, "#0-#9 left the prompt and the pass is still running")
	require.Eventually(t, func() bool { return e.model.calls() == 1 }, 3*time.Second, time.Millisecond)
	_, again := e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(10), time.Time{})
	assert.Len(t, again, 10, "the next turn, while the pass still runs, sees them too")
	text := withGap(summary, gap, 1000)
	assert.True(t, strings.HasPrefix(text, gapHeading), text)
	assert.Contains(t, text, "\nПотребителят: съобщение [#0]")
	assert.Contains(t, text, "\nТи: съобщение [#1]")
	assert.Contains(t, text, "[#9]")
	assert.NotContains(t, text, "[#10]")

	close(gate)
	e.o.summaryWG.Wait()
	summary, gap = e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(10), time.Time{})
	assert.Equal(t, "резюме-текст", saidMarks.ReplaceAllString(summary, ""))
	assert.Empty(t, gap, "the summary has them now")
}

// The whole turn: a long conversation without a summary yet - what left the window reaches
// the model, after the history.
func TestATurnSeesWhatLeftTheWindow(t *testing.T) {
	e := newAttachmentEnv(t)
	start := time.Now().Add(-time.Hour)
	for i := range 30 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		_, err := e.db.SqlDB.ExecContext(context.Background(),
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, $5)`,
			e.userID, "gap1", role, fmt.Sprintf("стар-ред-%02d", i), start.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	model := answeringModel()
	o := orchestratorWith(t, e, model)

	liftChat(t, o, e, "gap1", "Какво ти казах в началото?")
	o.summaryWG.Wait()

	require.NotEmpty(t, model.Requests)
	var all strings.Builder
	for _, m := range model.Requests[0].Messages {
		all.WriteString(m.Content + "\n")
	}
	prompt := all.String()
	assert.Contains(t, prompt, gapHeading)
	assert.Contains(t, prompt, "Потребителят: стар-ред-00", "the first message left the window but not the prompt")
	assert.Contains(t, prompt, "Ти: стар-ред-01")
}

// The gap takes only the room the window leaves: with long messages it holds the oldest of
// them, not all.
func TestTheGapTakesOnlyTheRoomTheWindowLeaves(t *testing.T) {
	e := newAttachmentEnv(t)
	start := time.Now().Add(-time.Hour)
	filler := strings.Repeat("я", 540)
	for i := range 30 {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		_, err := e.db.SqlDB.ExecContext(context.Background(),
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, $5)`,
			e.userID, "gap2", role, fmt.Sprintf("дълъг-ред-%02d %s", i, filler), start.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	model := answeringModel()
	o := orchestratorWith(t, e, model)

	liftChat(t, o, e, "gap2", "Какво ти казах в началото?")
	o.summaryWG.Wait()

	var all strings.Builder
	for _, m := range model.Requests[0].Messages {
		all.WriteString(m.Content + "\n")
	}
	prompt := all.String()
	assert.Contains(t, prompt, "Потребителят: дълъг-ред-00")
	assert.NotContains(t, prompt, "дълъг-ред-18", "no room for the whole gap")
}

func TestWithGapStaysInItsRoom(t *testing.T) {
	long := strings.Repeat("дълго ", 400)
	gap := []db.Message{{Role: "user", Content: "първо " + long}, {Role: "assistant", Content: "второ\n\n  ред"}, {Role: "user", Content: "трето"}}

	assert.Equal(t, "резюме", withGap("резюме", nil, 1000), "no gap")
	assert.Equal(t, "резюме", withGap("резюме", gap, 0), "no room")
	assert.Equal(t, "резюме", withGap("резюме", gap, -5))
	assert.Equal(t, "резюме", withGap("резюме", gap, 20), "not even the first message fits")

	text := withGap("резюме", gap, 400)
	assert.True(t, strings.HasPrefix(text, "резюме\n\n"+gapHeading), text)
	assert.LessOrEqual(t, estimateTokens(strings.TrimPrefix(text, "резюме\n\n")), 400)
	assert.Contains(t, text, "\nПотребителят: първо дълго")
	assert.Contains(t, text, "\nТи: второ ред", "the lines and spaces of a message are folded")
	assert.Contains(t, text, "\nПотребителят: трето")

	one := withGap("", gap[:1], 100000)
	assert.LessOrEqual(t, estimateTokens(one), estimateTokens(gapHeading+"\nПотребителят: ")+gapMessageMaxTokens, "a message is shortened even with room")

	longs := []db.Message{{Role: "user", Content: "първо " + long}, {Role: "assistant", Content: "второ " + long}, {Role: "user", Content: "трето " + long}}
	small := withGap("", longs, 150)
	assert.True(t, strings.HasPrefix(small, gapHeading), small)
	assert.Contains(t, small, "първо")
	assert.Contains(t, small, "второ")
	assert.NotContains(t, small, "трето", "what does not fit is left out")
	assert.LessOrEqual(t, estimateTokens(small), 150)
}

func TestRollingSummaryWorksThroughABacklogOldestFirst(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 110)

	e.summarise("sess", e.at(100))
	require.Equal(t, 1, e.model.calls())
	assert.Contains(t, e.model.prompt(0), "[#0]")
	assert.Contains(t, e.model.prompt(0), fmt.Sprintf("[#%d]", maxSummaryInputMessages-1))
	assert.NotContains(t, e.model.prompt(0), fmt.Sprintf("[#%d]", maxSummaryInputMessages), "one pass reads a bounded number of messages")

	row, _ := e.stored(t, e.userID, "sess")
	requireSameInstant(t, e.at(maxSummaryInputMessages-1), row.CoveredUntilAt, "first pass")

	// The following pass takes up exactly where the first stopped: no message is
	// skipped and none is read twice.
	e.summarise("sess", e.at(100))
	require.Equal(t, 2, e.model.calls())
	assert.NotContains(t, e.model.prompt(1), fmt.Sprintf("[#%d]", maxSummaryInputMessages-1))
	assert.Contains(t, e.model.prompt(1), fmt.Sprintf("[#%d]", maxSummaryInputMessages))
}

// TestRollingSummaryOnlyCoversTheMessagesItActuallyRead: a pass has a token
// budget. Messages that did not fit into it must stay pending, not be marked as
// summarised, or they would silently vanish from the conversation.
func TestRollingSummaryOnlyCoversTheMessagesItActuallyRead(t *testing.T) {
	e := newSummaryEnv(t)
	for i := 0; i < 30; i++ {
		// ~900 tokens each, cut to maxSummaryMessageTokens (500) in the transcript.
		_, err := e.db.SqlDB.ExecContext(e.ctx,
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, 'sess', 'user', $2, $3)`,
			e.userID, fmt.Sprintf("[#%d] %s", i, strings.Repeat("д", 1800)), e.at(i))
		require.NoError(t, err)
	}

	e.summarise("sess", e.at(25))

	require.Equal(t, 1, e.model.calls())
	prompt := e.model.prompt(0)
	read := 0
	for i := 0; i < 25; i++ {
		if strings.Contains(prompt, fmt.Sprintf("[#%d]", i)) {
			read++
		}
	}
	require.Greater(t, read, 0)
	require.Less(t, read, 25, "the transcript budget cuts the pass short")

	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	requireSameInstant(t, e.at(read-1), row.CoveredUntilAt, "covered exactly the messages that were read")
}

func TestRollingSummaryDoesNotDependOnHowMuchHistoryThePromptReads(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 200)

	// The old rule saw only the newest rows the prompt read; the position is
	// now a time, so the first message of a long session is still found.
	e.summarise("sess", e.at(190))

	require.Equal(t, 1, e.model.calls())
	assert.Contains(t, e.model.prompt(0), "[#0]")
}

func TestRollingSummaryFailureLeavesTheMessagesPending(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)
	e.model.setFailure(fmt.Errorf("llm unavailable"), "")

	require.Equal(t, "", e.summarise("sess", e.at(10)))

	_, ok := e.stored(t, e.userID, "sess")
	require.False(t, ok, "a failed pass records nothing")
	require.True(t, e.o.summaryRuns.begin(summaryKey(e.userID, "sess")),
		"the in-flight marker is cleared, or the session would never be summarised again")
	e.o.summaryRuns.end(summaryKey(e.userID, "sess"))

	e.model.setFailure(nil, "резюме-текст")
	e.summarise("sess", e.at(10))
	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok, "the next turn tries again with the same messages")
	requireSameInstant(t, e.at(9), row.CoveredUntilAt, "covered until")
}

func TestRollingSummaryIgnoresAnEmptyAnswer(t *testing.T) {
	for name, answer := range map[string]string{
		"blank":         "   ",
		"only thinking": "<think>няма какво да кажа</think>",
	} {
		t.Run(name, func(t *testing.T) {
			e := newSummaryEnv(t)
			e.addMessages(t, e.userID, "sess", 0, 20)
			e.model.setFailure(nil, answer)

			e.summarise("sess", e.at(10))

			_, ok := e.stored(t, e.userID, "sess")
			assert.False(t, ok, "covering the messages with an empty summary would lose them")
		})
	}
}

func TestRollingSummaryHidesThinkingFromTheStoredText(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)
	e.model.setFailure(nil, "<think>първо ще помисля</think>\nпотребителят обича чай")

	e.summarise("sess", e.at(10))

	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	assert.Equal(t, "потребителят обича чай", row.Summary)
}

// storeSummary puts a summary of points in place, covering the messages up to #upTo.
func (e *summaryEnv) storeSummary(t *testing.T, session string, points []string, upTo int) {
	t.Helper()
	require.NoError(t, e.db.Queries.UpsertSessionSummary(e.ctx, db.UpsertSessionSummaryParams{
		UserID:                e.userID,
		SessionID:             session,
		Summary:               strings.Join(points, "\n"),
		CoveredUntilMessageID: e.messageID(t, session, upTo),
		CoveredUntilAt:        e.at(upTo),
	}))
}

// fullSummary is 30 points of about 150 bytes: over maxSummaryTokens together.
func fullSummary() []string {
	points := make([]string, 30)
	for i := range points {
		points[i] = fmt.Sprintf("точка-%02d %s", i, strings.Repeat("я", 70))
	}
	return points
}

// foldOr answers the fold of the summary with fold and a pass with "нова-точка".
func foldOr(fold string, finish openai.FinishReason) func(string) (string, openai.FinishReason) {
	return func(system string) (string, openai.FinishReason) {
		if strings.Contains(system, "Съкрати") {
			return fold, finish
		}
		return "нова-точка", openai.FinishReasonStop
	}
}

// TestACutPassIsNotStored: on 2026-12-13 the live summaries of long conversations ended
// mid-word - the rewrite hit its answer limit on every pass and was stored as covering
// the messages, so nothing new got in any more.
//
// A cut answer of many messages is asked again at once for half of them: sent again whole, the same
// dense messages were cut on every turn and the summary never moved on (review 2026-12-19, #6).
func TestACutPassIsAskedAgainForHalfOfTheMessages(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)
	first := true
	e.model.setRespond(func(string) (string, openai.FinishReason) {
		if first {
			first = false
			return "- точка\n- отрязано по сре", openai.FinishReasonLength
		}
		return "- половината", openai.FinishReasonStop
	})

	e.summarise("sess", e.at(10))

	require.Equal(t, 2, e.model.calls())
	assert.Contains(t, e.model.prompt(0), "[#9]", "the first try reads all ten")
	assert.Contains(t, e.model.prompt(1), "[#4]")
	assert.NotContains(t, e.model.prompt(1), "[#5]", "the second reads the older half")
	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	assert.Equal(t, "- половината", row.Summary, "nothing of the cut answer is stored")
	requireSameInstant(t, e.at(4), row.CoveredUntilAt, "only the half it read is covered")

	// The next pass goes on from there.
	e.model.setRespond(nil)
	e.summarise("sess", e.at(10))
	assert.Contains(t, e.model.prompt(2), "[#5]")
	row, ok = e.stored(t, e.userID, "sess")
	require.True(t, ok)
	requireSameInstant(t, e.at(9), row.CoveredUntilAt, "covered until")
}

// Of one message whose points never fit, the whole points are kept and the summary moves on.
func TestOneMessageCutKeepsItsWholePoints(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 20)
	e.model.setRespond(func(string) (string, openai.FinishReason) {
		return "- цяла точка\n- отрязано по сре", openai.FinishReasonLength
	})

	e.summarise("sess", e.at(10))

	assert.Equal(t, 4, e.model.calls(), "10, 5, 2, 1 messages - and not a pass on every turn")
	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	assert.Equal(t, "- цяла точка", row.Summary)
	requireSameInstant(t, e.at(0), row.CoveredUntilAt, "covered until")

	assert.Equal(t, "един ред", withoutCutLine("един ред"))
	assert.Equal(t, "а\nб", withoutCutLine("а\nб\nв по сре"))
}

func TestNothingNewKeepsTheSummaryAndMovesOn(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)
	e.summarise("sess", e.at(30))

	e.addMessages(t, e.userID, "sess", 40, 50)
	e.model.setFailure(nil, " - ")
	e.summarise("sess", e.at(40))

	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	assert.Equal(t, "резюме-текст", row.Summary, "a pass with nothing new adds nothing")
	requireSameInstant(t, e.at(39), row.CoveredUntilAt, "and the messages count as read")
}

// TestAFullSummaryFoldsItsOlderPoints: over the cap the older two thirds are folded by the
// model and the newest third stays word for word.
func TestAFullSummaryFoldsItsOlderPoints(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 40)
	e.storeSummary(t, "sess", fullSummary(), 29)
	e.model.setRespond(foldOr("сгъстено-старо", openai.FinishReasonStop))

	e.summarise("sess", e.at(40))

	require.Equal(t, 2, e.model.calls(), "a pass and a fold")
	fold := e.model.prompt(1)
	assert.Contains(t, fold, "точка-00")
	assert.Contains(t, fold, "точка-19")
	assert.NotContains(t, fold, "точка-20", "the newest third is not folded")
	assert.NotContains(t, fold, "нова-точка")

	row, _ := e.stored(t, e.userID, "sess")
	points := summaryPoints(row.Summary)
	require.Len(t, points, 12)
	assert.Equal(t, "сгъстено-старо", points[0])
	assert.Equal(t, fullSummary()[20:], points[1:11], "the newest third word for word")
	assert.Equal(t, "нова-точка", points[11])
	assert.LessOrEqual(t, estimateTokens(row.Summary), maxSummaryTokens)
	requireSameInstant(t, e.at(39), row.CoveredUntilAt, "covered until")
}

// TestAFoldThatDoesNotHelpDropsTheOldestPoints: the new points must always fit.
func TestAFoldThatDoesNotHelpDropsTheOldestPoints(t *testing.T) {
	for name, respond := range map[string]func(string) (string, openai.FinishReason){
		"cut":      foldOr("сгъстено", openai.FinishReasonLength),
		"longer":   foldOr(strings.Repeat("дълго ", 600), openai.FinishReasonStop),
		"empty":    foldOr("  ", openai.FinishReasonStop),
		"no fold":  foldOr("-", openai.FinishReasonStop),
		"too long": foldOr(strings.Join(fullSummary()[:20], "\n")+"\nи още", openai.FinishReasonStop),
	} {
		t.Run(name, func(t *testing.T) {
			e := newSummaryEnv(t)
			e.addMessages(t, e.userID, "sess", 0, 40)
			e.storeSummary(t, "sess", fullSummary(), 29)
			e.model.setRespond(respond)

			e.summarise("sess", e.at(40))

			row, _ := e.stored(t, e.userID, "sess")
			points := summaryPoints(row.Summary)
			assert.LessOrEqual(t, estimateTokens(row.Summary), maxSummaryTokens)
			assert.Equal(t, "нова-точка", points[len(points)-1], "the new point is in")
			assert.Equal(t, fullSummary()[29], points[len(points)-2], "the newest old points stay")
			assert.NotContains(t, row.Summary, "точка-00", "the oldest went")
			assert.NotContains(t, row.Summary, "сгъстено")
			assert.NotContains(t, row.Summary, "дълго")
			// Only as many as needed went: one more old point would not fit.
			gone := len(fullSummary()) - (len(points) - 1)
			assert.Equal(t, fullSummary()[gone:], points[:len(points)-1])
			full, err := e.db.Queries.GetSessionSummary(e.ctx, db.GetSessionSummaryParams{UserID: e.userID, SessionID: "sess"})
			require.NoError(t, err)
			oneMore := markedUntil(fullSummary()[gone-1:gone], reminders.DayOf(e.at(29), reminders.Location()))[0]
			assert.Greater(t, estimateTokens(oneMore+"\n"+full.Summary), maxSummaryTokens)
		})
	}
}

func TestRollingSummaryIsScopedPerUser(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "shared-session", 0, 20)
	e.summarise("shared-session", e.at(10))

	other, err := e.db.Queries.CreateUser(e.ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.db.Pool, other.ID) })

	// Same session id, different owner: nothing of the first user's summary.
	summary, _ := e.o.summaryAndGap(e.ctx, other.ID, "shared-session", e.at(10), time.Time{})
	e.o.summaryWG.Wait()

	assert.Equal(t, "", summary)
	_, ok := e.stored(t, other.ID, "shared-session")
	assert.False(t, ok)
	assert.Equal(t, 1, e.model.calls(), "the other user has no messages, so there is nothing to summarise")
}

func TestUpsertSessionSummaryNeverMovesTheSummaryBack(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 3)
	newer, older := e.messageID(t, "sess", 2), e.messageID(t, "sess", 0)

	save := func(text string, id uuid.UUID, at time.Time) {
		require.NoError(t, e.db.Queries.UpsertSessionSummary(e.ctx, db.UpsertSessionSummaryParams{
			UserID: e.userID, SessionID: "sess", Summary: text, CoveredUntilMessageID: id, CoveredUntilAt: at,
		}))
	}
	save("новo", newer, e.at(2))
	save("старо", older, e.at(0)) // a pass that finished late

	row, _ := e.stored(t, e.userID, "sess")
	assert.Equal(t, "новo", row.Summary)
	assert.Equal(t, newer, row.CoveredUntilMessageID)
	requireSameInstant(t, e.at(2), row.CoveredUntilAt, "position")
}

// TestChatTurnSummarisesTheOldMessagesAndUsesThemNextTurn walks the real path:
// 39 messages in the database, a chat turn makes the 40th, the prompt reads the
// newest ten, and the first thirty end up in the summary - which the next turn's
// system prompt contains.
func TestChatTurnSummarisesTheOldMessagesAndUsesThemNextTurn(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 39)

	_, err := e.o.ProcessChat(e.ctx, e.userID, ChatRequest{SessionID: "sess", Content: "Първи въпрос след дълъг разговор"})
	require.NoError(t, err)
	e.o.summaryWG.Wait()

	require.Equal(t, 1, e.model.calls())
	row, ok := e.stored(t, e.userID, "sess")
	require.True(t, ok)
	requireSameInstant(t, e.at(29), row.CoveredUntilAt, "the first thirty messages are covered")

	_, err = e.o.ProcessChat(e.ctx, e.userID, ChatRequest{SessionID: "sess", Content: "Втори въпрос"})
	require.NoError(t, err)
	e.o.summaryWG.Wait()

	requests := e.model.MockLLM.Requests
	require.Len(t, requests, 2)
	assert.NotContains(t, requests[0].Messages[0].Content, "резюме-текст", "the first turn had no summary yet")
	assert.Contains(t, requests[1].Messages[0].Content, "резюме-текст", "the second turn has it in the system prompt")
	assert.True(t, strings.Contains(requests[1].Messages[0].Content, "Обобщение на предишни съобщения"))
	assert.Contains(t, requests[1].Messages[0].Content, ", вчера) резюме-текст", "with how long ago it was said (summary_days.go)")
}

// A summary of what was said before the last reset of the relationship is put aside, with the messages themselves.
func TestTheSummaryBeginsAnewAfterAReset(t *testing.T) {
	e := newSummaryEnv(t)
	e.addMessages(t, e.userID, "sess", 0, 4)
	_, err := e.db.SqlDB.ExecContext(e.ctx, `INSERT INTO session_summaries (user_id, session_id, summary, covered_until_message_id, covered_until_at)
		SELECT user_id, session_id, '- старо', id, created_at FROM messages WHERE user_id = $1 AND created_at = $2`, e.userID, e.at(0))
	require.NoError(t, err)

	summary, gap := e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(9), e.at(2).Add(time.Millisecond))
	assert.Empty(t, summary)
	require.Len(t, gap, 1)
	assert.Contains(t, gap[0].Content, "[#3]")

	summary, gap = e.o.summaryAndGap(e.ctx, e.userID, "sess", e.at(9), time.Time{})
	assert.Equal(t, "- старо", summary)
	assert.Len(t, gap, 3)
}
