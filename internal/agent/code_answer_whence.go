package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/internal/textutil"
)

// "Откъде знаеш?" after an answer (P122). The model answered it from its own words: on 2026-11-15
// "паметта ми е като библиотека, която преглеждам" for a fact it had from its training, and on
// 2026-11-30 an answer that began "В документите в библиотеката ти има…" had searched nothing. The
// server keeps what the tools of every answer did (messages.tool_log, tool_log.go) and its sources
// (messages.source_chunk_ids), so the code tells where the answer came from: the books it searched
// and the ones the passages were from, the internet, the files, the memories - or that nothing was
// searched and the answer is the model's own knowledge. The rule of the prompt on the same question
// stays (P48): only a measurement could show it may go.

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
		`where\s+did\s+you\s+(?:get|find|learn|read)|how\s+do\s+you\s+know|what(?:'s|\s+is|\s+are)\s+(?:your|the)\s+sources?` +
		`)(?:[^\p{L}]|$)`)
	// whenceGeneral: the question is about her knowledge as a whole ("откъде черпиш знанията си").
	whenceGeneral = regexp.MustCompile(`(?i)черпиш|знанията\s+си|толкова\s+много|изобщо|where\s+does\s+your\s+knowledge`)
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

// whenceMaxBooks bounds the books an answer names.
const whenceMaxBooks = 5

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
	m := strings.TrimSpace(withoutClosingNote(message))
	return m != "" && utf8.RuneCountInString(m) <= whenceAskMaxRunes && whenceAsk.MatchString(m)
}

// lastAnswerOf is the newest answer of the conversation before the message (dbMsgs come newest
// first, the message of this turn first): not a message the server wrote on its own (a reminder, a
// report), which no question is about. nil when the conversation has none.
func lastAnswerOf(dbMsgs []db.Message) *db.Message {
	for i := range dbMsgs {
		m := &dbMsgs[i]
		if m.Role == "assistant" && !isServerNotice(m.ToolLog.String) {
			return m
		}
	}
	return nil
}

// whenceAnswer is the answer of the code to "откъде знаеш?", or "" for any other message. With no
// answer before it in the conversation only the question about her knowledge as a whole ("откъде
// черпиш знанията си?") is answered: as the first message of a conversation it went to the model,
// which said it was "обучена от Google" and could read the documents the person "shared" (live
// check of 2026-12-11) - the three places and how to ask for them are the code's to tell. A bare
// "откъде знаеш?" with nothing before it is about nothing the server keeps: the model answers.
func (o *Orchestrator) whenceAnswer(ctx context.Context, userID uuid.UUID, message string, last *db.Message) string {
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
	b.WriteString(o.whenceOf(ctx, userID, last))
	return b.String()
}

// whenceOf tells where an answer came from, from its record and its sources.
func (o *Orchestrator) whenceOf(ctx context.Context, userID uuid.UUID, last *db.Message) string {
	switch {
	case last.ToolLog.String == codeAnswerLog:
		return "Предишния отговор го написа сървърът от записаните ти данни (сметки, напомняния, файлове, план) — без модел и без нищо измислено."
	case !last.ToolLog.Valid:
		return "За онзи отговор нямам запис какво съм ползвала — записът се пази за отговорите от 21.11 насам. " +
			"Ако искаш, ще проверя нещата в книгите или в интернет."
	}

	var lines []string
	searchedBooks := false
	for _, line := range strings.Split(last.ToolLog.String, toolLogSeparator) {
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

	passageBooks, summaryBooks, memories := o.whenceSources(ctx, userID, last)
	if len(passageBooks) > 0 {
		lines = append(lines, "Откъсите бяха от: "+strings.Join(passageBooks, ", ")+".")
	}
	if len(summaryBooks) > 0 {
		lines = append(lines, "Сървърът ми даде сам и обобщения от: "+strings.Join(summaryBooks, ", ")+" (без да съм търсила).")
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
// is no passage of a book that is still there and no memory is not counted.
func (o *Orchestrator) whenceSources(ctx context.Context, userID uuid.UUID, last *db.Message) (passageBooks, summaryBooks []string, memories int) {
	ids := chunkIDsOf(*last)
	if len(ids) == 0 || o.db == nil {
		return nil, nil, 0
	}
	chunks, err := o.db.Queries.GetDocumentChunksWithFile(ctx, db.GetDocumentChunksWithFileParams{ChunkIds: ids, UserID: userID})
	if err != nil {
		slog.WarnContext(ctx, "the sources of the last answer could not be read", "err", err)
		return nil, nil, 0
	}
	byID := make(map[uuid.UUID]db.GetDocumentChunksWithFileRow, len(chunks))
	for _, c := range chunks {
		byID[c.ID] = c
	}
	seenPassage, seenSummary := map[string]bool{}, map[string]bool{}
	var rest []uuid.UUID
	for _, id := range ids { // in the order the answer ranked them
		c, ok := byID[id]
		if !ok {
			rest = append(rest, id)
			continue
		}
		name := textutil.BookTitle(c.FileName)
		if c.ChunkType == "concept_summary" {
			if !seenSummary[name] && len(summaryBooks) < whenceMaxBooks {
				seenSummary[name] = true
				summaryBooks = append(summaryBooks, name)
			}
		} else if !seenPassage[name] && len(passageBooks) < whenceMaxBooks {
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
	if len(rest) > 0 {
		mems, err := o.db.Queries.GetMemoryVectors(ctx, db.GetMemoryVectorsParams{UserID: userID, Ids: rest})
		if err != nil {
			slog.WarnContext(ctx, "the memories of the last answer could not be read", "err", err)
		}
		memories = len(mems)
	}
	return passageBooks, summaryBooks, memories
}
