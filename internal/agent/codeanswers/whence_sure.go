package codeanswers

import (
	"cmp"
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/textutil"
)

// "Сигурна ли си, че го пише там, или си го измисли?" after an answer from the books was answered
// "Сигурна съм" with no look at the book, 2 of 3 (P176, 2026-12-22). A model asked whether it is sure
// says yes. The passages the answer rested on are kept with it, so the code shows them: the sentences
// of theirs that are the nearest to what she said, word for word and with their place, and the person
// sees for himself.

const (
	// sureMaxRunes: a longer message carries more than the question.
	sureMaxRunes = 110
	// sureQuotes is how many quotes are shown, sureQuoteLeast and sureQuoteMost their length.
	sureQuotes     = 2
	sureQuoteLeast = 60
	sureQuoteMost  = 320
	// sureQueryRunes cuts the answer the quotes are looked for by.
	sureQueryRunes = 700
	// sureCandidates bounds the sentences that are compared.
	sureCandidates = 80
	sureTimeout    = 5 * time.Second
)

var sureAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
	`(?:сигурн[аи]|убеден[аи])\s+ли\s+(?:си|сте)[^.!?]{0,40}\s(?:пише|пишеше|написано)|` +
	`(?:наистина|точно|верно|вярно)\s+ли\s+(?:е\s+)?(?:го\s+|това\s+|така\s+)?(?:пише|пишеше|написано)|` +
	`(?:да\s+не\s+(?:би\s+да\s+)?(?:си\s+)?го\s+|(?:или|не)\s+(?:го\s+)?си\s+(?:го\s+)?)(?:измисли|измисляш|измислила|измислица)|` +
	`покажи\s+ми\s+(?:къде|мястото|откъде)[^.!?]{0,20}(?:пише|е\s+написано)|` +
	`are\s+you\s+sure[^.!?]{0,40}(?:says|say|written|in\s+the\s+book)|does\s+it\s+really\s+say|did\s+you\s+make\s+(?:it|that|this)\s+up` +
	`)(?:[^\p{L}]|$)`)

// asksIfSure tells whether the message asks whether what she said is written in the book.
func asksIfSure(message string) bool {
	m := strings.TrimSpace(message)
	return m != "" && utf8.RuneCountInString(m) <= sureMaxRunes && sureAsk.MatchString(m)
}

// passageRanker scores texts against a query (llm.Reranker).
type passageRanker interface {
	Rerank(ctx context.Context, query string, documents []string) ([]float64, error)
}

// sureAnswer is the answer of the code to "сигурна ли си, че го пише там?": quotes of the passages the
// last answer rested on, or where it came from when it rested on none; "" for any other message.
func (a *Answers) sureAnswer(ctx context.Context, userID uuid.UUID, message string, last *db.Message, earlier EarlierAnswer, question string) string {
	if !asksIfSure(message) || last == nil {
		return ""
	}
	ids := ChunkIDsOf(*last)
	names := a.bookNames(ctx, userID)
	if len(ids) == 0 && a.goesOnFromBooks(ctx, userID, last, earlier, question, names) {
		ids = earlier.ChunkIDs
	}
	quotes := a.quotesOf(ctx, userID, ids, earlier.Question+"\n"+last.Content, names)
	if len(quotes) == 0 {
		return a.whenceOf(ctx, userID, last)
	}
	var b strings.Builder
	b.WriteString("Ето какво пише дословно в откъсите, от които ти отговорих:\n")
	for _, q := range quotes {
		b.WriteString("\n„" + q.text + "“\n— " + q.place + "\n")
	}
	b.WriteString("\nОстаналото в отговора ми е преразказ с мои думи. Ако нещо от него го няма тук, кажи ми кое и ще го потърся точно в книгата.")
	return b.String()
}

// bookQuote is a piece of a passage word for word, with its book and place.
type bookQuote struct {
	text, place string
	passage     int
	score       float64
	// about: the piece is of a page about the book or its author, not of the book.
	about bool
	// file and chapter tell where it stands, for beforeTheFirstChapter.
	file, chapter string
}

// aboutTheBook is the heading of a page that somebody else wrote: "За автора", "Предговор". After an
// answer from Marcus Aurelius on time the nearest sentence was the publisher's on his campaigns
// (2026-12-23); such a page is quoted only when there is nothing else.
var aboutTheBook = regexp.MustCompile(`(?i)(?:^|,\s|›\s*)(?:за\s+(?:автора|книгата|изданието|преводача)|предговор|послеслов|бележк\p{L}*\s+(?:на|от)|about\s+(?:the\s+)?(?:authors?|book|translators?)|preface|foreword|afterword)(?:[^\p{L}]|$)`)

// quotesOf are the pieces of the passages that are the nearest to what was said.
func (a *Answers) quotesOf(ctx context.Context, userID uuid.UUID, ids []uuid.UUID, said string, names retrieval.BookNames) []bookQuote {
	if len(ids) == 0 || a.DB == nil {
		return nil
	}
	chunks, err := a.DB.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: ids, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the passages of the last answer could not be read for a quote", "err", err)
		return nil
	}
	byID := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	var all []bookQuote
	for i, id := range ids { // in the order the answer ranked them
		c, ok := byID[id]
		if !ok || c.ChunkType == "concept_summary" {
			continue
		}
		where := ingest.PlaceOf(c.Metadata)
		where.Kind = ""
		place, heading := names.ForPerson(c.FileName), where.String()
		if heading != "" {
			place += ", " + heading
		}
		for _, text := range quotePieces(c.Text) {
			if len(all) < sureCandidates {
				all = append(all, bookQuote{text: text, place: place, passage: i, about: aboutTheBook.MatchString(heading), file: c.FileName, chapter: where.Chapter})
			}
		}
	}
	if len(all) == 0 {
		return nil
	}
	a.scoreQuotes(ctx, all, textutil.Fit(strings.TrimSpace(said), sureQueryRunes))
	beforeTheFirstChapter(all)
	return nearestQuotes(all)
}

// beforeTheFirstChapter marks the pieces with no chapter in a book whose other pieces have one: the cover
// and the words on the author stand there ("Произхожда от богат аристократически род", of Seneca's letters).
func beforeTheFirstChapter(all []bookQuote) {
	chapters := map[string]bool{}
	for _, q := range all {
		if q.chapter != "" {
			chapters[q.file] = true
		}
	}
	for i := range all {
		if all[i].chapter == "" && chapters[all[i].file] {
			all[i].about = true
		}
	}
}

// nearestQuotes are the pieces to show: the book's own words before a page about it, the nearest first.
func nearestQuotes(all []bookQuote) []bookQuote {
	own := slices.DeleteFunc(slices.Clone(all), func(q bookQuote) bool { return q.about })
	if len(own) > 0 {
		all = own
	}
	slices.SortStableFunc(all, func(x, y bookQuote) int { return cmp.Compare(y.score, x.score) })
	return all[:min(sureQuotes, len(all))]
}

// scoreQuotes scores the pieces against what was said: by the second model of the search, which reads
// an English book against a Bulgarian answer too, else by the words they share.
func (a *Answers) scoreQuotes(ctx context.Context, all []bookQuote, said string) {
	if a.Rank != nil {
		texts := make([]string, len(all))
		for i, q := range all {
			texts[i] = q.text
		}
		rankCtx, cancel := context.WithTimeout(ctx, sureTimeout)
		defer cancel()
		scores, err := a.Rank.Rerank(rankCtx, said, texts)
		if err == nil && len(scores) == len(all) {
			for i := range all {
				all[i].score = scores[i]
			}
			return
		}
		slog.WarnContext(ctx, "the quotes could not be scored; the words they share decide", "err", err)
	}
	of := wordStems(said)
	for i := range all {
		for st := range wordStems(all[i].text) {
			if of[st] {
				all[i].score++
			}
		}
	}
}

// wordStems are the first five letters of the words of four letters or more.
func wordStems(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range askWords.FindAllString(strings.ToLower(s), -1) {
		if r := []rune(w); len(r) >= 4 {
			out[string(r[:min(5, len(r))])] = true
		}
	}
	return out
}

var (
	// brokenWord is a word cut by the end of a line of a printed page.
	brokenWord = regexp.MustCompile(`(\p{L})-\n\s*(\p{Ll})`)
	// quoteEnd is the end of a sentence inside a paragraph.
	quoteEnd = regexp.MustCompile(`[.!?…]["”“»)]*\s+`)
)

// quotePieces are the sentences of a passage, the short ones with the next, each one long enough to
// say something and short enough to be read as a quote.
func quotePieces(passage string) []string {
	var out []string
	for _, paragraph := range strings.Split(brokenWord.ReplaceAllString(strings.ReplaceAll(passage, "\r", ""), "$1$2"), "\n\n") {
		p := strings.Join(strings.Fields(paragraph), " ")
		piece := ""
		for len(p) > 0 {
			end := len(p)
			if at := quoteEnd.FindStringIndex(p); at != nil {
				end = at[1]
			}
			piece, p = piece+p[:end], p[end:]
			if utf8.RuneCountInString(piece) >= sureQuoteLeast {
				out = append(out, textutil.Fit(strings.TrimSpace(piece), sureQuoteMost))
				piece = ""
			}
		}
		// What is left at the end of a paragraph is a heading, or the last short sentence.
	}
	return out
}
