package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

// The summary of the live run of 2026-12-13 where Lili answered "I cannot find it".
var keysSummary = strings.Join([]string{
	"- Ключовете за мазето са в синята кутия на шкафа.",
	"- Потребителят е хапнал супа на обяд.",
	"- Навън е студено и мрачно.",
	"- Колегата на потребителя отново закъснява.",
	"- Братът на потребителя му се обади.",
}, "\n")

func TestConversationMatchesFindsTheLineOfTheQuestion(t *testing.T) {
	lines := summaryPoints(keysSummary)

	for _, query := range []string{"ключове за мазето", "Къде оставих ключовете за мазето?", "ключ мазе", "мазето"} {
		got := conversationMatches(lines, query, 3)
		require.NotEmpty(t, got, query)
		assert.Equal(t, "- Ключовете за мазето са в синята кутия на шкафа.", got[0], query)
	}
}

func TestConversationMatchesNeedsAWordOfTheTopic(t *testing.T) {
	lines := summaryPoints(keysSummary)

	assert.Empty(t, conversationMatches(lines, "какво казах вчера", 3), "only words that carry no topic")
	assert.Empty(t, conversationMatches(lines, "любимият ми цвят", 3), "nothing of the topic was said")
	assert.Empty(t, conversationMatches(lines, "потребителят", 3), "every point names the user: not a topic")
	assert.Empty(t, conversationMatches(nil, "ключове", 3))
	assert.Empty(t, conversationMatches(lines, "ключове", 0))
}

func TestConversationMatchesRanksByWordsThenTheLaterLine(t *testing.T) {
	lines := []string{
		"- Ключовете са у брат ми.",
		"- Ключовете за мазето са в синята кутия.",
		"- Ключовете от колата са на масата.",
	}

	got := conversationMatches(lines, "ключовете за мазето", 2)
	assert.Equal(t, []string{"- Ключовете за мазето са в синята кутия.", "- Ключовете от колата са на масата."}, got,
		"two shared words first, then the later of the equals")
}

func TestSameStemComparesTheStartOfTheWords(t *testing.T) {
	assert.True(t, sameStem("ключове", "ключовете"))
	assert.True(t, sameStem("мазе", "мазето"))
	assert.False(t, sameStem("маза", "мазето"))
	assert.False(t, sameStem("кол", "колата"), "too short to compare")
}

func TestConversationLinesAreTheSummaryAndTheGap(t *testing.T) {
	gap := []db.Message{
		{Role: openai.ChatMessageRoleUser, Content: "Паркирах на   ниво 3,\nмясто 47"},
		{Role: openai.ChatMessageRoleAssistant, Content: "Запомних."},
		{Role: openai.ChatMessageRoleUser, Content: "  "},
	}

	got := conversationLines("- първа точка\n\n- втора точка", gap)
	assert.Equal(t, []string{"- първа точка", "- втора точка", "Потребителят: Паркирах на ниво 3, място 47", "Ти: Запомних."}, got)
}

func TestConversationRecallOutsideATurnFindsNothing(t *testing.T) {
	var turn *turnState
	turn.setConversation([]string{"ключове"})
	assert.Empty(t, turn.conversationRecall("ключове"))
}

func TestConversationRecallCutsALongLine(t *testing.T) {
	turn := &turnState{}
	turn.setConversation([]string{"ключовете " + strings.Repeat("я", 2000)})

	got := turn.conversationRecall("ключове")
	require.Len(t, got, 1)
	assert.LessOrEqual(t, len([]rune(got[0])), maxRecallLineRunes+1)
}

// TestATurnSearchesWhatLeftTheWindow: a chat turn gives search_memories what left the window -
// here the first message, not yet in a summary - and the model reads it in the tool's result.
func TestATurnSearchesWhatLeftTheWindow(t *testing.T) {
	e := newAttachmentEnv(t)
	start := time.Now().Add(-time.Hour)
	for i := range 30 {
		role, content := "user", fmt.Sprintf("стар-ред-%02d", i)
		if i%2 == 1 {
			role = "assistant"
		}
		if i == 0 {
			content = "Ключовете за мазето са в синята кутия на шкафа."
		}
		_, err := e.db.SqlDB.ExecContext(context.Background(),
			`INSERT INTO messages (user_id, session_id, role, content, created_at) VALUES ($1, $2, $3, $4, $5)`,
			e.userID, "recall1", role, content, start.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	model := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
		{toolCallChunk(0, "call-1", "search_memories", `{"query":"ключове за мазето"}`)},
		{textChunk("В синята кутия.")},
	}}
	o := orchestratorWith(t, e, model)

	liftChat(t, o, e, "recall1", "Къде оставих ключовете за мазето?")
	o.summaryWG.Wait()

	require.GreaterOrEqual(t, len(model.Requests), 2, "the model got the result of its search")
	var result string
	for _, m := range model.Requests[1].Messages {
		if m.Role == openai.ChatMessageRoleTool {
			result += m.Content
		}
	}
	assert.Contains(t, result, "Потребителят: Ключовете за мазето са в синята кутия на шкафа.")
	assert.Contains(t, result, conversationRecallSource)
}

// TestSearchMemoriesFindsWhatWasSaidInTheConversation: the user has no memory of it, the
// conversation does; the search gives it back, marked, and the tool log tells them apart.
func TestSearchMemoriesFindsWhatWasSaidInTheConversation(t *testing.T) {
	e := newToolEnv(t)
	ctx, turn := e.turn("sess", false)
	turn.setConversation(summaryPoints(keysSummary))

	args := map[string]interface{}{"query": "ключове за мазето"}
	res, err := e.reg.ExecuteTool(ctx, "search_memories", args)
	require.NoError(t, err)

	rows := res.(map[string]interface{})["results"].([]map[string]interface{})
	require.Len(t, rows, 1)
	assert.Equal(t, "- Ключовете за мазето са в синята кутия на шкафа.", rows[0]["content"])
	assert.Equal(t, conversationRecallSource, rows[0]["source"])
	// How to name the source: "нашите спомени" and "напомних си" were said (2026-12-13).
	assert.Equal(t, conversationRecallNote, res.(map[string]interface{})["note"])
	assert.Equal(t, `search_memories "ключове за мазето": 0 memories, 1 lines of this conversation`,
		toolLogLine("search_memories", args, res, 100))

	// Another topic: nothing of the conversation is added, and no note.
	res, err = e.reg.ExecuteTool(ctx, "search_memories", map[string]interface{}{"query": "любим цвят"})
	require.NoError(t, err)
	assert.Empty(t, res.(map[string]interface{})["results"])
	assert.NotContains(t, res.(map[string]interface{}), "note")

	// A memory comes with the day he said it (P179, package G); a line of the conversation has none.
	content := "Ивайло държи ключове за мазето в кутия."
	saved, err := e.db.Queries.CreateMemory(ctx, db.CreateMemoryParams{UserID: e.userID, Content: content, Status: "active",
		Embedding: pgvector.NewVector(mockVector(t, content)), EmbeddingModel: "test", Importance: 1, ContentHash: db.GenerateHash(content)})
	require.NoError(t, err)
	said := time.Date(2026, 12, 13, 11, 40, 0, 0, time.UTC)
	_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE memories SET created_at = $1 WHERE id = $2`, said, saved.ID)
	require.NoError(t, err)
	res, err = e.reg.ExecuteTool(ctx, "search_memories", args)
	require.NoError(t, err)
	rows = res.(map[string]interface{})["results"].([]map[string]interface{})
	require.Len(t, rows, 2)
	assert.Contains(t, rows[0]["noted_on"], "неделя, 13.12.2026")
	assert.NotContains(t, rows[1], "noted_on")
}
