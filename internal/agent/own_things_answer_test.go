package agent

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
)

func TestAsksLibraryOverview(t *testing.T) {
	for _, yes := range []string{
		"Какви книги имам",                     // 2026-11-30
		"А с какво разполагаш във твоята база", // 2026-11-30
		"колко книги имаш?",
		"Кои книги има в библиотеката?",
		"какво има в библиотеката?",
		"покажи ми книгите",
		"what books do I have?",
	} {
		assert.True(t, asksLibraryOverview(yes), yes)
	}
	for _, no := range []string{
		"Какви книги имаш за медицина?", // a topic: the search
		"разполагаш ли с данни за синузит?",
		"Имаш ли книгата Принципи на психологията?",
		"Какви файлове имаш?", // her own folder
		"Колко книги има написани Толстой?",
		"какви книги имам " + strings.Repeat("и още ", 30),
	} {
		assert.False(t, asksLibraryOverview(no), no)
	}
}

func TestAsksMemoryOverview(t *testing.T) {
	for _, yes := range []string{
		"не успявам да видя записаните спомени може ли да ми кажеш какви записани спомени има", // 2026-10-30
		"Какво помниш за мен?",
		"какви спомени имаш за мен",
		"покажи ми спомените",
		"Колко спомени имаш?",
		"what do you remember about me?",
	} {
		assert.True(t, asksMemoryOverview(yes), yes)
	}
	for _, no := range []string{
		"какви спомени имаш за ваканцията?", // a topic: search_memories
		"Какво помниш от детството си?",
		"Запомни, че обичам чай",
		"Кога ще ми напомниш",
		"Забрави, че живея в София",
	} {
		assert.False(t, asksMemoryOverview(no), no)
	}
}

func TestTheLibraryOverviewCountsByCategoryAndNamesTheNewest(t *testing.T) {
	at := func(d int) sql.NullTime {
		return sql.NullTime{Time: time.Date(2026, 12, d, 10, 0, 0, 0, time.Local), Valid: true}
	}
	files := []db.IngestedFile{ // the newest first, as GetIngestedFiles gives them
		{FileName: "Нова книга.pdf", Category: "medicine", Status: "processing", CreatedAt: at(10)},
		{FileName: "Go на практика.epub", Category: "programming", Status: "completed", CreatedAt: at(9)},
		{FileName: "Python.pdf", Category: "programming", Status: "completed", CreatedAt: at(8)},
		{FileName: "Стоицизъм.pdf", Category: "philosophy", Status: "completed", CreatedAt: at(7)},
		{FileName: "Rust.pdf", Category: "programming", Status: "completed", CreatedAt: at(6)},
		{FileName: "Стара.pdf", Category: "nonsense", Status: "completed", CreatedAt: at(5)},
	}
	text := libraryOverviewText(files)
	assert.Contains(t, text, "има 6 книги")
	assert.Contains(t, text, "• Програмиране — 3\n")
	assert.Less(t, strings.Index(text, "Програмиране"), strings.Index(text, "Медицина"), "the largest first")
	assert.Contains(t, text, "• nonsense — 1", "an unknown category keeps its name")
	assert.Contains(t, text, "1. Нова книга (10.12.2026)")
	assert.Contains(t, text, "5. Rust (06.12.2026)")
	assert.NotContains(t, text, "Стара (", "only the five newest by name")
	assert.Contains(t, text, "1 от тях още се обработва или не е прочетен докрай.")

	assert.Contains(t, libraryOverviewText(nil), "празна")

	// One book: not "1 книги" (live check of 2026-12-12); two waiting: the plural.
	one := libraryOverviewText(files[1:2])
	assert.Contains(t, one, "В библиотеката ти има 1 книга или документ:\n")
	assert.NotContains(t, one, "още се обработ", "nothing waits")
	two := libraryOverviewText([]db.IngestedFile{files[0], {FileName: "Друга.pdf", Category: "medicine", Status: "pending"}})
	assert.Contains(t, two, "има 2 книги и документа:\n")
	assert.Contains(t, two, "2 от тях още се обработват или не са прочетени докрай.")
}

func TestTheMemoryOverviewListsTheMostImportantFirst(t *testing.T) {
	mems := []db.Memory{ // the newest first
		{Content: "Пие кафе без захар.", Importance: 3},
		{Content: "Казва се Иван.", Importance: 9},
		{Content: "Живее в\nСофия.", Importance: 9},
	}
	text := memoryOverviewText(mems)
	assert.Contains(t, text, "Помня за теб 3 неща")
	assert.Contains(t, text, "1. Казва се Иван.\n2. Живее в София.\n3. Пие кафе без захар.\n", "importance first, then the newest; one line each")
	assert.Contains(t, text, "„Памет“")

	many := make([]db.Memory, memoryOverviewMax+3)
	for i := range many {
		many[i] = db.Memory{Content: "факт", Importance: 5}
	}
	assert.Contains(t, memoryOverviewText(many), "… и още 3")
	assert.Contains(t, memoryOverviewText(nil), "Още нямам записани спомени")

	single := memoryOverviewText(mems[:1])
	assert.Contains(t, single, "Помня за теб 1 нещо:\n1. Пие кафе без захар.\n")
	assert.NotContains(t, single, "неща")
}

// The whole turn: the code reads the tables of this person only, and the model is not asked.
func TestTheOverviewsAreAnsweredByTheCode(t *testing.T) {
	e := newAttachmentEnv(t)
	model := answeringModel()
	o := orchestratorWith(t, e, model)
	ctx := context.Background()
	e.seedBook(t, "Моята книга.pdf", "psychology", "текст")
	vec, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{"x"}, false)
	require.NoError(t, err)
	for user, content := range map[uuid.UUID]string{e.userID: "МОЙ-СПОМЕН: обича планините.", e.newUserForTest(t): "ЧУЖД-СПОМЕН."} {
		_, err := e.db.CreateMemoryWithCheck(ctx, db.CreateMemoryParams{
			UserID: user, Content: content, Status: "active", Importance: 5,
			Embedding: pgvector.NewVector(vec[0]), EmbeddingModel: config.DefaultEmbedModel,
		})
		require.NoError(t, err)
	}

	prep, err := o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "own-1", Content: "Какви книги имам"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "• Психология — 1")
	assert.Contains(t, prep.turn.statusAnswerText(), "Моята книга")

	prep, err = o.prepareTurn(ctx, e.userID, ChatRequest{SessionID: "own-2", Content: "Какво помниш за мен?"}, false)
	require.NoError(t, err)
	assert.Contains(t, prep.turn.statusAnswerText(), "МОЙ-СПОМЕН")
	assert.NotContains(t, prep.turn.statusAnswerText(), "ЧУЖД-СПОМЕН")
	assert.Empty(t, model.Requests, "the model was not asked")
}
