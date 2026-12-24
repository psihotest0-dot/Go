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
	"go-monolith/internal/dbtest"
	"go-monolith/internal/pastday"
	"go-monolith/internal/reminders"
)

func TestTheWordsOfAnEarlierConversation(t *testing.T) {
	for _, m := range []string{
		"За какво говорихме миналата седмица за котката?",
		"какво сме говорили за кафето",
		"Помниш ли какво ти казах за Миа?",
		"нали ти споменах за пътуването",
		"Какво ти казах за жирафите?",
		"за това те питах вчера",
		"миналия път ме посъветва нещо",
		"в архива има ли нещо за котки",
		"в стария чат обсъждахме диетата",
		"What did we talk about last time?",
		"Did I tell you about my cat?",
		"we discussed this in an earlier conversation",
		"What were we discussing yesterday?",
		"Last time you gave me a recipe",
	} {
		assert.True(t, asksAboutPastTalk(m), m)
	}
	// Real messages of the owner that are not about an earlier conversation.
	for _, m := range []string{
		"за какво се говори в тази книга",
		"В предния отговор бъркаш родовете",
		"Малко да си поговорим ,кажи ми колко кости има във човешкото тяло",
		"не успявам да видя записаните спомени",
		"Ами то не е от вчера",
		"Наговорихме се с Иво за събота", // "we agreed", not "we talked"
		"Tell me about cats",
	} {
		assert.False(t, asksAboutPastTalk(m), m)
	}
}

func TestTheSubjectOfTheQuestionIsSearchedFor(t *testing.T) {
	assert.Equal(t, []string{"котката"}, pastTalkWords("За какво говорихме миналата седмица за котката?"))
	assert.Equal(t, []string{"cat"}, pastTalkWords("What did we talk about the cat last time?"))
	assert.Equal(t, []string{"кафето", "миа"}, pastTalkWords("Какво ти казах за кафето и за Миа, за кафето?"))
	assert.Empty(t, pastTalkWords("За какво говорихме миналия път?"))
	assert.Equal(t, []string{"%котк%", "%каф%", "%cat%", "%миа%", "%диет%"}, archivePatterns([]string{"котката", "кафе", "cat", "миа", "диетология"}))
}

func TestTheFoundMessagesWithTheMostWordsComeFirst(t *testing.T) {
	row := func(content string) db.SearchSpokenMessagesRow {
		return db.SearchSpokenMessagesRow{Content: content}
	}
	rows := []db.SearchSpokenMessagesRow{ // the newest first, as the database gives them
		row("котката спи"),
		row("ескотката"), // found by "%котк%", but not the word
		row("котката Миа яде"),
		row("Миа"),
		row("котката пак"),
	}
	hits := bestArchiveHits(rows, []string{"котката", "миа"})
	require.Len(t, hits, archiveRecallHits)
	assert.Equal(t, []string{"котката Миа яде", "котката спи", "Миа"}, []string{hits[0].Content, hits[1].Content, hits[2].Content})
	assert.Empty(t, bestArchiveHits(rows[1:2], []string{"котката"}))
	// Another form of the word is the word: "котки" for "котката", "кафе" for "кафето".
	forms := bestArchiveHits([]db.SearchSpokenMessagesRow{row("две котки"), row("пия кафе")}, []string{"котката", "кафето"})
	assert.Len(t, forms, 2)
}

type recallEnv struct {
	*forgetEnv
}

func newRecallEnv(t *testing.T) *recallEnv {
	t.Helper()
	return &recallEnv{forgetEnv: newForgetEnv(t)}
}

// archive writes a conversation and puts it in the archive under name.
func (e *recallEnv) archive(t *testing.T, session, name string, at time.Time, turns ...string) string {
	t.Helper()
	ctx := context.Background()
	for i, text := range turns {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		m, err := e.db.Queries.CreateMessage(ctx, db.CreateMessageParams{UserID: e.userID, SessionID: session, Role: role, Content: text})
		require.NoError(t, err)
		_, err = e.db.SqlDB.Exec(`UPDATE messages SET created_at = $2 WHERE id = $1`, m.ID, at.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	res, err := e.db.ArchiveSession(ctx, e.userID, session, name)
	require.NoError(t, err)
	require.NotEmpty(t, res.ID)
	return res.ID
}

// note is what the model read next to the person's message in the last request.
func (e *recallEnv) note(t *testing.T) string {
	t.Helper()
	require.NotEmpty(t, e.chat.Requests)
	msgs := e.chat.Requests[len(e.chat.Requests)-1].Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == openai.ChatMessageRoleUser {
			return msgs[i].Content
		}
	}
	return ""
}

// P107 part B: a question about an earlier conversation gets what the archive holds about its subject,
// with the day and the name of the conversation, and nothing of another subject.
func TestAnEarlierConversationIsReadFromTheArchive(t *testing.T) {
	e := newRecallEnv(t)
	day := time.Date(2026, 11, 28, 10, 0, 0, 0, time.Local)
	e.archive(t, "older-cat", "Чат 1", day.AddDate(0, 0, -10), "Искам да си взема котка", "Добра идея.")
	e.archive(t, "old-cat", "Чат 2", day,
		"Котката ми се казва Миа и не яде сутрин", "Може да ѝ е рано, опитай по-късно.",
		"Добре, ще пробвам с мокра храна.", "Кажи как е.")
	e.archive(t, "old-coffee", "Чат 3", day.AddDate(0, 0, 1), "Пия твърде много кафе", "Опитай с едно по-малко на ден.")
	assert.Contains(t, helpOf(e.o), "• „За какво говорихме миналия път за …?“ — търся в архива на разговорите")

	named := func(n int) string { return pastday.Name(day.AddDate(0, 0, n), time.Now(), reminders.Location()) }

	e.tell(t, "За какво говорихме онзи път за котката?")

	note := e.note(t)
	assert.Contains(t, note, "За какво говорихме онзи път за котката?", "the message is still there")
	assert.Contains(t, note, `searched everything the two of you have said for "котката". What it found`)
	assert.NotContains(t, note, "deleted", "a note that spoke of deleting made the model talk of deleting files")
	assert.Contains(t, note, "do not offer to search it again")
	assert.Contains(t, note, `— conversation "Чат 2", `+named(0)+":\n")
	assert.Contains(t, note, "The person: Котката ми се казва Миа и не яде сутрин\nYou: Може да ѝ е рано, опитай по-късно.\n")
	assert.NotContains(t, note, "кафе", "another subject is not given")
	assert.Contains(t, note, "never invent what was said")
	assert.Contains(t, note, `— conversation "Чат 1", `+named(-10)+":\nThe person: Искам да си взема котка\nYou: Добра идея.\n")
	assert.Less(t, strings.Index(note, "Чат 2"), strings.Index(note, "Чат 1"), "of the same words, the newest first")

	e.tell(t, "Какво ти казах за мократа храна?")
	assert.Contains(t, e.note(t), "You: Може да ѝ е рано, опитай по-късно.\nThe person: Добре, ще пробвам с мокра храна.\nYou: Кажи как е.\n",
		"a message found in the middle of a conversation, with the one before and after it")

	e.tell(t, "Какво ти казах за жирафите?")
	note = e.note(t)
	assert.Contains(t, note, `for "жирафите" and no message holds these words`)
	assert.Contains(t, note, "in other words or in another language", "the newest conversations go with it")
	assert.Contains(t, note, `— conversation "Чат 3", 29.11.2026, 2 messages;`)
	assert.Contains(t, note, "say plainly that you found nothing about it")

	e.tell(t, "За какво говорихме в стария чат?")
	note = e.note(t)
	assert.Contains(t, note, "without naming a subject")
	assert.Contains(t, note, `— conversation "Чат 3", 29.11.2026, 2 messages; began with: Пия твърде много кафе`)
	assert.Contains(t, note, `— conversation "Чат 2", 28.11.2026, 4 messages;`)
	assert.Less(t, strings.Index(note, "Чат 3"), strings.Index(note, "Чат 2"), "the newest first")

	e.tell(t, "Какво е котката?")
	assert.NotContains(t, e.note(t), "Note for the answer: the person asks about an earlier conversation", "not a question about one")
}

// The summary of an archived conversation says what it was about better than its first message.
func TestTheNewestConversationsHaveSummaries(t *testing.T) {
	e := newRecallEnv(t)
	id := e.archive(t, "old", "", time.Now().Add(-time.Hour), "здравей", "здрасти")
	m, err := e.db.Queries.GetMessagesBySession(context.Background(), db.GetMessagesBySessionParams{UserID: e.userID, SessionID: id, Limit: 1})
	require.NoError(t, err)
	require.NoError(t, e.db.Queries.UpsertSessionSummary(context.Background(), db.UpsertSessionSummaryParams{
		UserID: e.userID, SessionID: id, Summary: "Разговор за\nградината", CoveredUntilMessageID: m[0].ID, CoveredUntilAt: time.Now(),
	}))

	e.tell(t, "what were we talking about in the old chat?")

	note := e.note(t)
	assert.Contains(t, note, "— an unnamed conversation, ")
	assert.Contains(t, note, "2 messages; summary: Разговор за градината")
}

// An empty archive, and the archive of another person, give nothing to read.
func TestAnEmptyArchiveIsSaidToBeEmpty(t *testing.T) {
	e := newRecallEnv(t)
	other, err := e.db.Queries.CreateUser(context.Background())
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, e.db.Pool, other.ID) })
	_, err = e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{UserID: other.ID, SessionID: "x", Role: "user", Content: "котката ми"})
	require.NoError(t, err)
	_, err = e.db.ArchiveSession(context.Background(), other.ID, "x", "чужд")
	require.NoError(t, err)

	e.tell(t, "За какво говорихме в архива?")
	assert.Contains(t, e.note(t), "The archive of earlier conversations is empty.")

	e.tell(t, "Какво ти казах за котката?")
	assert.Contains(t, e.note(t), `for "котката" and no message holds these words. Say so plainly.`, "another person's archive is not searched")
	assert.NotContains(t, e.note(t), "чужд")
}
