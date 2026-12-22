package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// "Още от книгата" (P121). On 2026-11-30 the owner asked three times in ten minutes for the whole
// of what a reference book of the library says about a country, and then why the answers only
// summed it up. Two of the three answers called no tool and told what "the documents" said in
// general words.
//
// Replayed on the real model with that history (go-monolith-backups\measurements\p121_2026-12-10):
// a request for all of it, "още" and "продължи" right after the answer from the search called no
// tool in 3 of 3 and made up "в документите има още" (the population, the economy). So, right
// after an answer from search_documents, a short message that asks for more:
//   - must search: the first round is forced to search_documents, as a question to the books is;
//   - with no subject of its own ("още", "продължи", "Няма ли повече подробности?") it gets the
//     passages that come next in the book of the earlier answer, in the order of the book, not a
//     new search: the sources of this answer then go on from there, and the next "още" goes on
//     after them; the end of the book is said;
//   - with a subject ("още за икономиката", "цялата информация за Франция") it is searched inside
//     that book, without the passages already shown (withEarlierAnswer, plan step 1.1).
// The book of the earlier answer is chosen as withEarlierAnswer chooses it.

const (
	// moreMaxRunes: "Няма ли повече подробности?" is short; a long message is a new request.
	moreMaxRunes = 120
	// morePlaces is how many places of the book the passages go on from (placesOf).
	morePlaces = 2
	// morePlaceGap: passages of the earlier answer this many passages apart or closer are one
	// place of the book (a country of the Factbook is 20-40 passages).
	morePlaceGap = 16
	// moreSeenAnswers is how many answers back a passage counts as shown: the next passages are
	// read from the start of a place, so a passage between those of an older answer could come
	// again.
	moreSeenAnswers = 4
)

// moreOfBookWords: a request for more of what was told, beyond asksForMore - the bare "още", "Няма
// ли повече подробности?", "цялата информация", "изкарай всичко", "more details".
var moreOfBookWords = regexp.MustCompile(`(?i)(?:` +
	`^[\s,.!]*(?:и\s+|а\s+|давай\s+|хайде\s+)?още(?:\s+(?:моля|веднъж))?[\s.!?…]*$|` +
	`(?:^|[^\p{L}])(?:` +
	`повече\s+(?:подробности|детайли|информация|инфо|данни)|` +
	`(?:цялата|пълната)\s+(?:информация|инфо)|целия\s+текст|` +
	`(?:изкарай|извади|дай|кажи|напиши|изпиши|покажи|цитирай)(?:\s+ми)?(?:\s+от\s+там)?\s+всичко|` +
	`нататък|` +
	// "Добре, започни с географията" (2026-11-30, right after "цялата информация за България"):
	// a part of what was asked, by its subject; in the live check of P147 (2026-12-11) the model
	// answered it from what it knew.
	`(?:започни|започнете|почни|почнете|мини|минете|премини|преминете|давай)\s+(?:с|със|от|на|към)\s+\p{L}+|` +
	`(?:start|begin)\s+with|move\s+on\s+to|` +
	`more\s+details?|is\s+there\s+(?:any\s+)?more|anything\s+more\s+(?:in|about|there|on)|` +
	`(?:give|show|tell)(?:\s+me)?\s+(?:the\s+rest|everything|all\s+of\s+it)|the\s+rest\s+of\s+it|everything\s+(?:it|in|from|there)` +
	`)(?:[^\p{L}]|$)|` +
	`^[\s,.!]*(?:and\s+)?more[\s.!?]*$` +
	`)`)

// moreDetailWords: "подробно", "по-подробно", "детайлно", "в детайли", "in detail". They ask for more of
// what was told only with no subject of their own ("Разкажи по-подробно"): "Обясни ми подробно какво е
// инфлацията" is a new question, and taken for more it was searched inside the book of the answer
// before (review 2026-12-19, #2).
var moreDetailWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:по-?\s?подробно|подробно|детайлно|в\s+детайли|in\s+(?:more\s+)?detail)(?:[^\p{L}]|$)`)

// asksForMoreOfBook tells whether a short message asks for more of what was told.
func asksForMoreOfBook(message string) bool {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > moreMaxRunes {
		return false
	}
	return asksForMore.MatchString(message) || moreOfBookWords.MatchString(message) ||
		moreDetailWords.MatchString(message) && moreWithoutSubject(message)
}

// moreFillerWords are the words of a request for more that name no subject.
var moreFillerWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`още продължи продължавай нататък повече подробности подробно детайли детайлно данни
		информация информацията инфо цялата цялото целия текст пълната пълния всичко останалото нещо малко друго други
		какво какви кои има няма ли пише казва казват кажи дай изкарай извади изпиши напиши покажи разкажи обясни цитирай
		моля искам може можеш ами добре хайде давай там нея него тях това тази този тези книгата книга документа
		документът документ файла файлът текста веднъж също започни започнете почни почнете мини минете премини преминете със към
		start begin with move
		more details detail about from what else does say says tell keep going continue rest everything all please give show
		any there other info information full whole text book document file the and that this it`) {
		moreFillerWords[w] = true
	}
}

var moreWord = regexp.MustCompile(`\p{L}+`)

// moreWithoutSubject tells whether a request for more names nothing but more: every word of three
// letters or more is one of moreFillerWords.
func moreWithoutSubject(message string) bool {
	for _, w := range moreWord.FindAllString(strings.ToLower(message), -1) {
		if utf8.RuneCountInString(w) >= 3 && !moreFillerWords[w] {
			return false
		}
	}
	return true
}

// moreKind is what a turn that asks for more of the book gets.
type moreKind int

const (
	moreNone     moreKind = iota
	moreNext              // the passages that come next in the book
	moreSearched          // a search inside the book (withEarlierAnswer)
)

// moreOf is the kind of a message right after an earlier answer: a request for more right after
// an answer from search_documents (the newest answer, with passages of the library) is moreNext
// or moreSearched; anything else is moreNone.
func moreOf(message string, earlier codeanswers.EarlierAnswer) moreKind {
	if !earlier.Newest || !earlier.Searched || len(earlier.ChunkIDs) == 0 || !asksForMoreOfBook(message) {
		return moreNone
	}
	if moreWithoutSubject(message) {
		return moreNext
	}
	return moreSearched
}

// setMore records the kind of the turn (moreOf).
func (t *turnState) setMore(k moreKind) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.more = k
}

// asksMoreOfBook tells whether the turn asks for more of the book of the earlier answer: its first
// round must search.
func (t *turnState) asksMoreOfBook() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.more != moreNone
}

// takesNextPassages tells whether the search of the turn gives the next passages of the book.
func (t *turnState) takesNextPassages() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.more == moreNext
}

// morePlace is one place of the book the earlier answer showed: its passages no more than
// morePlaceGap apart.
type morePlace struct {
	first int32 // the chunk_index of its first passage
	count int   // how many passages of the earlier answer it has
	rank  int   // the rank of its best passage among the sources of the answer
}

// nextPassagesNote tells the model what the passages are.
func nextPassagesNote(file string, ended bool) string {
	note := fmt.Sprintf("These passages come right after the passages of your earlier answer in %s, in the order of the document. "+
		"Tell the person what they say that your earlier answer did not, with their facts and numbers; do not tell again what you already said, "+
		"and do not add what they do not say.", file)
	if ended {
		note += " The document ends after them: say that this is the end of it."
	}
	return note
}

// endOfDocumentNote is the note of a search that found nothing after the earlier passages.
func endOfDocumentNote(file string) string {
	return fmt.Sprintf("The document %s ends right after the passages of your earlier answer: there is nothing more in it. "+
		"Tell the person so; do not make up more.", file)
}

// nextPassages is the result of search_documents for a turn that asks for more with no subject
// (moreNext): the passages that come right after those of the earlier answer in its book. ok is
// false when the earlier passages could not be read: the turn then searches as any other does.
func (r *DefaultToolRegistry) nextPassages(ctx context.Context, userID uuid.UUID, limit int) (map[string]interface{}, bool) {
	earlier := turnFrom(ctx).earlierAnswerOfTurn()
	if len(earlier.ChunkIDs) == 0 || r.db == nil {
		return nil, false
	}
	all := append(append([]uuid.UUID{}, earlier.ChunkIDs...), earlier.OlderIDs...)
	chunks, err := r.db.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: all, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the passages of the earlier answer could not be read", "error", err)
		return nil, false
	}
	byID := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	// The book: the one most of the passages came from, of two with as many the one ranked first.
	count := map[uuid.UUID]int{}
	var order []uuid.UUID
	var ranked []db.GetDocumentChunksWithFileRow
	for _, id := range earlier.ChunkIDs {
		c, ok := byID[id]
		if !ok || c.ChunkType != "raw_text" {
			continue
		}
		if count[c.FileID] == 0 {
			order = append(order, c.FileID)
		}
		count[c.FileID]++
		ranked = append(ranked, c)
	}
	book := uuid.Nil
	for _, f := range order {
		if count[f] > count[book] {
			book = f
		}
	}
	if book == uuid.Nil {
		return nil, false
	}
	file := ""
	var inBook []db.GetDocumentChunksWithFileRow
	for _, c := range ranked {
		if c.FileID == book {
			file = c.FileName
			inBook = append(inBook, c)
		}
	}
	// Shown: the passages of the book in the earlier answer and in the answers before it.
	shown := map[int32]bool{}
	for _, c := range chunks {
		if c.FileID == book {
			shown[c.ChunkIndex] = true
		}
	}
	places := placesOf(inBook)

	// A place is read from its first passage on, the passages between those shown included. The
	// places take a passage each in turn, the first first; a place at the end of the book leaves
	// the rest to the others. lastOfBook is the last passage of the book, when a place reached it
	// (-1 when none did).
	per := make([][]db.GetChunksAfterRow, len(places))
	lastOfBook := int32(-1)
	for i, place := range places {
		want := limit + len(shown)
		rows, err := r.db.Queries.GetChunksAfter(ctx, db.GetChunksAfterParams{FileID: book, UserID: userID, AfterIndex: place.first, MaxRows: int32(want)}) //nolint:gosec // G115: at most maxDocumentSearchResults and the sources of a few answers
		if err != nil {
			slog.WarnContext(ctx, "the next passages of the book could not be read", "error", err)
			return nil, false
		}
		if len(rows) > 0 && len(rows) < want {
			lastOfBook = rows[len(rows)-1].ChunkIndex
		}
		per[i] = rows
	}
	picked := takeNextPassages(per, shown, limit)

	told := r.retrieval.BookNames(ctx, userID).ForModel(file)
	turn := turnFrom(ctx)
	turn.markExternal(sourceSearchDocuments)
	if len(picked) == 0 {
		return map[string]interface{}{
			"status":         "success",
			"results":        []interface{}{},
			"continues_file": told,
			"note":           endOfDocumentNote(told),
		}, true
	}
	found := make([]api.SourceInfo, 0, len(picked))
	results := make([]map[string]interface{}, 0, len(picked))
	end := false
	for _, p := range picked {
		end = end || p.ChunkIndex == lastOfBook
		res := retrieval.SearchResult{ID: p.ID, Content: p.Text, FileName: file, Place: ingest.PlaceOf(p.Metadata)}
		found = append(found, passageSource(res))
		results = append(results, withPlace(map[string]interface{}{
			"id":        p.ID,
			"content":   textutil.Cut(p.Text, maxPassageRunes, "..."),
			"file_name": told,
		}, res.Place))
	}
	turn.addSources(found)
	out := map[string]interface{}{
		"status":         "success",
		"results":        results,
		"continues_file": told,
		"note":           nextPassagesNote(told, end),
	}
	tellPlaces(out, results)
	return out, true
}

// placesOf are the places of the book the earlier answer showed (inBook, in the order of the
// sources): the one with the most passages first, of two with as many the one ranked first; the
// first, and the next ones only when they have as many passages, at most morePlaces. A search
// gives at most two passages of a book, often far apart (two countries of a reference
// book): both are read on. A search inside the book gives places with one passage of other
// countries and the place of the country asked about with several (2026-12-10: 285, 300, 303
// among 53, 252, 352, 1698, 2043): that place alone.
func placesOf(inBook []db.GetDocumentChunksWithFileRow) []morePlace {
	rank := map[int32]int{}
	var idx []int32
	for i, c := range inBook {
		if _, ok := rank[c.ChunkIndex]; !ok {
			rank[c.ChunkIndex] = i
			idx = append(idx, c.ChunkIndex)
		}
	}
	sort.Slice(idx, func(a, b int) bool { return idx[a] < idx[b] })
	var places []morePlace
	for i, at := range idx {
		if i == 0 || at-idx[i-1] > morePlaceGap {
			places = append(places, morePlace{first: at, rank: rank[at]})
		}
		p := &places[len(places)-1]
		p.count++
		p.rank = min(p.rank, rank[at])
	}
	sort.SliceStable(places, func(a, b int) bool {
		if places[a].count != places[b].count {
			return places[a].count > places[b].count
		}
		return places[a].rank < places[b].rank
	})
	n := 1
	for n < len(places) && n < morePlaces && places[n].count == places[0].count {
		n++
	}
	return places[:n]
}

// takeNextPassages takes the next passages of each place in turn, up to limit, each passage once
// and none the earlier answer showed; they are given in the order of the book.
func takeNextPassages(per [][]db.GetChunksAfterRow, shown map[int32]bool, limit int) []db.GetChunksAfterRow {
	taken := map[int32]bool{}
	pos := make([]int, len(per))
	var out []db.GetChunksAfterRow
	total := 0
	for total < limit {
		progressed := false
		for i := range per {
			for pos[i] < len(per[i]) {
				c := per[i][pos[i]]
				pos[i]++
				if shown[c.ChunkIndex] || taken[c.ChunkIndex] {
					continue
				}
				taken[c.ChunkIndex] = true
				out = append(out, c)
				total++
				progressed = true
				break
			}
			if total == limit {
				break
			}
		}
		if !progressed {
			break
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ChunkIndex < out[b].ChunkIndex })
	return out
}
