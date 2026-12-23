package agent

import (
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/userfiles"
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

func TestNothingIsKeptAsAPDFWhenNothingWasWritten(t *testing.T) {
	e := newForgetEnv(t)
	store, err := userfiles.Open(t.TempDir(), userfiles.Limits{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	e.reg.WithFiles(store)
	e.o.groups = []toolGroup{filesGroup()}
	lastMessage := func() string {
		messages := e.chat.Requests[len(e.chat.Requests)-1].Messages
		return messages[len(messages)-1].Content
	}
	e.tell(t, "Запази го като PDF")
	assert.NotContains(t, lastMessage(), otherKindNoteStart, "there is no „it“ yet: she asks")
	e.tell(t, "Запази го като PDF")
	assert.Contains(t, lastMessage(), otherKindNoteStart+"as PDF")

	assert.Contains(t, officeNote("Направи ми Word документ с план", nil), "as Word", "the message says all of it")
	long := "Запази го като PDF, моля те, защото утре сутринта рано ще трябва да нося всичко отпечатано на работа, а няма да имам време"
	assert.Empty(t, officeNote(long, []openai.ChatCompletionMessage{chatLine(openai.ChatMessageRoleUser, "Здравей"), chatLine(openai.ChatMessageRoleUser, long)}), "the message is not what was before it")
}

// "Направи ми Excel таблица", "Искам го в PDF": no name, so no note, and the table was in the chat alone,
// the PDF "готов за изтегляне" over a .txt (P190, 2026-12-23).
func TestAFileOfAnOfficeProgramIsKeptAsText(t *testing.T) {
	for m, want := range map[string][]string{
		"Направи ми Word документ с план": {"as Word:", "ends in .md", "Word opens it", "the whole text"},
		"Искам го в ворд":                 {"as Word:"},
		"Дай ми го като docx":             {"as Word:"},
		"Направи ми Excel таблица":        {"as Excel:", "ends in .csv", `the columns apart by ";"`, "opens it as a table"},
		"Искам го в ексел":                {"as Excel:"},
		"Запази го като xlsx":             {"as Excel:"},
		"Запази го като PDF":              {"as PDF:", "ends in .md", "what goes into the file", "Never say that it is a PDF file"},
		"Дай ми го в пдф":                 {"as PDF:"},
		"Направи ми го в PowerPoint":      {"as PowerPoint:"},
		"Направи ми го в пауърпойнт":      {"as PowerPoint:"},
	} {
		note := officeKindNote(m)
		for _, w := range want {
			assert.Contains(t, note, w, m)
		}
		assert.NotContains(t, note, "%!", m)
		assert.True(t, strings.HasSuffix(note, otherKindNoteEnd), m)
		assert.Equal(t, m, withoutClosingNote(m+"\n\n"+note), "the note is not the person's words")
		assert.Equal(t, note, officeKindNote(m+"\n\n"+note), "read without its own note")
	}
	for _, m := range []string{"Запази го като отчет.docx", "Запиши го в план.md като PDF", "Какво е PDF?", "Здравей", "",
		"Направи ми Word документ план.md",               // he named one she can keep
		"Изтрий файла и го запази като PDF",              // the note of the removal is for it
		"Здравей\n\n" + officeKindNote("Искам го в PDF"), // the words of the note are not his
	} {
		assert.Empty(t, officeKindNote(m), m)
	}
}

func TestTheNameAFileIsKeptUnder(t *testing.T) {
	for name, want := range map[string]string{
		"word_counter.py": "word_counter.txt", "Index.HTML": "Index.txt", "отчет.docx": "отчет.md", "цени.xlsx": "цени.csv",
		"бележки.md": "бележки.md", "v1.2.txt": "v1.2.txt", // kept as they are
		"снимка.png": "снимка.png", "бележки": "бележки", ".py": ".py", "a..py": "a..py", // the check of the names answers these
	} {
		assert.Equal(t, want, keptName(name), name)
	}
}

// The live check of 2026-12-23: with no name in the message the model chose word_counter.py, the folder
// refused it, and the answer said "Записах го в word_counter.txt" with nothing saved.
func TestAScriptTheModelNamesIsKeptAsText(t *testing.T) {
	e, store := newFilesToolEnv(t)
	ctx, _ := e.turn("s", false)
	res, err := e.callFile(t, ctx, writeFileTool, map[string]interface{}{"name": "word_counter.py", "content": "print(1)"})
	require.NoError(t, err)
	assert.Equal(t, statusSaved, res["status"])
	assert.Equal(t, "word_counter.txt", res["name"])
	assert.Contains(t, res["message"], `kept as "word_counter.txt", not "word_counter.py"`)
	assert.Contains(t, res["message"], "ending to .py")
	assert.Equal(t, "print(1)", e.fileText(t, store, "word_counter.txt"))

	// The second time there is one: its replacement waits for him, under the same name.
	res, err = e.callFile(t, ctx, writeFileTool, map[string]interface{}{"name": "word_counter.py", "content": "print(2)"})
	require.NoError(t, err)
	assert.Contains(t, res["message"], "NOT saved yet")
	assert.Contains(t, res["message"], `kept as "word_counter.txt"`)
	assert.Equal(t, "print(1)", e.fileText(t, store, "word_counter.txt"))

	res, err = e.callFile(t, ctx, writeFileTool, map[string]interface{}{"name": "notes.md", "content": "a"})
	require.NoError(t, err)
	assert.NotContains(t, res["message"], "kept as", "nothing to say of a name that stays")

	// Read and added to by the name he knows it under.
	res, err = e.callFile(t, ctx, readFileTool, map[string]interface{}{"name": "word_counter.py"})
	require.NoError(t, err)
	assert.Contains(t, res["content"], "print(1)")
	ctx, _ = e.turn("s", false)
	res, err = e.callFile(t, ctx, appendFileTool, map[string]interface{}{"name": "word_counter.py", "content": "print(3)"})
	require.NoError(t, err)
	assert.Equal(t, "word_counter.txt", res["name"])
	assert.Contains(t, e.fileText(t, store, "word_counter.txt"), "print(3)")
}
