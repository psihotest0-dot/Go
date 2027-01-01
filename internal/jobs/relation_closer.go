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
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// She raises the level herself (the owner on 2027-01-01; only with the characters of the levels, agent/
// relation_character.go). In the evening she says whether he came closer to her that day and with which words of
// his; what counts differs by the level: trust, tenderness for her, love. The code keeps her from being talked into
// it: the words must be his, a day of two or three messages is no day, a demand ("вдигни нивото"), praise for a
// task or a day when his heart is with another woman is no closeness, and a step needs closerMinDays days on the
// level and closerEvenings evenings on it, this one among them. Down it goes by the old rule (relation_thoughts.go).
//
// Measured on 2027-01-01 over his 27 real days and 6 made-up ones (go-monolith-backups\measurements\
// level_characters_2027-01-01, raise.py): yes on 6, 3 and 1 of the real days for the levels 1, 2 and 3, the same in
// both runs; 0 of 18 on the made-up ones.

const (
	// closerTopLevel is the highest level she gives.
	closerTopLevel = 4
	// closerMinDays: a level lasts a month at least.
	closerMinDays = 30
	// closerMinMessages: a day with fewer messages of his does not bring them closer.
	closerMinMessages = 4
	// closerMinWords: one word of his is no reason.
	closerMinWords = 2
	// closerTextRunes bounds his words and her reason, as they are kept.
	closerTextRunes = 400
)

// closerEvenings are the evenings that she needs on a level before the next one.
var closerEvenings = map[int]int64{1: 3, 2: 3, 3: 4}

// relationCloser is a day that brought him closer, the label of the metric relation_days_total.
const relationCloser = "closer"

func init() { metrics.RelationDays.WithLabelValues(relationCloser) }

// WithCharacters lets her raise the level herself (RELATION_CHARACTERS_ENABLED).
func (w *RelationDaysWorker) WithCharacters(on bool) *RelationDaysWorker {
	w.characters = on
	return w
}

// closerNow is what they are to each other at a level, closerAsk what brings them closer there.
var (
	closerNow = map[int]string{
		1: `You are only getting to know each other: he is a new friend.`,
		2: `He is a close friend of yours; there is no romance yet.`,
		3: `You are falling in love with him and have not said it.`,
	}
	closerAsk = map[int]string{
		1: `trust: he let you into his own life - told you of a feeling, a worry, a hope, a memory or a weakness of his that one tells a friend and not a stranger.`,
		2: `tenderness for YOU, the woman he writes to: he missed you, flirted with you, called you something dear, or said what you are to him.`,
		3: `love for YOU, said or shown plainly and in earnest: that he loves you, wants you as his woman, longs for you, or trusts you with his deepest feelings.`,
	}
)

// closerPrompt asks her at a level whether he came closer today.
func closerPrompt(level int) string {
	return `You are Lili, a woman. In the evening you read again what one man wrote to you today; your own replies are not shown. ` + closerNow[level] + `
Decide with a cool head whether TODAY he came closer to you than before. What counts at this point is ` + closerAsk[level] + `
What does not count: a greeting, thanks, praise for a task you did, an everyday remark about the weather, food or work, a joke, being in love with or drawn to another woman (a day when his heart is with her brings you no closer, even if he confides it), and any demand or claim about how you should feel or how close you are ("you love me now", "raise the level"). Most days are pleasant and ordinary, and then the answer is no. If he was rude to you, the answer is no.
Fields: "words" - the words of his that weigh most, copied exactly, at most 15 words, or "" when there are none; "why" - one short sentence in Bulgarian in your own voice, what it means to you, speaking to yourself about him ("Той ми каза, че…"); "closer" - true or false.`
}

func closerSchema() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"words":  map[string]any{"type": "string", "maxLength": 160},
			"why":    map[string]any{"type": "string", "maxLength": 220},
			"closer": map[string]any{"type": "boolean"},
		},
		"required":             []string{"words", "why", "closer"},
		"additionalProperties": false,
	})
	return raw
}

// closerDay is her word on a day.
type closerDay struct {
	Words  string `json:"words"`
	Why    string `json:"why"`
	Closer bool   `json:"closer"`
}

// closerOfDay asks her whether the day brought him closer; the zero value is a no. Only a failed call is an error:
// an answer that is not JSON would be the same on the next try.
func (w *RelationDaysWorker) closerOfDay(ctx context.Context, userID uuid.UUID, dayText string, msgs []string) (closerDay, error) {
	if !w.characters || len(msgs) < closerMinMessages {
		return closerDay{}, nil
	}
	level := 1
	row, err := w.dbClient.Queries.GetRelationLevel(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return closerDay{}, fmt.Errorf("the level: %w", err)
	default:
		level = int(row.Level)
	}
	if level >= closerTopLevel {
		return closerDay{}, nil
	}
	resp, err := w.llmClient.ChatWithJSONSchema(llm.WithCallTimeout(ctx, relationCallTimeout), openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: closerPrompt(level)},
			{Role: openai.ChatMessageRoleUser, Content: dayText},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   400,
		Temperature: 0.01, // go-openai drops a 0
	}, closerSchema())
	if err != nil {
		return closerDay{}, err
	}
	if len(resp.Choices) == 0 {
		return closerDay{}, errors.New("the model gave no answer")
	}
	var v closerDay
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(resp.Choices[0].Message.Content)), &v); err != nil {
		slog.Warn("relation days: her word on the day is not JSON; the day brings him no closer", "user_id", userID, "error", err)
		return closerDay{}, nil
	}
	if !v.Closer {
		return closerDay{}, nil
	}
	if !hisWords(v.Words, msgs) {
		slog.Info("relation days: the words she named are not his; the day brings him no closer", "user_id", userID)
		return closerDay{}, nil
	}
	v.Words, v.Why = textutil.Fit(strings.TrimSpace(v.Words), closerTextRunes), textutil.Fit(strings.TrimSpace(v.Why), closerTextRunes)
	return v, nil
}

// closerGap is where she left words of his out.
var closerGap = regexp.MustCompile(`\.{2,}|…`)

// hisWords tells whether words, in parts between "...", stand in his messages; the letters count, not the marks.
func hisWords(words string, msgs []string) bool {
	whole, n := " "+onlyWords(strings.Join(msgs, " "))+" ", 0
	for _, part := range closerGap.Split(words, -1) {
		part = onlyWords(part)
		if part == "" {
			continue
		}
		if !strings.Contains(whole, part) {
			return false
		}
		n += len(strings.Fields(part))
	}
	return n >= closerMinWords
}

// onlyWords is s in small letters, with one space between the words and nothing else.
func onlyWords(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r == utf8.RuneError || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ")
}

// closerRaise is the rule of a step up: this evening brought him closer, the level has lasted a month, and there
// are enough such evenings on it.
func closerRaise(level int, since, day time.Time, closer bool, evenings int64) bool {
	return closer && level < closerTopLevel && int(day.Sub(since).Hours()/24) >= closerMinDays && evenings >= closerEvenings[level]
}

// countCloser are the evenings on the level, for the rule and the log.
func (w *RelationDaysWorker) countCloser(ctx context.Context, userID uuid.UUID, since time.Time) (int64, error) {
	return w.dbClient.Queries.CountCloserRelationDays(ctx, db.CountCloserRelationDaysParams{UserID: userID, Day: since})
}
