package codeanswers

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"

	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
	"go-monolith/internal/taskrun"
	"go-monolith/internal/userfiles"
)

func TestWhichBooksATaskIsOver(t *testing.T) {
	for message, want := range map[string]string{
		"За всяка книга по философия ми направи кратко резюме в отделен файл":               "по философия",
		"Направи отделен файл с ключовите факти за всяка книга по психология":               "по психология",
		"за всички книги на Фройд направи файл с резюме":                                    "на Фройд",
		"За всяка от книгите ми на немски: файл с ключовите факти":                          "на немски",
		"Make a file with a summary for each book by Freud":                                 "by Freud",
		"за всяка книга направи файл с резюме":                                              "",
		"За всички книги по медицина и психология запиши ключовите факти в отделни файлове": "по медицина и психология",
	} {
		words, ok := whichBooks(message)
		assert.True(t, ok, message)
		assert.Equal(t, want, words, message)
	}
	for _, no := range []string{"Каква е разликата между книгите по философия и по психология?", "за всеки от добавените източници направи файл", "направи резюме на книгата", ""} {
		_, ok := whichBooks(no)
		assert.False(t, ok, no)
	}
}

func TestTheBooksOfATask(t *testing.T) {
	shelf := shelfOfTest()
	names := func(words string) string {
		books, _ := booksOfTask(shelf, words)
		var out []string
		for _, b := range books {
			out = append(out, b.Name)
		}
		return strings.Join(out, ", ")
	}
	assert.Equal(t, "Нравствени писма - Сенека.docx, logic.pdf", names("по философия"))
	assert.Equal(t, "Psychoanalyse.epub", names("на немски"))
	assert.Equal(t, "Nevrozite.pdf, Vyvedenie.pdf", names("по психология на български"))
	assert.Len(t, strings.Split(names("на Фройд"), ", "), 3)
	for _, all := range []string{"", "от библиотеката", "които имам"} {
		assert.Empty(t, names(all), "no task over the whole library: %q", all)
	}
	assert.Empty(t, names("по астрология"))

	assert.Contains(t, noBooksOfTask("", 210), "210 книги")
	assert.Contains(t, noBooksOfTask("по астрология", 210), "Не намирам в библиотеката книги „по астрология“, затова нищо не съм започнала.")
}

type folderOfTest struct{ files []userfiles.Info }

func (f folderOfTest) FolderFiles(uuid.UUID) ([]userfiles.Info, error) { return f.files, nil }

func TestABookThatHasItsFileIsNotDoneAgain(t *testing.T) {
	shelf := shelfOfTest()[:2]
	made := taskrun.FileFor(taskrun.KindSummary, bookFileTitle(shelf[1]))
	assert.Equal(t, "Критично мислене - резюме.md", made, "by its title in Bulgarian")
	a := &Answers{Tools: folderOfTest{files: []userfiles.Info{{Name: strings.ToUpper(made)}}}}
	left := a.withoutFileYet(uuid.New(), taskrun.KindSummary, shelf)
	assert.Len(t, left, 1)
	assert.Equal(t, shelf[0].ID, left[0].ID)
	assert.Len(t, a.withoutFileYet(uuid.New(), taskrun.KindKeyFacts, shelf), 2, "the file is of another kind")
	assert.Len(t, (&Answers{}).withoutFileYet(uuid.New(), taskrun.KindSummary, shelf), 2)
	assert.Equal(t, "Писма Том I", bookFileTitle(retrieval.NamedFile{Title: "Писма. Том I."}), "no dot: what follows it is cut as an extension")
}

func TestTheQuestionBeforeATaskOverBooks(t *testing.T) {
	var books []retrieval.NamedFile
	for i := range taskplan.MaxSteps + 3 {
		books = append(books, retrieval.NamedFile{Title: fmt.Sprintf("Книга %d", i+1)})
	}
	text := libraryTaskText(taskrun.KindSummary, "по философия", books, taskplan.MaxSteps, 2)
	assert.Contains(t, text, fmt.Sprintf("отделен файл с резюме за %d книги по философия:\n• Книга 1\n", taskplan.MaxSteps))
	assert.NotContains(t, text, fmt.Sprintf("Книга %d\n", taskplan.MaxSteps+1))
	assert.Contains(t, text, "останалите 3")
	assert.Contains(t, text, "(Пропускам 2 — за тях такъв файл вече има.)")
	assert.True(t, strings.HasSuffix(text, "\n\nДа започна ли?"))
	one := libraryTaskText(taskrun.KindKeyFacts, "на немски", books[:1], 1, 0)
	assert.Contains(t, one, "отделен файл с ключовите факти за 1 книга на немски:")
	assert.NotContains(t, one, "останалите")
	assert.NotContains(t, one, "Пропускам")
	assert.Equal(t, "резюме на 1 книга по философия", libraryTaskGoal(taskrun.KindSummary, 1, "по философия"))
	assert.Equal(t, "ключовите факти на 4 книги на немски", libraryTaskGoal(taskrun.KindKeyFacts, 4, "на немски"))
}
