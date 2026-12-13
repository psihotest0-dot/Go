package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsLightTalk(t *testing.T) {
	light := []string{
		"Здравей, как си?",
		"здрасти",
		"Добро утро 😁",
		"Лека нощ",
		"Как си днес, мила?",
		"Какво правиш?",
		"Благодаря ти много!",
		"хахаха",
		"Добър вечер :)",
		"Как мина денят?",
		"Как е при теб?",
	}
	for _, m := range light {
		assert.True(t, isLightTalk(m), m)
	}

	notLight := []string{
		// something more in it
		"Здравей, как си? Искам да ми разкажеш какво казва Марк Аврелий за гнева",
		"Как си с Python-а, можеш ли да ми оправиш един скрипт?",
		// the news and the weather have their own roads
		"Какво ново по света?",
		"Какво ще е времето утре?",
		// personal, not light
		"Уморен съм, днес беше тежък ден",
		"Липсваше ли ти?",
		// a question about work, not small talk
		"Как е ботът днес?",
		"Какво става с бота?",
		// a word that only starts like a greeting
		"Хейтърите пак пишат глупости",
		"Окачих картината",
		"",
	}
	for _, m := range notLight {
		assert.False(t, isLightTalk(m), m)
	}
}

// Light talk gets its own notes, with the same dose of questions as the others.
func TestLightTalkGetsItsOwnClosingNotes(t *testing.T) {
	for replies := int64(0); replies < 8; replies++ {
		want := closingNoteLight
		if replies%4 == 3 {
			want = closingNoteLightQuestion
		}
		assert.Equal(t, want, closingNoteFor(replies, "Здравей, как си?", false, 4), "after %d replies", replies)
	}
	assert.Empty(t, closingNoteFor(0, "здравей", false, 0), "0 puts every note off")
	assert.Equal(t, closingNoteStatement, closingNoteFor(0, "Уморен съм, днес беше тежък ден", false, 4))

	for _, note := range []string{closingNoteLight, closingNoteLightQuestion} {
		assert.Contains(t, note, "not from the user")
		// 2026-12-13: not "one or two short sentences" - that made her answer "с две думи".
		assert.Contains(t, note, "as long as the moment asks")
		assert.NotContains(t, note, "short sentences")
		assert.Contains(t, strings.ToLower(note), "no offer of help", "no offer at the end")
		assert.Equal(t, "лека нощ", withoutClosingNote("лека нощ"+note), "the person's words come back")
	}
	assert.True(t, strings.Contains(closingNoteLightQuestion, "ONE short question"))
	assert.NotContains(t, closingNoteLight, "question back", "the statement note asks for no question")
}
