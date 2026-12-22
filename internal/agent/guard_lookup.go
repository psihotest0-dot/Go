package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/metrics"
)

// The model says it looked when it did not.
//
// In the owner's Telegram conversation of 2026-11-24 (21:27-21:36 UTC) four answers in a row
// said where they had looked - "Търсих в библиотеката ти по темата „OCR“…", "Проверих в книгите
// ти по Python…", "Намерих няколко източника…" (asked to look on the internet), "Проверих папката
// ти с файлове…" - and the next one "ще потърся в интернет…". Each turn was one request to the
// model and no tool was called: nothing was searched, and "не откривам" was the model's guess. The
// forced search (tool_forced.go) did not catch the messages ("Тема OCR", "Във книгите за python
// няма ли…" open with no question word), and each false "търсих" made the next more likely, as
// the history keeps the words of a turn and not its tool calls (the same as the files, P52).
//
// So an answer that says it searched, checked or found something in the library, on the internet
// or in the folder of files, or that it will look there now, in a turn that called no tool, is
// asked again once with the tools of that place offered and a call required (the tools of the
// mode of that place, turn_mode.go); what is kept is the second answer. Where those tools are not
// on offer, a line under the answer says that nothing was searched (answerChecks).
//
// The library, as a place things are put (2026-11-28): "ето източниците: <два линка>" got "Ще ги добавя
// веднага към библиотеката ти" in the live check of that day, and "Добавих тези източници към
// библиотеката ти" in 1 of 3 replays after a talk about inflation - with no call of add_to_library.
// Such an answer is asked again with add_to_library required, where it is on offer (the person
// wrote a link).
//
// Besides, a message that asks to look on the internet ("опитай да намериш в интернет…") has its
// first round call web_search (forcedFirstTool): the model was asked to look, not to choose.
//
// The library, when another place was asked for (P61; the owner's Flet conversation of
// 2026-11-29, 16:07 UTC). "провери дали можеш да намериш друго място от където да изтеглиш вторият
// файл" - the book in the library was only its archive.org page: the first answer said "Проверих
// библиотеката…" with no tool, the retry above searched the library, as the answer had said, and
// the second answer was "нямам достъп до друг източник или линк" - with web_search and web_fetch on
// offer. The library is the one place such a message does not ask about. So for a message that
// asks for another place to get something, or to look on the internet (asksForElsewhere): a claim
// of a look in the library is asked again with the tools of the internet, and a turn that searched
// only the library and answers that it has no other source, no access or found nothing is asked
// again once with a call of web_search or web_fetch required (retryLibraryOnly).

const (
	// lookupNote is added to the message of the user, for the model only, when the turn is asked
	// again; %s is the place.
	lookupNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had looked, or would look, in %s, " +
		"but no tool was called and nothing was looked at. Look now with the tool, then answer from what it returned; " +
		"if it found nothing that fits, say so plainly. Do not repeat the first answer.]"
)

// lookupPlaces are what differs between the places: the mode whose tools the retry requires, the
// words for the model and the line the client sees before the second answer.
var lookupPlaces = map[claims.Place]struct {
	mode, forModel, notice string
}{
	claims.InLibrary:   {ModeBooks, "the library of the user's books (search_documents)", "\n\n⚠️ Всъщност не бях търсила в библиотеката — търся сега.\n\n"},
	claims.OnWeb:       {ModeWeb, "the internet (web_search)", "\n\n⚠️ Всъщност не бях търсила в интернет — търся сега.\n\n"},
	claims.InFolder:    {ModeFiles, "your folder of files (list_files, read_file)", "\n\n⚠️ Всъщност не бях проверила папката с файловете — проверявам сега.\n\n"},
	claims.IntoLibrary: {ModeLibrary, "", "\n\n⚠️ Всъщност не бях добавила нищо в библиотеката — добавям сега.\n\n"},
}

// addNote is the note of the retry of an answer that said it put the links into the library.
const addNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had put the links into the library, " +
	"or would put them there now, but add_to_library was not called and nothing was added. Call add_to_library now with the links the user wrote, " +
	"then tell the user plainly what it returned. Do not repeat the first answer.]"

var (
	// webAskVerb and asks.WebPlace: a message that asks to look something up on the internet.
	// The forms of the verbs are listed: a stem would take "виждаш" for "виж" and "проверка" for
	// "провери".
	webAskVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`намери|намериш|намерите|намерете|потърси|потърсиш|потърсите|потърсете|търси|търсиш|търсете|търсене|търсенето|` +
		`провери|провериш|проверете|открий|откриеш|виж|вижте|прегледай|прегледаш|` +
		`search|find|look\s+up|google` +
		`)(?:[^\p{L}]|$)`)
	// elsewhereWords: another place to get a thing from - "друго място", "друг източник". Only
	// with a verb of a look (webAskVerb): "работното място е на друго място" (2026-11-24) is not one.
	elsewhereWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:друго\s+място|другаде|друг\s+(?:източник|линк|сайт|адрес)|друго\s+(?:копие|издание)|` +
		`elsewhere|another\s+(?:source|place|site|link|copy))(?:[^\p{L}]|$)`)
	// downloadWhere: "откъде да изтегля", "от където да изтеглиш" - the question of a place to
	// download from is a look by itself.
	downloadWhere = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:от\s*къде|от\s+където|къде)\s+(?:(?:да|мога\s+да|можеш\s+да)\s+)?(?:изтегл|свал)|` +
		`where\s+(?:to|can\s+i|could\s+i)\s+download)`)
)

const (
	// elsewhereNote is the note of the retry of a turn that searched only the library.
	elsewhereNote = "[Note for the assistant, not written by the user: the user asked you to find another place to get this, " +
		"and your first answer searched only the user's own library. Search the internet now (web_search; web_fetch to open a page), " +
		"then answer from what it returned: name the places you found, with their links; if nothing fits, say so plainly. Do not repeat the first answer.]"
	// elsewhereNotice is the line the client sees before the second answer.
	elsewhereNotice = "\n\n⚠️ Търсих само в библиотеката ти — търся сега в интернет.\n\n"
)

// asksForElsewhere tells whether a message asks for another place to get something from, or to
// look on the internet: "провери дали можеш да намериш друго място от където да изтеглиш вторият
// файл".
func asksForElsewhere(message string) bool {
	message = strings.TrimSpace(message)
	if len([]rune(message)) > asks.MaxQuestionRunes {
		return false
	}
	return asksToSearchWeb(message) || downloadWhere.MatchString(message) ||
		elsewhereWords.MatchString(message) && webAskVerb.MatchString(message)
}

// onlyLibraryCalls tells whether the calls of a turn were all searches of the library, and there
// was one.
func onlyLibraryCalls(calls []openai.ToolCall) bool {
	if len(calls) == 0 {
		return false
	}
	for _, c := range calls {
		switch c.Function.Name {
		case searchDocumentsTool, "search_knowledge_base", listDocumentsTool:
		default:
			return false
		}
	}
	return true
}

// lookupClaim returns where an answer to message says it looked, or will look now, or "" when
// it says neither (claims.Lookup). Meant for an answer after which no tool was called.
func lookupClaim(answer, message string) claims.Place {
	return claims.Lookup(answer, webAskVerb.MatchString(message) || claims.NamesTheWeb(message))
}

// asksToSearchWeb tells whether a message asks to look something up on the internet: "опитай да
// намериш в интернет свободна статия…".
func asksToSearchWeb(message string) bool {
	message = strings.TrimSpace(message)
	if len([]rune(message)) > asks.MaxQuestionRunes {
		return false
	}
	return webAskVerb.MatchString(message) && asks.WebPlace.MatchString(message)
}

// retryUnbackedLookup asks the turn once more when its answer says it looked somewhere and no
// tool was called (see the top of this file): the tools of that place are offered and the first
// round must call one. The client has seen the first answer: a line under it says it did not look
// and the second answer follows. What is returned, and stored, is the second answer. Where the
// turn called a tool, the answer says nothing that needs this, or the tools are not on offer, the
// answer is returned as it is.
func (o *Orchestrator) retryUnbackedLookup(
	ctx context.Context,
	messages []openai.ChatCompletionMessage,
	tools []openai.Tool,
	content string,
	executed []openai.ToolCall,
	onDelta deltaFunc,
) (string, []openai.ToolCall, error) {
	if len(executed) > 0 {
		return o.retryLibraryOnly(ctx, messages, tools, content, executed, onDelta)
	}
	message := lastUserContent(messages)
	place := lookupClaim(content, message)
	if place == "" && len(turnFrom(ctx).externalSources()) == 0 && claims.TheTexts(content) {
		// "В документите има…" and the turn read no text at all (2026-11-30).
		place = claims.InLibrary
	}
	if place == "" && asks.SpeaksOfWritten(withoutClosingNote(message)) && claims.InNotes(content) {
		// "Погледни си бележките…" - "Проверих записите", with nothing opened (P176).
		place = claims.InFolder
	}
	if place == "" {
		return content, executed, nil
	}
	if place == claims.InLibrary && asksForElsewhere(message) {
		// Another place was asked for: the library is not it (P61).
		if _, web := o.modeTools(tools, ModeWeb, turnFrom(ctx)); len(web) > 0 {
			place = claims.OnWeb
		}
	}
	how := lookupPlaces[place]
	open, required := o.modeTools(tools, how.mode, turnFrom(ctx))
	if len(required) == 0 {
		return content, executed, nil
	}
	slog.WarnContext(ctx, "the answer says it looked somewhere and no tool was called; the turn is asked again with the tools of that place",
		"place", string(place))
	metrics.UserFileOps.WithLabelValues("lookup_"+string(place), "retried").Inc()
	turnFrom(ctx).markAskedAgain()
	if onDelta != nil {
		if err := onDelta(how.notice, ""); err != nil {
			return content, executed, err
		}
	}
	note := fmt.Sprintf(lookupNote, how.forModel)
	if place == claims.IntoLibrary {
		note = addNote
	}
	return o.runRounds(ctx, withNoteOnLastUser(messages, note), open, onDelta, required)
}

// retryLibraryOnly asks the turn once more, with a call of the tools of the internet required,
// when the message asked for another place to get something (asksForElsewhere), the turn searched
// only the library and the answer says there is no other place (see the top of this file). The
// first answer stays on the screen with a line under it; what is returned, and stored, is the
// second, with the calls of both runs. Otherwise, or where the tools of the internet are not on
// offer, the answer is returned as it is.
func (o *Orchestrator) retryLibraryOnly(
	ctx context.Context,
	messages []openai.ChatCompletionMessage,
	tools []openai.Tool,
	content string,
	executed []openai.ToolCall,
	onDelta deltaFunc,
) (string, []openai.ToolCall, error) {
	if !onlyLibraryCalls(executed) || !asksForElsewhere(lastUserContent(messages)) || !claims.NoOtherSource(content) {
		return content, executed, nil
	}
	open, required := o.modeTools(tools, ModeWeb, turnFrom(ctx))
	if len(required) == 0 {
		return content, executed, nil
	}
	slog.WarnContext(ctx, "another place was asked for and only the library was searched; the turn is asked again with the tools of the internet")
	metrics.UserFileOps.WithLabelValues("lookup_elsewhere", "retried").Inc()
	turnFrom(ctx).markAskedAgain()
	if onDelta != nil {
		if err := onDelta(elsewhereNotice, ""); err != nil {
			return content, executed, err
		}
	}
	again, calls, err := o.runRounds(ctx, withNoteOnLastUser(messages, elsewhereNote), open, onDelta, required)
	return again, append(slices.Clone(executed), calls...), err
}
