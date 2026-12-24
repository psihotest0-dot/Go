package agent

import (
	"context"
	"fmt"
	"math"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/retrieval"
)

// questionAtOrigin embeds every question as the first axis, so a test decides the
// distance of each memory and summary to it (see unitAt).
type questionAtOrigin struct{}

func (questionAtOrigin) EmbedTexts(_ context.Context, texts []string, _ bool) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range out {
		v := make([]float32, config.VectorDimension)
		v[0] = 1
		out[i] = v
	}
	return out, nil
}

// unitAt is a vector whose cosine distance to questionAtOrigin's answer is distance.
func unitAt(distance float64) []float32 {
	v := make([]float32, config.VectorDimension)
	cos := 1 - distance
	v[0] = float32(cos)
	v[1] = float32(math.Sqrt(1 - cos*cos))
	return v
}

type contextEnv struct {
	o      *Orchestrator
	d      *db.Database
	userID uuid.UUID
	fileID uuid.UUID
}

func newContextEnv(t *testing.T) *contextEnv {
	t.Helper()
	connString := dbtest.ConnString(t)
	t.Chdir("../..") // db.RunMigrations resolves "migrations" from the working directory
	ctx := context.Background()
	require.NoError(t, db.RunMigrations(connString))
	d, err := db.Connect(ctx, connString)
	require.NoError(t, err)
	t.Cleanup(d.Close)

	user, err := d.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, d.Pool, user.ID) })

	file, err := d.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: user.ID, FileName: "book.txt", FileHash: "hash-" + uuid.NewString(),
		MimeType: "text/plain", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)

	rs := retrieval.NewRetrievalService(d, questionAtOrigin{})
	return &contextEnv{o: &Orchestrator{db: d, retrieval: rs}, d: d, userID: user.ID, fileID: file.ID}
}

func (e *contextEnv) memory(t *testing.T, content string, importance int32, distance float64) {
	t.Helper()
	_, err := e.d.Queries.CreateMemory(context.Background(), db.CreateMemoryParams{
		UserID: e.userID, Content: content, Status: "active",
		Embedding: pgvector.NewVector(unitAt(distance)), EmbeddingModel: config.DefaultEmbedModel,
		Importance: importance, ContentHash: uuid.NewString(),
	})
	require.NoError(t, err)
}

func (e *contextEnv) summaries(t *testing.T, distances map[string]float64) {
	t.Helper()
	var arg db.CreateDocumentChunksBatchParams
	arg.EmbeddingModel = config.DefaultEmbedModel
	i := 0
	for text, distance := range distances {
		arg.FileIds = append(arg.FileIds, e.fileID)
		arg.UserIds = append(arg.UserIds, e.userID)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(unitAt(distance)))
		arg.ChunkTypes = append(arg.ChunkTypes, "concept_summary")
		arg.Metadatas = append(arg.Metadatas, "{}")
		i++
	}
	require.NoError(t, e.d.Queries.CreateDocumentChunksBatch(context.Background(), arg))
}

func (e *contextEnv) load(t *testing.T) (chatContext, []string) {
	t.Helper()
	chatCtx, memoryIDs, err := e.o.loadContext(context.Background(), e.userID, ChatRequest{SessionID: "session", Content: "зюзюфлекс"})
	require.NoError(t, err)
	return chatCtx, memoryIDs
}

// The prompt carries the profile facts at every message. While the memories are no
// more than the profile holds, "Лична памет" would only repeat them.
func TestLoadContextDoesNotRepeatTheProfile(t *testing.T) {
	e := newContextEnv(t)
	e.memory(t, "Ивайло се казва.", 5, 0.10)
	e.memory(t, "малко уморен днес", 5, 0.12)
	e.memory(t, "промени по един друг проект", 5, 0.20)

	chatCtx, memoryIDs := e.load(t)

	assert.ElementsMatch(t, []string{"Ивайло се казва.", "малко уморен днес", "промени по един друг проект"}, chatCtx.TopMemories)
	assert.Empty(t, chatCtx.Memories, "all three are in the profile already")
	assert.Empty(t, memoryIDs)
	assert.Empty(t, chatCtx.Sources)
}

// The summaries of the books do not come into the prompt or among the sources, however near the
// message is to one of them: the books come through their search or through the lift (P185).
func TestLoadContextLeavesTheSummariesOfTheBooksOut(t *testing.T) {
	e := newContextEnv(t)
	e.summaries(t, map[string]float64{"The nearest summary": 0.01, "Close summary": 0.12})

	chatCtx, _ := e.load(t)

	assert.Empty(t, chatCtx.Sources)
	prompt, err := buildSystemPrompt(chatCtx)
	require.NoError(t, err)
	assert.NotContains(t, prompt.Content, "summary")
}

// With 21 memories kept and 15 in the profile the search could find only the other six, and they stood
// next to nearly every message, whatever it was about (P190, 2026-12-23): the profile holds them all.
func TestAFewDozenMemoriesAreAllInTheProfile(t *testing.T) {
	e := newContextEnv(t)
	for i := range 39 {
		e.memory(t, fmt.Sprintf("important %d", i), 9, 0.10)
	}
	e.memory(t, "живее във Варна", 1, 0.10)

	chatCtx, memoryIDs := e.load(t)

	assert.Len(t, chatCtx.TopMemories, 40)
	assert.Contains(t, chatCtx.TopMemories, "живее във Варна")
	assert.Empty(t, chatCtx.Memories)
	assert.Empty(t, memoryIDs)
}

// Beyond the profile's limit a memory that fits the message is still found and
// shown: as a source with no measure.
func TestLoadContextStillFindsAMemoryOutsideTheProfile(t *testing.T) {
	e := newContextEnv(t)
	for i := 0; i < topMemoryLimit; i++ {
		e.memory(t, "important and far "+uuid.NewString(), 9, 0.90)
	}
	e.memory(t, "unimportant but near", 1, 0.10)

	chatCtx, memoryIDs := e.load(t)

	assert.Len(t, chatCtx.TopMemories, topMemoryLimit)
	assert.NotContains(t, chatCtx.TopMemories, "unimportant but near")
	assert.Equal(t, []string{"unimportant but near"}, chatCtx.Memories)
	assert.Len(t, memoryIDs, 1)

	require.Len(t, chatCtx.Sources, 1)
	assert.Equal(t, "memory", chatCtx.Sources[0].SourceType)
	assert.Zero(t, chatCtx.Sources[0].Score, "a memory has no distance to show")
	assert.Empty(t, chatCtx.Sources[0].ScoreType)
}

// loadContext is loadContextWithLimits with the budgets of the configuration.
// Kept for the tests only (the server does not call it).
func (o *Orchestrator) loadContext(ctx context.Context, userID uuid.UUID, req ChatRequest) (chatContext, []string, error) {
	return o.loadContextWithLimits(ctx, userID, req, o.limits())
}
