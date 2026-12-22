package claims

import (
	"regexp"
	"strings"
)

// An answer that says it looked - in the library, on the internet, in the folder of files - or
// that it put something into the library. Meant for a turn that called no tool: the story, and
// the retry with the tools of that place, are in agent/guard_lookup.go.

// Place is where an answer says it looked: one of the lookup* constants, "" for nowhere.
type Place string

const (
	InLibrary   Place = "library" // the books: search_documents, list_documents
	OnWeb       Place = "web"     // the internet: web_search, web_fetch
	InFolder    Place = "folder"  // Lili's folder of files: the group of the files
	IntoLibrary Place = "add"     // into the library: add_to_library
)

const (
	// LookupCorrection goes under an answer that says it looked when no tool was called and the
	// turn could not be asked again (the tools of that place are not on offer).
	LookupCorrection = "⚠️ Поправка: в този отговор не съм търсила никъде — не е извикан нито един инструмент; написаното е от общите ми знания."

	// maxLookupClaimRunes: the claim opens the answer ("Търсих в…", "Намерих няколко източника…"
	// in all five real answers); a word deep in a long answer is more likely about something else.
	maxLookupClaimRunes = 800
)

// AddCorrection goes under an answer that says it put something into the library when nothing was
// (add_to_library was not on offer: no link the person wrote).
const AddCorrection = "⚠️ Поправка: в този отговор не съм добавила нищо в библиотеката — не е извикан нито един инструмент. За да добавя документ, прати ми линка към него."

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
	// lookupNotesWords: "Проверих записите", "прегледах списъка" is a look in the folder only after a
	// message about something written (InNotes): of his memories, which the prompt holds, she says the same.
	lookupNotesWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:записите|записките|записаното|бележките|бележника|списъка|дневника|плана|notes|list|diary|journal)(?:[^\p{L}]|$)`)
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

	// noOtherSource: the answer says it has no other place, no access, or found nothing.
	noOtherSource = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:нямам\s+(?:достъп|възможност|начин)|` +
		`не\s+мога\s+да\s+(?:намеря|открия|изтегля|сваля|достъпя|отворя)|няма\s+(?:друг|друго|друга|други)|` +
		`не\s+(?:откривам|намирам|открих|намерих)|i\s+(?:don['’]?t|do\s+not)\s+have\s+access|` +
		`i\s+(?:can['’]?t|cannot|could\s+not|couldn['’]?t)\s+(?:find|access|download)|no\s+other\s+(?:source|copy|link))(?:[^\p{L}]|$)`)
)

// NoOtherSource tells whether the opening of an answer says it has no other place, no access
// or found nothing.
func NoOtherSource(answer string) bool {
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	return noOtherSource.MatchString(answer)
}

// Lookup returns where an answer says it looked, or will look now, or "" when it says neither.
// askedToLook: the message asked to look somewhere ("намерих няколко източника" is then a look on
// the internet). Meant for an answer after which no tool was called. A plain filter: a false
// alarm costs one more request to the model, which then looks.
func Lookup(answer string, askedToLook bool) Place {
	answer = strings.TrimSpace(answer)
	offer := strings.HasSuffix(answer, "?")
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if lookupLibraryWords.MatchString(sentence) && claimsAnAdd(sentence, offer) {
			return IntoLibrary
		}
		if !claimsALook(sentence, offer) {
			continue
		}
		switch {
		case lookupLibraryWords.MatchString(sentence):
			return InLibrary
		case lookupFolderWords.MatchString(sentence):
			return InFolder
		case lookupWebWords.MatchString(sentence), askedToLook && lookupSourceWords.MatchString(sentence):
			return OnWeb
		}
	}
	return ""
}

// InNotes tells whether an answer says it looked, or will look now, in something written: "Проверих
// записите, но няма нищо за колата". Meant for an answer to a message about such a thing, after which no
// tool was called (P176).
func InNotes(answer string) bool {
	answer = strings.TrimSpace(answer)
	offer := strings.HasSuffix(answer, "?")
	if r := []rune(answer); len(r) > maxLookupClaimRunes {
		answer = string(r[:maxLookupClaimRunes])
	}
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		if lookupNotesWords.MatchString(sentence) && claimsALook(sentence, offer) {
			return true
		}
	}
	return false
}

// TheTexts tells whether the opening of an answer says that what it writes comes from the
// person's documents (lookupFromTexts). Meant for a turn that called no tool and read no text: the
// answer then can only be from what the model knows. An offer or a condition ("Ако искаш, ще
// потърся в документите") and a question to the person ("Кой от документите ти … смяташ, че…?",
// 2026-11-24) are no claim.
func TheTexts(answer string) bool {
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

// NamesTheWeb tells whether a text names the internet: "в интернет", "онлайн", "google".
func NamesTheWeb(text string) bool {
	return lookupWebWords.MatchString(text)
}
