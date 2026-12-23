package jobs

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"
	"github.com/sqlc-dev/pqtype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/llm"
)

// ---------------------------------------------------------------- the code's own rules (no database)

func TestADiaryEntryIsReadFromItsTwoLines(t *testing.T) {
	for name, tc := range map[string]struct{ text, event, lesson string }{
		"plain": {"Случка: Сбърках рода и написах „ние двете“.\nИзвод за мен: Ще внимавам за рода му.",
			"Сбърках рода и написах „ние двете“.", "Ще внимавам за рода му."},
		"labels in bold, a blank line, a third line": {"**Случка:** Подредих сметките.\n\n**Извод за мен:** Да запазя този ред.\nОще нещо.",
			"Подредих сметките.", "Да запазя този ред."},
		"an event on two lines": {"Случка: Направих анализ\nна кода.\nИзвод за мен: Да чета по-внимателно.",
			"Направих анализ на кода.", "Да чета по-внимателно."},
	} {
		t.Run(name, func(t *testing.T) {
			event, lesson, ok := parseDiaryEntry(tc.text)
			require.True(t, ok)
			assert.Equal(t, tc.event, event)
			assert.Equal(t, tc.lesson, lesson)
		})
	}
	for _, text := range []string{"НИЩО", "Случка: само случка.", "Извод за мен: само извод.", ""} {
		_, _, ok := parseDiaryEntry(text)
		assert.False(t, ok, text)
	}
}

func TestTheJudgeWordIsTheKindOfTheMoment(t *testing.T) {
	assert.Equal(t, diaryKindPraise, diaryKind("ПОХВАЛА"))
	assert.Equal(t, diaryKindPraise, diaryKind("Похвала."))
	assert.Equal(t, diaryKindCorrection, diaryKind("ПОПРАВКА"))
	assert.Equal(t, "", diaryKind("НЕ"))
	assert.Equal(t, "", diaryKind(""))
	assert.Equal(t, "", diaryKind("не знам"))
}

func TestOnlyACheckThatSaysNoLetsTheEntryIn(t *testing.T) {
	assert.True(t, diaryCheckPassed("НЕ"))
	assert.True(t, diaryCheckPassed("Не."))
	assert.False(t, diaryCheckPassed("ДА"))
	assert.False(t, diaryCheckPassed("Да, казва обратното"))
	assert.False(t, diaryCheckPassed(""), "an answer the code cannot read keeps the entry out")
	assert.False(t, diaryCheckPassed("Изводът е верен"))
}

func TestAnEntryThatBreaksARuleOfTheCodeIsNotStored(t *testing.T) {
	good := "Сбърках рода на думите си."
	lesson := "Ще внимавам за рода му."
	assert.Equal(t, "", diaryEntryProblem(good, lesson))
	assert.Equal(t, "length", diaryEntryProblem("Кратко.", lesson))
	assert.Equal(t, "length", diaryEntryProblem(good, "Кратко."))
	assert.Equal(t, "length", diaryEntryProblem(strings.Repeat("а", diaryEventRunes+1), lesson))
	assert.Equal(t, "length", diaryEntryProblem(good, strings.Repeat("а", diaryLessonRunes+1)))
	assert.Equal(t, "digits", diaryEntryProblem("Записах сметка за 120 лева.", lesson))
	assert.Equal(t, "digits", diaryEntryProblem(good, "Да проверя датата 5.12."))
	assert.Equal(t, "address", diaryEntryProblem("Прочетох https://example.org за него.", lesson))
	assert.Equal(t, "address", diaryEntryProblem(good, "Да пиша на ivan@example.org."))
	assert.Equal(t, "third person", diaryEntryProblem("Лили сбърка рода на думите.", lesson))
	// The bounds are counted in letters, not bytes: 400 Cyrillic letters are 800 bytes.
	assert.Equal(t, "", diaryEntryProblem(strings.Repeat("я", diaryEventRunes), lesson))
}

func TestTheSameLessonIsNotWrittenTwice(t *testing.T) {
	recent := []string{"Трябва да внимавам за рода на думите си."}
	assert.True(t, isRepeatLesson("Трябва да внимавам за рода на думите си!", recent))
	assert.True(t, isRepeatLesson("трябва да внимавам за рода на думите си", recent))
	assert.False(t, isRepeatLesson("Да пиша по-подробно, когато той пита за книгите.", recent))
	// Two lessons that begin alike are two lessons.
	assert.False(t, isRepeatLesson("Трябва да внимавам за дължината на отговорите си.", recent))
	assert.False(t, isRepeatLesson("Трябва да внимавам.", nil))
}

func TestAReplyThatReadAnOutsideSourceIsNotRead(t *testing.T) {
	for _, log := range []string{
		`web_search "новини": results read (3.1 KB)`,
		"web_fetch example.org/a: page read (9.0 KB)",
		`search_documents "стоицизъм": 4 passages` + "\n" + `read_file "бележки.txt": read`,
		`read_attachment "сметка.pdf": read`,
		"save_page: saved",
		"add_to_library: added",
	} {
		assert.True(t, readOutside(log), log)
	}
	for _, log := range []string{"", `search_documents "стоицизъм": 4 passages`, `search_memories "чай": 2 memories`, "web_searcher: nothing"} {
		assert.False(t, readOutside(log), log)
	}
}

func TestOnlyAShortAnswerToAReplyOfHersIsAMoment(t *testing.T) {
	row := func(content, beforeRole, before, toolLog string) db.GetDiaryPendingRow {
		return db.GetDiaryPendingRow{Content: content, BeforeRole: beforeRole, BeforeContent: before, BeforeToolLog: toolLog}
	}
	assert.Equal(t, "", diarySkipReason(row("браво", "assistant", "Ето отговора.", "")))
	assert.Equal(t, "empty", diarySkipReason(row("  ", "assistant", "Ето.", "")))
	assert.Equal(t, "no reply of hers before it", diarySkipReason(row("браво", "user", "още нещо", "")))
	assert.Equal(t, "no reply of hers before it", diarySkipReason(row("браво", "", "", "")))
	assert.Equal(t, "too long to be a reaction", diarySkipReason(row(strings.Repeat("я", diaryMaxMessageRunes+1), "assistant", "Ето.", "")))
	assert.Equal(t, "her reply read an outside source", diarySkipReason(row("браво", "assistant", "Ето.", "web_fetch a.org: page read (2.0 KB)")))
	assert.Equal(t, "a request to forget", diarySkipReason(row("Забрави, че обичам кафе", "assistant", "Добре.", "")))
}

func TestALongReplyIsReadByItsStartAndItsEnd(t *testing.T) {
	short := strings.Repeat("я", diaryReplyHead+diaryReplyTail)
	assert.Equal(t, short, diaryReply(short))
	long := "НАЧАЛО" + strings.Repeat("я", 3000) + "КРАЙ"
	got := diaryReply(long)
	assert.True(t, strings.HasPrefix(got, "НАЧАЛО"))
	assert.True(t, strings.HasSuffix(got, "КРАЙ"))
	assert.Contains(t, got, " […] ")
	assert.Equal(t, diaryReplyHead+diaryReplyTail+len([]rune(" […] ")), len([]rune(got)))
}

func TestThePromptsNameThePersonAndKeepHisWordsAsTheyAre(t *testing.T) {
	named := newDiaryPerson("Ивайло").fill(diaryWriterPrompt, "Отговорът ѝ", "Думите му {msg} {obj}", "")
	assert.Contains(t, named, "разговорите с Ивайло")
	assert.Contains(t, named, "Него наричай Ивайло.")
	assert.Contains(t, named, "Думите му {msg} {obj}", "a placeholder inside his message must stay as he wrote it")
	assert.NotContains(t, named, "{name_rule}")

	unnamed := newDiaryPerson("").fill(diaryJudgePrompt, "Отговорът ѝ", "браво", "")
	assert.Contains(t, unnamed, "съобщение на човека")
	assert.Contains(t, unnamed, "съобщение човекът ОЦЕНЯВА")
	assert.NotContains(t, newDiaryPerson("").fill(diaryWriterPrompt, "", "", ""), "Него наричай")

	check := newDiaryPerson("Ивайло").fill(diaryCheckPrompt, "", "защо обобщаваш", "Да обобщавам.")
	assert.Contains(t, check, "Думите на Ивайло:\n<<<\nзащо обобщаваш\n>>>")
	assert.Contains(t, check, "Изводът на Лили:\n<<<\nДа обобщавам.\n>>>")
	for _, p := range []string{named, unnamed, check} {
		assert.NotRegexp(t, `\{(subj|obj|reply|msg|lesson|name_rule)\}`, strings.ReplaceAll(p, "Думите му {msg} {obj}", ""))
	}
}

// ---------------------------------------------------------------- the job (test database)

// diaryLLM answers the four prompts of the job and remembers them. The rude judge goes through
// ChatWithJSONSchema and is kept apart (rudes), so requests holds the three plain calls.
type diaryLLM struct {
	mu                    sync.Mutex
	judge, writer, check  func(prompt string) (string, error)
	rude                  func(input string) (string, error)
	judged, wrote, checks []string
	rudes                 []openai.ChatCompletionRequest
	requests              []openai.ChatCompletionRequest
}

func (m *diaryLLM) Chat(ctx context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	if !llm.IsBackground(ctx) {
		return openai.ChatCompletionResponse{}, errors.New("the diary job must be background work")
	}
	prompt := req.Messages[len(req.Messages)-1].Content
	m.mu.Lock()
	m.requests = append(m.requests, req)
	var answer func(string) (string, error)
	switch {
	case strings.Contains(prompt, "Реши дали с това съобщение"):
		m.judged = append(m.judged, prompt)
		answer = m.judge
	case strings.Contains(prompt, "Водиш си личен дневник"):
		m.wrote = append(m.wrote, prompt)
		answer = m.writer
	case strings.Contains(prompt, "Изводът казва ли ОБРАТНОТО"):
		m.checks = append(m.checks, prompt)
		answer = m.check
	}
	m.mu.Unlock()
	if answer == nil {
		return openai.ChatCompletionResponse{}, errors.New("an unknown prompt")
	}
	content, err := answer(prompt)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: content}}}}, nil
}

func (m *diaryLLM) ChatStream(context.Context, openai.ChatCompletionRequest) (llm.Stream, error) {
	return nil, errors.New("not used")
}

func (m *diaryLLM) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	if !llm.IsBackground(ctx) {
		return openai.ChatCompletionResponse{}, errors.New("the diary job must be background work")
	}
	if len(req.Messages) != 2 || req.Messages[0].Content != diaryRudePrompt {
		return openai.ChatCompletionResponse{}, errors.New("an unknown prompt")
	}
	m.mu.Lock()
	m.rudes = append(m.rudes, req)
	m.mu.Unlock()
	content, err := m.rude(req.Messages[1].Content)
	if err != nil {
		return openai.ChatCompletionResponse{}, err
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: content}}}}, nil
}

func says(answer string) func(string) (string, error) {
	return func(string) (string, error) { return answer, nil }
}

const goodEntry = "Случка: Подредих сметките по дати и той каза, че е перфектно.\nИзвод за мен: Да запазя този ясен ред при сметките."

type diaryEnv struct {
	t        *testing.T
	ctx      context.Context
	database *db.Database
	llm      *diaryLLM
	worker   *DiaryWorker
	start    time.Time // the messages are a second apart from here
	written  int
}

// newDiaryEnv: a praise, a good entry, a check that passes; the clock an hour ahead (every
// conversation is quiet).
func newDiaryEnv(t *testing.T) *diaryEnv {
	t.Helper()
	ctx := context.Background()
	database, err := db.Connect(ctx, dbtest.ConnString(t))
	require.NoError(t, err)
	t.Cleanup(database.Close)
	m := &diaryLLM{judge: says("ПОХВАЛА"), writer: says(goodEntry), check: says("НЕ"), rude: says(`{"hurt": false}`)}
	w := NewDiaryWorker(database, m)
	w.now = func() time.Time { return time.Now().Add(time.Hour) }
	return &diaryEnv{t: t, ctx: ctx, database: database, llm: m, worker: w, start: time.Now().Add(-time.Minute)}
}

func (e *diaryEnv) user() uuid.UUID {
	e.t.Helper()
	u, err := e.database.Queries.CreateUser(e.ctx)
	require.NoError(e.t, err)
	e.t.Cleanup(func() { dbtest.DeleteUser(e.t, e.database.Pool, u.ID) })
	return u.ID
}

func (e *diaryEnv) message(user uuid.UUID, session, role, content, toolLog string) uuid.UUID {
	e.t.Helper()
	m, err := e.database.Queries.CreateMessage(e.ctx, db.CreateMessageParams{
		UserID: user, SessionID: session, Role: role, Content: content,
		ToolLog: sql.NullString{String: toolLog, Valid: toolLog != ""},
	})
	require.NoError(e.t, err)
	// The job finds the reply before a message by their times, and messages written one right after another
	// have times only the clock of the database keeps apart: once the reply was not found (2026-12-23).
	e.written++
	_, err = e.database.Pool.Exec(e.ctx, "UPDATE messages SET created_at = $2 WHERE id = $1", m.ID, e.start.Add(time.Duration(e.written)*time.Second))
	require.NoError(e.t, err)
	return m.ID
}

func (e *diaryEnv) run() {
	e.t.Helper()
	require.NoError(e.t, e.worker.Work(e.ctx, &river.Job[DiaryArgs]{}))
}

func (e *diaryEnv) entries(user uuid.UUID) []db.LiliDiary {
	e.t.Helper()
	rows, err := e.database.Queries.ListDiaryEntries(e.ctx, db.ListDiaryEntriesParams{UserID: user, MaxRows: 100})
	require.NoError(e.t, err)
	return rows
}

func (e *diaryEnv) checked(user, id uuid.UUID) bool {
	e.t.Helper()
	var v bool
	require.NoError(e.t, e.database.Pool.QueryRow(e.ctx, "SELECT diary_checked FROM messages WHERE id = $1 AND user_id = $2", id, user).Scan(&v))
	return v
}

func TestAPraiseInAQuietConversationBecomesAnEntryWithHisWords(t *testing.T) {
	e := newDiaryEnv(t)
	user := e.user()
	e.message(user, "s1", "user", "Подреди ми сметките", "")
	e.message(user, "s1", "assistant", "Ето сметките, подредени по дати.", "")
	praise := e.message(user, "s1", "user", "  Перфектно,   браво!  ", "")

	e.run()

	got := e.entries(user)
	require.Len(t, got, 1)
	assert.Equal(t, diaryKindPraise, got[0].Kind)
	assert.Equal(t, "Перфектно, браво!", got[0].HisWords, "his words as he wrote them, on one line")
	assert.Equal(t, "Подредих сметките по дати и той каза, че е перфектно.", got[0].Event)
	assert.Equal(t, "Да запазя този ясен ред при сметките.", got[0].Lesson)
	assert.Equal(t, praise, got[0].MessageID)
	assert.Equal(t, "s1", got[0].SessionID)
	assert.True(t, e.checked(user, praise))

	// The judge and the writer read her reply and his words; the check reads his words and the lesson.
	require.Len(t, e.llm.judged, 1)
	assert.Contains(t, e.llm.judged[0], "Ето сметките, подредени по дати.")
	assert.Contains(t, e.llm.judged[0], "Перфектно,   браво!")
	require.Len(t, e.llm.wrote, 1)
	assert.Contains(t, e.llm.wrote[0], "Ето сметките, подредени по дати.")
	require.Len(t, e.llm.checks, 1)
	assert.Contains(t, e.llm.checks[0], "Перфектно,   браво!")
	assert.Contains(t, e.llm.checks[0], "Да запазя този ясен ред при сметките.")
	assert.NotContains(t, e.llm.checks[0], "Ето сметките", "the check reads his words, not her reply (measured so)")
	// The first message has no reply of hers before it: read without a call.
	for _, req := range e.llm.requests {
		assert.Equal(t, map[string]any{"enable_thinking": false}, req.ChatTemplateKwargs)
		assert.NotZero(t, req.Temperature, "a zero temperature would be left out of the request")
	}

	// A second run reads nothing again.
	e.run()
	assert.Len(t, e.llm.judged, 1)
	assert.Len(t, e.entries(user), 1)
}

func TestTheNameOfThePersonIsInThePrompts(t *testing.T) {
	e := newDiaryEnv(t)
	user := e.user()
	vec := make([]float32, config.VectorDimension)
	vec[0] = 1
	_, err := e.database.Queries.CreateMemory(e.ctx, db.CreateMemoryParams{
		UserID: user, Content: "Името му е Петър", Status: "active", Embedding: pgvector.NewVector(vec),
		EmbeddingModel: config.DefaultEmbedModel, Importance: 5, ContentHash: db.GenerateHash("Името му е Петър"),
		Metadata: pqtype.NullRawMessage{RawMessage: []byte(`{"fact_key": "name", "value": "Петър"}`), Valid: true},
	})
	require.NoError(t, err)
	e.message(user, "s1", "assistant", "Ето.", "")
	e.message(user, "s1", "user", "браво", "")

	e.run()

	require.Len(t, e.llm.wrote, 1)
	assert.Contains(t, e.llm.wrote[0], "разговорите с Петър")
	assert.Contains(t, e.llm.wrote[0], "Него наричай Петър.")
}

func TestAConversationThatGoesOnIsReadWhenItIsQuiet(t *testing.T) {
	e := newDiaryEnv(t)
	e.worker.now = time.Now
	user := e.user()
	e.message(user, "s1", "assistant", "Ето отговора.", "")
	praise := e.message(user, "s1", "user", "браво", "")

	e.run()
	assert.Empty(t, e.llm.judged, "the conversation is not quiet yet")
	assert.False(t, e.checked(user, praise))

	e.worker.now = func() time.Time { return time.Now().Add(diaryQuiet + time.Minute) }
	e.run()
	assert.Len(t, e.llm.judged, 1)
	assert.Len(t, e.entries(user), 1)
}

func TestNothingIsStoredWhenAStepSaysNo(t *testing.T) {
	for name, tc := range map[string]struct {
		judge, writer, check string
		calls                int
	}{
		"not a moment":                    {"НЕ", goodEntry, "НЕ", 1},
		"the writer finds nothing":        {"ПОПРАВКА", "НИЩО", "НЕ", 2},
		"an entry with an amount":         {"ПОХВАЛА", "Случка: Записах сметката от 120 лева.\nИзвод за мен: Да записвам сметките точно.", "НЕ", 2},
		"an entry about herself as Лили":  {"ПОХВАЛА", "Случка: Лили подреди сметките добре.\nИзвод за мен: Да подреждам сметките така.", "НЕ", 2},
		"the check: the opposite":         {"ПОПРАВКА", goodEntry, "ДА", 3},
		"the check: an unreadable answer": {"ПОПРАВКА", goodEntry, "", 3},
	} {
		t.Run(name, func(t *testing.T) {
			e := newDiaryEnv(t)
			e.llm.judge, e.llm.writer, e.llm.check = says(tc.judge), says(tc.writer), says(tc.check)
			user := e.user()
			e.message(user, "s1", "assistant", "Ето.", "")
			msg := e.message(user, "s1", "user", "защо не изкарваш цялата информация", "")

			e.run()

			assert.Empty(t, e.entries(user))
			assert.True(t, e.checked(user, msg), "the message is read and not given to the model again")
			assert.Equal(t, tc.calls, len(e.llm.requests))
		})
	}
}

func TestACorrectionIsStoredAsOne(t *testing.T) {
	e := newDiaryEnv(t)
	e.llm.judge = says("ПОПРАВКА")
	user := e.user()
	e.message(user, "s1", "assistant", "Ние двете ще се справим.", "")
	e.message(user, "s1", "user", "ние двамата, аз съм мъж", "")
	e.run()
	got := e.entries(user)
	require.Len(t, got, 1)
	assert.Equal(t, diaryKindCorrection, got[0].Kind)
}

func TestARudeMessageIsNoLessonEvenAsACorrection(t *testing.T) {
	e := newDiaryEnv(t)
	e.llm.judge = says("ПОПРАВКА")
	e.llm.rude = says(`{"hurt": true}`)
	user := e.user()
	e.message(user, "s1", "assistant", "Срокът е до 15-ти.", "")
	rude := e.message(user, "s1", "user", "Пак сбърка, колко пъти да ти обяснявам", "")

	e.run()

	assert.Empty(t, e.entries(user))
	assert.True(t, e.checked(user, rude), "read once, not given to the model again")
	assert.Empty(t, e.llm.wrote, "no lesson is written from it")
	require.Len(t, e.llm.rudes, 1)
	req := e.llm.rudes[0]
	assert.Equal(t, "Lili's reply:\n<<<\nСрокът е до 15-ти.\n>>>\n\nHis message:\n<<<\nПак сбърка, колко пъти да ти обяснявам\n>>>", req.Messages[1].Content, "her reply and his words, as measured")
	assert.NotZero(t, req.Temperature, "a zero temperature would be left out of the request")
}

func TestOnlyAMomentGoesToTheRudeJudge(t *testing.T) {
	e := newDiaryEnv(t)
	e.llm.judge = says("НЕ")
	user := e.user()
	e.message(user, "s1", "assistant", "Ето.", "")
	e.message(user, "s1", "user", "разкажи ми за Рим", "")
	e.run()
	assert.Empty(t, e.llm.rudes, "a message that rates nothing costs no call to the rude judge")
}

func TestTheRudeJudgeKeepsTheEntryOutWhenItCannotBeRead(t *testing.T) {
	for name, answer := range map[string]string{"not JSON": "може би", "no field": `{"rude": false}`, "empty": ""} {
		t.Run(name, func(t *testing.T) {
			e := newDiaryEnv(t)
			e.llm.rude = says(answer)
			user := e.user()
			e.message(user, "s1", "assistant", "Ето.", "")
			msg := e.message(user, "s1", "user", "браво", "")
			e.run()
			assert.Empty(t, e.entries(user))
			assert.True(t, e.checked(user, msg))
		})
	}
}

func TestAFailedRudeJudgeLeavesTheMessageForTheNextRun(t *testing.T) {
	e := newDiaryEnv(t)
	e.llm.rude = func(string) (string, error) { return "", errors.New("the model is down") }
	user := e.user()
	e.message(user, "s1", "assistant", "Ето.", "")
	msg := e.message(user, "s1", "user", "браво", "")
	e.run()
	assert.False(t, e.checked(user, msg), "read again next time")
	assert.Empty(t, e.llm.wrote)

	e.llm.rude = says(`{"hurt": false}`)
	e.run()
	assert.True(t, e.checked(user, msg))
	assert.Len(t, e.entries(user), 1)
}

func TestTheSameLessonAgainIsNotStored(t *testing.T) {
	e := newDiaryEnv(t)
	user := e.user()
	e.message(user, "s1", "assistant", "Ето сметките.", "")
	e.message(user, "s1", "user", "перфектно", "")
	e.message(user, "s1", "assistant", "Ето и другите.", "")
	again := e.message(user, "s1", "user", "супер, браво", "")

	e.run()

	assert.Len(t, e.entries(user), 1)
	assert.Len(t, e.llm.checks, 2)
	assert.True(t, e.checked(user, again))
}

func TestAFailedModelLeavesTheMessageForTheNextRun(t *testing.T) {
	e := newDiaryEnv(t)
	fail := true
	e.llm.writer = func(string) (string, error) {
		if fail {
			return "", errors.New("the model is down")
		}
		return goodEntry, nil
	}
	user := e.user()
	e.message(user, "s1", "assistant", "Ето.", "")
	msg := e.message(user, "s1", "user", "браво", "")
	e.message(user, "s2", "assistant", "Друго.", "")
	other := e.message(user, "s2", "user", "супер", "")

	e.run()
	assert.Empty(t, e.entries(user))
	assert.False(t, e.checked(user, msg), "read again next time")
	assert.False(t, e.checked(user, other), "the run ends at the first failure")
	assert.Len(t, e.llm.wrote, 1, "a model that is down is not asked again in the same run")

	fail = false
	e.run()
	assert.True(t, e.checked(user, msg))
	assert.True(t, e.checked(user, other))
	assert.Len(t, e.entries(user), 1, "the second has the same lesson (the same writer answer)")
}

func TestMessagesThatAreNoReactionAreReadWithoutTheModel(t *testing.T) {
	e := newDiaryEnv(t)
	user := e.user()
	first := e.message(user, "s1", "user", "здравей", "") // nothing of hers before it
	e.message(user, "s1", "assistant", "Прочетох страницата: ...", "web_fetch example.org/a: page read (9.0 KB)")
	afterWeb := e.message(user, "s1", "user", "браво, точно това", "") // her reply read the web
	second := e.message(user, "s1", "user", "и още нещо", "")          // after his own message

	e.run()

	assert.Empty(t, e.llm.requests)
	for _, id := range []uuid.UUID{first, afterWeb, second} {
		assert.True(t, e.checked(user, id))
	}
}

func TestADeletedConversationIsNotRead(t *testing.T) {
	e := newDiaryEnv(t)
	user := e.user()
	e.message(user, "deleted:s1", "assistant", "Ето.", "")
	msg := e.message(user, "deleted:s1", "user", "браво", "")
	e.message(user, "s2", "assistant", "Друго.", "")
	live := e.message(user, "s2", "user", "супер", "")

	e.run()

	require.Len(t, e.llm.judged, 1, "only the live conversation")
	assert.Contains(t, e.llm.judged[0], "Друго.")
	assert.False(t, e.checked(user, msg), "left to the purge of the memory job")
	assert.True(t, e.checked(user, live))
}

func TestOneRunGivesTheModelAtMostTenMoments(t *testing.T) {
	e := newDiaryEnv(t)
	e.llm.judge = says("НЕ")
	user := e.user()
	for range diaryJudgedPerRun + 2 {
		e.message(user, "s1", "assistant", "Ето.", "")
		e.message(user, "s1", "user", "добре", "")
	}
	e.run()
	assert.Len(t, e.llm.judged, diaryJudgedPerRun)
	e.run()
	assert.Len(t, e.llm.judged, diaryJudgedPerRun+2)
}

func TestTheEntriesOfAnotherPersonAreNotRead(t *testing.T) {
	e := newDiaryEnv(t)
	one, other := e.user(), e.user()
	e.message(one, "s1", "assistant", "Ето.", "")
	e.message(one, "s1", "user", "браво", "")
	e.run()
	assert.Len(t, e.entries(one), 1)
	assert.Empty(t, e.entries(other))
	n, err := e.database.Queries.DeleteDiaryEntry(e.ctx, db.DeleteDiaryEntryParams{ID: e.entries(one)[0].ID, UserID: other})
	require.NoError(t, err)
	assert.Zero(t, n, "another person cannot delete the entry")
	assert.Len(t, e.entries(one), 1)
}
