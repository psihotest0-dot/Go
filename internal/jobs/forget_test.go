package jobs

import (
	"context"
	"strings"
	"testing"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/dbtest"
	"go-monolith/internal/prompts"
)

func TestWhichMessagesAskToForget(t *testing.T) {
	for message, what := range map[string]string{
		"Забрави, че обичам кафе":                "обичам кафе",
		"забрави че имам куче.":                  "имам куче",
		"Лили, забрави, че пуша!":                "пуша",
		"моля, не помни, че живея във Варна":     "живея във Варна",
		"спри да помниш, че работя нощем":        "работя нощем",
		"Изтрий спомена за кафето":               "кафето",
		"махни спомена, че имам котка":           "имам котка",
		"забрави този спомен за срещата с Петър": "срещата с Петър",
		"forget that I smoke":                    "I smoke",
		"Please forget the memory about my car.": "my car",
	} {
		got, ok := ForgetRequest(message)
		assert.True(t, ok, message)
		assert.Equal(t, what, got, message)
	}
	for _, message := range []string{
		"забрави",
		"забрави за това",                     // "never mind"
		"забрави, няма значение",              // "never mind"
		"забрави за срещата утре",             // "за" is left out on purpose
		"не забравяй, че утре имам среща",     // the opposite
		"забравих, че имам среща",             // something the person forgot
		"забрави, че това",                    // no word that names a memory
		"Какво помниш за мен?",                //
		"кажи ми, забрави ли, че обичам кафе", // not at the start
		"забрави, че " + strings.Repeat("много ", 60),
	} {
		_, ok := ForgetRequest(message)
		assert.False(t, ok, message)
	}
}

func TestSameWord(t *testing.T) {
	for _, pair := range [][2]string{{"обичам", "обича"}, {"кафе", "кафето"}, {"имам", "има"}, {"варна", "варна"}, {"пуша", "пуши"}, {"живея", "живее"}} {
		assert.True(t, SameWord(pair[0], pair[1]), pair)
	}
	for _, pair := range [][2]string{{"кафе", "кола"}, {"ям", "ям"}, {"обичам", "обида"}, {"куче", "котка"}, {"живея", "жилище"}} {
		assert.False(t, SameWord(pair[0], pair[1]), pair)
	}
}

// P103: the memory job does not learn from "забрави, че …" the very fact it was asked to forget.
func TestTheMemoryJobLearnsNothingFromARequestToForget(t *testing.T) {
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..")
	prompts.Init("prompts")

	ctx := context.Background()
	database, err := db.Connect(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })

	msg, err := database.Queries.CreateMessage(ctx, db.CreateMessageParams{
		UserID: user.ID, SessionID: "chat-a", Role: "user", Content: "Забрави, че живея във Варна",
	})
	require.NoError(t, err)

	llmMock := &mockLLMClient{responses: []string{
		`[{"evidence": "живея във Варна", "fact_key": "location", "value": "Varna", "statement": "Живея във Варна", "is_explicit_change": false}]`,
	}}
	worker := quietWorker(NewMemoryConsolidationWorker(database, llmMock, &mockEmbedder{}))
	require.NoError(t, worker.Work(ctx, &river.Job[MemoryConsolidationArgs]{Args: MemoryConsolidationArgs{UserID: user.ID}}))

	assert.Zero(t, llmMock.callCount, "the model is not asked about it")
	mems, err := database.Queries.GetMemories(ctx, db.GetMemoriesParams{UserID: user.ID})
	require.NoError(t, err)
	assert.Empty(t, mems)
	var analyzed bool
	require.NoError(t, database.Pool.QueryRow(ctx, "SELECT is_analyzed FROM messages WHERE id=$1", msg.ID).Scan(&analyzed))
	assert.True(t, analyzed, "and it is not read again")
}

// "Пуша по кутия на ден" and, before the job read it, "забрави, че пуша": the fact is not kept either
// (review 2026-12-19, #9). Another message is read as before.
func TestTheMemoryJobDoesNotKeepWhatWasAskedToBeForgottenBeforeItRead(t *testing.T) {
	dbURL := dbtest.ConnString(t)
	t.Chdir("../..")
	prompts.Init("prompts")

	ctx := context.Background()
	database, err := db.Connect(ctx, dbURL)
	require.NoError(t, err)
	t.Cleanup(database.Close)
	user, err := database.Queries.CreateUser(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { dbtest.DeleteUser(t, database.Pool, user.ID) })

	say := func(content string) db.Message {
		m, err := database.Queries.CreateMessage(ctx, db.CreateMessageParams{UserID: user.ID, SessionID: "chat-a", Role: "user", Content: content})
		require.NoError(t, err)
		return m
	}
	smoke := say("Пуша по кутия на ден, от години")
	dog := say("Имам куче на име Рекс")
	say("Забрави, че пуша")

	llmMock := &mockLLMClient{responses: []string{`[]`}}
	worker := quietWorker(NewMemoryConsolidationWorker(database, llmMock, &mockEmbedder{}))
	require.NoError(t, worker.Work(ctx, &river.Job[MemoryConsolidationArgs]{Args: MemoryConsolidationArgs{UserID: user.ID}}))

	analyzed := func(id any) bool {
		var a bool
		require.NoError(t, database.Pool.QueryRow(ctx, "SELECT is_analyzed FROM messages WHERE id=$1", id).Scan(&a))
		return a
	}
	assert.True(t, analyzed(smoke.ID), "read without a fact")
	assert.True(t, analyzed(dog.ID), "read as before")
	require.NotEmpty(t, llmMock.requests, "the model reads the rest")
	for _, req := range llmMock.requests {
		for _, m := range req.Messages {
			assert.NotContains(t, m.Content, "кутия на ден", "the model never sees what is to be forgotten")
		}
	}
}

func TestWhatARequestToForgetRetracts(t *testing.T) {
	smoke := ForgetWords("пуша")
	assert.True(t, Retracts(smoke, "Пуша по кутия на ден"))
	assert.True(t, Retracts(ForgetWords("живея във Варна"), "Вече живея във Варна от 2020"))
	assert.True(t, Retracts(ForgetWords("обичам кафе"), "много обичам кафето сутрин"))
	assert.False(t, Retracts(ForgetWords("обичам кафе"), "обичам планината"), "one word is not enough")
	assert.False(t, Retracts(smoke, "Имам куче"))
	assert.False(t, Retracts(nil, "Имам куче"))
}

// P179: "Изтрий от паметта си това за граха" went to the model, which said "Вече го премахнах".
func TestARequestToForgetThatNamesTheMemory(t *testing.T) {
	for message, what := range map[string]string{
		"Изтрий от паметта си това за граха":             "граха",
		"махни от паметта си, че обичам грах":            "обичам грах",
		"Лили, изтрий това за граха от паметта си!":      "граха",
		"изчисти от спомените си нещата за старата кола": "старата кола",
		"изтрий хляба от паметта си":                     "хляба",
		"delete from your memory that I smoke":           "I smoke",
	} {
		got, ok := ForgetRequest(message)
		assert.True(t, ok, message)
		assert.Equal(t, what, got, message)
	}
	for _, message := range []string{
		"изтрий го от паметта си", // what is not said
		"изтрий от паметта си",
		"не изтривай от паметта си това за граха",
		"махни хляба от списъка",
		"изтрих го от паметта на телефона",
		"можеш ли да изтриеш нещо от паметта си?",
	} {
		_, ok := ForgetRequest(message)
		assert.False(t, ok, message)
	}
}
