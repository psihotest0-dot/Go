package retrieval

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

// matchNamedFile is matchNamedFiles when it names exactly one file.
func matchNamedFile(files []NamedFile, texts ...string) (NamedFile, bool) {
	named := matchNamedFiles(files, texts...)
	if len(named) != 1 {
		return NamedFile{}, false
	}
	return named[0], true
}

// names are the names of files.
func names(files []NamedFile) []string {
	out := []string{}
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

// library returns the files newest first, as GetIngestedFiles does.
func library(names ...string) []NamedFile {
	files := make([]NamedFile, len(names))
	for i, n := range names {
		files[i] = NamedFile{ID: uuid.New(), Name: n}
	}
	return files
}

// A question names a file when it holds the whole name with its extension, or the title
// and a word that says "file" (or a title with a digit). The cases are the ones measured on
// the real library on 2026-11-15: 0 false alarms in 28 ordinary questions and 46 real
// messages, 119 of 119 files found by the whole name, 117 of 119 by file word + title.
func TestMatchNamedFile(t *testing.T) {
	lib := library(
		"CLBSV2.pdf",
		"Python Cookbook.pdf",
		"modern C.pdf",
		"Modern C++ Programming Cookbook, 2nd Edition - Author - Publisher (2020).pdf",
		"programming.pdf",
		"Go.pdf",
		"Advanced Algorithmic.pdf",
		"Algorithmic Trading from Beginner to Advanced.pdf",
	)
	cases := []struct {
		name, text, want string
	}{
		{"a title with a digit names the file by itself", "какво пише в CLBSV2", "CLBSV2.pdf"},
		{"the case in point", "какво пиши в файла CLBSV2", "CLBSV2.pdf"},
		{"file word and title", "какво пише във файла Python Cookbook", "Python Cookbook.pdf"},
		{"book word and title", "what does the book python cookbook say about csv", "Python Cookbook.pdf"},
		{"the whole name with the extension", "прочети ми Python Cookbook.pdf", "Python Cookbook.pdf"},
		{"case, underscores and dashes do not matter", "прочети ми python_cookbook.PDF", "Python Cookbook.pdf"},
		{"the title as a topic, without a file word, is only words", "рецепти от Python Cookbook", ""},
		{"an ordinary phrase that is also a title", "what is advanced algorithmic trading", ""},
		{"a plain word that is the title of a file", "how do I learn programming", ""},
		{"the extension makes even a plain word a file name", "what is in programming.pdf", "programming.pdf"},
		{"a title that is part of another name needs the whole name", "във файла Modern C++ Programming Cookbook", ""},
		{"the whole name of that file names it", "във файла modern C.pdf", "modern C.pdf"},
		{"a title shorter than four letters is a word", "във файла Go.pdf", ""},
		{"nothing is named", "Здрасти", ""},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := matchNamedFile(lib, c.text)
			if c.want == "" {
				assert.False(t, ok, "named %q", got.Name)
				return
			}
			assert.True(t, ok)
			assert.Equal(t, c.want, got.Name)
		})
	}
}

func TestMatchNamedFileLooksInEveryTextAndSaysFileFromAny(t *testing.T) {
	lib := library("Python Cookbook.pdf")

	got, ok := matchNamedFile(lib, "какво пише в него", "Python Cookbook.pdf")
	assert.True(t, ok, "the search query of the model names the file")
	assert.Equal(t, "Python Cookbook.pdf", got.Name)

	got, ok = matchNamedFile(lib, "какво пише във файла", "Python Cookbook")
	assert.True(t, ok, "the file word is in the message, the title in the query")
	assert.Equal(t, "Python Cookbook.pdf", got.Name)

	_, ok = matchNamedFile(lib, "", "   ")
	assert.False(t, ok)
	_, ok = matchNamedFile(nil, "във файла CLBSV2")
	assert.False(t, ok, "no files")
}

func TestMatchNamedFilesKeepsEveryFileButANameInsideALongerOne(t *testing.T) {
	t.Run("the longer name wins over a name inside it", func(t *testing.T) {
		lib := library("Docker Cookbook Second Edition.pdf", "Docker Cookbook.pdf")
		got, ok := matchNamedFile(lib, "във файла Docker Cookbook Second Edition")
		assert.True(t, ok)
		assert.Equal(t, "Docker Cookbook Second Edition.pdf", got.Name)

		_, ok = matchNamedFile(lib, "във файла Docker Cookbook")
		assert.False(t, ok, "the short title is part of the longer name: ambiguous without the extension")

		got, ok = matchNamedFile(lib, "във файла Docker Cookbook.pdf")
		assert.True(t, ok, "the whole name settles it")
		assert.Equal(t, "Docker Cookbook.pdf", got.Name)
	})

	t.Run("two different files named: both", func(t *testing.T) {
		lib := library("Alpha1.pdf", "Bravo1.pdf")
		assert.Equal(t, []string{"Alpha1.pdf", "Bravo1.pdf"}, names(matchNamedFiles(lib, "сравни Alpha1 и Bravo1")))
	})

	// P111: the longer of two different names had won alone.
	t.Run("two files of different length: both", func(t *testing.T) {
		lib := library("Епикурейство - бележки.txt", "Стоицизъм - бележки.txt")
		message := "В библиотеката ми са файловете „Стоицизъм - бележки“ и „Епикурейство - бележки“. Намери в тях основателите."
		assert.Equal(t, []string{"Епикурейство - бележки.txt", "Стоицизъм - бележки.txt"}, names(matchNamedFiles(lib, message, "основател дата място")))

		assert.Equal(t, []string{"Стоицизъм - бележки.txt"}, names(pickNamedFiles(matchNamedFiles(lib, message, "Стоицизъм - бележки основател"), "Стоицизъм - бележки основател")),
			"the query names one of them by itself: that one")
		assert.Equal(t, []string{"Стоицизъм - бележки.txt"}, names(pickNamedFiles(matchNamedFiles(lib, message, "стоицизъм_бележки.txt"), "стоицизъм_бележки.txt")),
			"or its whole name")
		assert.Len(t, pickNamedFiles(matchNamedFiles(lib, message, "основател дата място"), "основател дата място"), 2, "a query that names neither: both")
		assert.Len(t, pickNamedFiles(matchNamedFiles(lib, message, "стоицизъм бележки епикурейство бележки"), "стоицизъм бележки епикурейство бележки"), 2,
			"a query that names both: both")
	})

	t.Run("more files than a question names are a list", func(t *testing.T) {
		lib := library("Alpha1.pdf", "Bravo1.pdf", "Charlie1.pdf", "Delta1.pdf", "Echo1.pdf")
		four := matchNamedFiles(lib, "Alpha1, Bravo1, Charlie1 и Delta1")
		assert.Len(t, pickNamedFiles(four, ""), maxNamedFiles)
		five := matchNamedFiles(lib, "Alpha1, Bravo1, Charlie1, Delta1 и Echo1")
		assert.Len(t, five, 5)
		assert.Empty(t, pickNamedFiles(five, ""), "the whole library")
	})

	t.Run("two copies of one name: the newer one", func(t *testing.T) {
		lib := library("Alpha1.pdf", "Alpha1.pdf")
		got, ok := matchNamedFile(lib, "какво пише в Alpha1")
		assert.True(t, ok)
		assert.Equal(t, lib[0].ID, got.ID)
	})
}

func TestMatchNamedFileReadsOnlyTheStartOfALongText(t *testing.T) {
	lib := library("CLBSV2.pdf")
	pasted := strings.Repeat("дълъг текст ", maxNamedFileTextRunes) + " файла CLBSV2"

	_, ok := matchNamedFile(lib, pasted)
	assert.False(t, ok, "a pasted page is not a question about a file named at its far end")

	_, ok = matchNamedFile(lib, "файла CLBSV2 "+pasted)
	assert.True(t, ok)
}

func TestFileTitleCutsOnlyARealExtension(t *testing.T) {
	assert.Equal(t, "CLBSV2", fileTitle("CLBSV2.pdf"))
	assert.Equal(t, "Myths of Greece and Rome", fileTitle("Myths of Greece and Rome.epub"))
	assert.Equal(t, "host.site_learning-go-programming", fileTitle("host.site_learning-go-programming.pdf"))
	assert.Equal(t, "Mr. Smith and others", fileTitle("Mr. Smith and others"), "the dot of a sentence is not an extension")
	assert.Equal(t, "notes", fileTitle("notes"))
}

// "Закачи книгата <name>": the person writes as much of the name as they remember. Every word must
// be in the file name, as a whole word or (from three letters on) as the start of one; a whole name
// or title that is name wins alone.
func TestMatchFilesLike(t *testing.T) {
	lib := library(
		"Python Cookbook, 3rd Edition.pdf",
		"Python Crash Course.pdf",
		"Дао дъ дзин.pdf",
		"Дао дъ дзин - коментари.pdf",
		"Сенека - Писма до Луцилий.pdf",
		"modern C.pdf",
		"Modern C++ Programming Cookbook.pdf",
	)
	names := func(files []NamedFile) []string {
		var out []string
		for _, f := range files {
			out = append(out, f.Name)
		}
		return out
	}
	cases := []struct {
		name, text string
		want       []string
	}{
		{"part of the name", "python cookbook", []string{"Python Cookbook, 3rd Edition.pdf"}},
		{"another case and quotes do not matter", "PYTHON  Cookbook", []string{"Python Cookbook, 3rd Edition.pdf"}},
		{"two books with the word", "python", []string{"Python Cookbook, 3rd Edition.pdf", "Python Crash Course.pdf"}},
		{"the whole title wins alone", "Дао дъ дзин", []string{"Дао дъ дзин.pdf"}},
		{"the whole name with its extension too", "Дао дъ дзин.pdf", []string{"Дао дъ дзин.pdf"}},
		{"the start of a word", "сенека писм", []string{"Сенека - Писма до Луцилий.pdf"}},
		{"a word of two letters is whole", "дъ", []string{"Дао дъ дзин.pdf", "Дао дъ дзин - коментари.pdf"}},
		{"a short word is not the start of others", "py", nil},
		{"every word must be there", "python сенека", nil},
		{"nothing", "Марк Аврелий", nil},
		{"no words", " „“ ", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, names(matchFilesLike(lib, c.text)))
		})
	}
}
