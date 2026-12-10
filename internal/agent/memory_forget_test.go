package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

type forgetEnv struct {
	*taskRunEnv
	chat *llm.MockLLM
}

func newForgetEnv(t *testing.T, memories ...string) *forgetEnv {
	t.Helper()
	e := newAttachmentEnv(t)
	chat := answeringModel()
	o := orchestratorWith(t, e, chat)
	t.Cleanup(o.summaryWG.Wait)
	env := &forgetEnv{taskRunEnv: &taskRunEnv{attachmentEnv: e, o: o}, chat: chat}
	for _, content := range memories {
		_, err := e.db.Queries.CreateMemory(context.Background(), db.CreateMemoryParams{
			UserID: e.userID, Content: content, Status: "active", Embedding: pgvector.NewVector(mockVector(t, content)),
			EmbeddingModel: config.DefaultEmbedModel, Importance: 5, ContentHash: uuid.NewString(),
		})
		require.NoError(t, err)
	}
	return env
}

func (e *forgetEnv) tell(t *testing.T, message string) string {
	t.Helper()
	return streamedText(t, e.say(t, "forget", message))
}

// memories are the contents of the user's memories, in no order.
func (e *forgetEnv) memories(t *testing.T) []string {
	t.Helper()
	rows, err := e.db.Queries.GetMemories(context.Background(), db.GetMemoriesParams{UserID: e.userID})
	require.NoError(t, err)
	var out []string
	for _, m := range rows {
		out = append(out, m.Content)
	}
	return out
}

// P103: "забрави, че …" had no road; the model, with no tool to delete a memory, could only say it
// had forgotten. The code shows the memory and deletes it after the yes.
func TestAMemoryIsShownAndForgottenAfterTheYes(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе", "Ивайло живее във Варна")

	out := e.tell(t, "Забрави, че обичам кафе")
	assert.Contains(t, out, forgetOneHead+"\n„Ивайло обича кафе“")
	assert.NotContains(t, out, "Варна")
	assert.True(t, AwaitsYes(out), "Telegram puts the buttons under it")
	assert.Empty(t, e.chat.Requests, "the chat model was not asked")
	assert.Len(t, e.memories(t), 2, "nothing is deleted before the yes")

	out = e.tell(t, "да")
	assert.Equal(t, "Забравих ✅\n„Ивайло обича кафе“", out)
	assert.ElementsMatch(t, []string{"Ивайло живее във Варна"}, e.memories(t))

	out = e.tell(t, "да")
	assert.NotContains(t, out, "Забравих", "a second yes forgets nothing more")
	assert.ElementsMatch(t, []string{"Ивайло живее във Варна"}, e.memories(t))
}

// "Забрави го" is the yes to the question, although "забрави" alone is a no to the other questions.
func TestForgetItIsTheYesAndNoKeepsIt(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе", "Ивайло пуши")

	e.tell(t, "забрави, че пуша")
	assert.Equal(t, "Добре, помня го.", e.tell(t, "не"))
	assert.Len(t, e.memories(t), 2)

	e.tell(t, "забрави, че пуша")
	assert.Contains(t, e.tell(t, "забрави го"), "Забравих ✅\n„Ивайло пуши“")
	assert.ElementsMatch(t, []string{"Ивайло обича кафе"}, e.memories(t))
}

// P133: a message that only begins with "Добре" or "Да" is no yes; after "Да го забравя ли? Изтрива
// се завинаги." it deleted the memory for good.
func TestPraiseAfterTheQuestionForgetsNothing(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе")

	for _, message := range []string{"Добре се справяш", "Да идеш да ми купиш цигари 😁", "Добре ,кажи ми какво пише там"} {
		e.tell(t, "Забрави, че обичам кафе")
		out := e.tell(t, message)
		assert.NotContains(t, out, "Забравих", message)
		assert.Len(t, e.memories(t), 1, message)
	}

	e.tell(t, "Забрави, че обичам кафе")
	assert.Contains(t, e.tell(t, "Да, изтрий го 👍"), "Забравих ✅")
	assert.Empty(t, e.memories(t))
}

func TestOfSeveralMemoriesOnlyTheChosenAreForgotten(t *testing.T) {
	e := newForgetEnv(t, "Ивайло има куче на име Рекс", "Ивайло има котка", "Ивайло живее във Варна")

	out := e.tell(t, "забрави, че имам")
	require.Contains(t, out, forgetManyHead)
	assert.NotContains(t, out, "Варна", "only the memories with the most words in common")
	assert.False(t, AwaitsYes(out), "no yes or no: the numbers")
	shown, many, ok := forgetQuestion([]openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleAssistant, Content: out}})
	require.True(t, ok)
	require.True(t, many)
	require.Len(t, shown, 2)

	assert.Contains(t, e.tell(t, "да"), "Кои от тях?", "a yes to several does not say which")
	assert.Contains(t, e.tell(t, "7"), "Номерата са от 1 до 2.")
	assert.Len(t, e.memories(t), 3)

	assert.Equal(t, "Забравих ✅\n„"+shown[1]+"“", e.tell(t, "2"))
	assert.ElementsMatch(t, []string{shown[0], "Ивайло живее във Варна"}, e.memories(t))
}

// Only the memories with the most words in common: "има" of the newer one does not put it next to
// "има куче".
func TestOnlyTheBestMatchIsShown(t *testing.T) {
	e := newForgetEnv(t, "Ивайло има куче", "Ивайло има котка")
	out := e.tell(t, "забрави, че имам куче")
	assert.Contains(t, out, forgetOneHead+"\n„Ивайло има куче“")
	assert.NotContains(t, out, "котка")
}

func TestAllForgetsEveryMemoryShown(t *testing.T) {
	e := newForgetEnv(t, "Ивайло има куче", "Ивайло има котка", "Ивайло живее във Варна")
	e.tell(t, "забрави, че имам")
	out := e.tell(t, "всички")
	assert.Contains(t, out, "„Ивайло има куче“")
	assert.Contains(t, out, "„Ивайло има котка“")
	assert.ElementsMatch(t, []string{"Ивайло живее във Варна"}, e.memories(t))
}

func TestNothingIsForgottenWhenNothingMatches(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе")
	out := e.tell(t, "Забрави, че карам ски")
	assert.Contains(t, out, "Не намерих спомен за „карам ски“, нищо не е изтрито.")
	assert.Len(t, e.memories(t), 1)
}

// Another message after the question leaves it: a later "да" is not taken as its answer.
func TestTheQuestionIsLeftByAnotherMessage(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе")
	e.tell(t, "забрави, че обичам кафе")
	e.tell(t, "как си днес?")
	assert.NotEmpty(t, e.chat.Requests, "the model answered that")
	e.tell(t, "да")
	assert.Len(t, e.memories(t), 1)
}

// What the person saw is what is deleted: a memory gone in between is said so.
func TestAMemoryGoneMeanwhileIsSaidSo(t *testing.T) {
	e := newForgetEnv(t, "Ивайло обича кафе")
	e.tell(t, "забрави, че обичам кафе")
	_, err := e.db.Pool.Exec(context.Background(), "DELETE FROM memories WHERE user_id = $1", e.userID)
	require.NoError(t, err)
	assert.Equal(t, "Вече ги нямаше в спомените:\n„Ивайло обича кафе“", e.tell(t, "да"))
}

func TestAQuestionShowsAFewMemoriesAtMost(t *testing.T) {
	var memories []string
	for i := range forgetListed + 2 {
		memories = append(memories, fmt.Sprintf("Ивайло има книга номер %d", i))
	}
	e := newForgetEnv(t, memories...)
	out := e.tell(t, "забрави, че имам книга")
	assert.Contains(t, out, fmt.Sprintf("%d. „", forgetListed))
	assert.NotContains(t, out, fmt.Sprintf("%d. „", forgetListed+1))
	assert.Contains(t, out, "(още 2 със същите думи")
}
