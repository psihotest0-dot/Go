package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	pgvector "github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-monolith/internal/agent/places"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
)

// A part of a book of the library asked for by its place (P190, part 7).

func TestThePartOfTheBookAMessageAsksFor(t *testing.T) {
	book := retrieval.NamedFile{Name: "Kraiat_na_detstvoto.epub", Title: "Childhood's End", TitleBG: "Краят на детството", Author: "Arthur Clarke", AuthorBG: "Артър Кларк"}
	for message, want := range map[string]string{
		"Как свършва книгата?":                               "end",
		"как завършва?":                                      "end",
		"Как свършва „Краят на детството“?":                  "end",
		"Какво става накрая?":                                "end",
		"Какво става с Карелън накрая?":                      "end about",
		"Какъв е последният абзац?":                          "end",
		"How does the book end?":                             "end",
		"Как започва книгата?":                               "start",
		"Цитирай ми първото изречение":                       "start",
		"С какво започва Краят на детството на Артър Кларк?": "start",
		"Какво става в глава 5?":                             "chapter 5",
		"обобщи третата глава":                               "chapter 3",
		"за какво е последната глава":                        "chapter -1",
		"какво казва в писмо 12":                             "letter 12",
		"за какво се разказва?":                              "whole",
		"За какво се говори в тази книга?":                   "whole",
		"обобщи я": "whole",
		"Кои са основните идеи в книгата?":       "whole",
		"разкажи ми накратко Краят на детството": "whole",
		"Направи ми кратко резюме на книгата":    "whole",
		// Not a part of the book.
		"Краят на детството":                               "",
		"Кой е Карелън в „Краят на детството“?":            "",
		"Как завършва войната?":                            "",
		"Какво казва за човека в края на живота му?":       "",
		"Последните думи на Сократ какви са?":              "",
		"накрая ми кажи кой е Карелън":                     "",
		"Как започва болестта?":                            "",
		"Кои са основните идеи за свободата в книгата?":    "",
		"обобщи какво пише за страха":                      "",
		"къде е резюмето на книгата?":                      "",
		"Какво мисли авторът за бъдещето?":                 "",
		strings.Repeat("дълго съобщение ", 25) + "глава 5": "",
	} {
		got := bookPartAsked(message, book)
		name := map[bookPart]string{partStart: "start", partEnd: "end", partWhole: "whole", partChapter: fmt.Sprintf("%s %d", got.kind, got.n)}[got.part]
		if got.about {
			name += " about"
		}
		assert.Equal(t, want, name, message)
	}
}

// placedBook is a book of the library: its passages with their places, and a note of the distillation on
// every five.
type placedBook struct {
	file uuid.UUID
	ids  []uuid.UUID
}

func (e *toolEnv) placedBook(t *testing.T, name string, passages []ingest.Passage, notes bool) placedBook {
	t.Helper()
	ctx := context.Background()
	file, err := e.db.Queries.CreateIngestedFile(ctx, db.CreateIngestedFileParams{
		UserID: e.userID, FileName: name, FileHash: "hash-" + uuid.NewString(), MimeType: "application/pdf", FileSize: 1, Status: "completed", LocalPath: "storage/none",
	})
	require.NoError(t, err)
	b := placedBook{file: file.ID}
	add := func(at int, kind, text, metadata string) {
		vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{text}, false)
		require.NoError(t, err)
		require.NoError(t, e.db.Queries.CreateDocumentChunksBatch(ctx, db.CreateDocumentChunksBatchParams{
			EmbeddingModel: config.DefaultEmbedModel, FileIds: []uuid.UUID{file.ID}, UserIds: []uuid.UUID{e.userID}, ChunkIndices: []int32{int32(at)},
			Texts: []string{text}, Embeddings: []pgvector.Vector{pgvector.NewVector(vectors[0])}, ChunkTypes: []string{kind}, Metadatas: []string{metadata},
		}))
	}
	for i, p := range passages {
		add(i, ingest.ChunkTypeRaw, p.Text, p.Metadata())
	}
	rows, err := e.db.SqlDB.QueryContext(ctx, `SELECT id FROM document_chunks WHERE file_id = $1 ORDER BY chunk_index`, file.ID)
	require.NoError(t, err)
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		require.NoError(t, rows.Scan(&id))
		b.ids = append(b.ids, id)
	}
	for i := 0; notes && i < len(passages); i += 5 {
		of, err := json.Marshal(map[string]any{"source_chunk_ids": b.ids[i:min(i+5, len(passages))], "themes": []string{"a"}})
		require.NoError(t, err)
		add(len(passages)+i/5, ingest.ChunkTypeConcept, fmt.Sprintf("Note on %d-%d.", i, min(i+4, len(passages)-1)), string(of))
	}
	return b
}

// chaptersOfBook are the contents, a foreword, so many chapters of ten passages each, and an index.
func chaptersOfBook(chapters int) []ingest.Passage {
	out := []ingest.Passage{
		{Text: "Глава 1 ... 5", Place: ingest.Place{Chapter: "Съдържание", Kind: ingest.KindContents}},
		{Text: "Книгата е любима на мнозина.", Place: ingest.Place{Chapter: "Предговор", Kind: ingest.KindFront}},
	}
	for n := 1; n <= chapters; n++ {
		for i := 1; i <= 10; i++ {
			out = append(out, ingest.Passage{Text: fmt.Sprintf("Глава %d, откъс %d.", n, i), Place: ingest.Place{Chapter: fmt.Sprintf("Глава %d. Име", n)}})
		}
	}
	return append(out, ingest.Passage{Text: "ябълки 12, 45", Place: ingest.Place{Chapter: "Index", Kind: ingest.KindIndex}},
		ingest.Passage{Text: "Литература: много книги.", Place: ingest.Place{Chapter: "Литература"}})
}

// askBook runs search_documents for a message in a conversation pinned to a book: the passages by their
// place in it (-1 for a note), the texts, and the result.
func (e *toolEnv) askBook(t *testing.T, b placedBook, name, message string) (at []int, texts []string, out map[string]any, turn *turnState) {
	t.Helper()
	ctx, turn := e.turn("s", false)
	turn.setPinnedBook(retrieval.NamedFile{ID: b.file, Name: name}, true)
	res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, message), searchDocumentsTool, map[string]interface{}{"query": message})
	require.NoError(t, err)
	out = resultMap(t, res)
	return e.placesIn(b, out), e.textsIn(out), out, turn
}

func (e *toolEnv) placesIn(b placedBook, out map[string]any) (at []int) {
	for _, r := range out["results"].([]map[string]interface{}) {
		i := -1
		for k, id := range b.ids {
			if r["id"] == id {
				i = k
			}
		}
		at = append(at, i)
	}
	return at
}

func (e *toolEnv) textsIn(out map[string]any) (texts []string) {
	for _, r := range out["results"].([]map[string]interface{}) {
		texts = append(texts, r["content"].(string))
	}
	return texts
}

func TestAPinnedBookIsReadWhereTheQuestionIs(t *testing.T) {
	e := newToolEnv(t)
	const name = "Kniga.epub"
	b := e.placedBook(t, name, chaptersOfBook(6), true) // the chapters begin at 2, 12, 22, 32, 42 and 52; the last ends at 61

	at, _, out, turn := e.askBook(t, b, name, "Как започва книгата?")
	assert.Equal(t, []int{2, 3, 4, 5, 6, 7}, at, "neither the contents nor the foreword")
	assert.Contains(t, out["note"], bookStartNote)
	assert.Len(t, turn.foundSources(), 6)

	at, texts, out, turn := e.askBook(t, b, name, "Как свършва книгата?")
	assert.Equal(t, []int{-1, -1, -1, -1, 56, 57, 58, 59, 60, 61}, at, "neither the index nor the references")
	assert.Equal(t, []string{"Note on 35-39.", "Note on 40-44.", "Note on 45-49.", "Note on 50-54."}, texts[:4], "what comes before the end")
	assert.Contains(t, out["note"], bookEndNote)
	assert.Len(t, turn.foundSources(), 6, "the notes are no sources")
	assert.Equal(t, true, out["results"].([]map[string]interface{})[0][notesKey], "a note is no passage")
	assert.NotContains(t, out["results"].([]map[string]interface{})[4], notesKey)
	assert.True(t, turn.has(sourceSearchDocuments))

	at, texts, out, _ = e.askBook(t, b, name, "Какво става в глава 3?")
	passages := at[2:]
	assert.Equal(t, []int{22, 23}, passages[:2], "its beginning")
	assert.Equal(t, 31, passages[len(passages)-1], "its end")
	for _, i := range passages {
		assert.True(t, i >= 22 && i <= 31, "passage %d is of another chapter", i)
	}
	assert.Equal(t, []string{"Note on 20-24.", "Note on 25-29."}, texts[:2], "the notes on it, each once")
	assert.Equal(t, "Глава 3. Име", out["results"].([]map[string]interface{})[2][placeKey])
	assert.Contains(t, out["note"], bookChapterNote)

	at, _, _, _ = e.askBook(t, b, name, "за какво е последната глава?")
	assert.Contains(t, at, 52)
	assert.NotContains(t, at, 51)

	at, texts, out, _ = e.askBook(t, b, name, "За какво се разказва?")
	assert.Equal(t, []int{2, 3}, at[:2])
	require.Len(t, at, 3)
	lines := strings.Split(texts[2], "\n")
	assert.Len(t, lines, 13, "all its notes, from beginning to end")
	assert.Equal(t, []string{"- Note on 0-4.", "- Note on 60-63."}, []string{lines[0], lines[12]})
	assert.Contains(t, out["note"], bookWholeNote)
}

// "Какво става с Уина накрая?": she is not in the end of the book, but where she is told of last.
func TestWhatBecomesOfSomebodyInTheEnd(t *testing.T) {
	e := newToolEnv(t)
	const name = "Kniga.epub"
	passages := chaptersOfBook(6)
	for _, i := range []int{5, 9, 17, 25, 38, 44} {
		passages[i].Text += " There he saw Weena, and the little Weena ran."
	}
	b := e.placedBook(t, name, passages, true)

	at, _, out, _ := e.askBook(t, b, name, "Какво става с Уина накрая?")
	assert.Subset(t, at, []int{17, 25, 38, 44}, "the last four with her name")
	assert.Equal(t, []int{60, 61}, at[len(at)-2:])
	assert.LessOrEqual(t, len(at), withTheName+nearestOfPart+besideThem)
	assert.NotContains(t, at, -1, "no notes")
	assert.IsIncreasing(t, at)
	assert.Contains(t, out["note"], "do not tell the end of the book in its place")

	at, _, out, _ = e.askBook(t, b, name, "Как започва с Уина? Какво пише в началото на книгата?")
	assert.Subset(t, at, []int{2, 3, 5, 9, 17, 25})
	assert.Contains(t, out["note"], "do not tell the start of the book in its place")
}

func TestTheWholeOfABookIsToldByItsMap(t *testing.T) {
	e := newToolEnv(t)
	const name = "Kniga.epub"
	b := e.placedBook(t, name, chaptersOfBook(6), true)
	ctx := context.Background()
	for part := 1; part <= 20; part++ {
		for _, kind := range []string{"theme", "theme", "theme", "rule"} {
			vectors, err := (&llm.MockEmbedder{}).EmbedTexts(ctx, []string{kind}, false)
			require.NoError(t, err)
			require.NoError(t, e.db.Queries.InsertBookMapLine(ctx, db.InsertBookMapLineParams{FileID: b.file, UserID: e.userID, Part: int32(part), Kind: kind,
				Text: fmt.Sprintf("%s на част %d", kind, part), Embedding: pgvector.NewVector(vectors[0]), EmbeddingModel: "x"}))
		}
	}
	at, texts, _, _ := e.askBook(t, b, name, "за какво се говори в тази книга")
	require.Equal(t, []int{2, 3, -1}, at)
	lines := strings.Split(texts[2], "\n")
	assert.Len(t, lines, bookThemes)
	assert.Equal(t, "- theme на част 1", lines[0])
	assert.Equal(t, "- theme на част 20", lines[len(lines)-1])
	assert.NotContains(t, texts[2], "rule")
}

func TestABookWithoutNotesAndAShortOne(t *testing.T) {
	e := newToolEnv(t)
	long := e.placedBook(t, "Dalga.epub", chaptersOfBook(6), false)
	at, _, _, _ := e.askBook(t, long, "Dalga.epub", "За какво се разказва?")
	require.Len(t, at, maxDocumentSearchResults)
	assert.Equal(t, []int{2, 3, 4}, at[:3])
	assert.Equal(t, 61, at[len(at)-1], "passages from all over it")

	short := e.placedBook(t, "Kratka.md", []ingest.Passage{{Text: "едно"}, {Text: "две"}, {Text: "три"}}, false)
	for _, message := range []string{"обобщи я", "как започва?", "как свършва?"} {
		at, _, _, _ = e.askBook(t, short, "Kratka.md", message)
		assert.Equal(t, []int{0, 1, 2}, at, message)
	}
}

// A book whose chapters are only numbers in its text, as an old EPUB has them.
func TestAChapterByTheHeadingsInTheText(t *testing.T) {
	e := newToolEnv(t)
	var passages []ingest.Passage
	for _, n := range []string{"I", "II", "III", "IV", "V"} {
		passages = append(passages, ingest.Passage{Text: n + ".\nTitle of it\n\n" + strings.Repeat("Text of chapter "+n+". ", 20), Place: ingest.Place{Chapter: "Epilogue"}},
			ingest.Passage{Text: "More of chapter " + n, Place: ingest.Place{Chapter: "Epilogue"}})
	}
	b := e.placedBook(t, "Old.epub", passages, false)
	at, _, out, _ := e.askBook(t, b, "Old.epub", "Какво става в глава 3?")
	assert.Equal(t, []int{4, 5}, at)
	assert.NotContains(t, out["results"].([]map[string]interface{})[0], placeKey, "the kept heading is of another chapter")
	at, _, _, _ = e.askBook(t, b, "Old.epub", "Какво става в последната глава?")
	assert.Equal(t, []int{8, 9}, at)

	// The heading at the end of a passage: the chapter begins in the next one.
	passages[3].Text += "\n\nIII.\nTitle of it"
	passages[4].Text = strings.TrimPrefix(passages[4].Text, "III.\n")
	b = e.placedBook(t, "Older.epub", passages, false)
	at, _, _, _ = e.askBook(t, b, "Older.epub", "Какво става в глава 3?")
	assert.Equal(t, []int{4, 5}, at)
}

// The points of its lists are no chapters of a book.
func TestAListIsNoChapter(t *testing.T) {
	e := newToolEnv(t)
	var passages []ingest.Passage
	for i := range 12 {
		text := strings.Repeat("Обикновен текст. ", 20)
		if i%4 == 2 {
			text += "\n1. Провери сметките\nВсяка.\n2. Направи план\nНа лист.\n3. Отдели пари\nПоне малко.\n4. Повтори\nПак."
		}
		passages = append(passages, ingest.Passage{Text: text})
	}
	b := e.placedBook(t, "Pari.pdf", passages, false)
	_, _, out, _ := e.askBook(t, b, "Pari.pdf", "Какво пише в глава 3?")
	assert.Equal(t, bookNoChapterNote, out["note"])
}

func TestTheContentsAreNotTheStart(t *testing.T) {
	e := newToolEnv(t)
	passages := append([]ingest.Passage{{Text: "Глава 1 ... 5", Place: ingest.Place{Chapter: "Table of Contents"}}}, chaptersOfBook(6)...)
	b := e.placedBook(t, "Sadarzhanie.epub", passages, false)
	plain := e.placedBook(t, "Bez.epub", chaptersOfBook(6), false)
	at, _, _, _ := e.askBook(t, b, "Sadarzhanie.epub", "как започва?")
	without, _, _, _ := e.askBook(t, plain, "Bez.epub", "как започва?")
	assert.Equal(t, without[0]+1, at[0])
}

func TestAChapterThatIsNotThereIsSaid(t *testing.T) {
	e := newToolEnv(t)
	const name = "Kniga.epub"
	b := e.placedBook(t, name, chaptersOfBook(6), true)
	at, _, out, _ := e.askBook(t, b, name, "Какво става в глава 9?")
	assert.Len(t, at, maxDocumentSearchResults, "it is searched")
	assert.Equal(t, bookNoChapterNote, out["note"])

	// The kept headings know the chapters: what the text has with that number is something else.
	passages := chaptersOfBook(6)
	for n := range 9 {
		passages[2+6*n].Text = fmt.Sprintf("%d.\n%s", n+1, passages[2+6*n].Text)
	}
	b = e.placedBook(t, "Spisaci.epub", passages, false)
	_, _, out, _ = e.askBook(t, b, "Spisaci.epub", "Какво става в глава 9?")
	assert.Equal(t, bookNoChapterNote, out["note"])
}

// The model may search the book again in the same turn, and the part is given once.
func TestThePartOfABookIsGivenOnce(t *testing.T) {
	e := newToolEnv(t)
	const name = "Kniga.epub"
	b := e.placedBook(t, name, chaptersOfBook(6), true)
	ctx, turn := e.turn("s", false)
	turn.setPinnedBook(retrieval.NamedFile{ID: b.file, Name: name}, true)
	ctx = WithCurrentQuery(ctx, "Как свършва книгата?")
	var notes []any
	for range 2 {
		res, err := e.reg.ExecuteTool(ctx, searchDocumentsTool, map[string]interface{}{"query": "краят"})
		require.NoError(t, err)
		notes = append(notes, resultMap(t, res)["note"])
	}
	assert.Contains(t, notes[0], bookEndNote)
	assert.Nil(t, notes[1])
}

// A book the message names is read like a pinned one; two of them are searched.
func TestThePartOfABookTheMessageNames(t *testing.T) {
	e := newToolEnv(t)
	b := e.placedBook(t, "Putuvane kum moreto.epub", chaptersOfBook(6), true)
	e.placedBook(t, "Druga kniga.epub", chaptersOfBook(3), true)
	ask := func(message string) map[string]any {
		ctx, _ := e.turn("s", false)
		res, err := e.reg.ExecuteTool(WithCurrentQuery(ctx, message), searchDocumentsTool, map[string]interface{}{"query": message})
		require.NoError(t, err)
		return resultMap(t, res)
	}
	assert.Equal(t, []int{2, 3, 4, 5, 6, 7}, e.placesIn(b, ask("Как започва книгата Putuvane kum moreto?")))
	assert.Equal(t, []int{2, 3, 4, 5, 6, 7}, e.placesIn(b, ask("Как започва Putuvane kum moreto?")), "its title alone")
	assert.NotContains(t, ask("Как започват книгите Putuvane kum moreto и Druga kniga?"), "note")
	assert.NotContains(t, ask("Как започва книгата за готвене?"), "note")

	// The title alone names the book only in a question about a part of it, and the road sees it too.
	files := []retrieval.NamedFile{{ID: b.file, Name: "Putuvane kum moreto.epub"}, {ID: uuid.New(), Name: "Druga kniga.epub"}}
	for message, want := range map[string]bool{"Как свършва Putuvane kum moreto?": true, "Putuvane kum moreto, глава 3": true, "Ходя ли на Putuvane kum moreto?": false, "Как свършва денят?": false} {
		_, ok := bookOfPart(files, message)
		assert.Equal(t, want, ok, message)
	}
	o := &Orchestrator{db: e.db, retrieval: e.reg.retrieval}
	assert.True(t, o.asksOfNamedBook(context.Background(), e.userID, "Как свършва Putuvane kum moreto?"))
	assert.False(t, o.asksOfNamedBook(context.Background(), e.userID, "Как свършва денят?"))
}

func TestWhereTheBookItselfIs(t *testing.T) {
	kinds := func(s string) bookText {
		var b bookText
		for _, c := range s {
			p := map[rune]ingest.Place{'f': {Kind: ingest.KindFront}, 'c': {Kind: ingest.KindContents}, 'i': {Kind: ingest.KindIndex}, 'r': {Chapter: "References"},
				'n': {Chapter: "Notes on him"}, '.': {Chapter: "Глава 1"}}[c]
			b.places, b.passages = append(b.places, p), append(b.passages, db.DocumentChunk{})
		}
		return b
	}
	for s, want := range map[string][2]int{
		"cff.......rii": {3, 9}, "..........": {0, 9}, "ccffffffffff": {2, 11}, "c.rrrrrrrrrr": {1, 11}, ".": {0, 0}, "ff": {0, 1}, "........nn": {0, 7},
	} {
		from, to := kinds(s).body()
		assert.Equal(t, want, [2]int{from, to}, s)
	}
}

func TestPickIsEven(t *testing.T) {
	assert.Equal(t, []int{0, 3, 6, 9}, pick(span(0, 9), 4))
	assert.Equal(t, []int{0, 1}, pick(span(0, 1), 4))
	assert.Empty(t, pick(span(1, 0), 4))
}

func TestARequestForASummary(t *testing.T) {
	for _, m := range []string{"обобщи книгата", "Обобщи ми я", "направи ми кратко резюме на книгата", "може ли резюме на „Дюна“?", "резюме на книгата", "summarize the book", "give me a short summary"} {
		assert.True(t, bookSummaryAsk.MatchString(m), m)
	}
	for _, m := range []string{"къде е обобщението на книгата?", "готово ли е резюмето?", "обобщено казано, добре съм", "за какво е книгата"} {
		assert.False(t, bookSummaryAsk.MatchString(m), m)
	}
	assert.Equal(t, places.LastChapter, bookPartAsked("обобщи последната глава", retrieval.NamedFile{}).n)
}
