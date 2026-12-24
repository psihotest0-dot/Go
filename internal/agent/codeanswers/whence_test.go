package codeanswers

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
)

func TestAsksWhence(t *testing.T) {
	for _, yes := range []string{
		// The four of the real history (2026-11-15, 11-24, 11-30 twice).
		"Просто питам нямам представа ,от къде знаеш отговора",
		"От къде черпиш знанията си",
		"от къде взе инфото",
		"От къде е инфото",
		"Откъде знаеш?",
		"откъде го знаеш това",
		"какъв е източникът?",
		"Какви са източниците ти?",
		// The real message of 2026-11-24, which went to search the books instead.
		"До сега от собствени знания ли отговаря или и от моите книги ?",
		"От моите книги ли отговаряш?",
		"Отговаряш ли от книгите ми?",
		"Отговаряш само от книгите ли?",
		"отговаряш от собствени знания или от книгите ми?",
		"where did you get that?",
		"How do you know?",
	} {
		assert.True(t, asksWhence(yes), yes)
	}
	for _, no := range []string{
		"как се казвам и от къде съм", // the real message of 2026-10-30: where HE is from
		"откъде да знам",
		"Откъде да купя книгата?",
		"източник на витамин D",
		// Wishes how to answer, and what a book answers.
		"Отговаряй ми от книгите",
		"Искам да отговаряш от книгите ми",
		"Отговаря ли Сенека на този въпрос в писмата си?",
		"Има ли в книгите ми отговор на това?",
		"От коя книга е?", // the model reads the places of the passages (P181)
		"А на коя страница го пише?",
		"",
		"от къде взе инфото и после ми напиши дълъг разказ за Германия, нейната история, икономика и култура, моля те подробно",
	} {
		assert.False(t, asksWhence(no), no)
	}
}

func TestThePlacesOfABook(t *testing.T) {
	assert.Equal(t, "Писмо I, стр. 5, 7–8; Писмо II; стр. 90", PlacesText([]ingest.Place{
		{Chapter: "Писмо I", Page: 5}, {Chapter: "Писмо II"}, {Chapter: "Писмо I", Page: 7, PageTo: 8}, {Page: 90}}))
	assert.Equal(t, "Писмо I", PlacesText([]ingest.Place{{Chapter: "Писмо I"}}))
}

func storedAnswer(content string, toolLog *string) *db.Message {
	m := &db.Message{Role: "assistant", Content: content}
	if toolLog != nil {
		m.ToolLog = sql.NullString{String: *toolLog, Valid: true}
	}
	return m
}

// The answers that need no database: an answer of the code, one from before the record, one with
// no tool (and its false "в документите"), one from the internet.
func TestTheWhenceAnswerReadsTheRecord(t *testing.T) {
	a := &Answers{}
	ctx := context.Background()
	user := uuid.New()

	assert.Empty(t, a.whenceAnswer(ctx, user, "откъде знаеш?", nil, EarlierAnswer{}, ""), "no answer before it: the model answers")
	assert.Empty(t, a.whenceAnswer(ctx, user, "разкажи ми за Германия", storedAnswer("x", ptr("")), EarlierAnswer{}, ""))

	assert.Contains(t, a.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Ще ти напомня.", ptr(CodeAnswerLog)), EarlierAnswer{}, ""), "сървърът")
	assert.Contains(t, a.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Стар отговор.", nil), EarlierAnswer{}, ""), "нямам запис")

	bones := a.whenceAnswer(ctx, user, "от къде знаеш отговора", storedAnswer("Човешкото тяло има 206 кости.", ptr("")), EarlierAnswer{}, "")
	assert.Equal(t, whenceNothingText, bones, "the case of 2026-11-15: no tool, no source")

	germany := a.whenceAnswer(ctx, user, "От къде е инфото", storedAnswer("В документите в библиотеката ти има доста информация за Германия.", ptr("")), EarlierAnswer{}, "")
	assert.Contains(t, germany, "не съм търсила нищо")
	assert.Contains(t, germany, "бяха грешни", "the case of 2026-11-30: the answer said it was from the documents")

	web := a.whenceAnswer(ctx, user, "откъде знаеш?", storedAnswer("Курсът е…",
		ptr("web_search \"курс евро лев\": results read (3.2 KB)\nweb_fetch bnb.bg/rates: page read (12.0 KB)\nweb_search \"друго\": nothing found")), EarlierAnswer{}, "")
	assert.Contains(t, web, "Търсих в интернет „курс евро лев“.")
	assert.Contains(t, web, "Прочетох страницата bnb.bg/rates.")
	assert.Contains(t, web, "„друго“ — не намерих нищо")
	assert.Contains(t, web, whenceClosingText)

	assert.Contains(t, a.helpText(), "„Откъде знаеш?“")
	assert.True(t, asksWhence("Откъде знаеш?"), "the words of the help are recognized")

	general := a.whenceAnswer(ctx, user, "От къде черпиш знанията си", storedAnswer("x", ptr("")), EarlierAnswer{}, "")
	assert.Contains(t, general, "три места", "a question about her knowledge as a whole says it first")
	assert.Contains(t, general, whenceNothingText)

	// The first message of a conversation: the question about her knowledge as a whole is the
	// code's (live check of 2026-12-11), a bare "откъде знаеш?" stays with the model.
	for _, first := range []string{"откъде черпиш знанията си?", "Откъде знаеш изобщо?", "от къде знаеш толкова много"} {
		alone := a.whenceAnswer(ctx, user, first, nil, EarlierAnswer{}, "")
		assert.True(t, strings.HasPrefix(alone, "Отговарям от три места"), first)
		assert.Contains(t, alone, "„според книгите …“", first)
		assert.NotContains(t, alone, "За предишния отговор", first)
	}
	assert.Empty(t, a.whenceAnswer(ctx, user, "откъде знаеш?", nil, EarlierAnswer{}, ""))
	assert.Empty(t, a.whenceAnswer(ctx, user, "черпиш ли знания от книгите", nil, EarlierAnswer{}, ""), "not the whence question")
}
