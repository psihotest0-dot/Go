package program

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheFoldersOfAPathAreLeftOut(t *testing.T) {
	for text, want := range map[string]string{
		`File "C:\Users\ivan\Lili-files\10bb\Програми\Склад\main.py", line 12, in <module>`: `File "main.py", line 12, in <module>`,
		`PS C:\Users\ivan> python main.py`: `PS …> python main.py`,
		`C:\Users\Ivan Petrov\Моите неща\Калкулатор за ток\main.py гърми`: `main.py гърми`,
		`can't open file 'C:\\Users\\ivan\\main.py': [Errno 2]`:           `can't open file 'main.py': [Errno 2]`,
		`c:/Users/ivan/app/main.py и/или друго`:                           `main.py и/или друго`,
		`File "/home/ivan/app/main.py", line 3`:                           `File "main.py", line 3`,
		`D:\данни\стоки.csv`:                                              `стоки.csv`,
		`виж http://example.com/a/b и 1/2`:                                `виж http://example.com/a/b и 1/2`,
		"добави и отстъпки… после ДДС/такси":                              "добави и отстъпки… после ДДС/такси",
	} {
		assert.Equal(t, want, WithoutFolders(text))
	}
}

func TestAnOrderTakesTheChangeThatWasMade(t *testing.T) {
	first := Order{Name: "Склад", Wants: []string{"добавя стока"}, Said: []string{"направи ми"}, Others: 2}
	second := first.Changed(&Change{Folder: "Склад", Wants: []string{"отстъпки"}, Said: []string{"добави отстъпки"}})
	assert.Equal(t, []string{"добавя стока"}, second.Wants, "it is not there yet")
	assert.Zero(t, second.Others)
	assert.Nil(t, first.Change)
	third := second.Changed(&Change{Folder: "Склад", Fault: true, Wants: []string{"гърми"}, Said: []string{"гърми"}})
	assert.Equal(t, []string{"добавя стока", "отстъпки"}, third.Wants)
	assert.Equal(t, []string{"направи ми", "добави отстъпки"}, third.Said)
	fourth := third.Changed(&Change{Folder: "Склад"})
	assert.Equal(t, third.Wants, fourth.Wants, "what went wrong is not what it does")
	assert.Len(t, fourth.Said, 3)
	assert.Equal(t, []string{"добавя стока"}, first.Wants)
}

func TestWhatOfAProgramIsCode(t *testing.T) {
	for _, name := range []string{"main.py", "page.HTML", "style.css", "app.js", "base.sql", "README.txt"} {
		assert.True(t, HoldsCode(name), name)
	}
	for _, name := range []string{"stoki.json", "stoki.csv", "dumi.txt", "notes.md", "a.db", "py"} {
		assert.False(t, HoldsCode(name), name)
	}
	assert.True(t, SameText("\ufeffa\r\nb\r\n", "a\nb"))
	assert.False(t, SameText("a\nb", "a\nc"))
}
