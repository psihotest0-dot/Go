package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/places"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// A part of one book of the library, asked for by its place (P190, 2026-12-23). In a conversation pinned to
// a novel "Как свършва книгата?", "Какво става в глава 5?" and "За какво се разказва?" were ranked like any
// question: the passages nearest to the word "край" told of the end of a tunnel, and the answer gave it as
// the end of the book. No passage says where it stands, but the code knows: a question about the start, the
// end, a chapter or the whole of the pinned book, or of the only one the message names, gets
//   - the start: the first passages of the book itself, without the contents and the forewords;
//   - the end: its last passages, without the index and the references, and what comes before them in short;
//   - what becomes of somebody in the end ("Какво става с Уина накрая?"): the last passages with the name, the
//     ones nearest to the question, and the last of the book: Weena is lost three chapters before the end;
//   - a chapter: the notes of the distillation (one of every five passages) on all of it, its beginning, the
//     passages in it nearest to the question, and its last one;
//   - the whole: how it begins, and the themes of its map in their order (P146), or, for a book with no
//     map, the first sentence of each of its notes from beginning to end.
// Only the first search of a turn: when the model searches again, it searches inside the book.

// bookPart is what part of a book a message asks about.
type bookPart int

const (
	partNone bookPart = iota
	partStart
	partEnd
	partChapter
	partWhole
)

// bookAsk is a part of a book; kind and n are of the chapter (places.PartAsked).
type bookAsk struct {
	part bookPart
	kind string
	n    int
	// about: the message names something in the book too ("Какво става с Уина накрая?").
	about bool
}

const (
	// bookStartPassages and bookEndPassages are how much of the text itself the start and the end get.
	bookStartPassages, bookEndPassages = 6, 6
	// bookPlaceNotes is how many notes of the distillation are given at most, about 850 characters each.
	bookPlaceNotes = 12
	// bookBeforeEnd is how many passages before the end are told by their notes.
	bookBeforeEnd = 20
	// bookThemes is how many lines of the map are given at most, about 90 characters each, or first sentences
	// of the notes, about 150.
	bookThemes = 48
	// themeRunes cuts one of them.
	themeRunes = 260
	// withTheName is how many passages with a name are given, and besideThem how many of the end (the start)
	// of the book go with them.
	withTheName, besideThem = 4, 2
	// restOfPassage: a chapter whose heading is followed by less than this in its passage begins in the next.
	restOfPassage = 200
	// nearestOfPart is how many passages of a chapter are chosen by the question, and of the rest of the book
	// for one about its start or its end that names something.
	nearestOfPart = 3
	// notTheBook is the share of a book that may be put aside as its forewords, or as what follows its end;
	// more of it is a wrong heading.
	notTheBook = 0.3
)

// bookSummaryAsk: "обобщи", "преразкажи", "направи ми резюме": a request, not "къде е резюмето?".
var bookSummaryAsk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:обобщи(?:ш|те)?|резюмирай(?:те)?|резюмираш|преразкажи(?:те)?|преразкажеш|summari[sz]e|` +
	`(?:направи|напиши|дай|изготви|искам|трябва\s+ми|може\s+ли)(?:ш|те)?\s+(?:\p{L}+\s+){0,3}(?:резюме|обобщение|преразказ)|` +
	`(?:make|write|give|want|need)\s+(?:\p{L}+\s+){0,3}summary)(?:\P{L}|$)|^\s*(?:кратко\s+)?(?:резюме|обобщение|преразказ|summary)\s+(?:на|от|of)\s`)

// ofTheBook are the words, besides those of places.Words, that say nothing of what a book is asked for.
var ofTheBook = func() map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(`книга книгата книги учебник учебника учебникът роман романа романът разказ разказа разказът повест повестта история
		историята творба творбата автор автора авторът сюжет сюжета сюжетът заглавие заглавието pdf book novel story plot author title whole entire
		обобщиш обобщите обобщение обобщението резюмето резюмираш резюмирайте преразкажи преразкажеш преразкажете преразказ направи направиш
		напиши напишеш дай дадеш изготви може можете ли цялата целия цялото цяла цял закачена закачената качена качената нова новата последна последната
		разказва разказват разкажеш става въпрос дума иде реч представлява основна основни основните главни главните най-важните идея идеята идеи идеите
		мисъл мисълта мисли мислите теза тезата тези извод изводите изводи послание посланието послания моменти моментите нещата струва заслужава чета
		прочета четене думи summary make write want need short brief about key points idea ideas worth reading
		край края краят накрая начало началото започва започват почва завършва завършват свършва свършват приключва случва случи точно изобщо самия самото
		първо първото първите последни последните последното последния последният ред реда редове изречение изречението изречения изреченията
		абзац абзаца абзаци параграф параграфа глава главата глави част частта части end ends ending beginning start starts begin begins last first
		chapter part line lines sentence sentences paragraph paragraphs happens happen цитирай цитираш цитирайте цитат quote`) {
		out[w] = true
	}
	return out
}()

// ofOther finds what begins or ends in a message: "Как завършва войната?" is no question about the end of
// the book, nor is "в края на живота си".
var ofOther = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:първ|последн)(?:ия|ият|ата|ото|ите)\s+\p{L}+\s+на|` +
	`започват?|почват?|завършват?|свършват?|приключват?|кра(?:я|ят|й)\s+на|последн(?:ия|ият|ата|ото|ите)|(?:end|beginning|start)\s+of(?:\s+the)?|does\s+the)\s+(\p{L}+)`)

// atTheEnd: "Какво става с Уина накрая?", more than asks.ForTheEnd takes: of an attached file the answer to it is
// looked for by the question.
var atTheEnd = regexp.MustCompile(`(?i)(?:^|\P{L})(?:какво|как|къде|кой|кого|what|how|where|who)\s+(?:\P{Z}+\s+){1,6}(?:накрая|in\s+the\s+end)[\s?.!]*$`)

// placeOfOther tells whether the start or the end a message asks for is of something in the book.
func placeOfOther(message string) bool {
	for _, m := range ofOther.FindAllStringSubmatch(message, -1) {
		if len(restOf(m[1])) > 0 {
			return true
		}
	}
	return false
}

// restOf are the words of a message that name something in a book, not the book itself or the asking.
func restOf(message string, names ...string) []string {
	known := map[string]bool{}
	for _, n := range names {
		for _, w := range places.Words(n) {
			known[w] = true
		}
	}
	var out []string
	for _, w := range places.Words(message) {
		if !known[w] && !ofTheBook[w] {
			out = append(out, w)
		}
	}
	return out
}

// namesOfBook are the names a message may have for a book.
func namesOfBook(b retrieval.NamedFile) []string {
	return []string{b.Name, textutil.BookTitle(b.Name), b.Title, b.TitleBG, b.Author, b.AuthorBG}
}

// bookPartAsked is the part of the book a message asks about. A title is cut out first: "Краят на детството"
// is no question about an end.
func bookPartAsked(message string, book retrieval.NamedFile) bookAsk {
	message = strings.TrimSpace(withoutClosingNote(message))
	if utf8.RuneCountInString(message) > attachmentAskMaxRunes {
		return bookAsk{}
	}
	for _, name := range namesOfBook(book) {
		message = withoutBookName(message, name)
	}
	if kind, n, ok := places.PartAsked(message); ok {
		return bookAsk{part: partChapter, kind: kind, n: n}
	}
	about := len(restOf(message, namesOfBook(book)...)) > 0
	switch {
	case (asks.ForTheEnd(message) || atTheEnd.MatchString(message)) && !placeOfOther(message):
		return bookAsk{part: partEnd, about: about}
	case asks.ForTheStart(message) && !placeOfOther(message):
		return bookAsk{part: partStart, about: about}
	case (wholeTextWords.MatchString(message) || bookSummaryAsk.MatchString(message)) && !about:
		return bookAsk{part: partWhole}
	}
	return bookAsk{}
}

// withoutBookName puts "книгата" in the place of a name in a message.
func withoutBookName(message, name string) string {
	if utf8.RuneCountInString(name) < 4 {
		return message
	}
	re, err := regexp.Compile(`(?i)[„“"']?` + regexp.QuoteMeta(name) + `[“”"']?`)
	if err != nil {
		return message
	}
	return re.ReplaceAllString(message, " книгата ")
}

// bookOfPart is the book a message names by its title alone in a question about a part of it: "Как свършва The
// Time Machine?". In another question so many plain words are no title (retrieval.BooksNamed).
func bookOfPart(files []retrieval.NamedFile, message string) (retrieval.NamedFile, bool) {
	named, _ := retrieval.BooksNamed(files, "книга "+strings.TrimSpace(withoutClosingNote(message)), "")
	if len(named) != 1 || bookPartAsked(message, named[0]).part == partNone {
		return retrieval.NamedFile{}, false
	}
	return named[0], true
}

// takeBookPart tells whether the search of the turn may still be answered by a part of the book: once.
func (t *turnState) takeBookPart() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	taken := t.bookPartGiven
	t.bookPartGiven = true
	return !taken
}

// bookText is a book as it is stored: its passages in their order, the place of each, and its notes.
type bookText struct {
	passages []db.DocumentChunk
	places   []ingest.Place
	// notes are the notes of the distillation in the order of the book; of tells the passages of each.
	notes []string
	of    [][2]int
}

// bookTextOf reads a book.
func (r *DefaultToolRegistry) bookTextOf(ctx context.Context, userID, file uuid.UUID) (bookText, error) {
	rows, err := r.db.Queries.GetDocumentChunksByFile(ctx, db.GetDocumentChunksByFileParams{FileID: file, UserID: userID})
	if err != nil {
		return bookText{}, err
	}
	var b bookText
	at := map[uuid.UUID]int{}
	for _, c := range rows {
		if c.ChunkType == ingest.ChunkTypeRaw {
			at[c.ID] = len(b.passages)
			b.passages = append(b.passages, c)
			b.places = append(b.places, ingest.PlaceOf(c.Metadata))
		}
	}
	for _, c := range rows {
		if c.ChunkType != ingest.ChunkTypeConcept {
			continue
		}
		span := [2]int{-1, -1}
		for _, id := range ingest.SourcesOf(c.Metadata) {
			if i, ok := at[id]; ok {
				if span[0] < 0 || i < span[0] {
					span[0] = i
				}
				span[1] = max(span[1], i)
			}
		}
		b.notes = append(b.notes, c.Text)
		b.of = append(b.of, span)
	}
	return b, nil
}

// firstSentence is the first sentence of a note: what the passages are about.
func firstSentence(note string) string {
	if i := strings.Index(note, ". "); i > 0 {
		note = note[:i+1]
	}
	return textutil.Cut(note, themeRunes, "…")
}

// withNames are the passages from..to in which a name of the question stands ("Уина" in a book that writes Weena).
func (b bookText) withNames(question string, from, to int) []int {
	var text strings.Builder
	for i := from; i <= to; i++ {
		text.WriteString(b.passages[i].Text)
		text.WriteString("\n")
	}
	names := places.NamesIn(question, text.String())
	var out []int
	for i := from; i <= to && len(names) > 0; i++ {
		if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(b.passages[i].Text, n) }) {
			out = append(out, i)
		}
	}
	return out
}

// notesOn are the notes on the passages from..to (to included), at most most of them, evenly.
func (b bookText) notesOn(from, to, most int) []string {
	var in []string
	for i, span := range b.of {
		if span[0] < 0 {
			continue
		}
		// A note is of five passages: it is of the part when its middle is in it.
		if mid := (span[0] + span[1]) / 2; mid >= from && mid <= to {
			in = append(in, b.notes[i])
		}
	}
	return pick(in, most)
}

// pick takes at most most of the items, evenly from the first to the last.
func pick[T any](items []T, most int) []T {
	if len(items) <= most || most < 2 {
		return items[:min(len(items), most)]
	}
	out := make([]T, 0, most)
	for i := range most {
		out = append(out, items[i*(len(items)-1)/(most-1)])
	}
	return out
}

// afterTheEnd are the headings of what follows the end of a book.
var afterTheEnd = regexp.MustCompile(`^(?i:библиография|литература|използвана литература|приложени[ея]|индекс|азбучен указател|показалец|речник|бележки|благодарности|съдържание|за автора|` +
	`bibliography|references|further reading|glossary|appendi(?:x|ces)|index|notes|endnotes|acknowledge?ments|about the authors?|contents|answer key)(?:$|[\s.:–—-])`)

// onlyContents: a passage of the contents that was not told from the book.
var onlyContents = regexp.MustCompile(`^(?i:(?:table of )?contents|съдържание)[\s.:]*$`)

// body is where the book itself begins and ends: without its contents and forewords, its index and references.
func (b bookText) body() (from, to int) {
	last := len(b.passages) - 1
	most := int(notTheBook * float64(len(b.passages)))
	for from < last && (b.places[from].Listing() || b.places[from].Kind == ingest.KindFront || onlyContents.MatchString(b.places[from].Chapter)) {
		from++
	}
	if from > most { // the whole of it is a foreword, or its first chapter was not found
		for from = 0; from < last && b.places[from].Listing() && from < most; {
			from++
		}
	}
	to = last
	for to > from && (b.places[to].Listing() || afterTheEnd.MatchString(b.places[to].Chapter)) {
		to--
	}
	if last-to > most {
		for to = last; to > from && b.places[to].Listing() && last-to < most; {
			to--
		}
	}
	return from, to
}

// chapter is where a chapter of the book is: by the headings kept with its passages, else by those in its
// text (a book cut before they were kept, or one whose chapters are only numbers).
func (b *bookText) chapter(kind string, n int) (from, to int, ok bool) {
	labels := make([]string, len(b.places))
	for i, p := range b.places {
		if !p.Listing() {
			labels[i] = p.Chapter
		}
	}
	from, to, ok, numbered := places.ChapterByLabels(labels, kind, n)
	if ok || numbered {
		return from, to, ok
	}
	var lines []string
	var of []int
	for i, c := range b.passages {
		for _, l := range strings.Split(c.Text, "\n") {
			lines, of = append(lines, l), append(of, i)
		}
	}
	a, z, ok := places.ChapterOfBook(lines, kind, n)
	if !ok {
		return 0, 0, false
	}
	from, to = of[a-1], of[z-1]
	rest := 0
	for i := a; i < len(lines) && of[i] == from; i++ {
		rest += utf8.RuneCountInString(lines[i])
	}
	if rest < restOfPassage && from < to {
		from++
	}
	// The headings kept with the passages do not know this chapter: they would tell another.
	b.places = slices.Clone(b.places)
	for i := from; i <= to; i++ {
		b.places[i].Chapter = ""
	}
	return from, to, true
}

// The notes that tell the model what it is given.
const (
	bookStartNote = "These passages are the start of the book, in its order. Answer from them."
	bookEndNote   = "The book was looked at from its end: first short notes on what comes before the end, then its last passages word for word. " +
		"Tell how it ends from them, the last thing last; do not take the end from what you know of the book."
	bookChapterNote = "This is the chapter he asks about, and only it: first short notes on the whole of it in its order, then passages of it word for word. " +
		"Tell what happens or is said in it from them, from its beginning to its end, with the names and numbers as they are there. Do not speak of notes or passages."
	bookWholeNote = "This is the book as a whole: how it begins, and what it goes through from its beginning to its end, in its order. " +
		"Tell what it is about from this: what it is, what it goes through, how it ends or what it comes to. Do not speak of notes or passages, and add nothing you know of it from elsewhere."
	bookOfOneNote = "He asks about somebody or something in the book, how it begins or ends for them. These are passages of the book in its order: where they are told of, and the %s of the book. " +
		"Answer what he asks about, from the passages that tell of it; when none says it, say that you did not find it, and do not tell the %s of the book in its place."
	bookNoChapterNote = "The part of the book he asks for by its number was not found by its heading. These are the passages nearest to the question, from anywhere in the book: " +
		"say that you did not find that chapter, and answer only what they say."
)

// partOfBook is the result of search_documents for a question about a part of one book by its place; ok is
// false when it asks for none or the book could not be read, and it is searched. note is for the search
// that follows when the chapter was not found.
func (r *DefaultToolRegistry) partOfBook(ctx context.Context, userID uuid.UUID, book retrieval.NamedFile, query, queryEN string) (out map[string]interface{}, note string, ok bool) {
	ask := bookPartAsked(currentQuery(ctx), book)
	if ask.part == partNone || r.db == nil || !turnFrom(ctx).takeBookPart() {
		return nil, "", false
	}
	b, err := r.bookTextOf(ctx, userID, book.ID)
	if err != nil {
		slog.WarnContext(ctx, "the book could not be read for the part that is asked for; it is searched", "error", err)
		return nil, "", false
	}
	if len(b.passages) == 0 {
		return nil, "", false
	}
	from, to := b.body()
	var given []int // the passages, by their place in the book
	var short []string
	var says string
	first := false // the notes come before the passages
	switch ask.part {
	case partStart:
		if ask.about {
			says = fmt.Sprintf(bookOfOneNote, "start", "start")
			named := b.withNames(currentQuery(ctx), from, to)
			given = slices.Concat(span(from, min(from+besideThem-1, to)), named[:min(withTheName, len(named))], r.nearestIn(ctx, userID, book, b, from, to, query, queryEN))
			break
		}
		says, given = bookStartNote, span(from, min(from+bookStartPassages-1, to))
	case partEnd:
		if ask.about {
			says = fmt.Sprintf(bookOfOneNote, "end", "end")
			named := b.withNames(currentQuery(ctx), from, to)
			given = slices.Concat(named[max(0, len(named)-withTheName):], r.nearestIn(ctx, userID, book, b, from, to, query, queryEN), span(max(from, to-besideThem+1), to))
			break
		}
		says, given, first = bookEndNote, span(max(from, to-bookEndPassages+1), to), true
		short = b.notesOn(max(from, given[0]-bookBeforeEnd), given[0]-1, bookPlaceNotes)
	case partChapter:
		a, z, found := b.chapter(ask.kind, ask.n)
		if !found {
			return nil, bookNoChapterNote, false
		}
		says, given = bookChapterNote, span(a, z)
		if len(given) > maxDocumentSearchResults {
			// Its beginning, what is nearest to the question, its end; the notes tell all of it.
			given = append([]int{a, a + 1}, r.nearestIn(ctx, userID, book, b, a+2, z-1, query, queryEN)...)
			given = append(given, z)
			short, first = b.notesOn(a, z, bookPlaceNotes), true
		}
	case partWhole:
		says, given = bookWholeNote, span(from, min(from+1, to))
		if to-from < maxDocumentSearchResults {
			given = span(from, to)
			break
		}
		themes, err := r.db.Queries.GetBookThemes(ctx, db.GetBookThemesParams{FileID: book.ID, UserID: userID})
		if err != nil {
			slog.WarnContext(ctx, "the map of the book could not be read; its notes are taken", "error", err)
		}
		if len(themes) == 0 {
			for _, n := range b.notesOn(from, to, bookThemes) {
				themes = append(themes, firstSentence(n))
			}
		}
		if len(themes) > 0 {
			short = []string{"- " + strings.Join(pick(themes, bookThemes), "\n- ")}
		} else { // not distilled yet: passages from all over it
			given = append(given, pick(span(from+2, to), maxDocumentSearchResults-2)...)
		}
	}
	slices.Sort(given)
	given = slices.Compact(given)
	slog.InfoContext(ctx, "a part of a book is given by its place", "part", ask.part, "chapter", ask.n, "from", given[0], "to", given[len(given)-1],
		"passages", len(given), "notes", len(short))
	return r.bookPartResult(ctx, userID, book, b, given, short, first, says), "", true
}

// span are the numbers from..to.
func span(from, to int) []int {
	var out []int
	for i := from; i <= to; i++ {
		out = append(out, i)
	}
	return out
}

// nearestIn are the passages from..to nearest to the question, in the order of the book.
func (r *DefaultToolRegistry) nearestIn(ctx context.Context, userID uuid.UUID, book retrieval.NamedFile, b bookText, from, to int, query, queryEN string) []int {
	in := map[uuid.UUID]int{}
	for i := from; i <= to; i++ {
		in[b.passages[i].ID] = i
	}
	taken := map[int]bool{}
	pool, _ := r.poolSize(maxDocumentSearchResults)
	for _, q := range []string{queryEN, query} {
		if strings.TrimSpace(q) == "" || len(taken) >= nearestOfPart {
			continue
		}
		found, err := r.retrieval.SearchFileChunks(ctx, userID, book.ID, q, pool)
		if err != nil {
			slog.WarnContext(ctx, "the passages of a part of the book nearest to the question could not be found", "error", err)
			break
		}
		for _, f := range found {
			if i, ok := in[f.ID]; ok && !b.places[i].Listing() && len(taken) < nearestOfPart {
				taken[i] = true
			}
		}
	}
	var out []int
	for i := from; i <= to; i++ {
		if taken[i] {
			out = append(out, i)
		}
	}
	return out
}

// notesKey marks a result that is not the words of the book.
const notesKey = "notes_on_the_book"

// bookPartResult is the result for the model; the passages are the sources of the answer, the notes are not:
// they are in English and written by the model.
func (r *DefaultToolRegistry) bookPartResult(ctx context.Context, userID uuid.UUID, book retrieval.NamedFile, b bookText, given []int, short []string, first bool, says string) map[string]interface{} {
	told := r.retrieval.BookNames(ctx, userID).ForModel(book.Name)
	turn := turnFrom(ctx)
	turn.markExternal(sourceSearchDocuments)
	var results []map[string]interface{}
	addNotes := func() {
		for _, n := range short {
			results = append(results, map[string]interface{}{"file_name": told, notesKey: true, "content": n})
		}
	}
	if first {
		addNotes()
	}
	found := make([]api.SourceInfo, 0, len(given))
	for _, i := range given {
		c := b.passages[i]
		res := retrieval.SearchResult{ID: c.ID, Content: c.Text, FileName: book.Name, Place: b.places[i]}
		found = append(found, passageSource(res))
		results = append(results, withPlace(map[string]interface{}{
			"id":        c.ID,
			"content":   textutil.Cut(c.Text, maxPassageRunes, "..."),
			"file_name": told,
		}, res.Place))
	}
	if !first {
		addNotes()
	}
	turn.addSources(found)
	out := map[string]interface{}{
		"status":  "success",
		"results": results,
		"note":    fmt.Sprintf("About %s. %s", told, says),
	}
	tellPlaces(out, results)
	return out
}
