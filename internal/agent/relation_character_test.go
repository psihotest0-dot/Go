package agent

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
)

func characterPrompt(t *testing.T, c *relationCharacter) string {
	t.Helper()
	return promptAt(t, time.Date(2027, 1, 1, 20, 0, 0, 0, time.Local), chatContext{Curious: true, Character: c})
}

// Each level has its own character in the prompt, and what is common stands in all four.
func TestEachLevelHasItsCharacter(t *testing.T) {
	const noJealousy = "- Do not show jealousy,"
	old := characterPrompt(t, nil)
	assert.Contains(t, old, "his closest friend and a little more")
	assert.Contains(t, old, noJealousy)
	assert.Equal(t, 1, strings.Count(old, inDangerRule), "the help when he does not want to live is there without the characters too")
	seen := map[string]bool{}
	for level := 1; level <= 4; level++ {
		p := characterPrompt(t, relationCharacterFor(level))
		c := relationCharacterFor(level)
		assert.NotContains(t, p, "his closest friend and a little more", level)
		for _, part := range []string{c.Intro, c.Character, c.Body, c.Bounds, "първо извикай инструмента", "0800 111 0 111", "you are not a human but an AI", "IDENTITY & GENDER", "REPLY RULES"} {
			assert.Equal(t, 1, strings.Count(p, part), "level %d: %.40s", level, part)
		}
		assert.Equal(t, level < 3, strings.Contains(p, noJealousy), "level %d: a light jealousy from level 3 on", level)
		assert.Equal(t, level >= 3, strings.Contains(p, "do not make him feel guilty"), "level %d", level)
		assert.NotContains(t, p, "{{")
		seen[c.Intro] = true
	}
	assert.Len(t, seen, 4)
	assert.Same(t, relationCharacterFor(1), relationCharacterFor(0))
	assert.Same(t, relationCharacterFor(4), relationCharacterFor(9))
}

func TestWhatWasSaidBeforeTheResetIsLeftOut(t *testing.T) {
	at := func(m int) sql.NullTime {
		return sql.NullTime{Time: time.Date(2027, 1, 1, 20, m, 0, 0, time.UTC), Valid: true}
	}
	history := []db.Message{ // the newest first
		{Role: "user", Content: "нов", CreatedAt: at(9)},
		{Role: "assistant", Content: "нулирах", CreatedAt: at(6)},
		{Role: "user", Content: "да", CreatedAt: at(4)},
	}
	assert.Len(t, messagesSince(history, time.Time{}), 3, "no reset")
	left := messagesSince(history, at(5).Time)
	require.Len(t, left, 1, "the history begins with him")
	assert.Equal(t, "нов", left[0].Content)
}

// A turn on level 3 after a reset: her character is in the prompt, no note of the level, nothing from before.
func TestTheCharacterOfTheLevelGoesIntoTheTurn(t *testing.T) {
	e := newRelationThoughtsEnv(t, true)
	e.o.WithRelationCharacters()
	e.chat(t, "character-1", "Стара дума преди нулирането")
	require.NoError(t, e.db.ResetRelation(e.ctx, e.userID, personDay(time.Now())))
	setRelationLevel(t, e.attachmentEnv, e.userID, 3)

	_, last := e.chat(t, "character-1", "Здравей мило")

	assert.NotContains(t, last, relationNoteStart)
	messages := e.model.Requests[0].Messages
	assert.Contains(t, messages[0].Content, relationCharacterFor(3).Intro)
	for _, m := range messages {
		assert.NotContains(t, m.Content, "Стара дума")
	}
}
