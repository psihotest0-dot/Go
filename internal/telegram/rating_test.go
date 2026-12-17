package telegram

import (
	"context"
	"errors"
	"sync"
	"testing"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent"
	"go-monolith/internal/db"
)

// fakeRatings holds the newest answer of each conversation and the ratings given.
type fakeRatings struct {
	mu      sync.Mutex
	newest  map[string]uuid.UUID
	rated   []string // "<id> <rating> <channel>"
	rateErr error
}

func (r *fakeRatings) NewestAnswer(_ context.Context, _ uuid.UUID, session string) (uuid.UUID, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.newest[session], nil
}

func (r *fakeRatings) RateAnswer(_ context.Context, _ uuid.UUID, id uuid.UUID, rating int, channel string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rateErr != nil {
		return r.rateErr
	}
	r.rated = append(r.rated, id.String()+" "+map[int]string{1: "1", -1: "-1", 0: "0"}[rating]+" "+channel)
	return nil
}

// newRatedFixture is a bot whose turns store a new answer with the id answer.
func newRatedFixture(answer uuid.UUID) (*fixture, *fakeRatings) {
	f := newFixture(42)
	r := &fakeRatings{newest: map[string]uuid.UUID{"tg-42": uuid.MustParse("00000000-0000-4000-8000-000000000001")}}
	f.bot.ratings = r
	f.processor.onCall = func(context.Context, uuid.UUID, agent.ChatRequest) {
		r.mu.Lock()
		r.newest["tg-42"] = answer
		r.mu.Unlock()
	}
	return f, r
}

// The answer of a turn has 👍 and 👎 under it, for the id of that answer.
func TestAnAnswerHasThumbsUnderIt(t *testing.T) {
	answer := uuid.MustParse("6f1c2a52-0000-4000-8000-0000000000aa")
	f, _ := newRatedFixture(answer)

	f.bot.handleMessage(context.Background(), privateMessage(42, "здравей"))

	sent := f.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Equal(t, [][]string{{"rate:1:" + answer.String(), "rate:-1:" + answer.String()}}, keyboardData(t, sent[0].ReplyMarkup))
}

// No new answer was stored (an empty answer, a failed write): no buttons, nothing to rate wrongly.
func TestNoThumbsWithoutANewAnswer(t *testing.T) {
	f, r := newRatedFixture(uuid.Nil)
	f.processor.onCall = nil // the newest answer stays the one before the turn
	_ = r

	f.bot.handleMessage(context.Background(), privateMessage(42, "здравей"))

	sent := f.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Nil(t, sent[0].ReplyMarkup)
}

// An answer that waits for a yes has its "Да" and "Не", not the thumbs.
func TestAnAnswerThatWaitsForAYesHasNoThumbs(t *testing.T) {
	f, _ := newRatedFixture(uuid.New())
	f.processor.answer = question

	f.bot.handleMessage(context.Background(), privateMessage(42, "направи го"))

	sent := f.sender.sentMessages()
	require.Len(t, sent, 1)
	assert.Equal(t, [][]string{{callbackYes, callbackNo}}, keyboardData(t, sent[0].ReplyMarkup))
}

// A press keeps the rating, thanks, and marks the chosen button; a press of it again takes it back.
func TestAPressOfAThumbKeepsTheRating(t *testing.T) {
	answer := uuid.MustParse("6f1c2a52-0000-4000-8000-0000000000bb")
	f, r := newRatedFixture(answer)

	f.bot.dispatchCallback(context.Background(), press(42, 50, "rate:1:"+answer.String(), nil))
	f.bot.waitForTurns()
	f.bot.dispatchCallback(context.Background(), press(42, 50, "rate:0:"+answer.String(), nil))
	f.bot.waitForTurns()
	f.bot.dispatchCallback(context.Background(), press(42, 50, "rate:-1:"+answer.String(), nil))
	f.bot.waitForTurns()

	id := answer.String()
	assert.Equal(t, []string{id + " 1 telegram", id + " 0 telegram", id + " -1 telegram"}, r.rated)
	assert.Equal(t, [][][]string{
		{{"rate:0:" + id, "rate:-1:" + id}},
		{{"rate:1:" + id, "rate:-1:" + id}},
		{{"rate:1:" + id, "rate:0:" + id}},
	}, edits(t, f.sender))
	assert.Equal(t, []string{"👍 Благодаря!", "Оценката е махната.", "👎 Записах го — ще го прегледаме."}, callbackTexts(f.sender))
	assert.Zero(t, f.processor.calls.Load(), "a press of a thumb is no message")
	assert.Empty(t, f.sender.texts())
}

// The thumbs of an answer that is gone (regenerated in the app) go away.
func TestAThumbOfAnAnswerThatIsGone(t *testing.T) {
	answer := uuid.New()
	f, r := newRatedFixture(answer)
	r.rateErr = db.ErrNoSuchAnswer

	f.bot.dispatchCallback(context.Background(), press(42, 51, "rate:1:"+answer.String(), nil))
	f.bot.waitForTurns()

	assert.Equal(t, [][][]string{{}}, edits(t, f.sender))
	assert.Contains(t, callbackTexts(f.sender)[0], "вече го няма")

	broken, br := newRatedFixture(answer)
	br.rateErr = errors.New("connection refused")
	broken.bot.dispatchCallback(context.Background(), press(42, 51, "rate:1:"+answer.String(), nil))
	broken.bot.waitForTurns()
	assert.Empty(t, edits(t, broken.sender), "the buttons stay to be pressed again")
	assert.Contains(t, callbackTexts(broken.sender)[0], "Опитай пак")
}

// callbackTexts are the texts of the answers to presses that had one.
func callbackTexts(s *fakeSender) []string {
	var out []string
	for _, c := range s.requestLog() {
		if cb, ok := c.(tgbotapi.CallbackConfig); ok && cb.Text != "" {
			out = append(out, cb.Text)
		}
	}
	return out
}
