package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/reminders"
)

func TestWhatTheCodeCountedStandsNextToTheQuestion(t *testing.T) {
	now := time.Date(2026, 12, 26, 17, 10, 0, 0, reminders.Location())

	note, whole := countedNote("Коя дата е във вторник?", now)
	assert.True(t, whole)
	assert.Contains(t, note, "- вторник: вторник, 29.12.2026 – след 3 дни\n")
	noted := withHourNote("Коя дата е във вторник?"+note, now)
	assert.True(t, strings.HasSuffix(noted, "about 17:00.]"), "a day says nothing of the hour")
	assert.Equal(t, "Коя дата е във вторник?", withoutClosingNote(noted))

	note, whole = countedNote("Имам влак в 18:40, колко време ми остава?", now)
	assert.False(t, whole)
	assert.Contains(t, note, "- сега: 17:10\n- 18:40 е след 1 час и 30 минути\n")
	noted = withHourNote("Имам влак…"+note, now)
	assert.NotContains(t, noted, "about 17:00", "the time to the minute stands there already")
	assert.Equal(t, "Имам влак…\n\nоще", withoutClosingNote(noted+"\n\nоще"), "a note added after it stays")

	note, whole = countedNote("Чувствам се добре", now)
	assert.Empty(t, note)
	assert.False(t, whole)
	assert.Equal(t, "x", withoutCountedNote("x"+countedNoteStart+"- cut"))
}

func TestACountedDayIsNotLookedUp(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	previous := promptClock
	promptClock = func() time.Time { return time.Date(2026, 12, 26, 17, 10, 0, 0, reminders.Location()) }
	t.Cleanup(func() { promptClock = previous })
	for i, c := range []struct {
		question string
		noted    bool
	}{{"Кой ден е вдругиден?", true}, {"Кой ден е най-добре да тръгна?", false}} {
		session := "counted-" + string(rune('a'+i))
		storeTurnMessages(t, e, session, [2]string{"user", c.question})
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: session, Content: c.question}, false)
		require.NoError(t, err)
		said := prep.messages[len(prep.messages)-1].Content
		assert.Equal(t, c.noted, strings.Contains(said, "вдругиден: понеделник, 28.12.2026"), said)
		tool, chosen := prep.turn.routedTool()
		assert.Empty(t, tool)
		if c.noted {
			assert.True(t, chosen, "nothing is searched for it")
		}
	}
}
