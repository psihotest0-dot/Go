package textutil

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
)

func TestABookIsNamedByItsTitleNotItsFileName(t *testing.T) {
	for file, want := range map[string]string{
		"books.site_some-book-about-go.pdf":              "some book about go",
		"Author-Name_-_Zaglavie_na_knigata_-_1234-b.pdf": "Author Name Zaglavie na knigata",
		"Заглавие - Автор - books.me.pdf":                "Заглавие - Автор",
		"A Book of C++ 3rd Edition.epub":                 "A Book of C++ 3rd Edition",
		"why-something.pdf":                              "why something", "Node.js-Design.pdf": "Node.js Design", "Some C++ Cookbook - Publisher (2020).pdf": "Some C++ Cookbook - Publisher",
		"the bookof Things.epub": "the bookof Things",
		"книга.pdf":              "книга",
		".pdf":                   ".pdf",
	} {
		assert.Equal(t, want, BookTitle(file), file)
	}
	assert.Equal(t, 90, utf8.RuneCountInString(BookTitle(strings.Repeat("дума ", 40)+".pdf")), "a long title is cut")
}
