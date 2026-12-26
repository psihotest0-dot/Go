package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/taskrun"
)

// seedSummaries gives a book n summaries of concepts, as its distillation writes them.
func (e *attachmentEnv) seedSummaries(t *testing.T, file uuid.UUID, n int) {
	t.Helper()
	ctx := context.Background()
	var arg db.CreateDocumentChunksBatchParams
	arg.EmbeddingModel = config.DefaultEmbedModel
	for i := range n {
		text := fmt.Sprintf("Summary %d of the book: algorithms and data structures.", i+1)
		vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{text}, false)
		require.NoError(t, err)
		arg.FileIds = append(arg.FileIds, file)
		arg.UserIds = append(arg.UserIds, e.userID)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(1000+i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vectors[0]))
		arg.ChunkTypes = append(arg.ChunkTypes, "concept_summary")
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(ctx, arg))
}

// raw passages of a book: five make one summary of the distillation.
func rawPassages(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("Raw passage %d of the book about computers.", i+1)
	}
	return out
}

type paidBooks struct{ codeanswers.TaskRunWaker }

func (paidBooks) PaidBooks() bool { return true }

// BOOK_LLM=deepseek: who writes it, what goes out and the price are said before the yes.
func TestTheProposalOfABookNamesThePaidModelAndThePrice(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Introduction_To_Computer_Science_-_WEB.pdf", "programming", rawPassages(10)...)
	e.seedSummaries(t, book, 2)
	out := analyse(t, e.o, e.attachmentEnv, "bk0", "обобщи книгата Introduction To Computer Science")
	assert.NotContains(t, out, "DeepSeek")
	e.o.runner = paidBooks{e.o.runner}
	out = analyse(t, e.o, e.attachmentEnv, "bk0", "обобщи книгата Introduction To Computer Science")
	assert.Contains(t, out, "Пише го DeepSeek (платеният модел): при него отиват само тези бележки")
	assert.Contains(t, out, "Струва под цент.")
	assert.Contains(t, out, "Да започна ли?")
	assert.Equal(t, "обикновено под цент, най-много 3 цента", bookPrice(0.009, 0.021))
	assert.Equal(t, "обикновено около 12 цента, най-много 44", bookPrice(0.119, 0.434))
}

// The book of 2026-12-01: the button on a book the message names proposes its summary, the model is
// not asked, and the yes starts the task of the server.
func TestTheButtonOnANamedBookProposesItsSummaryAndAYesStartsIt(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Introduction_To_Computer_Science_-_WEB.pdf", "programming", rawPassages(10)...)
	e.seedSummaries(t, book, 2)

	out := analyse(t, e.o, e.attachmentEnv, "bk1", "обобщи книгата Introduction To Computer Science")
	assert.Contains(t, out, "Ще направя обобщение на „Introduction_To_Computer_Science_-_WEB.pdf“")
	assert.Contains(t, out, "2 бележки в 1 части")
	assert.Contains(t, out, "Да започна ли?")
	assert.NotContains(t, out, "Дистилацията е стигнала", "the distillation is whole")
	assert.Empty(t, e.model.Requests, "the code answers")

	out = e.say(t, "bk1", "да")
	assert.Contains(t, out, "Започнах")
	assert.Contains(t, out, "книгата част по част, после обобщението")
	assert.Equal(t, 1, e.waker.n, "the runner is woken")
	p, err := e.plans.Running(context.Background(), e.userID, "bk1")
	require.NoError(t, err)
	require.NotNil(t, p)
	assert.Equal(t, taskrun.KindBook, p.Kind)
	require.Len(t, p.Steps, 1)
	assert.Equal(t, book.String(), p.Steps[0].Ref)
	assert.Equal(t, 1, p.Steps[0].Parts)
}

// Without a name the button takes the book pinned to the conversation.
func TestTheButtonWithoutANameTakesThePinnedBook(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Psychology2e_WEB.pdf", "psychology", rawPassages(10)...)
	e.seedSummaries(t, book, 2)
	_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "bk2", FileID: book, UserID: e.userID})
	require.NoError(t, err)

	out := analyse(t, e.o, e.attachmentEnv, "bk2", "направи анализ")
	assert.Contains(t, out, "Ще направя обобщение на „Psychology2e_WEB.pdf“")
}

// "Книгата" with nothing else: the book added to the library last.
func TestTheBookIsTheOneAddedLast(t *testing.T) {
	e := newTaskRunEnv(t)
	old := e.seedBook(t, "Old.pdf", "general", rawPassages(5)...)
	e.seedSummaries(t, old, 1)
	_, err := e.db.SqlDB.Exec(`UPDATE ingested_files SET created_at = now() - interval '10 days' WHERE id = $1`, old)
	require.NoError(t, err)
	newer := e.seedBook(t, "Newer.pdf", "general", rawPassages(5)...)
	e.seedSummaries(t, newer, 1)

	out := analyse(t, e.o, e.attachmentEnv, "bk3", "обобщи книгата")
	assert.Contains(t, out, "„Newer.pdf“")

	_, err = e.db.SqlDB.Exec(`UPDATE ingested_files SET created_at = now() - interval '10 days' WHERE id = $1`, newer)
	require.NoError(t, err)
	out = analyse(t, e.o, e.attachmentEnv, "bk3b", "обобщи книгата")
	assert.Contains(t, out, bookNotFoundText, "a book of ten days ago is not \"the book\"")
}

// A book whose distillation has not run is not proposed; one half distilled is, and says so.
func TestTheDistillationOfTheBookDecides(t *testing.T) {
	e := newTaskRunEnv(t)
	e.seedBook(t, "Raw_Only.pdf", "general", rawPassages(10)...)
	out := analyse(t, e.o, e.attachmentEnv, "bk4", "обобщи книгата Raw Only")
	assert.Contains(t, out, "още няма кратки бележки от дистилацията")
	p, err := e.plans.Proposed(context.Background(), e.userID, "bk4")
	require.NoError(t, err)
	assert.Nil(t, p, "nothing is proposed")

	half := e.seedBook(t, "Half_Done.pdf", "general", rawPassages(20)...)
	e.seedSummaries(t, half, 2)
	out = analyse(t, e.o, e.attachmentEnv, "bk5", "обобщи книгата Half Done")
	assert.Contains(t, out, "Дистилацията е стигнала около 50 % от книгата")
	assert.Contains(t, out, "Да започна ли?")
}

// A book that is not in the library is said so; the model is not asked.
func TestAnUnknownBookIsSaidSo(t *testing.T) {
	e := newTaskRunEnv(t)
	out := analyse(t, e.o, e.attachmentEnv, "bk6", "обобщи книгата")
	assert.Contains(t, out, bookNotFoundText)
	assert.Empty(t, e.model.Requests)
}

// An attached file is still the one analysed, unless the message says "книгата".
func TestAnAttachedFileWinsUnlessTheMessageMeansABook(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Pinned.pdf", "general", rawPassages(5)...)
	e.seedSummaries(t, book, 1)
	_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "bk7", FileID: book, UserID: e.userID})
	require.NoError(t, err)
	e.attach(t, e.userID, "bk7", "main.go", "package main\n\nfunc main() {}\n")

	out := analyse(t, e.o, e.attachmentEnv, "bk7", "анализирай го")
	assert.NotContains(t, out, "Ще направя обобщение", "the attached file is analysed")

	out = analyse(t, e.o, e.attachmentEnv, "bk7", "обобщи книгата")
	assert.Contains(t, out, "Ще направя обобщение на „Pinned.pdf“")

	out = analyse(t, e.o, e.attachmentEnv, "bk7", "анализирай main.go като книга")
	assert.NotContains(t, out, "Ще направя обобщение", "the message names the attached file")
}

func TestTheWordsOfABook(t *testing.T) {
	for _, m := range []string{"обобщи книгата", "Анализирай учебника", "summarise the book", "този PDF"} {
		assert.True(t, bookWords.MatchString(m), m)
	}
	for _, m := range []string{"анализирай го", "какво мислиш за кода", "книжарница"} {
		assert.False(t, bookWords.MatchString(m), m)
	}
}

func TestDistillationShare(t *testing.T) {
	assert.Empty(t, distillationShare(784, 3919), "784 of 784 expected")
	assert.Empty(t, distillationShare(0, 0))
	assert.Contains(t, distillationShare(100, 1000), "около 50 %")
}

func TestTheAnswerWithoutAFileNamesTheBooksToo(t *testing.T) {
	assert.Contains(t, analyzeNoFile, "книга от библиотеката")
	assert.Contains(t, analyzeNoFile, "PDF, DOCX или EPUB")
	assert.Contains(t, analyzeNoFile, "до 1 MB")
	assert.NotContains(t, analyzeNoFile, "256 KB")
}
