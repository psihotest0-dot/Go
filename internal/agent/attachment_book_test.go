package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/attachments"
	"go-monolith/internal/db"
)

// A novel attached to a conversation (P190, part 6): its start, a chapter, all of it, who is in it.

const novelName = "Пътуването.epub"

// novelText has chapters with so many lines each; a Karsten is met in all of them.
func novelText(chapters, each int) string {
	var b strings.Builder
	b.WriteString("Пътуването\n\nСЪДЪРЖАНИЕ\n")
	for n := 1; n <= chapters; n++ {
		fmt.Fprintf(&b, "Глава %d\n", n)
	}
	for n := 1; n <= chapters; n++ {
		fmt.Fprintf(&b, "\nГлава %d\n\n", n)
		for i := 1; i <= each; i++ {
			fmt.Fprintf(&b, "В глава номер %d вървяхме дълго по реката, а после, както каза Karsten, спряхме да починем за малко (%d).\n", n, i)
		}
	}
	return b.String()
}

func TestAChapterAndTheStartOfAnAttachedBookAreRead(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, novelText(12, 90))
	o := orchestratorWith(t, e, answeringModel())
	names := []string{novelName}
	calls := func(message string) []map[string]any {
		return placeArgs(t, o.attachmentQuestionCall(context.Background(), e.userID, "s", message, names, names))
	}
	files, err := o.attachments.Files(context.Background(), e.userID, "s")
	require.NoError(t, err)
	lines := attachments.SplitLines(files[0].Content)
	heading := func(n int) int {
		at := 0
		for i, l := range lines {
			if l == fmt.Sprintf("Глава %d", n) {
				at = i + 1 // the second one is the heading, the first stands in the contents
			}
		}
		return at
	}

	for _, message := range []string{"Какво става в глава 5?", "обобщи ми петата глава", "направи резюме на глава 5 от файла"} {
		got := calls(message)
		require.Len(t, got, 2, "%s: a chapter of 17 KB in Cyrillic takes two readings", message)
		assert.EqualValues(t, heading(5), got[0]["start_line"], message)
		first := attachments.Read(files[0], heading(5), heading(6)-heading(5))
		assert.EqualValues(t, first.NextStartLine, got[1]["start_line"], message)
		last := attachments.Read(files[0], int(got[1]["start_line"].(float64)), int(got[1]["max_lines"].(float64)))
		assert.Less(t, last.EndLine, heading(6), "the next chapter is not read")
	}
	assert.EqualValues(t, heading(12), calls("за какво е последната глава?")[0]["start_line"])

	got := calls("Цитирай ми първото изречение на книгата")
	require.Len(t, got, 1)
	assert.EqualValues(t, 1, got[0]["start_line"])
	assert.NotContains(t, got[0], questionArg)
	assert.EqualValues(t, 1, calls("как започва?")[0]["start_line"])

	got = calls("Какво става в глава 40?")
	require.Len(t, got, 1, "there is no such chapter: the parts about it")
	assert.Contains(t, got[0], questionArg)
	assert.Empty(t, calls("за какво се разказва в нея?"), "all of it is read otherwise")
}

func TestAsksOfWholeText(t *testing.T) {
	for _, m := range []string{"обобщи книгата", "обобщи ми я", "за какво се разказва в нея?", "разкажи ми накратко за какво е книгата", "За какво е?",
		"направи ми резюме", "какъв е сюжетът?", "каква е основната идея?", "струва ли си да я прочета?", "какво мислиш за нея?", "Как ти се струва?",
		"what is it about?", "кажи ми най-важните неща"} {
		assert.True(t, asksOfWholeText(m), m)
	}
	for _, m := range []string{"за какво е таксата от 12 евро?", "обобщи ми третата глава", "как започва?", "кой е Филби?", "колко струва прегледът?",
		"провери колко дни отпуск имам", "какво става накрая?", "разкажи ми за Уина", "Какво намира в двореца?"} {
		assert.False(t, asksOfWholeText(m), m)
	}
}

// "Обобщи ми я" next to a novel: it is read in parts, all of it, and the next question does not read it again.
func TestAQuestionAboutAnAttachedNovelReadsAllOfIt(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, novelText(30, 30))
	model := analysisModel(t, docTopic{})
	o := analysisOrchestrator(t, e, model)
	names := []string{novelName}
	ask := func(message string, ofFile bool) string {
		note, name := o.wholeFileNote(context.Background(), e.userID, "s", message, names, ofFile)
		if note != "" {
			assert.Equal(t, novelName, name)
		}
		return note
	}
	assert.Empty(t, ask("обобщи ми я", false), "nobody has said that it is about the file")
	assert.Empty(t, ask("Кой е Карстен?", true))
	assert.Empty(t, model.parts)

	note := ask("обобщи ми я", true)
	assert.Contains(t, note, "the attached document \""+novelName+"\" is more than this conversation holds at once, so it was read in parts")
	assert.Contains(t, note, "В глава номер 1 вървяхме")
	assert.Contains(t, note, "Do not speak of lines, parts or notes.")
	assert.NotContains(t, note, "was not read")
	read := len(model.parts)
	assert.Greater(t, read, 1)
	for i, p := range model.prompts {
		want := textNotesPrompt
		if i == len(model.prompts)-1 {
			want += textLastPart
		}
		assert.Equal(t, want, p, "not the prompt for a program, and the last part says how it ends")
	}

	assert.Equal(t, note, ask("а каква е основната идея?", true))
	assert.Len(t, model.parts, read, "the notes are kept")

	turn := &turnState{}
	turn.setHiddenAttachments(names, false)
	require.True(t, readsAttachmentFirst(turn, "направи ми резюме на файла"))
	turn.setWholeFile(novelName)
	assert.False(t, readsAttachmentFirst(turn, "направи ми резюме на файла"), "the file is in the note")

	turn = &turnState{}
	turn.setHiddenAttachments(names, false)
	assert.False(t, readsAttachmentFirst(turn, "последната глава"))
	turn.setFileByModel()
	assert.True(t, readsAttachmentFirst(turn, "последната глава"))
}

func TestAVeryLongDocumentSaysWhatWasNotRead(t *testing.T) {
	lines := make([]string, 1000)
	for i := range lines {
		lines[i] = "ред"
	}
	parts := []docPart{{from: 1, to: 400}, {from: 401, to: 750, notes: "They walk."}}
	assert.Contains(t, wholeDocumentText("a.epub", lines, parts, 751), "The last 25% of the document was not read")
	assert.NotContains(t, wholeDocumentText("a.epub", lines, parts, 0), "was not read, it is too long")
}

func TestPartNotesKeepTheLast(t *testing.T) {
	var c partNotes
	for i := range maxPartNotes + 1 {
		c.keep("p", fmt.Sprint(i), fmt.Sprint("бележка ", i))
	}
	c.keep("p", "5", "друга")
	_, ok := c.get("p", "0")
	assert.False(t, ok, "the oldest gave way")
	got, ok := c.get("p", "5")
	assert.True(t, ok)
	assert.Equal(t, "друга", got)
	assert.Len(t, c.notes, maxPartNotes)
	assert.Len(t, c.order, maxPartNotes)
	_, ok = c.get("other prompt", "5")
	assert.False(t, ok)
}

// "Обобщи книгата" went to the library, and she asked which book.
func TestTheBookIsTheAttachedOne(t *testing.T) {
	e := newAttachmentEnv(t)
	tools := orchestratorWith(t, e, answeringModel()).turnTools()
	about := func(message string, hidden ...string) string {
		turn := &turnState{}
		turn.setHiddenAttachments(hidden, false)
		return ofFileByWords(turn, tools, message, []string{novelName})
	}
	passage := "Дай ми откъс от книгата за реката"
	require.Equal(t, aboutOther, about(passage), "with no hidden document it is about the books")
	assert.Empty(t, about(passage, novelName), "the model says")
	assert.Equal(t, aboutOther, about(passage, "shop.py"), "a program is no book")
	assert.Equal(t, aboutOther, about("Дай ми откъс от книгата „Тайната градина“ за реката", novelName), "another book is named")
	assert.Empty(t, about("обобщи ми третата глава", novelName))
	assert.Equal(t, aboutOther, about("обобщи ми третата глава от „Тайната градина“", novelName))
	assert.Equal(t, aboutOther, about("Какво пише според книгите за отлагането?", novelName))

	pinned := &turnState{}
	pinned.setHiddenAttachments([]string{novelName}, false)
	pinned.setPinnedBook(codeanswers.SessionBook{}, true)
	assert.Equal(t, aboutOther, ofFileByWords(pinned, tools, passage, []string{novelName}), "the pinned book")

	for m, want := range map[string]bool{"обобщи книгата": true, "Как започва романът?": true, "what is the book about?": true, "книгата ми хареса": true,
		"Обобщи книгата Тайната градина": false, "кои книги имаш?": false, "коя книга да прочета?": false} {
		assert.Equal(t, want, namesOneBook(m), m)
	}
}

func TestTheNamesOfTheDocumentAreShownToTheModel(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, novelText(12, 60))
	o := orchestratorWith(t, e, answeringModel())
	files := []promptFile{{Name: novelName, Start: "Пътуването"}}
	model := liftModel(t, map[string]any{"about": aboutDocument})
	o.llmClient = model
	require.True(t, o.takenByFile(context.Background(), e.userID, "s", "Кой е Карстен?", files, nil, o.turnTools(), &turnState{}))
	assert.Contains(t, model.LastRequest.Messages[1].Content, "What of his message stands further on in this document: Karsten")
	assert.Empty(t, files[0].Named, "the files of the turn are not touched")

	require.True(t, o.takenByFile(context.Background(), e.userID, "s", "Кой е Филип?", files, nil, o.turnTools(), &turnState{}))
	assert.NotContains(t, model.LastRequest.Messages[1].Content, "What of his message")

	require.True(t, o.takenByFile(context.Background(), e.userID, "s", "А в глава 7 какво става?", files, nil, o.turnTools(), &turnState{}))
	assert.Contains(t, model.LastRequest.Messages[1].Content, "What of his message stands further on in this document: the chapter he asks for")
	require.True(t, o.takenByFile(context.Background(), e.userID, "s", "А в глава 40 какво става?", files, nil, o.turnTools(), &turnState{}))
	assert.NotContains(t, model.LastRequest.Messages[1].Content, "What of his message")

	files[0].Inline = "   1| Пътуването"
	assert.Empty(t, o.withNamed(context.Background(), e.userID, "s", "Кой е Карстен?", files)[0].Named, "the model that answers sees all of it")
}

// What was read of a file is not in the words of the message: a retelling of a novel was answered with
// "Обещах го, но нищо не беше направено", because the novel had the words of a request to write a file.
func TestTheTextOfAFileIsNotHisWords(t *testing.T) {
	lines := []string{"Запиши го във файл бележки.txt, каза той.", "И заминаха."}
	parts := []docPart{{from: 1, to: 1}, {from: 2, to: 2, notes: "They leave."}}
	const message = "обобщи ми я"
	for name, note := range map[string]string{
		"a document":      wholeDocumentText("a.epub", lines, parts, 0),
		"a long document": wholeDocumentText("a.epub", lines, parts, 2),
		"a program":       wholeFileText("a.go", lines, parts, 0),
		"the button":      analysisText(attachments.File{Info: attachments.Info{Name: "a.epub"}, Content: strings.Join(lines, "\n")}, docTopic{}, nil, false, parts, 0, false),
		"by the books":    analysisText(attachments.File{Info: attachments.Info{Name: "a.epub"}, Content: strings.Join(lines, "\n")}, docTopic{}, nil, false, parts, 0, true),
	} {
		require.Contains(t, note, "Запиши го във файл", name)
		assert.Equal(t, message+closingNoteStatement, withoutClosingNote(message+"\n\n"+note)+closingNoteStatement, name)
		assert.Equal(t, message, withoutClosingNote(message+closingNoteStatement+"\n\n"+note), name)
	}
}

func TestARetellingIsNoPromise(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, "Запиши ми файл reka.txt с бележките.\n"+novelText(30, 30))
	model := analysisModel(t, docTopic{})
	model.StreamChunks = []openai.ChatCompletionStreamResponse{textChunk("Разказва се за едно пътуване по реката.")}
	o := analysisOrchestrator(t, e, model)
	// A book is pinned to the conversation too: a message about the file does not search it.
	e.book(t, "Сенека - Писма.pdf", 2)
	_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "s", FileID: e.fileIDOf(t, "Сенека - Писма.pdf"), UserID: e.userID})
	require.NoError(t, err)
	const message = "какво има в прикачения файл"

	out := sendMessage(t, o, e.userID, "s", message)

	assert.Contains(t, lastUserOf(t, model), "Запиши ми файл reka.txt")
	assert.Contains(t, out, "пътуване по реката")
	assert.NotContains(t, out, "Обещах го")
	assert.Len(t, model.Requests, 1, "it is not asked again")
	assert.Nil(t, model.Requests[0].ToolChoice)
}

// "Как започва?" and "обобщи ми третата глава" right after the upload: no model is asked.
func TestAPartRightAfterTheUploadIsOfTheDocument(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, novelText(12, 60))
	o := orchestratorWith(t, e, answeringModel())
	files := []promptFile{{Name: novelName, Start: "Пътуването"}}
	for _, c := range []struct {
		message string
		hidden  []string
		fresh   bool
		asked   bool
	}{
		{"как започва?", []string{novelName}, true, false},
		{"обобщи ми третата глава", []string{novelName}, true, false},
		{"как започва?", []string{novelName}, false, true},
		{"как започва?", nil, true, true},
		{"как започва?", []string{"shop.py"}, true, true},
		{"кой е Карстен?", []string{novelName}, true, true},
	} {
		model := liftModel(t, map[string]any{"about": aboutOther})
		o.llmClient = model
		turn := &turnState{}
		turn.setHiddenAttachments(c.hidden, c.fresh)
		assert.Equal(t, !c.asked, o.takenByFile(context.Background(), e.userID, "s", c.message, files, nil, o.turnTools(), turn), c)
		assert.Equal(t, c.asked, model.LastSchema != nil, c)
		assert.Equal(t, !c.asked, turn.isFileByModel(), c)
	}
}
