package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/prompts"
)

func writeDiaryEntry(t *testing.T, e *attachmentEnv, userID uuid.UUID, event, lesson string) {
	t.Helper()
	n, err := e.db.Queries.CreateDiaryEntry(context.Background(), db.CreateDiaryEntryParams{
		UserID: userID, SessionID: "s-diary", MessageID: uuid.New(), Kind: "praise",
		HisWords: "браво", Event: event, Lesson: lesson,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
}

// The newest entries of her diary reach the prompt in their own section, next to the notes on how
// we talk: the lesson first, then the event, the newest first, at most diaryPromptEntries.
func TestTheNewestEntriesOfTheDiaryAreInTheirOwnSectionOfThePrompt(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	ctx := context.Background()
	for _, word := range []string{"ПЪРВИ", "ВТОРИ", "ТРЕТИ", "ЧЕТВЪРТИ"} {
		writeDiaryEntry(t, e, e.userID, "СЛУЧКА-"+word+" стана днес", "ИЗВОД-"+word+" за мен")
	}
	other := e.newUserForTest(t)
	writeDiaryEntry(t, e, other, "ЧУЖДА-СЛУЧКА стана днес", "ЧУЖД-ИЗВОД за мен")
	storeTurnMessages(t, e, "s-diary", [2]string{"user", "здрасти"})

	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "s-diary", Content: "здрасти"}, false)
	require.NoError(t, err)
	system := prep.messages[0].Content

	section := "### Моят дневник — какво научих за себе си от разговорите ни (последните записи):\n"
	require.Contains(t, system, section)
	assert.Contains(t, system, section+
		"- ИЗВОД-ЧЕТВЪРТИ за мен (случка: СЛУЧКА-ЧЕТВЪРТИ стана днес)\n"+
		"- ИЗВОД-ТРЕТИ за мен (случка: СЛУЧКА-ТРЕТИ стана днес)\n"+
		"- ИЗВОД-ВТОРИ за мен (случка: СЛУЧКА-ВТОРИ стана днес)\n"+
		"Това са мои бележки за мен самата.")
	assert.NotContains(t, system, "ИЗВОД-ПЪРВИ", "only the newest entries")
	assert.NotContains(t, system, "ЧУЖД-ИЗВОД", "the diary of another person")
	assert.Less(t, strings.Index(system, "### Моят дневник"), strings.Index(system, "Current date"),
		"the diary changes only with a new entry: it stands in the shared beginning, before the date")
}

// A long entry is cut to its share of the budget; the lesson, which comes first, stays whole.
func TestALongEntryOfTheDiaryIsCutAfterItsLesson(t *testing.T) {
	e := newAttachmentEnv(t)
	o := orchestratorWith(t, e, answeringModel())
	long := "ДЪЛГА-СЛУЧКА " + strings.Repeat("и още нещо ", 40) + "КРАЙ-НА-СЛУЧКАТА"
	event := string([]rune(long)[:390]) // runes: the table holds up to 400 of them
	writeDiaryEntry(t, e, e.userID, event, "ИЗВОДЪТ-ОСТАВА цял")
	storeTurnMessages(t, e, "s-diary", [2]string{"user", "здрасти"})

	prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s-diary", Content: "здрасти"}, false)
	require.NoError(t, err)
	system := prep.messages[0].Content
	assert.Contains(t, system, "- ИЗВОДЪТ-ОСТАВА цял (случка: ДЪЛГА-СЛУЧКА")
	line := system[strings.Index(system, "- ИЗВОДЪТ-ОСТАВА"):]
	line = line[:strings.Index(line, "\n")]
	assert.Equal(t, maxDiaryChars+len("- "), len([]rune(line)), "an item is cut to maxDiaryChars")
	assert.True(t, strings.HasSuffix(line, "…"), "and says that it was cut")
}

func TestNoDiaryNoSection(t *testing.T) {
	previous := prompts.GlobalManager
	prompts.Init("")
	t.Cleanup(func() { prompts.GlobalManager = previous })
	without, err := buildSystemPrompt(chatContext{StyleNotes: []string{"БЕЛЕЖКА"}, TopMemories: []string{"ФАКТ"}})
	require.NoError(t, err)
	assert.NotContains(t, without.Content, "Моят дневник")
	assert.NotContains(t, without.Content, "не казвам, че съм си записала")
	// The prompt without a diary is the one before the diary: the section adds no line of its own.
	assert.Contains(t, without.Content, "- БЕЛЕЖКА\n\n\n\n### Базови профилни факти")
}
