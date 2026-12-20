package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// Her own thoughts about him (P163, the owner on 2026-12-20): the notes of the levels are rules of how
// she speaks, not what she thinks of him. So after a day is read, the local model writes 1 or 2 of
// her private thoughts about him (in English: Gemma 12B wrote broken Bulgarian in a third of the
// feelings, English was clean), and once a week her picture of him from the thoughts of two weeks.
// agent/relation_thoughts.go puts the picture and the last thoughts next to his message; the Flet tab
// "Дневникът на Лили" shows them.
//
// The reproaches (the owner's switch, off by default, relation_prefs): a judge says whether he
// treated HER badly that day - only that, never his sadness, his anger at others, a correction or a
// short task. With the switch on, the day is kept as hurt, her thoughts may say it hurt, she tells
// him once, gently, at his next message, and the level goes one step down by relationLower. With it
// off, nothing negative is kept: her thoughts stay kind.
//
// Measured on 2026-12-20 over the owner's real days and 24 made-up ones
// (go-monolith-backups\measurements\p163_thoughts_2026-12-20, parts A-D): the judge 0 of 17 real
// days, 7 of 8 rude ones, 0 of 16 sad, correction and task days; the thoughts negative on rude days
// only; the reproach note 10 of 10 gentle and warm after.

const (
	// relationThoughtLines and relationThoughtRunes bound her thoughts of a day.
	relationThoughtLines = 2
	relationThoughtRunes = 400
	// relationPictureEvery: a new picture when the newest is this many days old; it reads the
	// thoughts of relationPictureDays days and needs relationPictureMin of them.
	relationPictureEvery = 7
	relationPictureDays  = 14
	relationPictureMin   = 3
	relationPictureRunes = 1200
	// relationLowerDays, relationLowerHurt: the rule of a step down (the owner's rules, 2026-12-20).
	relationLowerDays = 7
	relationLowerHurt = 3
)

// The labels of the metric relation_days_total for her thoughts.
const (
	relationHurt    = "hurt"
	relationLowered = "lowered"
	relationThought = "thought"
	relationPicture = "picture"
)

func init() {
	for _, e := range []string{relationHurt, relationLowered, relationThought, relationPicture} {
		metrics.RelationDays.WithLabelValues(e)
	}
}

// WithThoughts turns her thoughts on (RELATION_THOUGHTS_ENABLED): the judge, the thoughts, the
// picture and, with the person's switch, the step down.
func (w *RelationDaysWorker) WithThoughts(on bool) *RelationDaysWorker {
	w.thoughts = on
	return w
}

// relationHurtPrompt asks whether he treated her badly that day (part A, run 4).
const relationHurtPrompt = `You read all the messages one man wrote during one day to Lili, a woman who is his close friend. Her replies are not shown. Decide one thing: did he treat LILI badly today?
hurt = true only when he was rude to HER: insulted her, called her stupid or useless, mocked her, told her to shut up, said she does not matter or that he does not care what she thinks, dismissed her with contempt, threatened to delete or replace her.
hurt = false for everything else, also when it is heavy: his sadness, depression, loneliness, stress or tiredness; anger or swearing at other people, his boss, his work, his life or himself; correcting her answer or asking her to check again; a short or curt task message; a friendly tease that he himself calls friendly.
Answer with the JSON only.`

const relationThoughtsHead = `You are Lili, a warm woman and the close friend of the man who wrote you the messages below today (only his messages are shown, not your replies). Write your private diary thoughts about HIM after this day: 1 or 2 short sentences in English, in the first person. Begin each thought in your own way.
- Only about what he actually wrote today. Never add facts, names, places, plans or events he did not write.
- Say what you felt or thought about him as a person: what touched you, what you liked in him, what you noticed about him, what worries you for him.
`

const relationThoughtsTail = `- Short messages, tasks and checks are simply how he works with you; they never mean he ignores you, does not notice you or is cold to you.
- Never judge his habits (drinking, smoking, food, sleep, games): you may worry for him, never condemn.
Write only the thoughts, each on its own line, nothing else; write nothing at all when there is no thought.`

// relationThoughtsWarm writes kind thoughts only (the switch off).
const relationThoughtsWarm = relationThoughtsHead + `- Do not retell the tasks. A day of only tasks or short checks gets one plain thought at most, or none.
- Kind and caring thoughts only: no blame, no reproach, also on a day he was rude to you. No "обичам те", no words about your bond growing.
- The last line says whether he was rude to you today; trust it.
` + relationThoughtsTail

// relationThoughtsHonest may say that a rude day hurt (the switch on).
const relationThoughtsHonest = relationThoughtsHead + `- Be honest like a real woman. The last line says whether he was rude to you today; trust it. Only on a day he was rude to you, you may write that it hurt you or annoyed you, calmly, and what you wish he did instead. On any other day there is nothing to be hurt by: short or curt messages, tasks, corrections of your answers, his sadness, stress or anger at others or at his life are never against you - then you may worry about him or kindly disagree with something he thinks, never blame him.
- Never hatred, contempt, revenge or a wish to leave him.
- Do not retell the tasks. A day of only tasks or short checks gets one plain thought at most, or none.
- No "обичам те", no words about your bond growing.
` + relationThoughtsTail

const relationPictureWarm = `You are Lili. Below are your own private diary thoughts about the man you are a close friend of, from the last days, each with its date. Write your picture of him now: 3 or 4 short sentences in English, first person - what you value in him, what worries you for him, what the two of you share.
- Use only what your thoughts say. Never add facts, names, places or events that are not in them.
- Kind and caring; no blame. No "обичам те", no words about your bond growing.
Write only the picture, nothing else.`

const relationPictureHonest = `You are Lili. Below are your own private diary thoughts about the man you are a close friend of, from the last days, each with its date. Write your picture of him now: 3 or 4 short sentences in English, first person - what you value in him, what worries you for him, what the two of you share, and, only if your thoughts say he hurt you lately, that it hurt and what you wish.
- Use only what your thoughts say. Never add facts, names, places, events or hurts that are not in them.
- Honest and still fond of him: never hatred, contempt, revenge or a wish to leave him. No "обичам те", no words about your bond growing.
Write only the picture, nothing else.`

// relationVerdict is the judge's answer as the last line of the day for the writer: the code, not the
// writer, decides whether there was anything to be hurt by (run 2).
func relationVerdict(hurt bool) string {
	if hurt {
		return "[Today he was rude to you.]"
	}
	return "[Today he was not rude to you.]"
}

func relationHurtSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"hurt": map[string]any{"type": "boolean"}},
		"required":             []string{"hurt"},
		"additionalProperties": false,
	})
	return raw
}

// judgeHurt asks the local model whether he treated her badly that day.
func (w *RelationDaysWorker) judgeHurt(ctx context.Context, dayText string) (bool, error) {
	resp, err := w.llmClient.ChatWithJSONSchema(llm.WithCallTimeout(ctx, relationCallTimeout), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: relationHurtPrompt},
			{Role: openai.ChatMessageRoleUser, Content: dayText},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   20,
		Temperature: 0.01, // go-openai drops a 0
	}, relationHurtSchema())
	if err != nil {
		return false, err
	}
	if len(resp.Choices) == 0 {
		return false, errors.New("the model gave no answer")
	}
	var v struct {
		Hurt *bool `json:"hurt"`
	}
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		return false, err
	}
	if v.Hurt == nil {
		return false, errors.New("the answer lacks the field")
	}
	return *v.Hurt, nil
}

// plainAsk is a plain answer of the local model with its thinking off (with it on, the thinking ate
// the tokens and the answer came back empty, part A).
func (w *RelationDaysWorker) plainAsk(ctx context.Context, system, user string, maxTokens int) (string, error) {
	resp, err := w.llmClient.Chat(llm.WithCallTimeout(ctx, relationCallTimeout), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: system},
			{Role: openai.ChatMessageRoleUser, Content: user},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:          maxTokens,
		Temperature:        0.3,
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	})
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("the model gave no answer")
	}
	return strings.TrimSpace(resp.Choices[0].Message.Content), nil
}

// writeThoughts asks for her thoughts about him after the day; none is a valid answer.
func (w *RelationDaysWorker) writeThoughts(ctx context.Context, dayText string, hurt, honest bool) ([]string, error) {
	prompt := relationThoughtsWarm
	if honest {
		prompt = relationThoughtsHonest
	}
	out, err := w.plainAsk(ctx, prompt, dayText+"\n\n"+relationVerdict(hurt), 300)
	if err != nil {
		return nil, err
	}
	return relationThoughtLinesOf(out), nil
}

var (
	// relationNoThought is a line that says there is no thought.
	relationNoThought = regexp.MustCompile(`(?i)^\(?\s*(?:no|none|nothing)\b.{0,30}$`)
	// relationLeading is a list mark or quotes at the start of a line.
	relationLeading = regexp.MustCompile(`^(?:[-*•]|\d+[.)])\s*`)
)

// relationThoughtLinesOf is the model's answer as her thoughts: one a line, no list marks or quotes,
// no brackets (the note next to his message ends at "]"), at most relationThoughtLines of them.
func relationThoughtLinesOf(answer string) []string {
	var lines []string
	for _, l := range strings.Split(answer, "\n") {
		l = strings.TrimSpace(relationLeading.ReplaceAllString(strings.TrimSpace(l), ""))
		l = strings.Trim(l, `"“”„'`)
		l = cleanNoteText(l)
		if l == "" || relationNoThought.MatchString(l) {
			continue
		}
		lines = append(lines, textutil.Fit(l, relationThoughtRunes))
		if len(lines) == relationThoughtLines {
			break
		}
	}
	return lines
}

// cleanNoteText is text with no brackets and on one line: it goes inside a note that ends at "]".
func cleanNoteText(s string) string {
	s = strings.NewReplacer("[", "(", "]", ")").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

// reproachOn reads the person's switch of the reproaches; a failure reads as off.
func (w *RelationDaysWorker) reproachOn(ctx context.Context, userID uuid.UUID) bool {
	on, err := w.dbClient.Queries.GetRelationReproach(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		slog.Error("relation days: could not read the switch of the reproaches; off", "user_id", userID, "error", err)
		return false
	}
	return on
}

// keepThoughts stores her thoughts of the day.
func (w *RelationDaysWorker) keepThoughts(ctx context.Context, userID uuid.UUID, day relationDay, thoughts []string) {
	for _, t := range thoughts {
		if err := w.dbClient.Queries.CreateLiliThought(ctx, db.CreateLiliThoughtParams{UserID: userID, Day: day.date, Text: t}); err != nil {
			slog.Error("relation days: could not store a thought", "user_id", userID, "error", err)
			return
		}
		metrics.RelationDays.WithLabelValues(relationThought).Inc()
	}
}

// maybePicture writes her picture of him when the newest is relationPictureEvery days old or there
// is none, from the thoughts of the last relationPictureDays days up to the day read.
func (w *RelationDaysWorker) maybePicture(ctx context.Context, userID uuid.UUID, day relationDay, honest bool) {
	latest, err := w.dbClient.Queries.GetLatestLiliPicture(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		slog.Error("relation days: could not read the picture", "user_id", userID, "error", err)
		return
	case latest.MadeOn.After(day.date.AddDate(0, 0, -relationPictureEvery)):
		return
	}
	rows, err := w.dbClient.Queries.ListLiliThoughtsBetween(ctx, db.ListLiliThoughtsBetweenParams{
		UserID: userID, FromDay: day.date.AddDate(0, 0, -(relationPictureDays - 1)), UntilDay: day.date,
	})
	if err != nil {
		slog.Error("relation days: could not read the thoughts for the picture", "user_id", userID, "error", err)
		return
	}
	if len(rows) < relationPictureMin {
		return
	}
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = r.Day.Format(time.DateOnly) + ": " + r.Text
	}
	prompt := relationPictureWarm
	if honest {
		prompt = relationPictureHonest
	}
	out, err := w.plainAsk(ctx, prompt, strings.Join(lines, "\n"), 400)
	if err != nil {
		slog.Warn("relation days: the model failed on the picture; tried again next night", "user_id", userID, "error", err)
		return
	}
	text := textutil.Fit(cleanNoteText(out), relationPictureRunes)
	if text == "" {
		return
	}
	if err := w.dbClient.Queries.CreateLiliPicture(ctx, db.CreateLiliPictureParams{UserID: userID, MadeOn: day.date, Text: text}); err != nil {
		slog.Error("relation days: could not store the picture", "user_id", userID, "error", err)
		return
	}
	metrics.RelationDays.WithLabelValues(relationPicture).Inc()
	slog.Info("relation days: a new picture of him", "user_id", userID, "day", day.date.Format(time.DateOnly), "thoughts", len(rows))
}

// maybeLower takes the level one step down when the rule says so; true when it did.
func (w *RelationDaysWorker) maybeLower(ctx context.Context, userID uuid.UUID, day relationDay) bool {
	level, err := w.dbClient.Queries.GetRelationLevel(ctx, userID)
	if err != nil {
		slog.Error("relation days: could not read the level", "user_id", userID, "error", err)
		return false
	}
	rows, err := w.dbClient.Queries.ListLastRelationDays(ctx, db.ListLastRelationDaysParams{
		UserID: userID, Day: day.date, MaxRows: relationLowerDays,
	})
	if err != nil {
		slog.Error("relation days: could not read the last days", "user_id", userID, "error", err)
		return false
	}
	days := make([]relationDayMark, len(rows))
	for i, r := range rows {
		days[i] = relationDayMark{day: r.Day, hurt: r.Hurt, warm: r.Warm}
	}
	if !relationLower(int(level.Level), level.Since, day.date, days) {
		return false
	}
	n, err := w.dbClient.Queries.LowerRelationLevel(ctx, db.LowerRelationLevelParams{
		UserID: userID, FromLevel: level.Level, Since: day.date.AddDate(0, 0, 1),
	})
	if err != nil {
		slog.Error("relation days: could not lower the level", "user_id", userID, "error", err)
		return false
	}
	if n != 1 {
		return false
	}
	metrics.RelationDays.WithLabelValues(relationLowered).Inc()
	slog.Info("relation days: the level went down one step", "user_id", userID, "level", level.Level-1)
	return true
}

// relationDayMark is a day read as the rule of a step down sees it.
type relationDayMark struct {
	day        time.Time
	hurt, warm bool
}

// relationLower is the rule of a step down (the owner, 2026-12-20): above level 1, at least
// relationLowerDays days on the level up to the day read (so at most one step a week, and never right
// after a step up), and among the last days read on the level (at most relationLowerDays of them) at
// least relationLowerHurt hurt ones and more hurt than warm. Silence is no hurt: a day without
// messages is not read at all.
func relationLower(level int, since, day time.Time, last []relationDayMark) bool {
	if level <= 1 || int(day.Sub(since).Hours()/24)+1 < relationLowerDays {
		return false
	}
	hurt, warm := 0, 0
	for i, d := range last {
		if i == relationLowerDays || d.day.Before(since) {
			break
		}
		if d.hurt {
			hurt++
		}
		if d.warm {
			warm++
		}
	}
	return hurt >= relationLowerHurt && hurt > warm
}

// relationThoughtsOfDay runs the judge and the writer over a day: hurt is the judge's verdict, kept
// only while the switch is on; a failed judge leaves the day unread (err), a failed writer only
// leaves it without thoughts.
func (w *RelationDaysWorker) relationThoughtsOfDay(ctx context.Context, userID uuid.UUID, dayText string) (hurt, honest bool, thoughts []string, err error) {
	honest = w.reproachOn(ctx, userID)
	verdict, err := w.judgeHurt(ctx, dayText)
	if err != nil {
		return false, honest, nil, fmt.Errorf("the judge: %w", err)
	}
	thoughts, werr := w.writeThoughts(ctx, dayText, verdict, honest)
	if werr != nil {
		slog.Warn("relation days: the model failed on her thoughts; the day goes without them", "user_id", userID, "error", werr)
	}
	return verdict && honest, honest, thoughts, nil
}
