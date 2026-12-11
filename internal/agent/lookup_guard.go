package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/metrics"
)

// The model says it looked when it did not.
//
// In the owner's Telegram conversation of 2026-11-24 (21:27-21:36 UTC) four answers in a row
// said where they had looked - "Търсих в библиотеката ти по темата „OCR“…", "Проверих в книгите
// ти по Python…", "Намерих няколко източника…" (asked to look on the internet), "Проверих папката
// ти с файлове…" - and the next one "ще потърся в интернет…". Each turn was one request to the
// model and no tool was called: nothing was searched, and "не откривам" was the model's guess. The
// forced search (forced_tool.go) did not catch the messages ("Тема OCR", "Във книгите за python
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

// lookupPlace is where an answer says it looked: one of the lookup* constants, "" for nowhere.
type lookupPlace string

const (
	lookupLibrary lookupPlace = "library" // the books: search_documents, list_documents
	lookupWeb     lookupPlace = "web"     // the internet: web_search, web_fetch
	lookupFolder  lookupPlace = "folder"  // Lili's folder of files: the group of the files
	lookupAdd     lookupPlace = "add"     // into the library: add_to_library
)

const (
	// lookupNote is added to the message of the user, for the model only, when the turn is asked
	// again; %s is the place.
	lookupNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had looked, or would look, in %s, " +
		"but no tool was called and nothing was looked at. Look now with the tool, then answer from what it returned; " +
		"if it found nothing that fits, say so plainly. Do not repeat the first answer.]"

	// lookupCorrection goes under an answer that says it looked when no tool was called and the
	// turn could not be asked again (the tools of that place are not on offer).
	lookupCorrection = "⚠️ Поправка: в този отговор не съм търсила никъде — не е извикан нито един инструмент; написаното е от общите ми знания."

	// maxLookupClaimRunes: the claim opens the answer ("Търсих в…", "Намерих няколко източника…"
	// in all five real answers); a word deep in a long answer is more likely about something else.
	maxLookupClaimRunes = 800
)

// lookupPlaces are what differs between the places: the mode whose tools the retry requires, the
// words for the model and the line the client sees before the second answer.
var lookupPlaces = map[lookupPlace]struct {
	mode, forModel, notice string
}{
	lookupLibrary: {ModeBooks, "the library of the user's books (search_documents)", "\n\n⚠️ Всъщност не бях търсила в библиотеката — търся сега.\n\n"},
	lookupWeb:     {ModeWeb, "the internet (web_search)", "\n\n⚠️ Всъщност не бях търсила в интернет — търся сега.\n\n"},
	lookupFolder:  {ModeFiles, "your folder of files (list_files, read_file)", "\n\n⚠️ Всъщност не бях проверила папката с файловете — проверявам сега.\n\n"},
	lookupAdd:     {ModeLibrary, "", "\n\n⚠️ Всъщност не бях добавила нищо в библиотеката — добавям сега.\n\n"},
}

// addCorrection goes under an answer that says it put something into the library when nothing was
// (add_to_library was not on offer: no link the person wrote).
const addCorrection = "⚠️ Поправка: в този отговор не съм добавила нищо в библиотеката — не е извикан нито един инструмент. За да добавя документ, прати ми линка към него."

// addNote is the note of the retry of an answer that said it put the links into the library.
const addNote = "[Note for the assistant, not written by the user: your first answer to this message said that you had put the links into the library, " +
	"or would put them there now, but add_to_library was not called and nothing was added. Call add_to_library now with the links the user wrote, " +
	"then tell the user plainly what it returned. Do not repeat the first answer.]"

var (
	// lookupSearched: "търсих", "проверих", "прегледах" - the assistant says it looked. With "не"
	// before it the answer is honest ("Не търсих в библиотеката") and is not a claim.
	lookupSearched = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+)?(?:търсих|потърсих|претърсих|проверих|прегледах|разгледах|прерових|i\s+(?:have\s+)?(?:searched|checked|looked|went\s+through))(?:[^\p{L}]|$)`)
	// lookupFound: "намерих", "открих", "не откривам" - a finding, or its lack, is a claim of a look.
	lookupFound = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:намерих|открих|не\s+(?:откривам|намирам|открих|намерих)|i\s+(?:have\s+)?found|i\s+(?:could\s+not|couldn['’]?t|did\s+not|didn['’]?t)\s+find)(?:[^\p{L}]|$)`)
	// lookupWill: "ще потърся", "нека проверя" - a look promised now; a condition ("ако искаш, ще
	// потърся") is an offer and is not one (see lookupClaim).
	lookupWill = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:ще|нека)\s+(?:потърся|проверя|търся|прегледам|претърся|разгледам)|i['’]ll\s+(?:search|look|check)|let\s+me\s+(?:search|look|check))(?:[^\p{L}]|$)`)
	// lookupCondition: the sentence is an offer or a condition - "ако искаш, ще потърся", "веднага
	// след това ще проверя мащаба им" (after the person sends the links; 2026-11-20, 17:57).
	lookupCondition = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ако|щом|когато|след\s+това|след\s+като|if|once|when|after|искаш\s+ли|would\s+you)(?:[^\p{L}]|$)`)

	// The places, by the words of the sentence. "файл" alone is not one: the person calls the
	// books "файловете", and Lili her own notes.
	lookupLibraryWords = regexp.MustCompile(`(?i)(?:библиотек|книг|(?:^|[^\p{L}])(?:library|books?)(?:[^\p{L}]|$))`)
	lookupFolderWords  = regexp.MustCompile(`(?i)(?:папк|(?:^|[^\p{L}])folder)`)
	lookupWebWords     = regexp.MustCompile(`(?i)(?:интернет|онлайн|(?:^|[^\p{L}])(?:уеба?|мрежата|нета|google|гугъл|internet|online|web)(?:[^\p{L}]|$))`)
	// lookupSourceWords: "намерих няколко източника" is a look on the internet only after a
	// message that asked to look (2026-11-24, 21:30); after "какво виждаш в ревюто" the sources
	// are those of the person's own text.
	lookupSourceWords = regexp.MustCompile(`(?i)(?:източни|сайт|(?:^|[^\p{L}])(?:sources?|websites?|sites?)(?:[^\p{L}]|$))`)

	// lookupFromTexts: the answer says what it writes comes from the person's texts - "В
	// документите има…", "Инфото извадих от документите…", "В „Factbook_europe.md“ има…", "в
	// фактбуците" (the owner's Telegram, 2026-11-30: five answers so, with no tool called and no
	// passage in the prompt; the last one said "Не съм търсила нищо сега — знам го от обучението
	// си"). No verb of a look is in them, and "документ" is no word of lookupLibraryWords. Only the
	// plural: "в документа няма ясни данни за сметка" (2026-12-05) is about the photo of a bill.
	lookupFromTexts = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`(?:в|във|от|според|по)\s+(?:\p{L}+\s+){0,2}?(?:документите|фактбу\p{L}*|справочник\p{L}*|енциклопеди\p{L}*)|` +
		`(?:в|във|от|според)\s+„[^“”"\n]{1,120}\.(?:md|pdf|txt|epub|docx?)[“”"]|` +
		`(?:in|from|according\s+to)\s+(?:the\s+|your\s+)?(?:documents|factbooks?)` +
		`)(?:[^\p{L}]|$)`)
	// textsLater: a sentence about what the two may do with the documents later is no claim of where
	// the answer comes from - "С удоволствие ще продължим да разглеждаме останалите факти от
	// документите ти" after "Добре се справяш" (the live check of P147, 2026-12-11).
	textsLater = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще|мога|можем|можеш|бих|бихме|will|can|could|would|shall)(?:[^\p{L}]|$)`)
	// sentenceWithEnd is a sentence with the marks that end it, to tell a question. A mark with no
	// space after it ends nothing: "„Factbook_europe.md“" is one name.
	sentenceWithEnd = regexp.MustCompile(`(?:[^.!?\n]|[.!?][^\s.!?])+[.!?\n]*`)

	// sentenceEnd splits an answer into sentences, roughly.
	sentenceEnd = regexp.MustCompile(`[.!?\n]+`)

	// addDone and addWill: the assistant says it put something into the library, or will now
	// ("добавих ги", "ще ги добавя веднага"); with a word for the library in the same sentence.
	addDone = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:добавих|свалих|качих|прибрах|i\s+(?:have\s+)?(?:added|saved|put))(?:[^\p{L}]|$)`)
	addWill = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:ще|нека)\s+(?:\p{L}+\s+){0,2}?(?:добавя|сваля|кача|прибера)|i['’]ll\s+add|let\s+me\s+add)(?:[^\p{L}]|$)`)
	// addNow: a promise said to be kept at once is one even in an answer that ends with a question.
	addNow = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:веднага|сега|now|right\s+away)(?:[^\p{L}]|$)`)

	// webAskVerb and webAskPlace: a message that asks to look something up on the internet.
	// The forms of the verbs are listed: a stem would take "виждаш" for "виж" and "проверка" for
	// "провери".
	webAskVerb = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:` +
		`намери|намериш|намерите|намерете|потърси|потърсиш|потърсите|потърсете|търси|търсиш|търсете|търсене|търсенето|` +
		`провери|провериш|проверете|открий|откриеш|виж|вижте|прегледай|прегледаш|` +
		`search|find|look\s+up|google` +
		`)(?:[^\p{L}]|$)`)
	webAskPlace = regexp.MustCompile(`(?i)(?:(?:в|из|от)\s+(?:интернет|мрежата|нета|google|гугъл|уеба)|онлайн|the\s+(?:internet|web)|online|on\s+google)`)

	// elsewhereWords: another place to get a thing from - "друго място", "друг източник". Only
	// with a verb of a look (webAskVerb): "работното място е на друго място" (2026-11-24) is not one.
	elsewhereWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:друго\s+място|другаде|друг\s+(?:източник|линк|сайт|адрес)|друго\s+(?:копие|издание)|` +
		`elsewhere|another\s+(?:source|place|site|link|copy))(?:[^\p{L}]|$)`)
	// downloadWhere: "откъде да изтегля", "от където да изтеглиш" - the question of a place to
	// download from is a look by itself.
	downloadWhere = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:от\s*къде|от\s+където|къде)\s+(?:(?:да|мога\s+да|можеш\s+да)\s+)?(?:изтегл|свал)|` +
		`where\s+(?:to|can\s+i|could\s+i)\s+download)`)
	// noOtherSource: the answer says it has no other place, no access, or found nothing.
	noOtherSource = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:нямам\s+(?:достъп|възможност|начин)|` +
		`не\s+мога\s+да\s+(?:намеря|открия|изтегля|сваля|достъпя|отворя)|няма\s+(?:друг|друго|друга|други)|` +
		`не\s+(?:откривам|намирам|открих|намерих)|i\s+(?:don['’]?t|do\s+not)\s+have\s+access|` +
		`i\s+(?:can['’]?t|cannot|could\s+not|couldn['’]?t)\s+(?:find|access|download)|no\s+other\s+(?:source|copy|link))(?:[^\p{L}]|$)`)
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
	if len([]rune(message)) > maxKnowledgeQuestionRunes {
		return false
	}
	return asksToSearchWeb(message) || downloadWhere.MatchString(message) ||
		elsewhereWords.MatchString(message) && webAskVerb.MatchString(message)
}

// saysNoOtherSource tells whether the opening of an answer says it has no other place, no access
// or found nothing.
func saysNoOtherSource(answer string) bool {
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	return noOtherSource.MatchString(answer)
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
// it says neither. Meant for an answer after which no tool was called. A plain filter: a false
// alarm costs one more request to the model, which then looks.
func lookupClaim(answer, message string) lookupPlace {
	answer = strings.TrimSpace(answer)
	offer := strings.HasSuffix(answer, "?")
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	askedToLook := webAskVerb.MatchString(message) || lookupWebWords.MatchString(message)
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if lookupLibraryWords.MatchString(sentence) && claimsAnAdd(sentence, offer) {
			return lookupAdd
		}
		if !claimsALook(sentence, offer) {
			continue
		}
		switch {
		case lookupLibraryWords.MatchString(sentence):
			return lookupLibrary
		case lookupFolderWords.MatchString(sentence):
			return lookupFolder
		case lookupWebWords.MatchString(sentence), askedToLook && lookupSourceWords.MatchString(sentence):
			return lookupWeb
		}
	}
	return ""
}

// claimsTheTexts tells whether the opening of an answer says that what it writes comes from the
// person's documents (lookupFromTexts). Meant for a turn that called no tool and read no text: the
// answer then can only be from what the model knows. An offer or a condition ("Ако искаш, ще
// потърся в документите") and a question to the person ("Кой от документите ти … смяташ, че…?",
// 2026-11-24) are no claim.
func claimsTheTexts(answer string) bool {
	answer = strings.TrimSpace(answer)
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	for _, sentence := range sentenceWithEnd.FindAllString(answer, -1) {
		if strings.Contains(sentence, "?") {
			continue
		}
		if lookupFromTexts.MatchString(sentence) && !lookupCondition.MatchString(sentence) && !textsLater.MatchString(sentence) {
			return true
		}
	}
	return false
}

// claimsALook tells whether a sentence says the assistant looked, or will look now. offer: the
// answer ends with a question, so a promise in it hands the turn back to the user.
func claimsALook(sentence string, offer bool) bool {
	for _, m := range lookupSearched.FindAllStringSubmatch(sentence, -1) {
		if m[1] == "" {
			return true
		}
	}
	if lookupFound.MatchString(sentence) {
		return true
	}
	return !offer && lookupWill.MatchString(sentence) && !lookupCondition.MatchString(sentence)
}

// claimsAnAdd tells whether a sentence says the assistant put something into the library, or will now.
func claimsAnAdd(sentence string, offer bool) bool {
	if lookupCondition.MatchString(sentence) {
		return false
	}
	if addDone.MatchString(sentence) {
		return true
	}
	return addWill.MatchString(sentence) && (!offer || addNow.MatchString(sentence))
}

// asksToSearchWeb tells whether a message asks to look something up on the internet: "опитай да
// намериш в интернет свободна статия…".
func asksToSearchWeb(message string) bool {
	message = strings.TrimSpace(message)
	if len([]rune(message)) > maxKnowledgeQuestionRunes {
		return false
	}
	return webAskVerb.MatchString(message) && webAskPlace.MatchString(message)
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
	if place == "" && len(turnFrom(ctx).externalSources()) == 0 && claimsTheTexts(content) {
		// "В документите има…" and the turn read no text at all (2026-11-30).
		place = lookupLibrary
	}
	if place == "" {
		return content, executed, nil
	}
	if place == lookupLibrary && asksForElsewhere(message) {
		// Another place was asked for: the library is not it (P61).
		if _, web := o.modeTools(tools, ModeWeb, turnFrom(ctx)); len(web) > 0 {
			place = lookupWeb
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
	if place == lookupAdd {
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
	if !onlyLibraryCalls(executed) || !asksForElsewhere(lastUserContent(messages)) || !saysNoOtherSource(content) {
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
