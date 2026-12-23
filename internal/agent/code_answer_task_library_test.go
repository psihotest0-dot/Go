package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
)

// "За всяка книга по философия ми направи резюме в отделен файл" (P179): left to the model it stopped
// after a book or two with no file made. The code names the books and asks.
func TestATaskOverTheBooksOfAShelf(t *testing.T) {
	e := newTaskRunEnv(t)
	ctx := context.Background()
	seneca := e.seedBook(t, "x-1.docx", "philosophy", "Гневът е кратко безумие.")
	e.card(t, seneca, "Нравствени писма", "Нравствени писма", "Seneca", "Сенека", "bulgarian")
	logic := e.seedBook(t, "logic.pdf", "philosophy", "A claim needs a reason.")
	e.card(t, logic, "Critical Thinking", "Критично мислене", "Eric Dayton", "Ерик Дейтън", "english")
	other := e.seedBook(t, "skin.pdf", "medicine", "Кожата…")
	e.card(t, other, "Кожата", "Кожата", "", "", "bulgarian")

	const ask = "За всяка книга по философия ми направи кратко резюме в отделен файл"
	storeTurnMessages(t, e.attachmentEnv, "tl", [2]string{"user", ask})
	out := e.say(t, "tl", ask)
	assert.Contains(t, out, "отделен файл с резюме за 2 книги по философия")
	assert.Contains(t, out, "Нравствени писма")
	assert.NotContains(t, out, "Кожата")
	assert.Contains(t, out, "Да започна ли?")
	assert.Empty(t, e.model.Requests, "the model was not asked")
	proposed, err := e.plans.Proposed(ctx, e.userID, "tl")
	require.NoError(t, err)
	require.NotNil(t, proposed)
	assert.Equal(t, taskrun.KindSummary, proposed.Kind)
	require.Len(t, proposed.Steps, 2)
	titles := map[string]taskplan.Step{}
	for _, s := range proposed.Steps {
		titles[s.Title] = s
	}
	assert.Equal(t, logic.String(), titles["Критично мислене"].Ref, "the file goes by the Bulgarian title")
	assert.Equal(t, seneca.String(), titles["Нравствени писма"].Ref)

	out = e.say(t, "tl", "да")
	assert.Contains(t, out, "Започнах.")
	assert.Equal(t, 1, e.waker.n)

	assert.Contains(t, e.say(t, "tl2", "За всяка книга по астрология направи резюме в отделен файл"), "нищо не съм започнала")
	assert.Contains(t, e.say(t, "tl3", "За всяка книга направи резюме в отделен файл"), "за всички наведнъж е много")
	none, err := e.plans.Proposed(ctx, e.userID, "tl2")
	require.NoError(t, err)
	assert.Nil(t, none)
	assert.Empty(t, e.model.Requests)
}
