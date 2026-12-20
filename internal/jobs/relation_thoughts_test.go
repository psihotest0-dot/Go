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
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

func TestTheLevelGoesDownOnlyByTheRule(t *testing.T) {
	d := func(day int) time.Time { return time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC) }
	// marks makes the last days read, the newest first, from the day read back.
	marks := func(last int, kinds string) []relationDayMark {
		out := make([]relationDayMark, len(kinds))
		for i, k := range kinds {
			out[i] = relationDayMark{day: d(last - i), hurt: k == 'h' || k == 'b', warm: k == 'w' || k == 'b'}
		}
		return out
	}
	assert.True(t, relationLower(2, d(1), d(7), marks(7, "hhh....")), "3 hurt, 0 warm, the 7th day")
	assert.True(t, relationLower(3, d(1), d(20), marks(20, "h.h.h.w")), "3 hurt against 1 warm")
	assert.False(t, relationLower(2, d(1), d(7), marks(7, "hh.....")), "2 hurt are not enough")
	assert.False(t, relationLower(2, d(1), d(7), marks(7, "hhhwww.")), "as many warm as hurt")
	assert.False(t, relationLower(2, d(1), d(7), marks(7, "bbb....")), "a day both hurt and warm counts for both")
	assert.False(t, relationLower(2, d(1), d(6), marks(6, "hhhhhh")), "6 days on the level: at most a step a week")
	assert.False(t, relationLower(1, d(1), d(30), marks(30, "hhhhhhh")), "never below 1")
	// Days without messages are not read: the last 7 days read reach back before the level.
	gaps := []relationDayMark{{day: d(19)}, {day: d(16), hurt: true}, {day: d(12), hurt: true}, {day: d(11), hurt: true}, {day: d(10), hurt: true}}
	assert.True(t, relationLower(2, d(10), d(19), gaps), "all on the level")
	assert.False(t, relationLower(2, d(13), d(19), gaps), "the hurt days of the level before do not count again")
	assert.False(t, relationLower(2, d(1), d(30), marks(30, ".......hhhh")), "only the last 7 days read")
}

func TestHerThoughtsAreCleanedLines(t *testing.T) {
	assert.Empty(t, relationThoughtLinesOf(""))
	assert.Empty(t, relationThoughtLinesOf("No thoughts today."))
	assert.Empty(t, relationThoughtLinesOf("(none)"))
	assert.Equal(t, []string{"He trusted me with his worry (about work).", "I like how he laughs at himself."},
		relationThoughtLinesOf("- \"He trusted me with his worry [about work].\"\n\n2. I like how he  laughs at himself.\n3. A third one."))
	long := relationThoughtLinesOf(strings.Repeat("word ", 200))
	require.Len(t, long, 1)
	assert.LessOrEqual(t, len([]rune(long[0])), relationThoughtRunes)
	assert.NotContains(t, cleanNoteText("a [b]\nc"), "[")
	assert.Equal(t, "[Today he was rude to you.]", relationVerdict(true))
	assert.Equal(t, "[Today he was not rude to you.]", relationVerdict(false))
}

// ---------------------------------------------------------------- the job (test database)

// thoughtsLLM answers the reader, the judge, the writer and the picture, and remembers what each got.
type thoughtsLLM struct {
	mu                      sync.Mutex
	signals                 string
	hurt                    bool
	thoughts, picture       string
	failJudge, failWriter   bool
	judged, wrote, pictured []openai.ChatCompletionRequest
}

func (m *thoughtsLLM) ChatStream(context.Context, openai.ChatCompletionRequest) (llm.Stream, error) {
	return nil, errors.New("not used")
}

func answer(s string) openai.ChatCompletionResponse {
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: s}}}}
}

func (m *thoughtsLLM) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, _ interface{}) (openai.ChatCompletionResponse, error) {
	if !llm.IsBackground(ctx) {
		return openai.ChatCompletionResponse{}, errors.New("the days must be background work")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Messages[0].Content != relationHurtPrompt {
		return answer(m.signals), nil
	}
	m.judged = append(m.judged, req)
	if m.failJudge {
		return openai.ChatCompletionResponse{}, errors.New("the model is down")
	}
	if m.hurt {
		return answer(`{"hurt": true}`), nil
	}
	return answer(`{"hurt": false}`), nil
}

func (m *thoughtsLLM) Chat(ctx context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	if !llm.IsBackground(ctx) {
		return openai.ChatCompletionResponse{}, errors.New("the thoughts must be background work")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.HasPrefix(req.Messages[0].Content, "You are Lili. Below") {
		m.pictured = append(m.pictured, req)
		return answer(m.picture), nil
	}
	m.wrote = append(m.wrote, req)
	if m.failWriter {
		return openai.ChatCompletionResponse{}, errors.New("the model is down")
	}
	return answer(m.thoughts), nil
}

type thoughtsEnv struct {
	*relationEnv
	m *thoughtsLLM
}

func newThoughtsEnv(t *testing.T) *thoughtsEnv {
	t.Helper()
	e := newRelationEnv(t)
	m := &thoughtsLLM{signals: signals(false, false, false), thoughts: "He was kind today.\nI worry he sleeps too little.", picture: "I value his honesty."}
	e.worker = NewRelationDaysWorker(e.database, m).WithThoughts(true)
	return &thoughtsEnv{relationEnv: e, m: m}
}

// readDayOf stores a message of the person on the day and runs the job in the night after it.
func (e *thoughtsEnv) readDayOf(u uuid.UUID, day time.Time, text string) {
	e.t.Helper()
	e.message(u, "s", "user", text, day.Add(12*time.Hour))
	e.runAt(day, relationReadHour)
}

func (e *thoughtsEnv) thoughts(u uuid.UUID) []string {
	e.t.Helper()
	rows, err := e.database.Queries.ListLiliThoughts(e.ctx, db.ListLiliThoughtsParams{UserID: u, MaxRows: 100})
	require.NoError(e.t, err)
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Day.Format("02") + " " + r.Text
	}
	return out
}

func (e *thoughtsEnv) hurtDays(u uuid.UUID) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, e.database.Pool.QueryRow(e.ctx, "SELECT count(*) FROM relation_days WHERE user_id = $1 AND hurt", u).Scan(&n))
	return n
}

func (e *thoughtsEnv) reproach(u uuid.UUID, on bool) {
	e.t.Helper()
	require.NoError(e.t, e.database.Queries.SetRelationReproach(e.ctx, db.SetRelationReproachParams{UserID: u, Reproach: on}))
}

// With the switch off (the default): the judge still tells the writer the truth of the day, the
// writer is the kind one, and nothing negative is kept.
func TestHerThoughtsAfterADayWithTheSwitchOff(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	e.m.hurt = true
	e.readDayOf(u, time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc), "Млъкни, глупава си")

	require.Len(t, e.m.judged, 1)
	assert.Equal(t, "- Млъкни, глупава си", e.m.judged[0].Messages[1].Content)
	require.Len(t, e.m.wrote, 1)
	w := e.m.wrote[0]
	assert.Equal(t, relationThoughtsWarm, w.Messages[0].Content)
	assert.Equal(t, "- Млъкни, глупава си\n\n[Today he was rude to you.]", w.Messages[1].Content, "the code's verdict goes to the writer")
	assert.Equal(t, map[string]any{"enable_thinking": false}, w.ChatTemplateKwargs, "with thinking on the answer came back empty")
	assert.ElementsMatch(t, []string{"10 I worry he sleeps too little.", "10 He was kind today."}, e.thoughts(u))
	assert.Equal(t, 0, e.hurtDays(u), "with the switch off no day is kept as hurt")
	assert.Empty(t, e.m.pictured, "2 thoughts are too few for a picture")
}

// With the switch on: the day is kept as hurt and the honest writer may say it hurt.
func TestADayHeHurtHerWithTheSwitchOn(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	e.reproach(u, true)
	e.m.hurt = true
	e.readDayOf(u, time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc), "Млъкни, глупава си")

	require.Len(t, e.m.wrote, 1)
	assert.Equal(t, relationThoughtsHonest, e.m.wrote[0].Messages[0].Content)
	assert.Equal(t, 1, e.hurtDays(u))

	e.m.hurt = false
	e.readDayOf(u, time.Date(2026, 12, 11, 0, 0, 0, 0, e.loc), "Тъжно ми е днес")
	assert.True(t, strings.HasSuffix(e.m.wrote[1].Messages[1].Content, "[Today he was not rude to you.]"))
	assert.Equal(t, 1, e.hurtDays(u), "a sad day is no hurt")
}

// Two runs reading the same day (a run still going when the next one starts): only the run that
// stored the day keeps its thoughts.
func TestADayReadTwiceKeepsItsThoughtsOnce(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc)
	e.message(u, "s", "user", "Здравей", day.Add(12*time.Hour))
	read := daysBack(day.AddDate(0, 0, 1).Add(12*time.Hour), e.loc, 1)
	e.worker.readDay(llm.WithBackground(e.ctx), u, read)
	e.worker.readDay(llm.WithBackground(e.ctx), u, read)
	assert.Len(t, e.m.wrote, 2, "both runs asked")
	assert.Len(t, e.thoughts(u), 2, "the thoughts of one run")
}

// A failed judge leaves the day unread; a failed writer only leaves it without thoughts.
func TestAFailedJudgeOrWriter(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc)
	e.m.failJudge = true
	e.readDayOf(u, day, "Здравей")
	assert.Equal(t, 0, e.days(u), "read again next time")
	assert.Empty(t, e.m.wrote)

	e.m.failJudge, e.m.failWriter = false, true
	e.runAt(day, relationReadHour+1)
	assert.Equal(t, 1, e.days(u))
	assert.Empty(t, e.thoughts(u))
}

// With the thoughts off nothing new is asked: the levels as before.
func TestTheThoughtsOff(t *testing.T) {
	e := newThoughtsEnv(t)
	e.worker.WithThoughts(false)
	u := e.user()
	e.reproach(u, true)
	e.m.hurt = true
	e.readDayOf(u, time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc), "Млъкни")
	assert.Equal(t, 1, e.days(u))
	assert.Empty(t, e.m.judged)
	assert.Empty(t, e.m.wrote)
	assert.Equal(t, 0, e.hurtDays(u))
}

// Her picture: once there are 3 thoughts in two weeks, then once a week, from the thoughts of the
// last 14 days, the oldest first.
func TestHerPictureOfHimOnceAWeek(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	e.m.thoughts = "A thought."
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, e.loc)
	for i := 0; i < 2; i++ {
		e.readDayOf(u, start.AddDate(0, 0, i), "ден")
	}
	assert.Empty(t, e.m.pictured)
	e.readDayOf(u, start.AddDate(0, 0, 2), "ден")
	require.Len(t, e.m.pictured, 1)
	assert.Equal(t, relationPictureWarm, e.m.pictured[0].Messages[0].Content)
	assert.Equal(t, "2026-12-01: A thought.\n2026-12-02: A thought.\n2026-12-03: A thought.", e.m.pictured[0].Messages[1].Content)
	p, err := e.database.Queries.GetLatestLiliPicture(e.ctx, u)
	require.NoError(t, err)
	assert.Equal(t, "I value his honesty.", p.Text)
	assert.Equal(t, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), p.MadeOn)

	for i := 3; i < 9; i++ {
		e.readDayOf(u, start.AddDate(0, 0, i), "ден")
	}
	assert.Len(t, e.m.pictured, 1, "not again within the week")
	e.reproach(u, true)
	e.readDayOf(u, start.AddDate(0, 0, 9), "ден")
	require.Len(t, e.m.pictured, 2, "the 10th, a week after the 3rd")
	assert.Equal(t, relationPictureHonest, e.m.pictured[1].Messages[0].Content, "the switch on: the honest picture")
}

// Three hurt days in a week on level 2, with the switch on: level 1 from the day after. The same
// days with the switch off lower nothing.
func TestHurtDaysLowerTheLevelOnlyWithTheSwitchOn(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := newThoughtsEnv(t)
		u := e.user()
		e.reproach(u, on)
		since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		require.NoError(t, e.database.Queries.EnsureRelationLevel(e.ctx, db.EnsureRelationLevelParams{UserID: u, Since: since}))
		_, err := e.database.Queries.RaiseRelationLevel(e.ctx, db.RaiseRelationLevelParams{UserID: u, FromLevel: 1, Since: since})
		require.NoError(t, err)
		start := time.Date(2026, 12, 1, 0, 0, 0, 0, e.loc)
		for i, hurt := range []bool{true, false, true, false, false, false} {
			e.m.hurt = hurt
			e.readDayOf(u, start.AddDate(0, 0, i), "ден")
		}
		level, _, _ := e.level(u)
		assert.EqualValues(t, 2, level, "2 hurt days in 6")
		e.m.hurt = true
		e.readDayOf(u, start.AddDate(0, 0, 6), "ден")
		level, levelSince, _ := e.level(u)
		if on {
			assert.EqualValues(t, 1, level, "the 3rd hurt day of the week")
			assert.Equal(t, time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), levelSince)
		} else {
			assert.EqualValues(t, 2, level, "the switch off: never down")
		}
	}
}

// After "нулирай връзката" the day before is not read again: he starts on level 1 from today.
func TestAResetIsNotUndoneByTheNextRun(t *testing.T) {
	e := newThoughtsEnv(t)
	u := e.user()
	day := time.Date(2026, 12, 10, 0, 0, 0, 0, e.loc)
	e.readDayOf(u, day, "Прекрасна си")
	require.Equal(t, 1, e.days(u))
	require.NotEmpty(t, e.thoughts(u))

	require.NoError(t, e.database.ResetRelation(e.ctx, u, time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)))
	assert.Equal(t, 0, e.days(u))
	assert.Empty(t, e.thoughts(u))
	_, _, ok := e.level(u)
	assert.False(t, ok)

	e.runAt(day, relationReadHour+2)
	assert.Equal(t, 0, e.days(u), "the 10th is before the reset")
	e.readDayOf(u, day.AddDate(0, 0, 1), "нов ден")
	assert.Equal(t, 1, e.days(u), "the day of the reset is read")
	_, err := e.database.Queries.GetLatestLiliPicture(e.ctx, u)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}
