package codeanswers

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/ingest"
	"go-monolith/internal/retrieval"
)

// "Откъде знаеш?" after an answer (P122). The model answered it from its own words: on 2026-11-15
// "паметта ми е като библиотека, която преглеждам" for a fact it had from its training, and on
// 2026-11-30 an answer that began "В документите в библиотеката ти има…" had searched nothing. The
// server keeps what the tools of every answer did (messages.tool_log, tool_log.go) and its sources
// (messages.source_chunk_ids), so the code tells where the answer came from: the books it searched
// and the ones the passages were from, the internet, the files, the memories - or that nothing was
// searched and the answer is the model's own knowledge. The rule of the prompt on the same question
// stays (P48): only a measurement could show it may go.
//
// "От коя книга е?" is not of these questions: the model reads the chapter and the page with every
// passage and names the one it told from (P181: right in all but one or two of 24 answers); the code knows
// only all the passages of the search.

// whenceAskMaxRunes: a longer message carries more than the question (the longest of the real
// ones has 52).
const whenceAskMaxRunes = 80

var (
	// whenceAsk: the person asks where the last answer came from.
	whenceAsk = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:от\s*къде|откъде)\s+(?:го\s+|това\s+|така\s+|пък\s+|всъщност\s+)?` +
		`(?:знаеш|взе|взимаш|вземаш|черпиш|намери|разбра|научи|е\s+(?:инфото|информацията|това|тази)|са\s+(?:данните|тези|нещата))|` +
		`(?:какъв|кой)\s+е\s+източник\p{L}*|какви\s+(?:са\s+)?(?:ти\s+)?източници\p{L}*|източникът\s+ти|` +
		`на\s+какво\s+(?:се\s+)?(?:основаваш|основава)|` +
		// "До сега от собствени знания ли отговаря или и от моите книги?" (2026-11-24): which of the places.
		`(?:от|със?)\s+(?:\p{L}+\s+){0,2}(?:знания|книг|библиотек|обучение)\p{L}*\s+(?:\p{L}+\s+)?ли\s+(?:\p{L}+\s+)?отговаря(?:ш|ше|л)?|` +
		`отговаря(?:ш|ше)?\s+(?:ли\s+)?(?:ми\s+)?(?:само\s+)?от\s+(?:\p{L}+\s+){0,2}(?:знания|книг|библиотек|обучение)\p{L}*(?:\s+ми|\s+си)?(?:\s+ли|\s+или)|` +
		`отговаря(?:ш|ше)?\s+ли\s+(?:ми\s+)?от\s+(?:\p{L}+\s+){0,2}(?:знания|книг|библиотек|обучение)\p{L}*|` +
		`where\s+did\s+you\s+(?:get|find|learn|read)|how\s+do\s+you\s+know|what(?:'s|\s+is|\s+are)\s+(?:your|the)\s+sources?` +
		`)(?:[^\p{L}]|$)`)
	// whenceGeneral: the question is about her knowledge as a whole ("откъде черпиш знанията си",
	// "от собствени знания ли отговаряш").
	whenceGeneral = regexp.MustCompile(`(?i)черпиш|отговаря|знанията\s+си|толкова\s+много|изобщо|where\s+does\s+your\s+knowledge`)
	// claimsLibrary: an answer that says it is from the library ("В документите…", "Според книгите…").
	claimsLibrary = regexp.MustCompile(`(?i)(?:в|от)\s+(?:документите|книгите|библиотеката|файловете)|според\s+(?:книг|документ|библиотек)`)

	// The lines of the record this answer reads (tool_log.go writes them).
	whenceBooksLine  = regexp.MustCompile(`^search_documents "(.*)": (\d+) passages$`)
	whenceWebLine    = regexp.MustCompile(`^web_search "(.*)": results read`)
	whenceNoWebLine  = regexp.MustCompile(`^web_search "(.*)": nothing found$`)
	whencePageLine   = regexp.MustCompile(`^web_fetch (\S+): page read`)
	whenceMemoryLine = regexp.MustCompile(`^search_memories "(.*)": (\d+) memories$`)
	whenceFileLine   = regexp.MustCompile(`^(?:read_file|read_attachment) "(.*)": read$`)
)

// whenceMaxBooks bounds the books an answer names, whenceMaxPlaces the places of one of them.
const (
	whenceMaxBooks  = 5
	whenceMaxPlaces = 3
)

// whenceGeneralText opens the answer to a question about her knowledge as a whole.
const whenceGeneralText = "Отговарям от три места: книгите в библиотеката ти (търся в тях), интернет (когато търся там) и " +
	"обучението на модела — общите знания, с които съм направена; те може и да грешат.\n\n"

// whenceGeneralAloneText ends the answer to a question about her knowledge as a whole when the
// conversation has no answer before it to tell about: how to ask for each of the three places.
const whenceGeneralAloneText = "Ако искаш отговор от книгите ти, кажи „според книгите …“; от интернет — „потърси в интернет …“. " +
	"След всеки мой отговор „Откъде знаеш?“ ти казва откъде е бил."

// whenceNothingText is the answer when the last answer used no tool and no source.
const whenceNothingText = "За предишния отговор не съм търсила нищо — нито в книгите ти, нито в интернет. " +
	"Знам го от обучението си (общите знания на модела), затова може и да греши. " +
	"Ако искаш, ще го проверя в книгите или в интернет."

// whenceClosingText ends an answer that names sources.
const whenceClosingText = "Не мога да кажа кое изречение точно откъде е. Ако искаш, ще проверя нещо конкретно в книгите или в интернет."

// asksWhence tells whether the message asks where the last answer came from.
func asksWhence(message string) bool {
	m := strings.TrimSpace(message)
	return m != "" && utf8.RuneCountInString(m) <= whenceAskMaxRunes && whenceAsk.MatchString(m)
}

// whenceAnswer is the answer of the code to "откъде знаеш?", or "" for any other message. With no
// answer before it in the conversation only the question about her knowledge as a whole ("откъде
// черпиш знанията си?") is answered: as the first message of a conversation it went to the model,
// which said it was "обучена от Google" and could read the documents the person "shared" (live
// check of 2026-12-11) - the three places and how to ask for them are the code's to tell. A bare
// "откъде знаеш?" with nothing before it is about nothing the server keeps: the model answers.
//
// before is the answer from the library that stands before the last one, and question what the last one
// answered: "От коя книга е и от коя глава?" is answered from the passages read already, and "откъде
// знаеш?" after it was told that nothing was searched and she knew it from her training (2026-12-22).
func (a *Answers) whenceAnswer(ctx context.Context, userID uuid.UUID, message string, last *db.Message, before EarlierAnswer, question string) string {
	if !asksWhence(message) {
		return ""
	}
	general := whenceGeneral.MatchString(message)
	if last == nil {
		if !general {
			return ""
		}
		return whenceGeneralText + whenceGeneralAloneText
	}
	var b strings.Builder
	if general {
		b.WriteString(whenceGeneralText)
	}
	if len(ChunkIDsOf(*last)) == 0 && a.goesOnFromBooks(ctx, userID, last, before, question, a.bookNames(ctx, userID)) {
		if books := a.whencePassages(ctx, userID, before.ChunkIDs); len(books) > 0 {
			b.WriteString("За предишния отговор не съм търсила отново — говорех по това, което прочетох в книгите ти за отговора преди него.\n" +
				"• Откъсите бяха от: " + strings.Join(books, "; ") + ".\n\n" + whenceClosingText)
			return b.String()
		}
	}
	b.WriteString(a.whenceOf(ctx, userID, last))
	return b.String()
}

// whencePassages are the books of the passages, with their places.
func (a *Answers) whencePassages(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) []string {
	books, _, _ := a.whenceSourcesOf(ctx, userID, ids)
	return books
}

// ofTheBook: a question about the book just read - "От коя книга е и от коя глава?", "А какво още пише там?".
var ofTheBook = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:книг\p{L}*|глав[аи]\p{L}*|страниц\p{L}*|автор\p{L}*|откъс\p{L}*|пише|book|chapter|page|author)(?:[^\p{L}]|$)`)

// goesOnFromBooks tells whether an answer that looked nowhere goes on with the passages of the answer
// from the library before it: the question was about the book, or the answer names one of the books.
func (a *Answers) goesOnFromBooks(ctx context.Context, userID uuid.UUID, last *db.Message, before EarlierAnswer, question string, names retrieval.BookNames) bool {
	if a.DB == nil || before.Newest || len(before.ChunkIDs) == 0 || !last.ToolLog.Valid || strings.TrimSpace(last.ToolLog.String) != "" {
		return false
	}
	if ofTheBook.MatchString(question) || claimsLibrary.MatchString(last.Content) {
		return true
	}
	chunks, err := a.DB.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: before.ChunkIDs, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the passages of the answer before could not be read", "err", err)
		return false
	}
	said := strings.ToLower(last.Content)
	return slices.ContainsFunc(chunks, func(c db.GetDocumentChunksWithFileRow) bool {
		title, _, _ := strings.Cut(strings.ToLower(names.ForPerson(c.FileName)), " — ")
		return title != "" && strings.Contains(said, title)
	})
}

// questionBeforeLast is the message of the person that the last answer answered, "" for none. The
// history ends with the message of the turn.
func questionBeforeLast(history []openai.ChatCompletionMessage) string {
	answered := false
	for i := len(history) - 2; i >= 0; i-- {
		switch history[i].Role {
		case openai.ChatMessageRoleAssistant:
			answered = true
		case openai.ChatMessageRoleUser:
			if answered {
				return history[i].Content
			}
		}
	}
	return ""
}

// whenceOf tells where an answer came from, from its record and its sources.
func (a *Answers) whenceOf(ctx context.Context, userID uuid.UUID, last *db.Message) string {
	switch {
	case last.ToolLog.String == CodeAnswerLog:
		return "Предишния отговор го написа сървърът от записаните ти данни (сметки, напомняния, файлове, план) — без модел и без нищо измислено."
	case !last.ToolLog.Valid:
		return "За онзи отговор нямам запис какво съм ползвала — записът се пази за отговорите от 21.11 насам. " +
			"Ако искаш, ще проверя нещата в книгите или в интернет."
	}

	var lines []string
	searchedBooks := false
	for _, line := range strings.Split(last.ToolLog.String, ToolLogSeparator) {
		line = strings.TrimSpace(line)
		if m := whenceBooksLine.FindStringSubmatch(line); m != nil {
			searchedBooks = true
			if n, _ := strconv.Atoi(m[2]); n == 0 {
				lines = append(lines, fmt.Sprintf("Търсих в книгите ти „%s“ — не намерих нищо.", m[1]))
			} else {
				lines = append(lines, fmt.Sprintf("Търсих в книгите ти „%s“ (%d откъса).", m[1], n))
			}
		} else if m := whenceWebLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("Търсих в интернет „%s“.", m[1]))
		} else if m := whenceNoWebLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("Търсих в интернет „%s“ — не намерих нищо.", m[1]))
		} else if m := whencePageLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("Прочетох страницата %s.", m[1]))
		} else if m := whenceMemoryLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("Потърсих в спомените си за теб „%s“ (%s).", m[1], m[2]))
		} else if m := whenceFileLine.FindStringSubmatch(line); m != nil {
			lines = append(lines, fmt.Sprintf("Прочетох файла „%s“.", m[1]))
		}
	}

	passageBooks, summaryBooks, memories := a.whenceSources(ctx, userID, last)
	if len(passageBooks) > 0 {
		lines = append(lines, "Откъсите бяха от: "+strings.Join(passageBooks, "; ")+".")
	}
	if len(summaryBooks) > 0 {
		lines = append(lines, "Сървърът ми даде сам и обобщения от: "+strings.Join(summaryBooks, "; ")+" (без да съм търсила).")
	}
	if memories > 0 {
		lines = append(lines, fmt.Sprintf("Ползвах и спомени за теб (%d).", memories))
	}

	if len(lines) == 0 {
		text := whenceNothingText
		if claimsLibrary.MatchString(last.Content) {
			text += " Затова думите в отговора ми, че е „от документите/книгите“, бяха грешни — извинявай."
		}
		return text
	}
	var b strings.Builder
	b.WriteString("За предишния отговор:\n")
	for _, l := range lines {
		b.WriteString("• " + l + "\n")
	}
	if !searchedBooks && len(passageBooks) == 0 && claimsLibrary.MatchString(last.Content) {
		b.WriteString("В книгите ти не съм търсила, така че „от документите/книгите“ в отговора ми беше грешно — извинявай.\n")
	}
	b.WriteString("\n" + whenceClosingText)
	return b.String()
}

// whenceSources are the books of the passages an answer rested on, the books of the summaries the
// server put into its prompt, and how many memories it had, from the stored sources. A source that
// is no passage of a book that is still there and no memory is not counted. A book of passages is
// told with the chapters and the pages they are on, when it has them (P181).
func (a *Answers) whenceSources(ctx context.Context, userID uuid.UUID, last *db.Message) (passageBooks, summaryBooks []string, memories int) {
	return a.whenceSourcesOf(ctx, userID, ChunkIDsOf(*last))
}

// whenceSourcesOf tells from which books the sources of an answer are, those that gave passages apart from
// those that gave summaries, and how many memories were among them.
func (a *Answers) whenceSourcesOf(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (passageBooks, summaryBooks []string, memories int) {
	if len(ids) == 0 || a.DB == nil {
		return nil, nil, 0
	}
	chunks, err := a.DB.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: ids, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the sources of the last answer could not be read", "err", err)
		return nil, nil, 0
	}
	byID := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	names := a.bookNames(ctx, userID)
	seenPassage, seenSummary := map[string]bool{}, map[string]bool{}
	places := map[string][]ingest.Place{}
	var rest []uuid.UUID
	for _, id := range ids { // in the order the answer ranked them
		c, ok := byID[id]
		if !ok {
			rest = append(rest, id)
			continue
		}
		name := names.ForPerson(c.FileName)
		if c.ChunkType == "concept_summary" {
			if !seenSummary[name] && len(summaryBooks) < whenceMaxBooks {
				seenSummary[name] = true
				summaryBooks = append(summaryBooks, name)
			}
			continue
		}
		where := ingest.PlaceOf(c.Metadata)
		where.Kind = "" // only where it is written is told
		if where != (ingest.Place{}) && len(places[name]) < whenceMaxPlaces && !slices.Contains(places[name], where) {
			places[name] = append(places[name], where)
		}
		if !seenPassage[name] && len(passageBooks) < whenceMaxBooks {
			seenPassage[name] = true
			passageBooks = append(passageBooks, name)
		}
	}
	// A book that gave passages is not named again among the summaries.
	kept := summaryBooks[:0]
	for _, name := range summaryBooks {
		if !seenPassage[name] {
			kept = append(kept, name)
		}
	}
	summaryBooks = kept
	for i, name := range passageBooks {
		if len(places[name]) > 0 {
			passageBooks[i] = name + " (" + PlacesText(places[name]) + ")"
		}
	}
	if len(rest) > 0 {
		mems, err := a.DB.Queries.GetMemoryVectors(ctx, db.GetMemoryVectorsParams{UserID: userID, Ids: rest})
		if err != nil {
			slog.WarnContext(ctx, "the memories of the last answer could not be read", "err", err)
		}
		memories = len(mems)
	}
	return passageBooks, summaryBooks, memories
}

// PlacesText are the places of one book: a chapter is named once, with all its pages.
func PlacesText(places []ingest.Place) string {
	var chapters []string
	pages := map[string][]string{}
	for _, p := range places {
		if !slices.Contains(chapters, p.Chapter) {
			chapters = append(chapters, p.Chapter)
		}
		if page := (ingest.Place{Page: p.Page, PageTo: p.PageTo}).String(); page != "" {
			pages[p.Chapter] = append(pages[p.Chapter], strings.TrimPrefix(page, "стр. "))
		}
	}
	for i, c := range chapters {
		var parts []string
		if c != "" {
			parts = append(parts, c)
		}
		if len(pages[c]) > 0 {
			parts = append(parts, "стр. "+strings.Join(pages[c], ", "))
		}
		chapters[i] = strings.Join(parts, ", ")
	}
	return strings.Join(chapters, "; ")
}
