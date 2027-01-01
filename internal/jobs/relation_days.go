package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// The days of the relationship (P163, the owner on 2026-12-19): Lili's closeness to the person grows
// by itself, slowly, from what the days held - never because
// he says "вече ме обичаш". Once a day, in the night, the local model reads the person's messages of
// the day before (and the days missed while the server was off) and says whether it held a
// compliment to her, something personal he shared, or a warm moment; the code keeps the answer
// (relation_days) and raises the level one step when he has been on it for relationMinDays days and
// relationMinWarm of them were warm. A pause never lowers it; only days he hurt her do, and only
// while the person's switch of the reproaches is on (relation_thoughts.go, 2026-12-20). The level is
// used by agent/relation_level.go: a note next to the message.
//
// With the characters of the levels (2027-01-01) she decides on the step up herself: relation_closer.go.
//
// His words never leave the machine: the local model reads them in the background slot.

const (
	// relationInterval is how often the job looks whether the day before has been read.
	relationInterval = 30 * time.Minute
	// relationReadHour: the day before is read from this hour of the night on (the person's clock).
	relationReadHour = 4
	// relationCatchUpDays: a day missed while the server was off is read up to this many days back.
	relationCatchUpDays = 7
	// relationMinDays and relationMinWarm are the rule of a step up (the owner's decision).
	relationMinDays = 7
	relationMinWarm = 4
	// relationTopLevel is the highest level this rule gives; the fourth is hers to give (relation_closer.go).
	relationTopLevel = 3
	// relationMaxMessages, relationMaxMessageRunes, relationMessageRunes and relationDayRunes bound what
	// the model reads: a longer message (a pasted text) is no talk with her.
	relationMaxMessages     = 120
	relationMaxMessageRunes = 1200
	relationMessageRunes    = 300
	relationDayRunes        = 9000
	relationCallTimeout     = 3 * time.Minute
	// relationZone is the person's clock: reminders.Zone (that package imports this one).
	relationZone = "Europe/Berlin"
)

// Results of a day, the labels of the metric relation_days_total.
const (
	relationWarm   = "warm"
	relationCool   = "cool"
	relationFailed = "failed"
	relationRaised = "raised"
)

func init() {
	for _, e := range []string{relationWarm, relationCool, relationFailed, relationRaised} {
		metrics.RelationDays.WithLabelValues(e)
	}
}

// RelationDaysArgs is the periodic job of the days (only while RELATION_LEVELS_ENABLED is on).
type RelationDaysArgs struct{}

func (RelationDaysArgs) Kind() string { return "relation_days" }

// RelationDaysWorker reads the days of the relationship.
type RelationDaysWorker struct {
	river.WorkerDefaults[RelationDaysArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
	// now is the clock; nil is time.Now.
	now func() time.Time
	// thoughts: her thoughts about him, the picture and the reproaches (relation_thoughts.go).
	thoughts bool
	// characters: she raises the level herself (relation_closer.go).
	characters bool
}

func NewRelationDaysWorker(dbClient *db.Database, llmClient llm.LLMClient) *RelationDaysWorker {
	return &RelationDaysWorker{dbClient: dbClient, llmClient: llmClient}
}

func (w *RelationDaysWorker) clock() time.Time {
	if w.now != nil {
		return w.now()
	}
	return time.Now()
}

func (w *RelationDaysWorker) Timeout(*river.Job[RelationDaysArgs]) time.Duration {
	return 20 * time.Minute
}

// relationDaysJob is the periodic job, registered only while RELATION_LEVELS_ENABLED is on.
func relationDaysJob() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(relationInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return RelationDaysArgs{}, &river.InsertOpts{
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

// relationDay is a day of the calendar on the person's clock: its date (as DATE is stored: midnight
// UTC) and the instants it starts and ends.
type relationDay struct {
	date        time.Time
	from, until time.Time
}

// daysBack is the day n days before the day of now, on the person's clock.
func daysBack(now time.Time, loc *time.Location, n int) relationDay {
	y, m, d := now.In(loc).AddDate(0, 0, -n).Date()
	from := time.Date(y, m, d, 0, 0, 0, 0, loc)
	return relationDay{
		date:  time.Date(y, m, d, 0, 0, 0, 0, time.UTC),
		from:  from,
		until: from.AddDate(0, 0, 1),
	}
}

// Work reads the days not read yet, the oldest first: the day before (from relationReadHour on, when
// the talk is over) and, when the server was off, the days it missed - up to relationCatchUpDays back
// and never a day before the person's first day read, so that turning the levels on starts at level 1
// and does not read the weeks before it (the owner's choice, 2026-12-19).
func (w *RelationDaysWorker) Work(ctx context.Context, _ *river.Job[RelationDaysArgs]) error {
	ctx = llm.WithBackground(ctx)
	loc, err := time.LoadLocation(relationZone)
	if err != nil {
		return fmt.Errorf("relation days: the zone %s: %w", relationZone, err)
	}
	now := w.clock()
	newest := 1
	if now.In(loc).Hour() < relationReadHour {
		newest = 2 // the day before is read in the night, when the talk is over
	}
	for back := relationCatchUpDays; back >= newest; back-- {
		day := daysBack(now, loc, back)
		users, err := w.dbClient.Queries.GetUsersWithRelationDayPending(ctx, db.GetUsersWithRelationDayPendingParams{
			From:  sql.NullTime{Time: day.from, Valid: true},
			Until: sql.NullTime{Time: day.until, Valid: true},
			Day:   day.date,
		})
		if err != nil {
			return fmt.Errorf("relation days: the users with a day to read: %w", err)
		}
		for _, userID := range users {
			if ctx.Err() != nil {
				return nil
			}
			if back > 1 && !w.startedBefore(ctx, userID, day) {
				continue
			}
			w.readDay(ctx, userID, day)
		}
	}
	return nil
}

// startedBefore tells whether the person's first day read is before day: only then is a missed day
// caught up. A person with no day read yet starts with the day before.
func (w *RelationDaysWorker) startedBefore(ctx context.Context, userID uuid.UUID, day relationDay) bool {
	first, err := w.dbClient.Queries.GetFirstRelationDay(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		slog.Error("relation days: could not read the first day; no catching up", "user_id", userID, "error", err)
		return false
	}
	return first.Before(day.date)
}

// relationSignals is what the local model found in a day.
type relationSignals struct {
	Compliment bool `json:"compliment"`
	Personal   bool `json:"personal"`
	Warm       bool `json:"warm"`
}

func (s relationSignals) any() bool { return s.Compliment || s.Personal || s.Warm }

// readDay reads one day of one person, keeps what it held and raises the level when its time has
// come. A failed call to the model leaves the day unread: the next run tries it again.
func (w *RelationDaysWorker) readDay(ctx context.Context, userID uuid.UUID, day relationDay) {
	msgs, err := w.dbClient.Queries.GetRelationDayMessages(ctx, db.GetRelationDayMessagesParams{
		UserID:  userID,
		From:    sql.NullTime{Time: day.from, Valid: true},
		Until:   sql.NullTime{Time: day.until, Valid: true},
		MaxRows: relationMaxMessages,
	})
	if err != nil {
		slog.Error("relation days: could not read the messages of the day", "user_id", userID, "error", err)
		return
	}
	text := relationDayText(msgs)
	var signals relationSignals
	var hurt, honest bool
	var thoughts []string
	var closer closerDay
	if text != "" {
		signals, err = w.ask(ctx, text)
		if err == nil && w.thoughts {
			hurt, honest, thoughts, err = w.relationThoughtsOfDay(ctx, userID, text)
		}
		if err == nil {
			closer, err = w.closerOfDay(ctx, userID, text, msgs)
		}
		if err != nil {
			metrics.RelationDays.WithLabelValues(relationFailed).Inc()
			slog.Warn("relation days: the model failed; the day is read again next time", "user_id", userID, "error", err)
			return
		}
	}
	if hurt {
		closer = closerDay{}
	}
	// The first day read starts the person on level 1.
	if err := w.dbClient.Queries.EnsureRelationLevel(ctx, db.EnsureRelationLevelParams{UserID: userID, Since: day.date}); err != nil {
		slog.Error("relation days: could not start the level", "user_id", userID, "error", err)
		return
	}
	stored, err := w.dbClient.Queries.CreateRelationDay(ctx, db.CreateRelationDayParams{
		UserID:     userID,
		Day:        day.date,
		Messages:   int32(len(msgs)),
		Compliment: signals.Compliment,
		Personal:   signals.Personal,
		WarmMoment: signals.Warm,
		Hurt:       hurt,

		Closer: closer.Closer, CloserWords: closer.Words, CloserWhy: closer.Why,
	})
	if err != nil {
		slog.Error("relation days: could not store the day", "user_id", userID, "error", err)
		return
	}
	if signals.any() {
		metrics.RelationDays.WithLabelValues(relationWarm).Inc()
	} else {
		metrics.RelationDays.WithLabelValues(relationCool).Inc()
	}
	if hurt {
		metrics.RelationDays.WithLabelValues(relationHurt).Inc()
	}
	if closer.Closer {
		metrics.RelationDays.WithLabelValues(relationCloser).Inc()
	}
	slog.Info("relation days: day read", "user_id", userID, "day", day.date.Format(time.DateOnly), "messages", len(msgs),
		"compliment", signals.Compliment, "personal", signals.Personal, "warm", signals.Warm, "hurt", hurt, "closer", closer.Closer, "thoughts", len(thoughts))
	// Only the run that stored the day keeps its thoughts: another run of the same day keeps none twice.
	if stored == 1 && w.thoughts {
		w.keepThoughts(ctx, userID, day, thoughts)
		w.maybePicture(ctx, userID, day, honest)
	}
	if honest && w.maybeLower(ctx, userID, day) {
		return
	}
	w.maybeRaise(ctx, userID, day, closer.Closer)
}

// maybeRaise raises the level one step when the rule says so.
func (w *RelationDaysWorker) maybeRaise(ctx context.Context, userID uuid.UUID, day relationDay, closer bool) {
	level, err := w.dbClient.Queries.GetRelationLevel(ctx, userID)
	if err != nil {
		slog.Error("relation days: could not read the level", "user_id", userID, "error", err)
		return
	}
	warm, err := w.dbClient.Queries.CountWarmRelationDays(ctx, db.CountWarmRelationDaysParams{UserID: userID, Day: level.Since})
	if err != nil {
		slog.Error("relation days: could not count the warm days", "user_id", userID, "error", err)
		return
	}
	raise := relationRaise(int(level.Level), level.Since, day.date, warm)
	if w.characters {
		evenings, err := w.countCloser(ctx, userID, level.Since)
		if err != nil {
			slog.Error("relation days: could not count the evenings that brought him closer", "user_id", userID, "error", err)
			return
		}
		raise = closerRaise(int(level.Level), level.Since, day.date, closer, evenings)
	}
	if !raise {
		return
	}
	// The new level starts the day after the day read: the day of now.
	n, err := w.dbClient.Queries.RaiseRelationLevel(ctx, db.RaiseRelationLevelParams{
		UserID: userID, FromLevel: level.Level, Since: day.date.AddDate(0, 0, 1),
	})
	if err != nil {
		slog.Error("relation days: could not raise the level", "user_id", userID, "error", err)
		return
	}
	if n == 1 {
		metrics.RelationDays.WithLabelValues(relationRaised).Inc()
		slog.Info("relation days: the level went up one step", "user_id", userID, "level", level.Level+1, "warm_days", warm)
	}
}

// relationRaise is the rule of a step up: below the top, at least relationMinDays days on the level
// up to the day read (both counted), and at least relationMinWarm warm days among them.
func relationRaise(level int, since, day time.Time, warm int64) bool {
	days := int(day.Sub(since).Hours()/24) + 1
	return level < relationTopLevel && days >= relationMinDays && warm >= relationMinWarm
}

// relationDayText is the person's messages of a day as the model reads them, one a line; a long one
// (a pasted text) is left out, the others cut. "" when nothing is left.
func relationDayText(msgs []string) string {
	var lines []string
	for _, m := range msgs {
		m = strings.Join(strings.Fields(m), " ")
		if m == "" || utf8.RuneCountInString(m) > relationMaxMessageRunes {
			continue
		}
		lines = append(lines, "- "+textutil.Fit(m, relationMessageRunes))
	}
	if len(lines) == 0 {
		return ""
	}
	return textutil.Fit(strings.Join(lines, "\n"), relationDayRunes)
}

// relationPrompt asks the local model what the day held.
const relationPrompt = `You read all the messages one man wrote during one day to Lili, a woman who is his close friend. Her replies are not shown. Decide three things about the day:
- compliment: he said something kind about HER - praised her or her answers warmly, called her lovely, beautiful, golden, dear, said she matters to him or that he likes her. A plain thanks for a done task ("благодаря", "супер", "ок") is not.
- personal: he shared something personal of his own - how he feels, his mood, his health, a worry, a hope, a memory, his loneliness, his day at home or at work. Only asking for information, a search, a task or a file is not.
- warm: there was a warm, tender or playful moment between them - an affectionate greeting or name for her, flirting, a joke shared with her, saying he enjoyed the talk or looks forward to the next.
Answer with the JSON only.`

func relationSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"compliment": map[string]any{"type": "boolean"},
			"personal":   map[string]any{"type": "boolean"},
			"warm":       map[string]any{"type": "boolean"},
		},
		"required":             []string{"compliment", "personal", "warm"},
		"additionalProperties": false,
	})
	return raw
}

// ask asks the local model what the day held.
func (w *RelationDaysWorker) ask(ctx context.Context, dayText string) (relationSignals, error) {
	resp, err := w.llmClient.ChatWithJSONSchema(llm.WithCallTimeout(ctx, relationCallTimeout), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: relationPrompt},
			{Role: openai.ChatMessageRoleUser, Content: dayText},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   40,
		Temperature: 0,
	}, relationSchema())
	if err != nil {
		return relationSignals{}, err
	}
	if len(resp.Choices) == 0 {
		return relationSignals{}, errors.New("the model gave no answer")
	}
	return parseRelationSignals(resp.Choices[0].Message.Content)
}

// parseRelationSignals reads the model's JSON; all three fields must be there.
func parseRelationSignals(content string) (relationSignals, error) {
	var v struct {
		Compliment *bool `json:"compliment"`
		Personal   *bool `json:"personal"`
		Warm       *bool `json:"warm"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(content)), &v); err != nil {
		return relationSignals{}, err
	}
	if v.Compliment == nil || v.Personal == nil || v.Warm == nil {
		return relationSignals{}, errors.New("the answer lacks a field")
	}
	return relationSignals{Compliment: *v.Compliment, Personal: *v.Personal, Warm: *v.Warm}, nil
}
