package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The line "he means more to me than a friend" is the code's to give: every 4th reply of a
// conversation on level 3, never on level 2 (run 4 of the measurement: 0 declarations without it).
func TestTheLineOfLevelThreeIsDosedByTheCode(t *testing.T) {
	assert.Empty(t, relationNoteFor(0, 3), "no level yet")
	assert.Empty(t, relationNoteFor(1, 3), "level 1 is the tone she has always had")
	for replies := int64(0); replies < 8; replies++ {
		assert.Equal(t, relationNoteLevel2, relationNoteFor(2, replies), "level 2 has no line")
	}
	var lines []int64
	for replies := int64(0); replies < 12; replies++ {
		note := relationNoteFor(3, replies)
		require.True(t, note == relationNoteLevel3 || note == relationNoteLevel3Line, note)
		if note == relationNoteLevel3Line {
			lines = append(lines, replies)
		}
	}
	assert.Equal(t, []int64{3, 7, 11}, lines, "the 4th, 8th and 12th reply")
	assert.Equal(t, relationNoteFor(3, 3), relationNoteFor(4, 3), "level 4 is not given yet and reads as 3")
	for _, note := range []string{relationNoteLevel2, relationNoteLevel3, relationNoteLevel3Line} {
		assert.True(t, strings.HasPrefix(note, relationNoteStart), note)
		assert.True(t, strings.HasSuffix(note, "]"), note)
		assert.NotContains(t, note, "мислих за теб", "no phrase to copy (run 1: a tick in 14 of 37)")
	}
}

func TestTheNoteOfTheLevelIsNotHisWords(t *testing.T) {
	msg := "Здравей мило"
	for _, note := range []string{relationNoteLevel2, relationNoteLevel3, relationNoteLevel3Line} {
		with := withNoteOnLastUser([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: msg + closingNoteStatement}}, thinkAheadNote)
		with = withNoteOnLastUser(with, note)
		assert.Equal(t, msg, withoutClosingNote(with[0].Content))
	}
}

func TestTheLevelLeavesTheRoadsOfTheToolsAlone(t *testing.T) {
	o := &Orchestrator{relationLevels: true}
	tools := o.turnTools()
	_, turn := withTurn(context.Background(), "s", false)

	assert.True(t, o.relationTurn("Здравей мило", nil, tools, false, false, false, turn), "light talk gets it")
	assert.True(t, o.relationTurn("Днес ми беше тежко на работа", nil, tools, false, false, false, turn))
	assert.False(t, (&Orchestrator{}).relationTurn("Здравей мило", nil, tools, false, false, false, turn), "off")
	assert.False(t, o.relationTurn("Здравей мило", nil, tools, true, false, false, turn), "a file of the conversation")
	assert.False(t, o.relationTurn("Здравей мило", nil, tools, false, true, false, turn), "a task")
	assert.False(t, o.relationTurn("Здравей мило", nil, tools, false, false, true, turn), "a book of the conversation")
	assert.False(t, o.relationTurn("Какви книги имам", nil, tools, false, false, false, turn), "the list of the library")
	assert.False(t, o.relationTurn("Запомни, че утре съм на зъболекар", nil, tools, false, false, false, turn), "a forced tool")
	assert.False(t, o.relationTurn("Потърси в интернет кога е мачът", nil, tools, false, false, false, turn), "the internet")

	// The roads that look at the answer before (review 2026-12-19, #24).
	assert.False(t, o.relationTurn("Изброй всички", matchesHistory("Изброй всички"), tools, false, false, false, turn), "the whole list from the internet")
	offer := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "как се отглеждат домати?"},
		{Role: openai.ChatMessageRoleAssistant, Content: "В книгите няма. Ако искаш, мога да потърся в интернет."},
		{Role: openai.ChatMessageRoleUser, Content: "да"},
	}
	assert.False(t, o.relationTurn("да", offer, tools, false, false, false, turn), "a yes to the internet")
	assert.True(t, o.relationTurn("да", offer[2:], tools, false, false, false, turn), "a yes with no offer before it")

	_, explaining := withTurn(context.Background(), "s", false)
	explaining.setExplain("стоицизъм")
	assert.False(t, o.relationTurn("Здравей мило", nil, tools, false, false, false, explaining), "an explanation")
	_, more := withTurn(context.Background(), "s", false)
	more.setMore(moreNext)
	assert.False(t, o.relationTurn("Здравей мило", nil, tools, false, false, false, more), "more of a book")
}

// setRelationLevel puts the person on level.
func setRelationLevel(t *testing.T, e *attachmentEnv, userID uuid.UUID, level int16) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, e.db.Queries.EnsureRelationLevel(ctx, db.EnsureRelationLevelParams{UserID: userID, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}))
	for from := int16(1); from < level; from++ {
		n, err := e.db.Queries.RaiseRelationLevel(ctx, db.RaiseRelationLevelParams{UserID: userID, FromLevel: from, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)})
		require.NoError(t, err)
		require.EqualValues(t, 1, n)
	}
}

// The whole way: the person's level goes next to his message (the copy for the model only), and
// the 4th reply of the conversation gets the line.
func TestTheLevelGoesNextToTheMessage(t *testing.T) {
	for name, tc := range map[string]struct {
		on      bool
		level   int16
		replies int
		want    string
	}{
		"off":                       {false, 3, 0, ""},
		"no level yet":              {true, 0, 0, ""},
		"level 1":                   {true, 1, 0, ""},
		"level 2":                   {true, 2, 3, relationNoteLevel2},
		"level 3, the first reply":  {true, 3, 0, relationNoteLevel3},
		"level 3, the fourth reply": {true, 3, 3, relationNoteLevel3Line},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAttachmentEnv(t)
			model := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Здравей и на теб.")}}
			o := orchestratorWith(t, e, model)
			if tc.on {
				o.WithRelationLevels()
			}
			if tc.level > 0 {
				setRelationLevel(t, e, e.userID, tc.level)
			}
			session := "relation-" + strings.ReplaceAll(name, " ", "-")
			for i := 0; i < tc.replies; i++ {
				for _, role := range []string{"user", "assistant"} {
					_, err := e.db.Queries.CreateMessage(context.Background(), db.CreateMessageParams{
						UserID: e.userID, SessionID: session, Role: role, Content: "по-рано " + role,
					})
					require.NoError(t, err)
				}
			}

			out := liftChat(t, o, e, session, "Здравей мило")

			assert.Contains(t, out, "Здравей и на теб.")
			last := liftLastUser(t, model)
			if tc.want == "" {
				assert.NotContains(t, last, relationNoteStart)
				return
			}
			assert.True(t, strings.HasSuffix(last, "\n\n"+tc.want), last)
			assert.Equal(t, 1, strings.Count(last, relationNoteStart), "one note of the level")
			assert.Equal(t, "Здравей мило", strings.TrimSpace(withoutClosingNote(last)), "the notes are not his words")
		})
	}
}

// A search the code forces on level 3: no note.
func TestATaskOnLevelThreeGetsNoNote(t *testing.T) {
	e := newAttachmentEnv(t)
	model := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Не намерих.")}}
	o := orchestratorWith(t, e, model).WithRelationLevels()
	setRelationLevel(t, e, e.userID, 3)

	liftChat(t, o, e, "relation-task", "Потърси в интернет кога е мачът")

	assert.NotContains(t, liftLastUser(t, model), relationNoteStart)
	require.NotNil(t, model.Requests[0].ToolChoice, "the search is forced as without the level")
}
