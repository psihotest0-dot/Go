package agent

import (
	"context"
	"strings"
	"testing"

	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/attachments"
	"go-monolith/internal/db"
	"go-monolith/internal/taskrun"
)

// "Обобщи книгата …" without the button, and the button on a novel (P190, part 7).

// withCard gives a book the card of a title and an author.
func (e *attachmentEnv) withCard(t *testing.T, file any, title, titleBG, author, authorBG string) {
	t.Helper()
	_, err := e.db.SqlDB.Exec(`INSERT INTO book_cards (file_id, user_id, title, title_bg, author, author_bg, language, source) VALUES ($1, $2, $3, $4, $5, $6, 'english', 'model')
		ON CONFLICT (file_id) DO UPDATE SET title = EXCLUDED.title, title_bg = EXCLUDED.title_bg, author = EXCLUDED.author, author_bg = EXCLUDED.author_bg`,
		file, e.userID, title, titleBG, author, authorBG)
	require.NoError(t, err)
}

func (e *taskRunEnv) proposal(t *testing.T, session string) string {
	t.Helper()
	p, err := e.plans.Proposed(context.Background(), e.userID, session)
	require.NoError(t, err)
	if p == nil {
		return ""
	}
	require.Equal(t, taskrun.KindBook, p.Kind)
	return p.Steps[0].Text
}

func TestASummaryOfABookIsProposedWithoutTheButton(t *testing.T) {
	e := newTaskRunEnv(t)
	long := rawPassages(shortBookPassages + 10)
	older := e.seedBook(t, "Dune.epub", "literature", long...)
	e.seedSummaries(t, older, 14)
	e.withCard(t, older, "Dune", "Дюна", "Frank Herbert", "Франк Хърбърт")
	newest := e.seedBook(t, "Stoicism_notes.pdf", "philosophy", long...)
	e.seedSummaries(t, newest, 14)
	_, err := e.db.SqlDB.Exec(`UPDATE ingested_files SET created_at = now() - interval '10 days' WHERE id = $1`, older)
	require.NoError(t, err)

	for i, c := range []struct{ message, want string }{
		{"обобщи книгата Dune", "Dune.epub"},
		{"Обобщи Dune", "Dune.epub"},
		{"направи ми кратко резюме на „Дюна“ от Франк Хърбърт", "Dune.epub"},
		{"обобщи ми книгата", "Stoicism_notes.pdf"},
		{"summarize the book Dune please", "Dune.epub"},
		{"обобщи глава 3 от книгата Dune", ""},
		{"обобщи какво пише в Dune за пустинята", ""},
		{"обобщи книгата „Война и мир“", ""},
		{"обобщи книгата Stoicism_notes.pdf", "Stoicism_notes.pdf"},
		{"обобщи книгите", ""},
		{"обобщи последната глава на книгата", ""},
		{"обобщи всички книги", ""},
		{"обобщи го", ""},
		{"обобщи разговора", ""},
		{"за какво се разказва в книгата Dune?", ""},
		{"обобщи https://example.org/book", ""},
	} {
		session := "bw" + string(rune('a'+i))
		out := e.say(t, session, c.message)
		assert.Equal(t, c.want, e.proposal(t, session), c.message)
		assert.Equal(t, c.want != "", strings.Contains(out, "Да започна ли?"), c.message)
	}
	out := e.say(t, "bwa", "да")
	assert.Contains(t, out, "Започнах")
	running, err := e.plans.Running(context.Background(), e.userID, "bwa")
	require.NoError(t, err)
	require.NotNil(t, running)
	assert.Equal(t, older.String(), running.Steps[0].Ref)
}

func TestASummaryOfThePinnedBook(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Pinned.epub", "literature", rawPassages(shortBookPassages+10)...)
	e.seedSummaries(t, book, 14)
	short := e.seedBook(t, "Kratka.md", "general", rawPassages(4)...)
	e.seedSummaries(t, short, 1)
	for _, s := range []string{"p1", "p2", "p3", "p4"} {
		_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: s, FileID: book, UserID: e.userID})
		require.NoError(t, err)
	}
	e.say(t, "p1", "обобщи я")
	assert.Equal(t, "Pinned.epub", e.proposal(t, "p1"))
	e.say(t, "p2", "обобщи го")
	assert.Empty(t, e.proposal(t, "p2"), "that is what she said")
	e.say(t, "p3", "обобщи книгата „Мобидик“")
	assert.Empty(t, e.proposal(t, "p3"), "another book")

	// A short one is told at once.
	_, err := e.db.Queries.PinSessionBook(context.Background(), db.PinSessionBookParams{SessionID: "p4", FileID: short, UserID: e.userID})
	require.NoError(t, err)
	assert.NotContains(t, e.say(t, "p4", "обобщи я"), "Да започна ли?")
	assert.Empty(t, e.proposal(t, "p4"))
}

// With a book attached "книгата" is that one; the button takes a title alone when nothing is attached.
func TestTheAttachedBookIsTheBook(t *testing.T) {
	e := newTaskRunEnv(t)
	book := e.seedBook(t, "Newest.pdf", "general", rawPassages(shortBookPassages+10)...)
	e.seedSummaries(t, book, 14)

	out := analyse(t, e.o, e.attachmentEnv, "a1", "Newest")
	assert.Contains(t, out, "Ще направя обобщение на „Newest.pdf“", "its title alone")

	e.attach(t, e.userID, "a2", novelName, novelText(12, 60))
	e.say(t, "a2", "обобщи книгата")
	assert.Empty(t, e.proposal(t, "a2"))
	analyse(t, e.o, e.attachmentEnv, "a2", "обобщи книгата")
	assert.Empty(t, e.proposal(t, "a2"))
	analyse(t, e.o, e.attachmentEnv, "a2", "обобщи книгата Newest")
	assert.Equal(t, "Newest.pdf", e.proposal(t, "a2"), "the message names another")

	// The same book is in the library and attached: the attached one is meant.
	e.attach(t, e.userID, "a5", "Newest.pdf", novelText(12, 60))
	e.say(t, "a5", "обобщи Newest.pdf")
	assert.Empty(t, e.proposal(t, "a5"))
	// And a file of her folder with the name of the book.
	_, err := e.files.Create(e.userID, "Newest.md", "Кратки бележки.\n")
	require.NoError(t, err)
	e.say(t, "a6", "обобщи Newest.md")
	assert.Empty(t, e.proposal(t, "a6"))
	e.say(t, "a7", "обобщи книгата Newest")
	assert.Equal(t, "Newest.pdf", e.proposal(t, "a7"))

	e.attach(t, e.userID, "a3", "писмо.txt", "Уважаеми господине, утре няма ток.\n")
	analyse(t, e.o, e.attachmentEnv, "a3", "обобщи книгата")
	assert.Equal(t, "Newest.pdf", e.proposal(t, "a3"), "a short letter is no book")
}

func TestTheButtonOnAnAttachedNovel(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "s", novelName, novelText(30, 30))
	model := analysisModel(t, docTopic{Category: "literature", Keywords: []string{"travel"}})
	o := analysisOrchestrator(t, e, model)

	analyse(t, o, e, "s", "обобщи книгата")
	note := lastUserOf(t, model)
	assert.Contains(t, note, wholeFileStart+"document")
	assert.NotContains(t, note, "weak points", "a retelling, not an analysis")
	assert.NotContains(t, note, "was not read")
	assert.Empty(t, model.topicRead, "no books are looked for")
	read := func() (n int) { // the rest are of the summary of the conversation
		for _, p := range model.prompts {
			assert.NotEqual(t, partNotesPrompt, p, "not the prompt for a program")
			if strings.HasPrefix(p, textNotesPrompt) {
				n++
			}
		}
		return n
	}
	parts := read()
	assert.Greater(t, parts, 1)

	model.Requests = nil
	analyse(t, o, e, "s", "анализирай я")
	note = lastUserOf(t, model)
	assert.Contains(t, note, analysisByButton)
	assert.Contains(t, note, "what happens in it, from its beginning to its end")
	assert.Contains(t, note, "do not speak of lines, parts or notes")
	assert.NotContains(t, note, "three concrete next steps")
	assert.NotContains(t, note, "5) what the books above say", "there are none")
	assert.NotContains(t, note, "has no book on this subject")
	assert.Equal(t, parts, read(), "the same notes serve both")

	assert.Contains(t, analysisText(attachments.File{Info: attachments.Info{Name: novelName}}, docTopic{Category: "literature"}, []bookPassages{{file: "Поетика.pdf", passages: []string{"Краят идва от началото."}}}, true, nil, 0, false),
		"5) what the books above say")

	// A document that is no novel is analysed as before, and a program is not retold.
	business := analysisModel(t, docTopic{Category: "business", Keywords: []string{"plan"}})
	analyse(t, analysisOrchestrator(t, e, business), e, "s", "анализирай го")
	assert.Contains(t, lastUserOf(t, business), "three concrete next steps")
	e.attach(t, e.userID, "s3", "huge.go", bigFile())
	program := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"go"}})
	analyse(t, analysisOrchestrator(t, e, program), e, "s3", "обобщи файла")
	assert.Contains(t, lastUserOf(t, program), "three concrete next steps")

	// A short one is in the prompt: nothing is added to the message.
	e.attach(t, e.userID, "s2", "разказ.txt", "Имало едно време една баба.\nКрай.\n")
	model.Requests = nil
	analyse(t, o, e, "s2", "обобщи разказа")
	assert.NotContains(t, lastUserOf(t, model), "[Note for the answer")
	assert.Equal(t, openai.ChatMessageRoleUser, model.Requests[0].Messages[len(model.Requests[0].Messages)-1].Role)
}
