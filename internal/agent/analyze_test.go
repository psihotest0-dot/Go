package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

func TestLanguageOf(t *testing.T) {
	for name, want := range map[string]string{
		"main.py": "Python", "app/server.go": "Go", "index.ts": "JavaScript", "lib.rs": "Rust",
		"Dockerfile": "Docker", "docker-compose.yml": "Docker", "query.sql": "SQL", "notes.md": "", "article.txt": "",
		"main.py.txt": "Python", "Main.PY.TXT": "Python", "main.py.bak": "", "py.txt": "",
	} {
		got, _ := languageOf(name)
		assert.Equal(t, want, got, name)
	}
	for name, want := range map[string]string{"x.py.txt": "x.py", "X.PY.TXT": "X.PY", "x.py": "x.py", "notes.txt": "notes.txt", "снимка.png.txt": "снимка.png.txt", ".txt": ".txt"} {
		assert.Equal(t, want, codeName(name))
	}
	_, titles := languageOf("main.py")
	assert.True(t, titles.MatchString("Python Cookbook.pdf"))
	assert.False(t, titles.MatchString("why-rust.pdf"))
	_, titles = languageOf("server.go")
	assert.True(t, titles.MatchString("learning-go-programming.pdf"))
	assert.True(t, titles.MatchString("Go_Programming_-_Tristan_Hurley.pdf"))
	assert.False(t, titles.MatchString("Google-Flutter.pdf"))
	assert.NotNil(t, titleWordsOf("python"))
	assert.Nil(t, titleWordsOf(""))
}

// seedBook puts a finished book of a category into the library of the test user.
func (e *attachmentEnv) seedBook(t *testing.T, name, category string, texts ...string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	file, err := e.db.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: e.userID, FileName: name, FileHash: "hash-" + name,
		MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)
	require.NoError(t, e.db.Queries.UpdateIngestedFileCategoryAuto(ctx, db.UpdateIngestedFileCategoryAutoParams{ID: file.ID, Category: category}))
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, texts, false)
	require.NoError(t, err)
	var arg db.CreateDocumentChunksBatchParams
	arg.EmbeddingModel = config.DefaultEmbedModel
	for i, text := range texts {
		arg.FileIds = append(arg.FileIds, file.ID)
		arg.UserIds = append(arg.UserIds, e.userID)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vectors[i]))
		arg.ChunkTypes = append(arg.ChunkTypes, "raw_text")
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(ctx, arg))
	return file.ID
}

// seedConcept gives a book a summary of a concept, as the distillation writes it, with the vector
// of near (the mock embedder gives the same text the same vector: distance 0 to a search for it).
func (e *attachmentEnv) seedConcept(t *testing.T, file uuid.UUID, summary, near string) {
	t.Helper()
	ctx := context.Background()
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{near}, true)
	require.NoError(t, err)
	require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(ctx, db.CreateDocumentChunksBatchParams{
		FileIds: []uuid.UUID{file}, UserIds: []uuid.UUID{e.userID}, ChunkIndices: []int32{100},
		Texts: []string{summary}, Embeddings: []pgvector.Vector{pgvector.NewVector(vectors[0])},
		ChunkTypes: []string{"concept_summary"}, Metadatas: []string{`{"themes":["dreams"]}`},
		EmbeddingModel: config.DefaultEmbedModel,
	}))
}

// onceBrokenEmbedder gives a vector of the wrong size the first time it is asked for query, which
// makes that one search fail.
type onceBrokenEmbedder struct {
	llm.MockEmbedder
	query  string
	broken atomic.Bool
}

func (m *onceBrokenEmbedder) EmbedTexts(ctx context.Context, texts []string, isQuery bool) ([][]float32, error) {
	if len(texts) == 1 && texts[0] == m.query && m.broken.CompareAndSwap(false, true) {
		return [][]float32{{1, 2, 3}}, nil
	}
	return m.MockEmbedder.EmbedTexts(ctx, texts, isQuery)
}

// topicModel is the chat model of a test that also remembers what it was given to read the topic.
type topicModel struct {
	*llm.MockLLM
	topicRead string
	// parts are the parts of a file the model was asked to write notes on; failPart makes the
	// call for that part fail.
	parts    []string
	prompts  []string // of the calls for the parts
	thinking []any
	failPart int
	partNote string // of every part, instead of a short one
}

func (m *topicModel) Chat(_ context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	m.parts = append(m.parts, req.Messages[1].Content)
	m.prompts = append(m.prompts, req.Messages[0].Content)
	m.thinking = append(m.thinking, req.ChatTemplateKwargs["enable_thinking"])
	if len(m.parts) == m.failPart {
		return openai.ChatCompletionResponse{}, assert.AnError
	}
	notes := fmt.Sprintf("Part %d: handlers that return nil; problem at line %d.", len(m.parts), 100*len(m.parts))
	if m.partNote != "" {
		notes = m.partNote
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: notes}}}}, nil
}

func (m *topicModel) ChatWithJSONSchema(ctx context.Context, req openai.ChatCompletionRequest, schema interface{}) (openai.ChatCompletionResponse, error) {
	if len(req.Messages) > 1 {
		m.topicRead = req.Messages[1].Content
	}
	return m.MockLLM.ChatWithJSONSchema(ctx, req, schema)
}

// analysisModel reads the topic as topic and answers the turn with "Анализът е готов.".
func analysisModel(t *testing.T, topic docTopic) *topicModel {
	t.Helper()
	raw, err := json.Marshal(topic)
	require.NoError(t, err)
	return &topicModel{MockLLM: &llm.MockLLM{
		Response:     openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: string(raw)}}}},
		StreamChunks: []openai.ChatCompletionStreamResponse{textChunk("Анализът е готов.")},
	}}
}

// analysisOrchestrator is orchestratorWith for a topicModel.
func analysisOrchestrator(t *testing.T, e *attachmentEnv, model *topicModel) *Orchestrator {
	t.Helper()
	o := orchestratorWith(t, e, model.MockLLM)
	o.llmClient = model
	return o
}

// analyse sends a message with the button "Анализ".
func analyse(t *testing.T, o *Orchestrator, e *attachmentEnv, session, message string) string {
	t.Helper()
	body, _ := json.Marshal(ChatRequest{SessionID: session, Content: message, Mode: ModeAnalyze})
	req := httptest.NewRequest(http.MethodPost, "/chat/stream", bytes.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), api.ParsedUserIDKey, e.userID))
	rec := httptest.NewRecorder()
	o.HandleStreamChat(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.String()
}

// lastUserOf is the person's message of the first request to the chat model, with its notes.
func lastUserOf(t *testing.T, model *topicModel) string {
	t.Helper()
	require.NotEmpty(t, model.Requests, "the chat model was asked")
	msgs := model.Requests[0].Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == openai.ChatMessageRoleUser {
			return msgs[i].Content
		}
	}
	t.Fatal("no message of the person")
	return ""
}

const flutterApp = "import asyncio\nimport flet as ft\n\ndef main(page):\n    page.title = 'Lili'\n\nft.app(main)\n"

// Code is analysed by the books of its language: of the programming books, those with the language
// in the title; never a book of another category.
func TestCodeIsAnalysedByTheBooksOfItsLanguage(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio to run coroutines in an event loop.", "Keep the configuration in a module of its own.")
	e.seedBook(t, "learning-go-programming.pdf", "programming", "A goroutine is a lightweight thread.")
	e.seedBook(t, "Freud.pdf", "psychology", "The ego mediates between the id and reality.")
	e.attach(t, e.userID, "a1", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"asyncio", "GUI"}, Language: "python"})

	out := analyse(t, analysisOrchestrator(t, e, model), e, "a1", "анализирай")

	assert.Contains(t, out, "Анализът е готов.")
	note := lastUserOf(t, model)
	assert.Contains(t, note, `the button "Анализ"`)
	assert.Contains(t, note, `"main.py" (7 lines; subject: programming, Python, asyncio, GUI)`)
	assert.Contains(t, note, "Its text is above, in the attached files.", "a small file is in the prompt already")
	assert.Contains(t, note, "Python Cookbook")
	assert.NotContains(t, note, "goroutine", "a book of another language")
	assert.NotContains(t, note, "ego", "a book of another category")
	assert.Contains(t, note, "4) what the books above say")
	assert.Contains(t, note, "You see only this file: do not say what other files, modules or tests do or lack")
	assert.Contains(t, note, "Never write that something has no test")
	assert.Contains(t, model.topicRead, "import flet as ft", "the topic is read from the file")
	assert.Nil(t, model.Requests[0].ToolChoice, "nothing is forced in an analysis")
}

// An article on psychology is analysed by the books on psychology.
func TestATextIsAnalysedByTheBooksOfItsCategory(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Use asyncio to run coroutines in an event loop.")
	e.seedBook(t, "Freud.pdf", "psychology", "The ego mediates between the id and reality.", "Dreams are the royal road to the unconscious.")
	e.attach(t, e.userID, "a2", "article.md", "Why we dream: a short article about the unconscious mind and sleep.\n")
	model := analysisModel(t, docTopic{Category: "psychology", Keywords: []string{"dreams", "unconscious"}})

	analyse(t, analysisOrchestrator(t, e, model), e, "a2", "какво мислиш за статията")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "subject: psychology, dreams, unconscious")
	assert.Contains(t, note, "Freud")
	assert.NotContains(t, note, "asyncio")
}

// No book of the subject: the note says so, and no book is named by chance.
func TestAnAnalysisWithoutBooksOfTheSubjectSaysSo(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Freud.pdf", "psychology", "The ego mediates between the id and reality.")
	e.attach(t, e.userID, "a3", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"asyncio"}, Language: "python"})

	analyse(t, analysisOrchestrator(t, e, model), e, "a3", "анализирай")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "The person's library has no book on this subject")
	assert.NotContains(t, note, "Freud")
}

// A file too big for the prompt: its first part goes into the note.
func TestABigFileIsAnalysedFromItsFirstPart(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "a4", "huge.go", bigFile())
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"handlers"}, Language: "go"})

	analyse(t, analysisOrchestrator(t, e, model), e, "a4", "анализирай")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "of 1500 follow in full; the notes after them cover the rest that was read")
	assert.Contains(t, note, "Never tell the person to call a tool.")
	assert.Contains(t, note, "<<< huge.go >>>")
	assert.Contains(t, note, "   1| ")
	// The other parts: notes by the local model, one call each, with the numbers of the file.
	require.Len(t, model.parts, analyzeMaxParts-1)
	assert.Contains(t, model.parts[0], "(part 2 of 8)")
	for _, th := range model.thinking {
		assert.Equal(t, false, th, "the notes are written without thinking: it ate the whole answer")
	}
	first := strings.Index(note, "<<< end of the part")
	require.Positive(t, first)
	assert.Contains(t, note, "Notes on lines ")
	assert.Contains(t, note, "Part 1: handlers that return nil")
	assert.Contains(t, note, "Part 7: handlers that return nil")
	// 1 500 lines fit in the bigger parts of a big file (P117): all of it is read.
	assert.Contains(t, note, "Notes on lines 1419-1500")
	assert.NotContains(t, note, "were not read")
	assert.Less(t, estimateTokens(note), analyzeDocTokens+2500, "the part and the notes are bounded")
}

// A file the biggest parts do not cover says which lines were not read.
func TestAFileTooBigForTheBiggestPartsNamesWhatWasNotRead(t *testing.T) {
	e := newAttachmentEnv(t)
	var b strings.Builder
	for i := 1; i <= 6000; i++ {
		fmt.Fprintf(&b, "func handler%d(payload map[string]any) error { return nil } // %d\n", i, i)
	}
	e.attach(t, e.userID, "a4b", "huger.go", b.String())
	model := analysisModel(t, docTopic{Category: "programming", Language: "go"})

	analyse(t, analysisOrchestrator(t, e, model), e, "a4b", "анализирай")

	note := lastUserOf(t, model)
	require.Len(t, model.parts, analyzeMaxParts-1)
	assert.Contains(t, note, "were not read (the file is too long for one analysis)")
	assert.Less(t, estimateTokens(note), analyzeDocTokens+2500, "bigger parts make no longer notes")
}

// A part whose notes fail is named as not analysed; the rest goes on.
func TestAPartThatCouldNotBeReadIsNamed(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "a8", "huge.go", bigFile())
	model := analysisModel(t, docTopic{Category: "programming", Language: "go"})
	model.failPart = 2

	analyse(t, analysisOrchestrator(t, e, model), e, "a8", "анализирай")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "could not be read: say that they were not analysed")
	assert.Contains(t, note, "Part 3: handlers")
}

func TestTheNotesOnAPartKeepItsEnd(t *testing.T) {
	assert.Equal(t, "- a b\n- c d", cutNotes("- a b\n- c d\n", 6))
	assert.Equal(t, "- a b …\n- the end", cutNotes("- a b\n- c d\n- e f\n- the end", 6))
	assert.Equal(t, "one two …", cutNotes("one two three four", 2))

	e := newAttachmentEnv(t)
	model := analysisModel(t, docTopic{})
	o := analysisOrchestrator(t, e, model)
	long := strings.Repeat("- дума дума дума дума дума дума дума дума дума\n", 30)
	model.partNote = long + "- и така свършва"
	lines := attachments.SplitLines(novelText(30, 30))
	parts, unseen := splitPartsTo(lines, analyzeDocTokens, wholeTextMaxParts)
	require.Zero(t, unseen)
	require.Greater(t, len(parts), 2)
	o.readParts(context.Background(), novelName, textNotesPrompt, lines, parts)
	for i, p := range parts[1:] {
		assert.True(t, strings.HasSuffix(p.notes, "- и така свършва"), i)
		assert.Equal(t, i == len(parts)-2, p.notes == model.partNote, "the last part is told in full")
	}
}

func TestSplitParts(t *testing.T) {
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = strings.Repeat("x", 92) // 100 bytes with the numbering: 34 tokens a line
	}
	parts, unseen := splitPartsTo(lines, 1000, analyzeMaxParts)
	require.NotEmpty(t, parts)
	assert.Equal(t, 1, parts[0].from)
	assert.Equal(t, 29, parts[0].to, "the first part fits its budget")
	assert.Equal(t, 30, parts[1].from, "the parts follow each other")
	assert.Equal(t, 300, parts[len(parts)-1].to)
	assert.Zero(t, unseen)

	long := make([]string, 2000)
	for i := range long {
		long[i] = strings.Repeat("y", 92)
	}
	parts, unseen = splitPartsTo(long, 1000, analyzeMaxParts)
	assert.Len(t, parts, analyzeMaxParts)
	assert.Equal(t, parts[len(parts)-1].to+1, unseen)

	// A file the parts of analyzePartTokens do not cover gets bigger parts, up to analyzeBigPartTokens.
	mid := make([]string, 1200) // ~40 800 tokens: 7 parts of 3 000 would leave half of it unread
	for i := range mid {
		mid[i] = strings.Repeat("w", 92)
	}
	parts, unseen = splitPartsTo(mid, 1000, analyzeMaxParts)
	assert.Zero(t, unseen, "the whole file is read")
	assert.LessOrEqual(t, len(parts), analyzeMaxParts)
	assert.Equal(t, 1200, parts[len(parts)-1].to)
	assert.Greater(t, parts[1].to-parts[1].from+1, 3000/34, "a part is bigger than analyzePartTokens")
	assert.LessOrEqual(t, (parts[1].to-parts[1].from+1)*34, analyzeBigPartTokens)

	// What is left after the last whole part goes with it.
	stub := make([]string, 575)
	for i := range stub {
		stub[i] = strings.Repeat("y", 60)
	}
	parts, unseen = splitPartsTo(stub, 1000, wholeTextMaxParts)
	assert.Zero(t, unseen)
	last := parts[len(parts)-1]
	assert.Equal(t, 575, last.to)
	assert.Greater(t, last.to-last.from, parts[1].to-parts[1].from, "the last whole part and the few lines after it")

	// A line longer than a part still makes a part of its own.
	parts, _ = splitPartsTo([]string{strings.Repeat("z", 20000), "end"}, 1000, analyzeMaxParts)
	assert.Equal(t, 1, parts[0].to)
}

func TestRenumberAndCutWords(t *testing.T) {
	assert.Equal(t, " 101| a\n 102| b", renumber("   1| a\n   2| b", 101))
	assert.Equal(t, "   1| a", renumber("   1| a", 1))
	assert.Equal(t, "one two …", cutWords("one two three four", 2))
	assert.Equal(t, "one two", cutWords("one two", 5))
}

// Nothing attached: the code says how, and the model is not asked.
func TestAnAnalysisWithoutAFileSaysHow(t *testing.T) {
	e := newAttachmentEnv(t)
	model := analysisModel(t, docTopic{Category: "general"})

	out := analyse(t, analysisOrchestrator(t, e, model), e, "a5", "анализирай")

	assert.Contains(t, out, "За „Анализ“ ми трябва прикачен файл")
	assert.Empty(t, model.Requests, "the chat model was not asked")
}

// The message names one of two files: that one is analysed.
func TestTheFileTheMessageNamesIsAnalysed(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "a6", "first.py", "print('one')\n")
	e.attach(t, e.userID, "a6", "second.py", "print('two')\n")
	model := analysisModel(t, docTopic{Category: "programming", Language: "python"})

	analyse(t, analysisOrchestrator(t, e, model), e, "a6", "анализирай first.py")

	assert.Contains(t, lastUserOf(t, model), `"first.py"`)
	assert.True(t, strings.Contains(model.topicRead, "print('one')"))
}

// A name counts only whole, and the longest named wins (P62): "old_main.py" is not "main.py".
func TestTheFileIsNamedWhole(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	file := func(name string, minute int) attachments.File {
		return attachments.File{Info: attachments.Info{Name: name, CreatedAt: at.Add(time.Duration(minute) * time.Minute)}}
	}
	for _, c := range []struct {
		files   []attachments.File
		message string
		want    string
	}{
		{[]attachments.File{file("main.py", 2), file("old_main.py", 1)}, "анализирай old_main.py", "old_main.py"},
		{[]attachments.File{file("old_main.py", 2), file("main.py", 1)}, "анализирай main.py.", "main.py"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "виж main.py.bak", "notes.txt"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "виж my-main.py", "notes.txt"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "виж ./Main.PY, моля", "main.py"},
		{[]attachments.File{file("бележки.txt", 1), file("x.txt", 2)}, "прегледай бележки.txt", "бележки.txt"},
		{[]attachments.File{file("a.go", 1), file("data.go", 2)}, "анализирай a.go", "a.go"},
		{[]attachments.File{file("my main.py", 1), file("main.py", 2)}, "виж my main.py", "my main.py"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "виж old_main.py", "notes.txt"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "виж main.py,моля", "main.py"},
		{[]attachments.File{file("main.py", 1), file("notes.txt", 2)}, "не old_main.py, а main.py", "main.py"},
	} {
		got, ok := analysisFile(c.files, c.message)
		require.True(t, ok)
		assert.Equal(t, c.want, got.Name, c.message)
	}
}

// One book of the language that could not be searched leaves the passages of the others (P62).
func TestOneBookThatFailsKeepsTheOthers(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Cookbook: run coroutines in an event loop.")
	e.seedBook(t, "Python Tricks.pdf", "programming", "Tricks: an asyncio queue between two tasks.")
	e.attach(t, e.userID, "a8", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"asyncio", "GUI"}, Language: "python"})
	o := analysisOrchestrator(t, e, model)
	o.retrieval = retrieval.NewRetrievalService(e.db, &onceBrokenEmbedder{query: "Python asyncio GUI"})

	analyse(t, o, e, "a8", "анализирай")

	note := lastUserOf(t, model)
	assert.NotContains(t, note, "has no book on this subject")
	assert.Contains(t, note, "Passages of the person's books")
	assert.NotEqual(t, strings.Contains(note, "Cookbook:"), strings.Contains(note, "Tricks:"), "the passages of the one book that was searched")
}

// Without the embedder the search of a book is the search of the whole library: a passage of
// another book is not labelled with the name of this one (P62).
func TestWithoutTheEmbedderNoOtherBookTakesTheName(t *testing.T) {
	e := newAttachmentEnv(t)
	e.seedBook(t, "Python Cookbook.pdf", "programming", "Python asyncio GUI: run coroutines in an event loop.")
	e.seedBook(t, "Freud.pdf", "psychology", "The ego of a Python asyncio GUI programmer.")
	e.attach(t, e.userID, "a9", "main.py", flutterApp)
	model := analysisModel(t, docTopic{Category: "programming", Keywords: []string{"asyncio", "GUI"}, Language: "python"})
	o := analysisOrchestrator(t, e, model)
	o.retrieval = retrieval.NewRetrievalService(e.db, &llm.MockEmbedderWithConfig{Err: assert.AnError})

	analyse(t, o, e, "a9", "анализирай")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "run coroutines", "the book's own passage")
	assert.NotContains(t, note, "ego", "a passage of another book")
}

// The analysis of a text shows the passages of the books, not the English summaries of the
// concepts as if they were passages (P83).
func TestAnAnalysisShowsNoSummaryAsAPassage(t *testing.T) {
	e := newAttachmentEnv(t)
	freud := e.seedBook(t, "Freud.pdf", "psychology", "Dreams are the royal road to the unconscious.")
	e.seedConcept(t, freud, "SUMMARY: the theory of dreams in brief.", "dreams unconscious")
	e.attach(t, e.userID, "a10", "article.md", "Why we dream: a short article about the unconscious mind and sleep.\n")
	model := analysisModel(t, docTopic{Category: "psychology", Keywords: []string{"dreams", "unconscious"}})

	analyse(t, analysisOrchestrator(t, e, model), e, "a10", "какво мислиш за статията")

	note := lastUserOf(t, model)
	assert.Contains(t, note, "royal road")
	assert.NotContains(t, note, "SUMMARY")
}

// "Какво мислиш за този код" with a file too big for the prompt would read it first (attachment_force.go);
// in an analysis its part is in the note, and nothing is forced.
func TestAnAnalysisForcesNoTool(t *testing.T) {
	e := newAttachmentEnv(t)
	e.attach(t, e.userID, "a7", "huge.go", bigFile())
	model := analysisModel(t, docTopic{Category: "programming", Language: "go"})

	analyse(t, analysisOrchestrator(t, e, model), e, "a7", "какво мислиш за този код")

	require.NotEmpty(t, model.Requests)
	assert.Nil(t, model.Requests[0].ToolChoice)
	assert.Greater(t, len(model.Requests[0].Tools), 1, "all the tools are on offer")
}
