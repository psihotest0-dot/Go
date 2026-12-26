package claims

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAClaimOfAChangeThatDidNotHappen(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		wrote  bool
		want   string
		asked  bool
	}{
		{"a removal, the real answer", "Разбрах, изтрих файла `mood_log.txt` от папката ти. Тъй като е тест, няма проблем.", false, RemovalCorrection, false},
		{"a removal is never backed, even after a write", "Записах го и изтрих стария файл бележки.md.", true, RemovalCorrection, false},
		{"a write the real answer claimed", "Записах го в `mood_log.txt`. Това е много силно допълнение.", false, WriteCorrection, false},
		{"a write again", "Записвам го отново в `mood_log.txt`. Запазих: „не се предавам“.", false, WriteCorrection, false},
		{"a write that was really made", "Записах го в `mood_log.txt`.", true, "", false},
		{"a memory, not a file", "Записах го в паметта си.", false, "", false},
		{"a book, not a file", "Добавих книгата в списъка за четене.", false, "", false},
		{"no claim", "Файлът `mood_log.txt` съдържа един ред.", false, "", false},
		{"a plan to write, not a claim", "Ще го запиша във файла веднага щом ми кажеш името.", false, "", false},
		{"English", "I saved it to notes.txt for you.", false, WriteCorrection, false},
		{"English removal", "I deleted the file notes.txt.", false, RemovalCorrection, false},
		{"empty", "", false, "", false},
		{"the name of a field in an analysis, the real answer", "Изтриването на чат е в една транзакция, а нечетеното съобщение се мести в `deleted:<id>`; файлът се чете на части.", false, "", false},
		{"names and words of the document", "Файлът има полета `created`, „removed“ и\n```sql\nselect created, deleted from files;\n```", false, "", false},
		{"her own words next to such a name", "Полето `deleted` вече го няма: изтрих файла `стар.md`.", false, RemovalCorrection, false},
		{"a write of the text in quotes", "Записах „deleted“ във файла `бележки.md`.", false, WriteCorrection, false},
		{"no file named, but the message was about one and no tool ran", "Записах го веднага. Тази малка доза оптимизъм помага.", false, WriteCorrection, true},
		{"the same words to a message about no file", "Записах го веднага. Тази малка доза оптимизъм помага.", false, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, FileChange(tt.answer, tt.wrote, tt.asked))
		})
	}
}

func TestEachPhraseOfAWorkInProgressCountsOnItsOwn(t *testing.T) {
	for _, a := range []string{
		"В момента съм в процес на преобразуване.",
		"Все още пренаписвам файла.",
		"Когато приключа, ще те уведомя.",
		"Щом е готово, ще ти го покажа.",
		"I'm in the process of writing it.",
		"As soon as I'm finished, I'll tell you.",
	} {
		assert.True(t, PromisesWork(a), a)
	}
}

func TestEachWordOfAClaimedChangeCountsForAFile(t *testing.T) {
	for _, a := range []string{
		"Замених съдържанието на файла notes.md.",
		"Замянах текста във файла notes.md.",
		"Презаписах файла notes.md.",
		"Пренаписах файла notes.md.",
		"Обнових файла notes.md.",
		"Подготвих файла notes.md.",
		"I created the file notes.md.",
	} {
		assert.Equal(t, WriteCorrection, FileChange(a, false, false), a)
	}
}

func TestTheNewClaimWordsNeedAFileToCount(t *testing.T) {
	for _, answer := range []string{
		"Създадох план за деня: 1. закуска, 2. разходка.",
		"Направих кафе и седнах да четеш.",
		"Подготвих отговор на въпроса ти.",
	} {
		assert.Equal(t, "", FileChange(answer, false, false), answer)
	}
	assert.Equal(t, WriteCorrection, FileChange("Създадох файла notes.md.", false, false))
	assert.Equal(t, "", FileChange("Създадох файла notes.md.", true, false), "a write was made")
}

func TestAnAnswerThatAddsToAList(t *testing.T) {
	for _, a := range []string{"Добавих масло към списъка ти. 🧈", "Включих и яйцата в списъка, както поиска."} {
		assert.True(t, AddedToList(a), a)
	}
	for _, a := range []string{
		"Не го добавих в списъка.",
		"Добавих наема в списъка.",
		"Добавих масло.",
		"Добавих масло в списъка:\n- хляб\n- масло",
		"Списъкът е готов.",
	} {
		assert.False(t, AddedToList(a), a)
	}
	assert.True(t, AboutList("Сложи вътре и масло", "Добавих масло към списъка ти."))
	assert.False(t, AboutList("Сложи наема", "Добавих наема в списъка."))
}

func TestSavedToNotes(t *testing.T) {
	for _, a := range []string{
		"Запазих го в твоите бележки, за да можеш да го провериш лесно, когато се подготвяш.",
		"Запазих този списък в твоите бележки, за да можеш да го провериш лесно преди да тръгнеш.",
		"Готово, добавих списъка към бележките ти.",
		"Записвам го в бележките.",
	} {
		assert.True(t, SavedToNotes(a), a)
	}
	for _, a := range []string{
		"Не го запазих в бележките ти.",
		"Искаш ли да го запазя в бележките ти?",
		"Когато добавяш точни бележки, кодът започва да разказва.",
		"Можеш да го добавиш като стилова бележка.",
		"В бележките ти няма такъв списък.",
	} {
		assert.False(t, SavedToNotes(a), a)
	}
}
