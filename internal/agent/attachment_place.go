package agent

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/places"
	"go-monolith/internal/attachments"
	"go-monolith/internal/textutil"
)

// A message that names a place of an attached file gets that place read by the code (P176, 2026-12-22),
// as the page and the file of the folder are (given_calls.go). read_attachment was forced only for a
// message with a word for the file itself ("кода", "закачения файл"), and it was the model that asked:
// for a function it searched for the name, got the one line with its header, and told what a function
// with such a name usually does. "А save_report къде записва?" had no word for the file: the answer
// named a file and a line that are not there ("report.txt", "ред 212"); it had come out right before
// only because the word "записва" sent the turn back as a false report of a write.
//
// Read are the lines around the definition of the name, or around its first use when it is not defined
// there or the question is where it is used, with the list of all the lines that have it.

const (
	// maxGivenPlaces: "каква е разликата между load_items и load_prices?".
	maxGivenPlaces = 2
	// placeLines are read around a name: from placeBefore lines above its definition (the comment, the
	// decorator), or from useBefore lines above its first use, which is inside something.
	placeLines, placeBefore, useBefore = 60, 3, 20
	// maxPlainWordLines: a plain word on more lines of the file than that names no place in it.
	maxPlainWordLines = 12
	// minPlainWord: "vip", not "id".
	minPlainWord = 3
)

var (
	// latinWord is a word of a program: "normalize_price", "parseDate", "vip".
	latinWord = regexp.MustCompile("`?" + `[A-Za-z_][A-Za-z0-9_]*` + "`?" + `(?:\(\)?)?`)
	// codeShape: a name nobody writes for an ordinary word - with an underscore inside, a capital after a
	// small letter, a number at the end, a bracket after it, or in backticks.
	codeShape = regexp.MustCompile(`[A-Za-z0-9]_+[A-Za-z0-9]|^_+[a-z]|[a-z][A-Z]|[A-Za-z]\d+$|\($|\)$|^` + "`")
	// usesAsk: "къде се вика save_report?" is about the uses of a name: read around its definition, the model
	// told where the function is (3 of 3).
	usesAsk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:къде|откъде|кой|коя|кое|кои|where|who|what)\s+(?:[\p{L}\p{N}_]+\s+){0,2}?(?:вика|викат|извиква|извикват|използва|използват|ползва|ползват|called|used|calls|uses)(?:\P{L}|$)`)

	// oneThingAsk: "провери колко дни отпуск имам" looks for one thing, "провери договора" for none.
	oneThingAsk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:колко|кога|къде|кой|коя|кое|кои|кого|дали|има\s+ли|how\s+(?:much|many|long)|when|where|who|whether)(?:\P{L}|$)`)

	// opinionAsk: what she thinks of all of it, with no word of wholeFileWords.
	opinionAsk = regexp.MustCompile(`(?i)(?:^|\P{L})(?:как\s+(?:ти\s+)?се\s+(?:струва|вижда|стори)|как\s+(?:го|я|ги)\s+(?:намираш|виждаш)|харесва(?:т)?\s+ли\s+ти|how\s+do\s+you\s+(?:like|find))(?:\P{L}|$)`)

	cyrillicLetter = regexp.MustCompile(`\p{Cyrillic}`)
	// generalWords are about programs, not in one.
	generalWords = regexp.MustCompile(`(?i)^(?:code|file|files|script|program|api|url|html|css|json|csv|xml|yaml|yml|txt|pdf|bug|bugs|error|import|print|return|true|false|none|null|nil|int|str|string|float|bool|list|dict|the|and|for|not|def|func|class|self|this|lili)$`)
)

// placeName is a name in a message that may stand in an attached file. A plain word ("vip") is weaker
// than a name with the shape of code.
type placeName struct {
	word  string
	plain bool
}

// placeNames are the names in a message, in its order; attached are the names of the files, which are no
// place in them.
func placeNames(message string, attached []string) []placeName {
	message = strings.TrimSpace(withoutClosingNote(message))
	if message == "" || utf8.RuneCountInString(message) > attachmentAskMaxRunes || asks.ToWrite(message) ||
		len(linksOf(message)) > 0 || asksToAnalyseByTheBooks(message, attached) {
		return nil
	}
	rest := strings.ToLower(message)
	for _, name := range attached {
		if i := strings.Index(rest, strings.ToLower(name)); name != "" && i >= 0 && len(rest) == len(message) {
			message = message[:i] + strings.Repeat(" ", len(name)) + message[i+len(name):]
			rest = strings.ToLower(message)
		}
	}
	// In an English message every word is a Latin one; the books and the news have words of their own.
	plainToo := cyrillicLetter.MatchString(message) && !asksByTheBooks(message) && !asksForPassage(message) && !asksForNews(message)
	var out []placeName
	for _, at := range latinWord.FindAllStringIndex(message, -1) {
		written := message[at[0]:at[1]]
		// "report.json", "go.dev", "2x": a part of something else.
		if at[1] < len(message) && message[at[1]] == '.' && at[1]+1 < len(message) && isASCIILetter(message[at[1]+1]) ||
			at[0] > 0 && (message[at[0]-1] == '.' || message[at[0]-1] >= '0' && message[at[0]-1] <= '9') {
			continue
		}
		word := strings.Trim(written, "`()")
		plain := !codeShape.MatchString(written)
		if plain && (!plainToo || len(word) < minPlainWord || generalWords.MatchString(word) || namesALanguage(word)) {
			continue
		}
		if word == "" || slices.ContainsFunc(out, func(p placeName) bool { return p.word == word }) {
			continue
		}
		out = append(out, placeName{word: word, plain: plain})
	}
	return out
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// place is where a name stands in a file: the line of its definition and of its first use, 0 for none,
// and on how many lines it is.
type place struct{ definition, use, lines int }

// from is the line to read from: a question about the uses of a name starts with a use.
func (p place) from(uses bool) int {
	if p.definition > 0 && (!uses || p.use == 0) {
		return max(1, p.definition-placeBefore)
	}
	return max(1, p.use-useBefore)
}

// placeIn looks for a name in an attached file: how many lines have it, where it is defined and where it is
// first used; a plain word is also looked for inside longer names.
func placeIn(f attachments.File, name placeName) place {
	quoted := regexp.QuoteMeta(name.word)
	whole, letters := regexp.MustCompile(`(?:^|[^A-Za-z0-9_])`+quoted+`(?:[^A-Za-z0-9_]|$)`), quoted
	if name.plain {
		// "vip" is in "is_vip" and "VIP_DISCOUNT", not in "vipers".
		whole, letters = regexp.MustCompile(`(?i)(?:^|[^A-Za-z])`+quoted+`(?:[^A-Za-z]|$)`), `(?i:\w*`+quoted+`\w*)`
	}
	definition := regexp.MustCompile(`^\s*(?:(?:export|default|public|private|protected|static|async|pub|create|CREATE)\s+)*` +
		`(?:(?:def|func|function|fn|class|type|struct|interface|enum|const|let|var|sub|procedure|table|TABLE|view|VIEW)\s+(?:\([^)]*\)\s*)?` + letters + `\b|` + letters + `\s*(?::=|=[^=]))`)
	var p place
	for i, line := range attachments.SplitLines(f.Content) {
		if !whole.MatchString(line) {
			continue
		}
		p.lines++
		switch {
		case definition.MatchString(line):
			if p.definition == 0 {
				p.definition = i + 1
			}
		case p.use == 0:
			p.use = i + 1
		}
	}
	return p
}

// placeCalls are the readings of the places of the attached files a message names, nil when it names
// none. Only the files the prompt does not show (hidden) are read; uses: he asks where they are used.
func placeCalls(names []placeName, uses bool, files []attachments.File, hidden []string) []openai.ToolCall {
	var calls []openai.ToolCall
	places := 0
	for _, name := range names {
		best, at, shown := "", place{}, false
		for _, f := range files {
			p := placeIn(f, name)
			if p.lines == 0 || name.plain && p.lines > maxPlainWordLines {
				continue
			}
			if !slices.Contains(hidden, f.Name) {
				shown = shown || p.definition > 0
				continue
			}
			if best == "" || p.definition > 0 && at.definition == 0 {
				best, at = f.Name, p
			}
		}
		if best == "" || shown {
			continue
		}
		if places++; places > maxGivenPlaces {
			break
		}
		if at.lines > 1 || uses {
			calls = append(calls, givenCall(len(calls), readAttachmentTool, map[string]interface{}{"name": best, "find": name.word}))
		}
		calls = append(calls, givenCall(len(calls), readAttachmentTool, map[string]interface{}{"name": best, "start_line": at.from(uses), "max_lines": placeLines}))
	}
	return calls
}

// attachmentPlaceCalls are the calls of placeCalls for a message of a conversation with attached files.
func (o *Orchestrator) attachmentPlaceCalls(ctx context.Context, userID uuid.UUID, session, message string, hidden, attached []string) []openai.ToolCall {
	if o.attachments == nil || len(hidden) == 0 {
		return nil
	}
	names := placeNames(message, attached)
	if len(names) == 0 {
		return nil
	}
	files, err := o.attachments.Files(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "the attached files could not be read for a name in the message; the turn reads them with the tool", "err", err)
		return nil
	}
	return placeCalls(names, usesAsk.MatchString(message), files, hidden)
}

// attachmentQuestionCall reads the parts of a long attached document nearest to a question about it, nil for
// any other message. Forced to read, the model took the first lines: of a contract of 95 articles "Колко
// дни отпуск имам?" was answered with "не е посочено", and the days were in article 90 (P180, 2026-12-23).
// A question about the end gets the last lines, about the start the first, and one about a chapter the
// chapter (P190). A question about all of the file is read otherwise, and so is a program: there the model
// asks for the lines itself, as measured (P176).
func (o *Orchestrator) attachmentQuestionCall(ctx context.Context, userID uuid.UUID, session, message string, hidden, attached []string) []openai.ToolCall {
	kind, chapter, byChapter := places.ChapterAsked(withoutClosingNote(message))
	if o.attachments == nil || !byChapter && asksAboutWholeFile(message, hidden) || asksToAnalyseByTheBooks(message, attached) {
		return nil
	}
	files, err := o.attachments.Files(ctx, userID, session)
	if err != nil {
		slog.WarnContext(ctx, "the attached files could not be read for the question; the turn reads them with the tool", "err", err)
		return nil
	}
	file, ok := analysisFile(files, message)
	if !ok || !slices.Contains(hidden, file.Name) || !isDocument(file.Name) {
		return nil
	}
	question := strings.Join(strings.Fields(cutNameIn(strings.TrimSpace(withoutClosingNote(message)), file.Name)), " ")
	args := map[string]interface{}{"name": file.Name}
	if asks.ToWrite(question) || utf8.RuneCountInString(question) > attachmentAskMaxRunes {
		return nil
	}
	if byChapter {
		if calls := chapterCalls(file, kind, chapter); calls != nil {
			return calls
		}
	}
	switch {
	case asksOfWholeText(question):
		// "Провери договора за грешки", "Как ти се струва?": no part is nearest to that.
		return nil
	case asks.ForTheEnd(question):
		args["start_line"] = max(1, len(attachments.SplitLines(file.Content))-endOfFileLines+1)
	case asks.ForTheStart(question):
		args["start_line"] = 1
	case len(places.Words(question)) > 0:
		args[questionArg] = textutil.Fit(question, maxFindRunes)
	default:
		return nil
	}
	return []openai.ToolCall{givenCall(0, readAttachmentTool, args)}
}

// chapterReadings is how many readings of read_attachment a chapter gets at most, as many as wholeFileTurnTokens
// counts on.
const chapterReadings = 2

// chapterCalls read a chapter of an attached document, nil when it has no heading with that number.
func chapterCalls(file attachments.File, kind string, n int) []openai.ToolCall {
	from, to, ok := places.Chapter(attachments.SplitLines(file.Content), kind, n)
	if !ok {
		return nil
	}
	var calls []openai.ToolCall
	for from > 0 && from <= to && len(calls) < chapterReadings {
		calls = append(calls, givenCall(len(calls), readAttachmentTool, map[string]interface{}{"name": file.Name, "start_line": from, "max_lines": to - from + 1}))
		from = attachments.Read(file, from, to-from+1).NextStartLine
	}
	return calls
}
