package agent

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAFileOfAKindThatIsNotWrittenHere(t *testing.T) {
	for message, want := range map[string]string{
		"Напиши ми скрипт на Python, който преброява думите в текстов файл, и го запази като broi.py": "broi.py broi.txt",
		"Направи ми проста HTML страница с едно заглавие и я запази като index.html":                  "index.html index.txt",
		"запиши кода във файл „main.go“": "main.go main.txt",
		"запиши го в отчет.docx":         "отчет.docx отчет.md",
		"Save the table as prices.xlsx":  "prices.xlsx prices.csv",
	} {
		asked, kept := otherKind(message)
		assert.Equal(t, want, asked+" "+kept, message)
	}
	for _, no := range []string{
		"запази го като broi.txt",
		"Прочети main.py и запиши какво прави в бележки.md",
		"Запомни, че main.py не работи",
		"запиши, че main.py не работи",
		"Какво прави main.py?",
		"изтрий файла main.py",
		"Запиши го като main.py и като бележки.md", // hers is one of them
		"Това го пише във файл main.py",            // no request
		"",
	} {
		asked, _ := otherKind(no)
		assert.Empty(t, asked, no)
	}
}

func TestTheNoteAboutAnotherKindIsNotThePersonsWords(t *testing.T) {
	note := otherKindNote("broi.py", "broi.txt")
	assert.Contains(t, note, `Call write_file now, in this answer, with the name "broi.txt"`)
	assert.Contains(t, note, "files of the kind .py")
	assert.True(t, strings.HasSuffix(note, otherKindNoteEnd), "the note is found by its end")
	assert.Equal(t, "запази го като broi.py", withoutClosingNote("запази го като broi.py\n\n"+note))
}
