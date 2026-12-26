package taskrun

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	pgvector "github.com/pgvector/pgvector-go"
	openai "github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/taskplan"
)

// bookLLM answers by what it is asked: the notes of a part, a group of parts, or the whole book.
type bookLLM struct {
	llm.MockLLM
	mu                  sync.Mutex
	parts, group, final string
	requests            []openai.ChatCompletionRequest
}

func (b *bookLLM) Chat(_ context.Context, req openai.ChatCompletionRequest) (openai.ChatCompletionResponse, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests = append(b.requests, req)
	answer := b.parts
	switch req.Messages[0].Content {
	case bookGroupPrompt:
		answer = b.group
	case bookFinalPrompt:
		answer = b.final
	}
	return openai.ChatCompletionResponse{Choices: []openai.ChatCompletionChoice{{Message: openai.ChatCompletionMessage{Content: answer}}}}, nil
}

func (b *bookLLM) asked(prompt string) []openai.ChatCompletionRequest {
	var out []openai.ChatCompletionRequest
	for _, r := range b.requests {
		if r.Messages[0].Content == prompt {
			out = append(out, r)
		}
	}
	return out
}

const (
	bookPartAnswer  = "- Частта обяснява алгоритмите и структурите от данни.\n- Дава примери с графове.\n- Сравнява сортиранията."
	bookGroupAnswer = "- Тези части покриват алгоритмите, данните и мрежите.\n- Показват примери от практиката."
	bookFinalAnswer = "Ето обобщението на книгата:\n\nНакратко: учебник по компютърни науки за начинаещи.\nГлавните теми:\n- Алгоритми и структури от данни.\n- Мрежи и сигурност.\n- Бази данни.\nКакво ще научиш:\n- Да мислиш изчислително."
)

// withBook gives the env a model that answers a book.
func withBook(e *env) *bookLLM {
	fake := &bookLLM{parts: bookPartAnswer, group: bookGroupAnswer, final: bookFinalAnswer}
	e.runner = New(e.db, e.plans, nil, fake, e.files)
	return fake
}

// summaries are n summaries of concepts of about 1 000 characters each: 11 make a part.
func summaries(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("Summary %d: ", i+1) + strings.Repeat("Algorithms and data structures with graphs. ", 22)
	}
	return out
}

// bookDocument puts a book whose distillation made the given summaries in the library, with a
// passage of raw text before them.
func (e *env) bookDocument(t *testing.T, name string, texts ...string) db.IngestedFile {
	t.Helper()
	file := e.document(t, name, "completed")
	all := append([]string{"The raw text of the first page."}, texts...)
	vectors, err := (&llm.MockEmbedder{}).EmbedTexts(e.ctx, all, false)
	require.NoError(t, err)
	var arg db.CreateDocumentChunksBatchParams
	arg.EmbeddingModel = config.DefaultEmbedModel
	for i, text := range all {
		kind := "concept_summary"
		if i == 0 {
			kind = "raw_text"
		}
		arg.FileIds = append(arg.FileIds, file.ID)
		arg.UserIds = append(arg.UserIds, e.user)
		arg.ChunkIndices = append(arg.ChunkIndices, int32(i))
		arg.Texts = append(arg.Texts, text)
		arg.Embeddings = append(arg.Embeddings, pgvector.NewVector(vectors[i]))
		arg.ChunkTypes = append(arg.ChunkTypes, kind)
		arg.Metadatas = append(arg.Metadatas, "{}")
	}
	require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(e.ctx, arg))
	return file
}

func TestBookPartsKeepEverySummaryWhole(t *testing.T) {
	parts := BookParts(summaries(25))
	require.Len(t, parts, 3)
	for _, p := range parts {
		assert.LessOrEqual(t, utf8.RuneCountInString(p), BookPartRunes)
		assert.True(t, strings.HasPrefix(p, "Summary "), "a part begins with a whole summary")
	}
	assert.Contains(t, parts[2], "Summary 25:")
	long := strings.Repeat("x", BookPartRunes+10)
	assert.Equal(t, []string{"a", long, "b"}, BookParts([]string{"a", long, " ", "b"}), "a longer summary is a part of its own")
	assert.Empty(t, BookParts(nil))
}

func TestNoteSectionsAreReadBackInTheirOrder(t *testing.T) {
	first := "# Бележки по части: x\n\nИзточник\n\n## Част 1 от 3\n\n- едно\n\n## Част 2 от 3\n\n- две\n"
	second := "# Бележки по части: x (продължение)\n\n## Част 3 от 3\n\n- три\n\n### Части 1-2\n\n- група\n\n### Части 3-3\n\nНЯМА\n"
	parts, groups := noteSections(first, second)
	assert.Equal(t, []string{"- едно", "- две", "- три"}, parts, "a group after the last part is not in its notes")
	assert.Equal(t, map[string]string{"1-2": "- група", "3-3": noneWord}, groups)
	parts, groups = noteSections("# само заглавие")
	assert.Empty(t, parts)
	assert.Empty(t, groups)
}

func TestABookIsSummarisedFromItsDistillation(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	doc := e.bookDocument(t, "Computer_Science.pdf", summaries(25)...)
	e.start(t, KindBook, "book", doc)

	require.True(t, e.runner.pass(e.ctx))
	p := e.plan(t, "book")
	assert.Equal(t, 3, p.Steps[0].Parts)
	assert.Equal(t, 1, p.Steps[0].PartsDone, "one part a pass")
	notes := p.Steps[0].File
	assert.Equal(t, "Computer_Science - бележки по части.md", notes)

	e.walk(t)
	p = e.plan(t, "book")
	assert.Equal(t, taskplan.PlanDone, p.Status)
	step := p.Steps[0]
	assert.Equal(t, taskplan.StepDone, step.Status)
	assert.Equal(t, 3, strings.Count(e.read(t, notes), "## Част "))

	parts := fake.asked(recipes[KindBook].instructions)
	require.Len(t, parts, 3, "a request a part")
	assert.Contains(t, parts[0].Messages[1].Content, "Summary 1:", "the model reads the summaries of the distillation")
	assert.NotContains(t, parts[0].Messages[1].Content, "raw text", "not the raw text")
	assert.NotContains(t, parts[1].Messages[1].Content, bookLastPart)
	assert.True(t, strings.HasSuffix(parts[2].Messages[1].Content, bookLastPart), "how the book ends is in the notes")
	assert.Empty(t, fake.asked(bookGroupPrompt), "three parts need no groups")
	final := fake.asked(bookFinalPrompt)
	require.Len(t, final, 1)
	assert.Contains(t, final[0].Messages[1].Content, "структурите от данни", "the whole book is written from the notes")

	summary := e.read(t, "Computer_Science - обобщение.md")
	assert.Contains(t, summary, "# Обобщение на книгата: Computer_Science")
	assert.Contains(t, summary, "Накратко: учебник")
	assert.NotContains(t, summary, "Ето обобщението", "what comes before \"Накратко\" is left out")
	assert.NotContains(t, summary, "## По части")
	assert.True(t, strings.HasPrefix(step.Brief, "Накратко:"))
	assert.Contains(t, step.Evidence, "Computer_Science - обобщение.md")
	assert.Contains(t, step.Evidence, notes)

	reports := e.assistantMessages(t, "book")
	require.Len(t, reports, 1)
	assert.Contains(t, reports[0], "Готово: обобщение на „Computer_Science.pdf“")
	assert.Contains(t, reports[0], "Накратко: учебник", "the report carries the summary itself")
	assert.Contains(t, reports[0], "Computer_Science - обобщение.md")
}

// The file of the notes deleted after the first part: the notes go on in a new file and the summary
// is made of them; before, the end failed on the deleted file (review 2026-12-19, #12).
func TestABookWhoseNotesWereDeletedIsStillSummarised(t *testing.T) {
	e := newEnv(t)
	withBook(e)
	doc := e.bookDocument(t, "Deleted.pdf", summaries(25)...)
	e.start(t, KindBook, "book", doc)
	require.True(t, e.runner.pass(e.ctx))
	require.NoError(t, e.files.Delete(e.user, "Deleted - бележки по части.md"))

	e.walk(t)
	p := e.plan(t, "book")
	require.Equal(t, taskplan.StepDone, p.Steps[0].Status, p.Steps[0].Note)
	assert.Contains(t, p.Steps[0].File+p.Steps[0].Evidence, "продължение")
	assert.NotContains(t, p.Steps[0].Evidence, "Deleted - бележки по части.md;", "the deleted file is not named")
	assert.Contains(t, e.read(t, "Deleted - обобщение.md"), "# Обобщение на книгата: Deleted")
}

func TestALongBookIsPutTogetherInGroups(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	texts := summaries(11*bookGroupParts + 11*3)
	n := len(BookParts(texts))
	require.Greater(t, n, bookGroupParts+1)
	require.LessOrEqual(t, n, 2*bookGroupParts)
	doc := e.bookDocument(t, "Big.pdf", texts...)
	e.start(t, KindBook, "book", doc)
	e.walk(t)

	p := e.plan(t, "book")
	require.Equal(t, taskplan.StepDone, p.Steps[0].Status, p.Steps[0].Note)
	assert.Equal(t, n, p.Steps[0].Parts)
	groups := fake.asked(bookGroupPrompt)
	require.Len(t, groups, 2, "parts 1-10 and the rest")
	assert.Contains(t, groups[1].Messages[1].Content, fmt.Sprintf("части 11-%d от %d", n, n))
	final := fake.asked(bookFinalPrompt)
	require.Len(t, final, 1)
	assert.Contains(t, final[0].Messages[1].Content, "покриват алгоритмите", "the whole book is written from the groups")
	assert.NotContains(t, final[0].Messages[1].Content, "Дава примери с графове", "not from the notes of every part")
	summary := e.read(t, "Big - обобщение.md")
	assert.Contains(t, summary, "## По части")
	assert.Contains(t, summary, "### Части 1-10")
	assert.Contains(t, summary, fmt.Sprintf("### Части 11-%d", n))
	notes := e.read(t, "Big - бележки по части.md")
	assert.Contains(t, notes, "### Части 1-10\n\n- Тези части покриват", "every group is kept in the notes")
}

// longBook starts the summary of a book of two groups and reads all its parts.
func longBook(t *testing.T, e *env, name string) {
	t.Helper()
	doc := e.bookDocument(t, name, summaries(11*bookGroupParts+11*3)...)
	e.start(t, KindBook, "book", doc)
	for e.plan(t, "book").Steps[0].Parts == 0 || e.plan(t, "book").Steps[0].PartsDone < e.plan(t, "book").Steps[0].Parts {
		require.True(t, e.runner.pass(e.ctx))
	}
}

// TestEveryGroupOfTheEndIsAUnitOfItsOwn is P125: the end of a book of ~100 parts was one unit of
// stepTimeout with up to 15 requests to the model in it; now a unit asks the model once.
func TestEveryGroupOfTheEndIsAUnitOfItsOwn(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	longBook(t, e, "Units.pdf")

	for i, want := range []string{bookGroupPrompt, bookGroupPrompt, bookFinalPrompt} {
		before := len(fake.requests)
		require.True(t, e.runner.pass(e.ctx))
		require.Len(t, fake.requests, before+1, "unit %d of the end asks the model once", i+1)
		assert.Equal(t, want, fake.requests[before].Messages[0].Content)
		status := e.plan(t, "book").Steps[0].Status
		if i < 2 {
			assert.Equal(t, taskplan.StepDoing, status, "a group is not the end of the step")
		} else {
			assert.Equal(t, taskplan.StepDone, status)
		}
	}
}

func TestARestartBetweenTheGroupsDoesNotAskTheFirstAgain(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	longBook(t, e, "Halfway.pdf")
	require.True(t, e.runner.pass(e.ctx))
	require.Len(t, fake.asked(bookGroupPrompt), 1)

	again := &bookLLM{parts: bookPartAnswer, group: "- Втората група: мрежите и сигурността.", final: bookFinalAnswer}
	e.runner = New(e.db, e.plans, nil, again, e.files)
	e.walk(t)
	require.Equal(t, taskplan.StepDone, e.plan(t, "book").Steps[0].Status, e.plan(t, "book").Steps[0].Note)
	groups := again.asked(bookGroupPrompt)
	require.Len(t, groups, 1, "only the group that was not written")
	assert.Contains(t, groups[0].Messages[1].Content, "части 11-")
	final := again.asked(bookFinalPrompt)
	require.Len(t, final, 1)
	assert.Contains(t, final[0].Messages[1].Content, "покриват алгоритмите", "the first group is read back from the notes")
	assert.Contains(t, final[0].Messages[1].Content, "Втората група")
}

func TestAGroupWithNoCheckedLineIsLeftOutAndNotAskedAgain(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	fake.group = "Не мога."
	longBook(t, e, "Empty.pdf")
	require.True(t, e.runner.pass(e.ctx))
	assert.Contains(t, e.read(t, "Empty - бележки по части.md"), "### Части 1-10\n\nНЯМА")
	fake.group = bookGroupAnswer
	e.walk(t)

	p := e.plan(t, "book")
	require.Equal(t, taskplan.StepDone, p.Steps[0].Status, p.Steps[0].Note)
	assert.Len(t, fake.asked(bookGroupPrompt), 2, "the empty group is not asked again")
	summary := e.read(t, "Empty - обобщение.md")
	assert.NotContains(t, summary, "### Части 1-10")
	assert.NotContains(t, summary, "НЯМА")
	assert.Contains(t, summary, "### Части 11-")
}

func TestABookWhoseGroupsAllGiveNothingFails(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	fake.group = "Не мога."
	longBook(t, e, "Nothing.pdf")
	e.walk(t)
	p := e.plan(t, "book")
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Contains(t, p.Steps[0].Note, "бележките не се събраха в обобщение")
	assert.Len(t, fake.asked(bookGroupPrompt), 2)
	assert.Empty(t, fake.asked(bookFinalPrompt))
}

func TestABookWithoutItsDistillationFailsWithItsReason(t *testing.T) {
	e := newEnv(t)
	withBook(e)
	doc := e.document(t, "New.pdf", "completed", "Only raw text, the distillation has not run.")
	e.start(t, KindBook, "book", doc)
	e.walk(t)
	p := e.plan(t, "book")
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Contains(t, p.Steps[0].Note, "бележки от дистилацията")
	reports := e.assistantMessages(t, "book")
	require.Len(t, reports, 1)
	assert.Contains(t, reports[0], "Обобщението на „New.pdf“ не стана")
}

func TestALineOfTheSummaryWithANumberFromElsewhereIsLeftOut(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	fake.final = bookFinalAnswer + "\n- Книгата има 999 страници."
	doc := e.bookDocument(t, "Numbers.pdf", summaries(5)...)
	e.start(t, KindBook, "book", doc)
	e.walk(t)
	p := e.plan(t, "book")
	require.Equal(t, taskplan.StepDone, p.Steps[0].Status, p.Steps[0].Note)
	assert.NotContains(t, e.read(t, "Numbers - обобщение.md"), "999")
	assert.NotContains(t, p.Steps[0].Brief, "999")
}

func TestASummaryWithTooFewLinesFailsTheStep(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	fake.final = "Не мога да обобщя книгата."
	doc := e.bookDocument(t, "Thin.pdf", summaries(5)...)
	e.start(t, KindBook, "book", doc)
	e.walk(t)
	p := e.plan(t, "book")
	assert.Equal(t, taskplan.StepFailed, p.Steps[0].Status)
	assert.Contains(t, p.Steps[0].Note, "обобщението на книгата не излезе")
	assert.Contains(t, p.Steps[0].Note, "Thin - бележки по части.md", "the notes that were written are named")
}

func TestARestartAfterTheLastPartPutsTheNotesTogether(t *testing.T) {
	e := newEnv(t)
	fake := withBook(e)
	doc := e.bookDocument(t, "Restart.pdf", summaries(25)...)
	e.start(t, KindBook, "book", doc)
	for range 3 {
		require.True(t, e.runner.pass(e.ctx))
	}
	p := e.plan(t, "book")
	require.Equal(t, 3, p.Steps[0].PartsDone)
	require.Equal(t, taskplan.StepDoing, p.Steps[0].Status, "the summary is a unit of its own")

	// A new runner, as after a restart: it reads no part again, it writes the summary.
	again := &bookLLM{parts: bookPartAnswer, group: bookGroupAnswer, final: bookFinalAnswer}
	e.runner = New(e.db, e.plans, nil, again, e.files)
	e.walk(t)
	assert.Empty(t, again.asked(recipes[KindBook].instructions))
	assert.Len(t, again.asked(bookFinalPrompt), 1)
	assert.Len(t, fake.asked(bookFinalPrompt), 0)
	assert.Equal(t, taskplan.StepDone, e.plan(t, "book").Steps[0].Status)
}

// TestTheBriefKeepsWhatYouWillLearnWhenTheThemesAreMany is the live check of 2026-12-06: the model
// wrote 16 themes and the cut by characters lost "Какво ще научиш".
func TestTheBriefKeepsWhatYouWillLearnWhenTheThemesAreMany(t *testing.T) {
	var b strings.Builder
	b.WriteString("Накратко: Книга за монолит на Go.\n\nГлавните теми:\n")
	for i := 1; i <= 16; i++ {
		fmt.Fprintf(&b, "- Тема номер %d с доста дълго описание, което заема място в отчета.\n", i)
	}
	b.WriteString("\nКакво ще научиш:\n- Как се търси във векторите.\n- Как се пази паметта.")

	brief := briefOf(b.String())

	assert.Contains(t, brief, "- Тема номер 8 ")
	assert.NotContains(t, brief, "- Тема номер 9 ")
	assert.Contains(t, brief, "- … и още 8 — във файла\n\nКакво ще научиш:")
	assert.True(t, strings.HasSuffix(brief, "- Как се пази паметта."), brief)
	assert.Equal(t, brief, cutRunes(brief, briefRunes), "the brief fits the report whole")

	few := "Накратко: x.\nГлавните теми:\n- а\n- б\nКакво ще научиш:\n- в"
	assert.Equal(t, few, briefOf(few), "a short summary is left as it is")
}

// The paid model writes longer lines: ten of them for a novel were 3100 characters, and the report ended before
// the last one, which tells how the book ends (P197).
func TestTheBriefOfANovelTellsHowItEnds(t *testing.T) {
	line := "- " + strings.Repeat("Уенди и Питър летят над морето. ", 10)
	novel := "Накратко: приказка за деца.\n\nКакво се случва:\n" + strings.Repeat(line+"\n", 9) + "- Накрая Джейн отлита с Питър.\n\nЗа какво кара да мислим:\n- За детството."
	require.Greater(t, len([]rune(novel)), 3000)

	assert.Equal(t, novel, cutRunes(briefOf(novel), briefRunes))
}

func TestCutRunesEndsAtALine(t *testing.T) {
	assert.Equal(t, "short", cutRunes("short", 10))
	assert.Equal(t, "line one\nline two\n…", cutRunes("line one\nline two\nline three", 22))
	assert.Equal(t, "abcde…", cutRunes("abcdefghij", 5))
}
