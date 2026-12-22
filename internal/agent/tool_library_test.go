package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

func TestAsksAboutLibrary(t *testing.T) {
	asks := []string{
		// the real chat of 2026-11-05, where the model answered "Не разполагам" without a look
		"а имаш ли достъп до книгата принципи на психологията",
		"това е странно ,би трябвало да разполагаш с два тома на Принципи на психологията",
		"имаш ли книгата Принципи на психологията",
		"Има ли в библиотеката ти книга за готвене?",
		"Имаш ли файла с рецептите?",
		"какви книги имаш",
		"Колко книги имаш по психология?",
		"Кои книги по програмиране си прочела? Имаш ли Rust Atomics and Locks",
		"Do you have the book Principles of Psychology?",
		"Which books do you have on cooking?",
		"имате ли документ за лични финанси",
		// a folder is named, and so is the library
		"Има ли в папката с книги книга за готвене?",
		"Какви книги имаш в тази папка?",
		"Имаш ли записана книга за Rust?",
		// data with no subject is what the library holds (2026-11-30, answered with no tool; P119.0)
		"Мека проверим медицината - какви данни имаш",
		"Каква информация имаш?",
	}
	for _, m := range asks {
		assert.True(t, asksAboutLibrary(m), m)
	}

	doesNotAsk := []string{
		"",
		"хареса ми отговора",
		"Какво казва Марк Аврелий за смъртта?",
		"Чета една книга за стоиците и много ми харесва", // talks about a book, asks nothing
		"имаш ли време за мен",                           // asks, but not about a book
		"Колко атома има във водата?",                    // "том" inside a word
		"Имаш ли томати за салатата?",                    // "том" at the start of a word
		// the folder of the assistant's own files, not the library (live acceptance: the
		// list of the library answered "няма файлове")
		"Какви файлове имаш в папката?",
		"Какви файлове имаш в папката си?",
		"Имаш ли файла бележки.md в папката?",
		"Which files do you have in the folder?",
		"Какво имаш записано във файлове за мен?",
		"Имаш ли някакви бележки за мен във файл?",
		"Which files have you saved for me?",
		// data on a subject is searched in the books (asksForDataOn), data on the two who talk is not
		"разполагаш ли с данни за синузит?",
		"какви данни имаш за мен",
		"имаш ли информация за днешните новини",
	}
	for _, m := range doesNotAsk {
		assert.False(t, asksAboutLibrary(m), m)
	}

	// A long message is a story or a task, whatever words it has.
	long := "имаш ли книгата " + strings.Repeat("и още много думи ", 20)
	assert.False(t, asksAboutLibrary(long))
}

// With the real chat's history in front of it the model answers "Не разполагам" without
// a look. A question about what the library holds therefore opens with only
// list_documents on offer and a call required; every other question - and the round
// after the list - keeps all the tools and the model's own choice.
func TestGenerateResponseRequiresTheLibraryListForAQuestionAboutBooks(t *testing.T) {
	ask := func(question string) (*llm.MockLLM, *fakeToolRegistry) {
		mock := &llm.MockLLM{StreamScript: [][]openai.ChatCompletionStreamResponse{
			{toolCallChunk(0, "call_0", listDocumentsTool, `{}`)},
			{textChunk("Да, имам ги.")},
		}}
		reg := &fakeToolRegistry{result: map[string]interface{}{"status": "success"}}
		o := newGenerateOrchestrator(mock, reg)
		_, _, err := o.generateResponse(context.Background(), []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: "system"},
			{Role: openai.ChatMessageRoleUser, Content: question},
		}, toolDefinitions(), nil)
		require.NoError(t, err)
		return mock, reg
	}

	mock, reg := ask("а имаш ли достъп до книгата принципи на психологията")
	require.Len(t, mock.Requests, 2)
	first, second := mock.Requests[0], mock.Requests[1]
	require.Len(t, first.Tools, 1, "the first round offers one tool")
	assert.Equal(t, listDocumentsTool, first.Tools[0].Function.Name)
	assert.Equal(t, "required", first.ToolChoice)
	assert.Greater(t, len(second.Tools), 1, "the answer round has all the tools")
	assert.Nil(t, second.ToolChoice, "and the model's own choice")
	assert.Equal(t, []string{listDocumentsTool}, reg.executed)

	// The same question without a book in it is not touched.
	mock, _ = ask("а имаш ли достъп до интернет")
	require.Len(t, mock.Requests, 2)
	assert.Greater(t, len(mock.Requests[0].Tools), 1)
	assert.Nil(t, mock.Requests[0].ToolChoice)
}

// Without the tool among those on offer nothing is forced: a request must not
// ask for a tool the server has not been given.
func TestGenerateResponseDoesNotRequireAToolThatIsNotOffered(t *testing.T) {
	mock := &llm.MockLLM{StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Да.")}}
	o := newGenerateOrchestrator(mock, &fakeToolRegistry{})

	_, _, err := o.generateResponse(context.Background(), []openai.ChatCompletionMessage{
		{Role: openai.ChatMessageRoleUser, Content: "имаш ли книгата Принципи на психологията"},
	}, nil, nil)
	require.NoError(t, err)

	require.Len(t, mock.Requests, 1)
	assert.Empty(t, mock.Requests[0].Tools)
	assert.Nil(t, mock.Requests[0].ToolChoice)
}

func TestAsksWhatToRead(t *testing.T) {
	for _, m := range []string{
		"Коя от тях да прочета първо, ако съм начинаещ?", // advice with no title 2 of 3 times (2026-12-22)
		"Какво да прочета за инвестиране?",
		"Коя книга да прочета за стреса?",
		"Препоръчай ми някоя книга за спокойствие",
		"можеш ли да ми предложиш нещо за четене",
		"What should I read about investing?",
	} {
		assert.True(t, asksWhatToRead(m), m)
		assert.Equal(t, listDocumentsTool, narrowFirstTool(toolDefinitions(), m), m)
	}
	for _, m := range []string{
		"",
		"Кои редове да прочета от файла?",
		"Коя статия да прочета за това?",
		"има упътване, ще го прочета после",
		"направи предложение как да прекарам свободния си ден днес",
		"предложи ти нещо какво да правим",
		"Чета една книга и ми харесва",
		"Коя книга да прочета " + strings.Repeat("и още много думи ", 20),
	} {
		assert.False(t, asksWhatToRead(m), m)
	}

	// The list asks for a title then, and only then.
	e := newToolEnv(t)
	e.book(t, "Stoics.pdf", 1)
	ctx, _ := e.turn("s", false)
	res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, "Коя да прочета първо?"), listDocumentsTool, map[string]interface{}{})
	require.NoError(t, err)
	assert.Equal(t, libraryListNote+whatToReadNote, resultMap(t, res)["note"])
	res, err = e.reg.ExecuteTool(WithCurrentQuery(ctx, "Кои книги имаш?"), listDocumentsTool, map[string]interface{}{})
	require.NoError(t, err)
	assert.Equal(t, libraryListNote, resultMap(t, res)["note"])
}

func TestAsksForBooks(t *testing.T) {
	asks := []string{
		"Имаш ли книга на Уилям Джеймс?", // sent to the passages, answered "няма" (2026-12-22)
		"Имаш ли книгата „Умни пари“?",
		"имаме ли някоя друга книга за стреса",
		"Има ли в библиотеката ти книга за готвене?",
		"Имаш ли роман на Гришам?",
		"Какви книги имаш за медицина?",
		"Кои книги на Фройд имаме в библиотеката?",
		"Какви романи и приказки имаш в библиотеката?",
		"Кои от книгите са на български?",
		"Колко книги имам по философия?",
		"Do you have the book Crime and Punishment?",
		"Which books do you have on cooking?",
	}
	for _, m := range asks {
		assert.True(t, asksForBooks(m), m)
		assert.Equal(t, listDocumentsTool, narrowFirstTool(toolDefinitions(), m), m)
	}
	doesNotAsk := []string{
		"",
		"Имаш ли в книгите нещо за съня?", // a subject: the passages answer it
		"Какво пише в книгите за стреса?",
		"Коя книга да прочета за стреса?", // advice
		"Кои книги казват, че кафето е вредно?",
		"Имаш ли файла с рецептите?",
		"Имаш ли нещо от Достоевски?",
		"Чета една книга и ми харесва",
		"имаш ли книга " + strings.Repeat("и още много думи ", 20),
	}
	for _, m := range doesNotAsk {
		assert.False(t, asksForBooks(m), m)
	}
}

// card gives a file its card.
func (e *toolEnv) card(t *testing.T, file uuid.UUID, title, titleBG, author, authorBG, language string) {
	t.Helper()
	_, err := e.db.Queries.SaveBookCard(context.Background(), db.SaveBookCardParams{
		FileID: file, Title: title, TitleBg: titleBG, Author: author, AuthorBg: authorBG, Language: language, Source: "model",
	})
	require.NoError(t, err)
}

func TestListDocumentsNamesTheFinishedFilesOnly(t *testing.T) {
	e := newToolEnv(t)
	ctx, turn := e.turn("session", false)

	add := func(name, status, category string) uuid.UUID {
		f, err := e.db.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
			UserID: e.userID, FileName: name, FileHash: "hash-" + uuid.NewString(),
			MimeType: "application/pdf", FileSize: 1, Status: status, LocalPath: "storage/none",
		})
		require.NoError(t, err)
		if category != "" {
			require.NoError(t, e.db.Queries.UpdateIngestedFileCategory(ctx, db.UpdateIngestedFileCategoryParams{ID: f.ID, Category: category, UserID: e.userID}))
		}
		return f.ID
	}
	james := add("the principlesof Psychology.epub", "completed", "psychology")
	e.card(t, james, "The Principles of Psychology", "Принципи на психологията", "William James", "Уилям Джеймс", "english")
	freud := add("Sigmund-Freud_-_Nevrozite_-_1473-b.pdf", "completed", "psychology")
	e.card(t, freud, "Неврозите", "Неврозите", "Sigmund Freud", "Зигмунд Фройд", "bulgarian")
	add("Граф Монте Кристо .epub", "completed", "literature")
	add("a-book-still-being-read.pdf", "processing", "")
	deleted := add("deleted.pdf", "completed", "")
	require.NoError(t, e.db.Queries.SoftDeleteIngestedFile(ctx, db.SoftDeleteIngestedFileParams{ID: deleted, UserID: e.userID}))

	ctx = WithCurrentQuery(ctx, "Имаш ли книга на Уилям Джеймс?")
	res, err := e.reg.ExecuteTool(ctx, listDocumentsTool, map[string]interface{}{})
	require.NoError(t, err)

	got := res.(map[string]interface{})
	assert.Equal(t, 3, got["count"])
	assert.Equal(t, map[string]int{"english": 1, "bulgarian": 1, withoutCard: 1}, got["by_language"])
	assert.Equal(t, []map[string]interface{}{
		{"category": "psychology", "count": 2, "english": []string{"The Principles of Psychology — William James"}, "bulgarian": []string{"Неврозите — Зигмунд Фройд"}},
		{"category": "literature", "count": 1, withoutCard: []string{"Граф Монте Кристо"}},
	}, got["library"], "by category and language, finished and not deleted; a file without a card by its name")
	assert.Equal(t, []string{"The Principles of Psychology — William James"}, got[namedInQuestion])
	assert.Equal(t, libraryListNote, got["note"])
	assert.Contains(t, turn.external, sourceListDocuments, "file names come from uploads, so memory writes of this turn wait for the user")
}

func TestListDocumentsOfAnEmptyLibrary(t *testing.T) {
	e := newToolEnv(t)
	ctx, turn := e.turn("session", false)

	res, err := e.reg.ExecuteTool(ctx, listDocumentsTool, map[string]interface{}{})
	require.NoError(t, err)

	got := res.(map[string]interface{})
	assert.Equal(t, 0, got["count"])
	assert.Empty(t, got["library"])
	assert.NotContains(t, got, "note")
	assert.NotContains(t, got, namedInQuestion)
	assert.Empty(t, turn.external, "nothing was read")
}

// The list was cut at 200 names; with 217 files all the 17 it lost had Bulgarian names (2026-12-22).
func TestTheListOfALibraryHidesNoBook(t *testing.T) {
	shelf := func(category string, n int) *libraryShelf {
		s := &libraryShelf{category: category, count: n, books: map[string][]string{}}
		for i := range n {
			s.books["bulgarian"] = append(s.books["bulgarian"], fmt.Sprintf("Книга %04d", n-i))
		}
		return s
	}
	shelves := map[string]*libraryShelf{"history": shelf("history", 300), "medicine": shelf("medicine", 3)}

	got := shelvesForModel(shelves, maxListedRunes)
	require.Len(t, got, 2)
	assert.Equal(t, "history", got[0]["category"], "the largest first")
	assert.Len(t, got[0]["bulgarian"], 300, "every book")
	assert.Equal(t, []string{"Книга 0001", "Книга 0002", "Книга 0003"}, got[1]["bulgarian"], "in alphabetical order")

	// Too long even so: the largest category keeps its count and says that its names are not here.
	got = shelvesForModel(shelves, 100)
	assert.Equal(t, 300, got[0]["count"])
	assert.NotContains(t, got[0], "bulgarian")
	assert.Contains(t, got[0]["books"], "too many to list")
	assert.Len(t, got[1]["bulgarian"], 3, "the others keep their names")
}

func TestTheNamesInTheQuestionAreBounded(t *testing.T) {
	var books []retrieval.NamedFile
	for i := range maxNamedInQuestion + 3 {
		books = append(books, retrieval.NamedFile{Name: fmt.Sprintf("%d.pdf", i)})
	}
	assert.Len(t, bookNames(books), maxNamedInQuestion)
}
