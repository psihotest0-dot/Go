package agent

import (
	"context"
	"testing"

	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

// healthBook puts a book of one category with these passages into the library.
func (e *toolEnv) healthBook(t *testing.T, name, category string, texts ...string) {
	t.Helper()
	ctx := context.Background()
	file, err := e.db.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: e.userID, FileName: name, FileHash: "hash-" + name,
		MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)
	_, err = e.db.SqlDB.ExecContext(ctx, `UPDATE ingested_files SET category = $1 WHERE id = $2`, category, file.ID)
	require.NoError(t, err)
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, texts, false)
	require.NoError(t, err)
	arg := db.CreateDocumentChunksBatchParams{EmbeddingModel: config.DefaultEmbedModel}
	for i, text := range texts {
		arg.FileIds = append(arg.FileIds, file.ID)
		arg.UserIds = append(arg.UserIds, e.userID)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vectors[i]))
		arg.ChunkTypes = append(arg.ChunkTypes, "raw_text")
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(ctx, arg))
}

func TestTheBooksSayWhetherASubjectIsOfHealth(t *testing.T) {
	e := newToolEnv(t)
	ctx := context.Background()
	o := routed(say("локално"), say("облак"), true).WithExplainHealth(true)
	o.retrieval = retrieval.NewRetrievalService(e.db, &llm.MockEmbedder{})

	assert.False(t, o.aboutHealth(ctx, e.userID, "апендицит"), "an empty library knows nothing of health")
	e.healthBook(t, "finance.pdf", "economics", "Апендицит няма в тази книга.", "Лихвата е цена на парите.")
	assert.False(t, o.aboutHealth(ctx, e.userID, "апендицит"), "no book of medicine")
	e.healthBook(t, "cook.pdf", "medicine", "Апендицит: възпаление на апендикса.")
	assert.False(t, o.aboutHealth(ctx, e.userID, "апендицит"), "one passage of a book of medicine is not enough")
	e.healthBook(t, "doctor.pdf", "medicine", "Болката при апендицит започва около пъпа.")
	assert.True(t, o.aboutHealth(ctx, e.userID, "апендицит"), "two passages from books of medicine")

	assert.False(t, o.aboutHealth(ctx, e.userID, ""), "a turn that explains nothing")
	assert.False(t, o.WithExplainHealth(false).aboutHealth(ctx, e.userID, "апендицит"), "the setting is off")
	o.WithExplainHealth(true).paid = nil
	assert.False(t, o.aboutHealth(ctx, e.userID, "апендицит"), "there is no paid model")
	o.WithPaidModel(say("облак"), "deepseek-flash", true)
	gone, cancel := context.WithCancel(ctx)
	cancel()
	assert.False(t, o.aboutHealth(gone, e.userID, "апендицит"), "a library that cannot be searched keeps the explanation at home")
}

// The whole way: the message, the search of its subject, the model of the turn.
func TestATurnThatExplainsHealthIsMarked(t *testing.T) {
	e := newAttachmentEnv(t)
	e.healthBook(t, "doctor.pdf", "medicine", "Апендицит: възпаление на апендикса.", "Болката при апендицит започва около пъпа.")
	o := orchestratorWith(t, e, answeringModel()).WithPaidModel(say("облак"), "deepseek-flash", true).WithExplainHealth(true)
	for message, health := range map[string]bool{"Какво е апендицит?": true, "Нещо ме боли коремът": false} {
		storeTurnMessages(t, e, "s", [2]string{"user", message})
		prep, err := o.prepareTurn(context.Background(), e.userID, ChatRequest{SessionID: "s", Content: message}, false)
		require.NoError(t, err)
		assert.Equal(t, health, prep.turn.explainsHealth(), message)
		paid, reason := o.routeToPaid(prep.ctx, prep.messages, prep.tools)
		if health {
			assert.True(t, paid)
			assert.Equal(t, "explain_health", reason)
		}
	}
}

// setExplainTask gives a turn made by hand what prepareTurn gives a real one (paid_task.go).
func setExplainTask(o *Orchestrator, turn *turnState, messages []openai.ChatCompletionMessage) {
	if kind := o.explainKind(turn); kind != "" {
		turn.setPaidTask(&paidTask{kind: kind, messages: messages, turnLen: len(messages), asked: messages[len(messages)-1].Content})
	}
}

func TestOnlyAnExplanationAboutHealthGoesToThePaidModel(t *testing.T) {
	const message = "Какво е апендицит?"
	explain := func(t *testing.T, o *Orchestrator, ctx context.Context, subject string, health bool) string {
		t.Helper()
		ctx, turn := withTurn(ctx, "s")
		turn.setExplain(subject)
		turn.setExplainHealth(health)
		messages := []openai.ChatCompletionMessage{{Role: openai.ChatMessageRoleUser, Content: message}}
		setExplainTask(o, turn, messages)
		content, _, err := o.generateResponse(ctx, messages, nil, nil)
		require.NoError(t, err)
		return content
	}
	o := func(health bool) *Orchestrator {
		return routed(say("локално"), say("облак"), true).WithExplainHealth(health)
	}

	cloud, local := routeCount("paid", "explain_health"), routeCount("local", "explain_local")
	assert.Equal(t, "облак", explain(t, o(true), context.Background(), "апендицит", true))
	assert.EqualValues(t, 1, routeCount("paid", "explain_health")-cloud)
	assert.Equal(t, "локално", explain(t, o(true), context.Background(), "горутините в Go", false), "the others stay at home")
	assert.EqualValues(t, 1, routeCount("local", "explain_local")-local)

	assert.Equal(t, "локално", explain(t, o(false), context.Background(), "апендицит", true), "the setting is off")
	assert.Equal(t, "локално", explain(t, o(true), WithLLMChoice(context.Background(), no()), "апендицит", true), "the button of the conversation decides first")

	_, turn := withTurn(context.Background(), "s")
	turn.setExplainHealth(true)
	assert.False(t, turn.explainsHealth(), "a turn that explains nothing is not about health")
}
