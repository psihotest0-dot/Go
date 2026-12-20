package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

var gapZone = time.FixedZone("EET", 2*3600)

func gapAt(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, gapZone)
}

// P161: the owner wrote in Telegram the morning after an evening talk and Lili went on as if no
// time had passed (2026-12-14).
func TestAMessageTheDayAfterSaysWhenTheOneBeforeWas(t *testing.T) {
	note := timeGapNote("Здрасти", gapAt(13, 21, 20), gapAt(14, 10, 5), gapAt(14, 10, 5))
	assert.Contains(t, note, "The message before this one was yesterday (Sunday) at 21:20, about 13 hours ago;")
	assert.Contains(t, note, "now it is Monday, 14.12.2026, 10:05.")
	assert.Contains(t, note, "do not carry on that moment as if it were still happening.")
	assert.Contains(t, note, "you may ask how it went or say you hope it went well.]")
}

// A message with news of its own after a pause: the time now alone. With "you may ask how it went"
// Gemma answered the news as past ("Утре в 11 водя котката на ветеринар" -> "Надявам се, че всичко
// е минало добре при ветеринара", 16 of 20); with "the message before was yesterday" still 2-3 of
// 20; with the time now alone 0 of 20 (measured 2026-12-18).
func TestNewsAfterAPauseGetsTheTimeNowAlone(t *testing.T) {
	for _, news := range []string{
		"Утре в 11 водя котката на ветеринар",
		"Утре съм на зъболекар",
		"Сложих пилето във фурната и отивам да се изкъпя",
		"Довечера ще ходим с брат ми на мач",
		"В петък пътувам за Варна",
		"Ще си стопля вечеря",
		"в 9 на зъболекар",
	} {
		note := timeGapNote(news, gapAt(13, 21, 20), gapAt(14, 10, 5), gapAt(14, 10, 5))
		assert.Equal(t, "\n\n[Note for the answer, not from the user: it is now Monday, 14.12.2026, 10:05.]", note, news)
		assert.Equal(t, news, withoutTimeGapNote(news+note), "the note is found and taken out: %s", news)
	}
}

// What only opens the talk after a pause keeps the whole note (the owner's wish of P161): light talk,
// and a few words with no time or plan, as the owner's own first messages after a pause were.
func TestAGreetingAfterAPauseMayBeAskedHowItWent(t *testing.T) {
	for _, greeting := range []string{"Здрасти", "Как си мило", "Лили", "Ехо", "Оп ,добър вечер 🙂", "добро утро", "Скучно ми е",
		"Здравей мила, как мина денят"} {
		note := timeGapNote(greeting, gapAt(13, 21, 20), gapAt(14, 10, 5), gapAt(14, 10, 5))
		assert.Contains(t, note, "you may ask how it went or say you hope it went well.]", greeting)
		assert.Equal(t, greeting, withoutTimeGapNote(greeting+note), greeting)
	}
}

func TestTheNoteNamesTheDayOrTheDateOfAnOlderMessage(t *testing.T) {
	assert.Contains(t, timeGapNote("ехо", gapAt(14, 9, 0), gapAt(14, 13, 30), gapAt(14, 13, 30)), "was earlier today at 09:00, about 5 hours ago;")
	assert.Contains(t, timeGapNote("ехо", gapAt(11, 21, 20), gapAt(14, 10, 5), gapAt(14, 10, 5)), "was on Friday, 11.12, at 21:20, 3 days ago;")
	assert.Contains(t, timeGapNote("ехо", gapAt(1, 8, 0), gapAt(14, 10, 5), gapAt(14, 10, 5)), "was on 01.12.2026, at 08:00, 13 days ago;")
	// The time is counted in the location of now, whatever the database gave.
	assert.Contains(t, timeGapNote("ехо", gapAt(13, 21, 20).UTC(), gapAt(14, 10, 5).UTC(), gapAt(14, 10, 5)), "yesterday (Sunday) at 21:20")
}

func TestNoNoteWithinAFewHours(t *testing.T) {
	assert.Equal(t, "", timeGapNote("ехо", gapAt(14, 9, 0), gapAt(14, 11, 59), gapAt(14, 11, 59)))
	assert.Equal(t, "", timeGapNote("ехо", gapAt(13, 23, 30), gapAt(14, 0, 10), gapAt(14, 0, 10)), "after midnight, but the same talk")
	assert.Equal(t, "", timeGapNote("ехо", time.Time{}, gapAt(14, 10, 0), gapAt(14, 10, 0)))
	// A regeneration hours later of an answer to a message that came right after the one before.
	assert.Equal(t, "", timeGapNote("ехо", gapAt(13, 21, 20), gapAt(13, 21, 25), gapAt(14, 10, 0)))
}

func TestTheNoteGoesNextToThePersonsLastMessageOnly(t *testing.T) {
	c := chatContext{
		History: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleUser, Content: "сложих яденето да се топли"},
			{Role: openai.ChatMessageRoleAssistant, Content: "Не го забравяй!"},
			{Role: openai.ChatMessageRoleUser, Content: "добро утро"},
		},
		HistoryAt: []time.Time{gapAt(13, 21, 0), gapAt(13, 21, 1), gapAt(14, 9, 30)},
	}
	out := withTimeGapNote(c, gapAt(14, 9, 30))
	assert.Equal(t, "сложих яденето да се топли", out.History[0].Content)
	assert.Equal(t, "Не го забравяй!", out.History[1].Content)
	assert.Contains(t, out.History[2].Content, "добро утро"+timeGapNoteStart+"The message before this one was yesterday (Sunday) at 21:01, about 12 hours ago;")

	// The last message is not the person's: nothing.
	answered := chatContext{History: c.History[:2], HistoryAt: c.HistoryAt[:2]}
	assert.Equal(t, "Не го забравяй!", withTimeGapNote(answered, gapAt(14, 9, 30)).History[1].Content)
	// The times do not go with the messages: nothing.
	c.History[2].Content = "добро утро"
	odd := chatContext{History: c.History, HistoryAt: c.HistoryAt[:2]}
	assert.Equal(t, "добро утро", withTimeGapNote(odd, gapAt(14, 9, 30)).History[2].Content)
}

// The whole way, as on 2026-12-14: an evening talk, a Telegram message the next morning. The
// model gets the note; the stored messages never carry it.
func TestTheModelIsToldThatTimeHasPassedAndTheNoteIsNeverStored(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	storeTurnMessages(t, e, "tg-gap", [2]string{"user", "сложих яденето да се топли"}, [2]string{"assistant", "Не го забравяй, докато гледаш!"})
	_, err := e.db.Pool.Exec(context.Background(),
		"UPDATE messages SET created_at = created_at - interval '15 hours' WHERE user_id = $1 AND session_id = 'tg-gap'", e.userID)
	require.NoError(t, err)

	_, err = o.ProcessChat(context.Background(), e.userID, ChatRequest{SessionID: "tg-gap", Content: "добро утро"})
	require.NoError(t, err)

	require.NotEmpty(t, model.Requests)
	sent := model.Requests[0].Messages
	last := sent[len(sent)-1].Content
	assert.True(t, strings.HasPrefix(last, "добро утро"+timeGapNoteStart+"The message before this one was "), last)
	assert.Contains(t, last, "about 15 hours ago;")
	for _, m := range sent[:len(sent)-1] {
		assert.NotContains(t, m.Content, timeGapNoteStart, "only the message of the turn carries it")
	}

	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "tg-gap", Limit: 50})
	require.NoError(t, err)
	for _, m := range stored {
		assert.NotContains(t, m.Content, "time has passed", "stored %s message", m.Role)
	}

	// The next message, a minute later, gets no note: the talk goes on.
	model.Requests = nil
	_, err = o.ProcessChat(context.Background(), e.userID, ChatRequest{SessionID: "tg-gap", Content: "как си?"})
	require.NoError(t, err)
	require.NotEmpty(t, model.Requests)
	next := model.Requests[0].Messages
	assert.NotContains(t, next[len(next)-1].Content, timeGapNoteStart)
	assert.NotContains(t, next[len(next)-1].Content, timeNowNoteStart)
}

// News the next morning, the whole way: the model is told the time now and nothing of the evening
// before; the stored message stays his own words.
func TestNewsTheDayAfterIsToldTheTimeNowAndNeverStored(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	storeTurnMessages(t, e, "tg-gap-news", [2]string{"user", "ще гледам филм"}, [2]string{"assistant", "Приятно гледане!"})
	_, err := e.db.Pool.Exec(context.Background(),
		"UPDATE messages SET created_at = created_at - interval '15 hours' WHERE user_id = $1 AND session_id = 'tg-gap-news'", e.userID)
	require.NoError(t, err)

	_, err = o.ProcessChat(context.Background(), e.userID, ChatRequest{SessionID: "tg-gap-news", Content: "Утре в 11 водя котката на ветеринар"})
	require.NoError(t, err)

	require.NotEmpty(t, model.Requests)
	sent := model.Requests[0].Messages
	last := sent[len(sent)-1].Content
	assert.True(t, strings.HasPrefix(last, "Утре в 11 водя котката на ветеринар"+timeNowNoteStart), last)
	assert.NotContains(t, last, "The message before this one")
	assert.NotContains(t, last, "how it went")

	stored, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: "tg-gap-news", Limit: 50})
	require.NoError(t, err)
	for _, m := range stored {
		assert.NotContains(t, m.Content, "it is now", "stored %s message", m.Role)
	}
}

// The detectors read the person's words through withoutClosingNote: the note is not theirs.
func TestTheNoteIsNotThePersonsWords(t *testing.T) {
	note := timeGapNote("колко дължа за ток?", gapAt(13, 21, 20), gapAt(14, 10, 5), gapAt(14, 10, 5))
	assert.Equal(t, "колко дължа за ток?", withoutClosingNote("колко дължа за ток?"+note+closingNoteStatement))
	assert.Equal(t, "колко дължа за ток?", withoutClosingNote("колко дължа за ток?"+note))
	assert.Equal(t, note, timeGapNoteIn("колко дължа за ток?"+note+closingNoteStatement))
	assert.Equal(t, "", timeGapNoteIn("колко дължа за ток?"))
}
