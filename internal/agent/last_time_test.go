package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const lastTimeStart = archiveNoteStart + " without naming a subject. Now it is "

// "За какво говорихме миналия път?" was given the newest archived conversations, weeks old. Now it gets the last
// sitting before the one of now, of whichever conversation; the talk of now is no last time.
func TestTheLastTimeTheyTalked(t *testing.T) {
	e := newRecallEnv(t)
	e.archive(t, "old", "Чат 1", daysAgo(20, 9, 0), "Пия твърде много кафе", "Опитай с по-малко.")
	e.spoken(t, "tg-5", "user", "Играх шах с Иво", daysAgo(4, 9, 0))
	for i, text := range []string{"Посадих домати", "Къде?", "На балкона", "Браво!", "И краставици", "Чудесно!"} {
		role := []string{"user", "assistant"}[i%2]
		e.spoken(t, "tg-5", role, text, daysAgo(3, 20, 10*i))
	}
	e.spoken(t, "forget", "user", "Счупих чаша", time.Now().Add(-5*time.Minute))
	e.spoken(t, "forget", "assistant", "Нищо, на късмет!", time.Now().Add(-4*time.Minute))

	for _, asked := range []string{"За какво говорихме миналия път?", "Помниш ли за какво си говорихме?", "What did we talk about last time?"} {
		e.tell(t, asked)
		note := e.note(t)
		assert.Contains(t, note, lastTimeStart+dayName(0)+". The last time the two of you talked before this conversation was "+dayName(3)+", from 20:00 to 20:50.", asked)
		assert.Contains(t, note, "— "+dayName(3)+", Telegram:\n20:00 he: Посадих домати\n20:10 you: Къде?\n20:20 he: На балкона\n", asked)
		for _, other := range []string{"шах", "кафе", "That was short", "Счупих"} {
			assert.NotContains(t, note, other, asked)
		}
		assert.Equal(t, asked, withoutClosingNote(note), "the note is not part of the message")
	}
}

// A last time of a word or two goes with the ones before it, three in all; the question asked in the app right
// after a talk in Telegram is about that talk.
func TestAShortLastTime(t *testing.T) {
	e := newRecallEnv(t)
	e.spoken(t, "tg-5", "user", "Играх шах с Иво", daysAgo(9, 9, 0))
	e.spoken(t, "tg-5", "user", "Ходих на пазар", daysAgo(8, 9, 0))
	e.spoken(t, "flet-2", "user", "Боядисах оградата", daysAgo(7, 9, 0))
	e.spoken(t, "tg-5", "user", "Какво пише тука?", time.Now().Add(-10*time.Minute))

	e.tell(t, "За какво говорихме миналия път?")

	note := e.note(t)
	now, short := strings.Index(note, "Какво пише тука?"), strings.Index(note, "That was short. The times before it, the newest first:\n")
	fence, market := strings.Index(note, "Боядисах оградата"), strings.Index(note, "Ходих на пазар")
	require.Positive(t, now)
	assert.Less(t, now, short)
	assert.Less(t, short, fence)
	assert.Contains(t, note, "\n"+dayName(7)+", from 09:00 to 09:00:\n— "+dayName(7)+", another conversation, in the app:\n09:00 he: Боядисах")
	assert.Less(t, fence, market)
	assert.NotContains(t, note, "шах")
}

func TestThereWasNoLastTime(t *testing.T) {
	e := newRecallEnv(t)
	// A long talk of now: its first message is hours old, with no pause after it.
	e.spoken(t, "forget", "user", "Счупих чаша", time.Now().Add(-4*time.Hour))
	e.spoken(t, "forget", "assistant", "На късмет!", time.Now().Add(-2*time.Hour))
	e.tell(t, "За какво говорихме миналия път?")
	assert.Contains(t, e.note(t), archiveNoteStart+". The code looked: there is none before this one. Say so plainly.")
}

func TestTheSameConversationAfterAPauseIsAnEarlierTime(t *testing.T) {
	e := newRecallEnv(t)
	e.spoken(t, "forget", "user", "Счупих чаша", time.Now().Add(-timeGapNoteAfter-time.Minute))
	e.tell(t, "За какво говорихме миналия път?")
	assert.Contains(t, e.note(t), "he: Счупих чаша\n")
}
