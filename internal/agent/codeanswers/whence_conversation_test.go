package codeanswers

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAsksConversationBooks(t *testing.T) {
	for _, yes := range []string{
		"В досегашният ни разговор от кой книги използва идей", // the real message of 2026-12-14
		"от кои книги използва идеи?",
		"Кои книги ползва днес?",
		"от коя книга взе идеята",
		"кои книги бяха в разговора ни",
		"откъде знаеш всичко това в разговора?",
		"Откъде черпиш идеите досега?",
		"Кажи ми четивата, на които се опираш днес",
		"книгите, от които взимаш идеите",
	} {
		assert.True(t, asksConversationBooks(yes), yes)
	}
	for _, no := range []string{
		"Какви книги имам?",
		"Кои книги ползваш за медицина?", // now, in general: the library
		"какви книги да чета днес?",
		"Коя книга е закачена?",
		"откъде знаеш?", // the last answer: whence
		"идеи за вечеря?",
		"четивата на масата са мои",
		"",
		"от кои книги използва идеи и после ми напиши дълъг разказ за Германия, нейната история, икономика, култура и кухня, моля те подробно",
	} {
		assert.False(t, asksConversationBooks(no), no)
	}
}

func TestConversationBooksTextWithNone(t *testing.T) {
	text := conversationBooksText(nil, 7)
	assert.Contains(t, text, "7 отговора")
	assert.Contains(t, text, "не съм ползвала книгите ти")
	assert.Contains(t, conversationBooksText(nil, 1), "(1 отговор)")
}
