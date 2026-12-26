package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/llm"
)

// curiousTalk is a conversation of the person's messages and her replies, in turns.
func curiousTalk(replies ...string) []openai.ChatCompletionMessage {
	var out []openai.ChatCompletionMessage
	for _, r := range replies {
		out = append(out,
			openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "И какво от това?"},
			openai.ChatCompletionMessage{Role: openai.ChatMessageRoleAssistant, Content: r})
	}
	return append(out, openai.ChatCompletionMessage{Role: openai.ChatMessageRoleUser, Content: "Ще сготвя супа"})
}

func TestAQuestionIsWantedAfterTwoRepliesWithoutOne(t *testing.T) {
	assert.False(t, wantsQuestion(nil))
	assert.False(t, wantsQuestion(curiousTalk("Супер.")), "one reply is too early")
	assert.True(t, wantsQuestion(curiousTalk("Супер.", "Добре.")), "his own questions do not count")
	assert.True(t, wantsQuestion(curiousTalk("Как си?", "Супер.", "Добре.")))
	assert.False(t, wantsQuestion(curiousTalk("Супер.", "Как мина?")))
	assert.False(t, wantsQuestion(curiousTalk("Как мина? Кажи ми.", "Добре.")), "the last but one asked")
}

func TestTheQuestionIsNotAskedForOnASadMessageOrCode(t *testing.T) {
	quiet := curiousTalk("Супер.", "Добре.")
	on := (&Orchestrator{}).WithCuriousReplies()

	assert.Equal(t, strings.TrimSpace(closingNoteQuestion), on.curiousNote("Ще сготвя супа", quiet, nil))
	assert.Equal(t, strings.TrimSpace(closingNoteLightQuestion), on.curiousNote("Добро утро", quiet, nil), "light talk has its own")
	assert.Empty(t, on.curiousNote("Писна ми от тая работа", quiet, nil))
	assert.Empty(t, on.curiousNote("Виж това ```go\nx := 1\n```", quiet, nil))
	assert.Empty(t, on.curiousNote("Ще сготвя супа", curiousTalk("Супер.", "Каква супа?"), nil))
	assert.Empty(t, (&Orchestrator{}).curiousNote("Ще сготвя супа", quiet, nil), "off")
	for _, night := range []string{
		"Ще си лягам, че едвам гледам", "Лека нощ, до утре", "Ще хапна и ще лягам след това", "Лягам си, утре ще продължим", "Отивам да спя", "време е да лягам",
	} {
		assert.Empty(t, on.curiousNote(night, quiet, nil), night)
	}
	for _, story := range []string{"Вчера си легнах късно, днес едвам гледам", "Заспал съм и спах чак до вечерта", "Полегнах малко следобед"} {
		assert.NotEmpty(t, on.curiousNote(story, quiet, nil), story)
	}
}

func TestTheStockPhrasesLeaveHerOldReplies(t *testing.T) {
	for name, tc := range map[string]struct{ in, want string }{
		"a wish at the end":          {"Супата е добра идея. Надявам се да ти хареса.", "Супата е добра идея."},
		"a wish in the middle":       {"Леле. Надявам се да мине. Кажи ми после!", "Леле. Кажи ми после!"},
		"an opening alone":           {"Разбирам те. Шефът ти прекалява.", "Шефът ти прекалява."},
		"an opening before a dash":   {"Напълно те разбирам – почивката е важна.", "Почивката е важна."},
		"an opening with a comma":    {"Чувам те, денят е бил дълъг.", "Денят е бил дълъг."},
		"there is something in this": {"Има нещо успокояващо в това да готвиш. Аз обичам супа.", "Аз обичам супа."},
		"I am here":                  {"Почини си. Винаги съм тук за теб.", "Почини си."},
		"paragraphs stay":            {"Първо.\n\nНадявам се да спиш.\n\nВторо.", "Първо.\n\nВторо."},
		"a paragraph ends with one":  {"Първо. Надявам се да спиш.\n\nВторо.", "Първо. \n\nВторо."},
		"nothing else to say":        {"Надявам се да спиш добре.", "Надявам се да спиш добре."},
		"code stays":                 {"Надявам се да помогне:\n```go\nx := 1\n```", "Надявам се да помогне:\n```go\nx := 1\n```"},
		"nothing stock":              {"  В .env стои 3.14 ... и толкова!\n\n\n\nКрай ?!", "  В .env стои 3.14 ... и толкова!\n\n\n\nКрай ?!"},
		"dots next to one":           {".env е тайна. Надявам се да помниш.\n...и толкова.", ".env е тайна. ...и толкова."},
		"a word that only begins so": {"Разбирам темата. Има нещо ново. Надявамс.", "Разбирам темата. Има нещо ново. Надявамс."},
	} {
		assert.Equal(t, tc.want, withoutStock(tc.in), name)
	}
}

func TestOnlyHerRepliesAreCleanedAndOnlyInTheCopy(t *testing.T) {
	history := []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "Добре е. Надявам се да вали."},
		{Role: openai.ChatMessageRoleAssistant, Content: "И аз. Надявам се да вали."},
	}

	out := withoutStockPhrases(history)

	assert.Equal(t, "Добре е. Надявам се да вали.", out[0].Content, "his words stay")
	assert.Equal(t, "И аз.", out[1].Content)
	assert.Equal(t, "И аз. Надявам се да вали.", history[1].Content, "the history itself is not changed")
}

// curiousEnv is a conversation with two stored replies without a question.
func curiousEnv(t *testing.T, on bool, first, second string) (*attachmentEnv, *llm.MockLLM, *Orchestrator) {
	t.Helper()
	e := newAttachmentEnv(t)
	at := time.Now().Add(-10 * time.Minute)
	for i, m := range []struct{ role, content string }{
		{"user", "Днес почивам"}, {"assistant", first}, {"user", "Ходих до пазара"}, {"assistant", second},
	} {
		_, err := e.db.SqlDB.ExecContext(context.Background(),
			`INSERT INTO messages (user_id, session_id, role, content, created_at, is_analyzed) VALUES ($1, 'curious', $2, $3, $4, true)`,
			e.userID, m.role, m.content, at.Add(time.Duration(i)*time.Minute))
		require.NoError(t, err)
	}
	model := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Супа от какво?")}}
	o := orchestratorWith(t, e, model)
	o.questionEvery = 4
	if on {
		o.WithCuriousReplies()
	}
	t.Cleanup(o.summaryWG.Wait)
	return e, model, o
}

// The whole way: the rule of the prompt, the note, the cleaned copy and the stored conversation.
func TestALivelierReplyFromEndToEnd(t *testing.T) {
	e, model, o := curiousEnv(t, true, "Почивката е добра идея. Надявам се да поспиш.", "Пазарът е весело място.")

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	msgs := model.Requests[0].Messages
	assert.Contains(t, msgs[0].Content, "Answer exactly what he said")
	assert.NotContains(t, msgs[0].Content, "End the reply with a statement")
	last := liftLastUser(t, model)
	assert.Equal(t, 1, strings.Count(last, "[Note for the answer"), "one note, not the old dose too: "+last)
	assert.Contains(t, last, closingNoteQuestion)
	assert.Equal(t, "Ще сготвя супа", withoutClosingNote(last), "the note is not his words")
	var replies []string
	for _, m := range msgs {
		if m.Role == openai.ChatMessageRoleAssistant {
			replies = append(replies, m.Content)
		}
	}
	assert.Equal(t, []string{"Почивката е добра идея.", "Пазарът е весело място."}, replies)

	stored := storedReplies(t, e, "curious")
	assert.Equal(t, []string{"Почивката е добра идея. Надявам се да поспиш.", "Пазарът е весело място.", "Супа от какво?"}, stored,
		"the stored conversation is as it was")

	// Her reply had a question: the next one has no note.
	model.Requests = nil
	liftChat(t, o, e, "curious", "От тиква")
	assert.Equal(t, "От тиква", liftLastUser(t, model))
}

func TestWithTheSwitchOffNothingChanges(t *testing.T) {
	e, model, o := curiousEnv(t, false, "Почивката е добра идея. Надявам се да поспиш.", "Пазарът е весело място.")

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	msgs := model.Requests[0].Messages
	assert.Contains(t, msgs[0].Content, "End the reply with a statement")
	assert.NotContains(t, msgs[0].Content, "Answer exactly what he said")
	assert.Contains(t, liftLastUser(t, model), closingNoteStatement, "the old dose")
	assert.Contains(t, msgs[2].Content, "Надявам се да поспиш.")
}

func TestNoQuestionIsAskedForOnATask(t *testing.T) {
	e, model, o := curiousEnv(t, true, "Добре.", "Супер.")

	liftChat(t, o, e, "curious", "Запомни, че утре съм на зъболекар")

	assert.NotContains(t, liftLastUser(t, model), closingNoteQuestion)
}

// The day he hurt her: the reproach has its own ending, so no question next to it.
func TestNoQuestionNextToAReproach(t *testing.T) {
	e, model, o := curiousEnv(t, true, "Добре.", "Супер.")
	o.WithRelationLevels().WithRelationThoughts()
	r := &relationThoughtsEnv{attachmentEnv: e, model: model, o: o, ctx: context.Background()}
	r.reproach(t, true)
	r.hurtDay(t, personDay(time.Now()).AddDate(0, 0, -1))

	liftChat(t, o, e, "curious", "Ще сготвя супа")

	last := liftLastUser(t, model)
	require.Contains(t, last, relationReproachNoteStart)
	assert.NotContains(t, last, closingNoteQuestion)
}

// storedReplies are her replies of the conversation as they are stored, the oldest first.
func storedReplies(t *testing.T, e *attachmentEnv, session string) []string {
	t.Helper()
	rows, err := e.db.SqlDB.QueryContext(context.Background(),
		`SELECT content FROM messages WHERE user_id = $1 AND session_id = $2 AND role = 'assistant' ORDER BY created_at`, e.userID, session)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}
