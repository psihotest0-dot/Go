package claims

import (
	"regexp"
	"strings"
	"unicode"
)

// "Запомних тези детайли" with no create_memory called (the live check of the short-term memory,
// 2026-12-13, measurements\stm_2026-12-13): asked where he had parked, Lili answered from the
// conversation and added that she had remembered it, and no memory was saved. The same in the
// owner's chat of 2026-11-01 ("Запомних го — това, че…"). The memory tools are on offer in every
// turn, so the claim is checked as a claimed look is (agent/guard_lookup.go): the turn is asked once
// more with create_memory required, and only the second answer is kept (agent/claim_memory.go).
// Where create_memory is not on offer, a line under the answer says that nothing was saved.

// MemoryCorrection goes under such an answer when the turn could not be asked again.
const MemoryCorrection = "⚠️ Поправка: в този отговор нищо не е запазено в паметта ми. Ако искаш да го помня, кажи ми „запомни, че …“."

var (
	// rememberClaimDone: the assistant says it has remembered or saved something. With "не" before
	// it the answer is honest ("не запомних") and is no claim.
	rememberClaimDone = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+)?(?:запомних|запаметих|запомнила\s+съм|записах\s+си|отбелязах\s+си|запомням|записвам\s+си|отбелязвам\s+си|` +
		`i(?:\s+have|['’]ve)?\s+(?:remembered|memorized|noted\s+down)|i(?:\s+have|['’]ve)\s+saved\s+(?:it|that|this))(?:[^\p{L}]|$)`)
	// rememberClaimWill: "ще го запомня", "I'll remember that" - a promise to keep it, said now. A
	// condition or an offer ("ако искаш, ще го запомня") is none (see claimsToRemember).
	// "Ще го помня" and "ще помня, че…" were the usual words of the measured answers to "любимият ми
	// цвят е тюркоазен" (2026-12-12); "ще помня този момент" says nothing is kept and is none.
	rememberClaimWill = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще\s+(?:го\s+|я\s+|ги\s+|това\s+|си\s+го\s+)?запомня|ще\s+(?:го|я|ги|това)\s+помня|ще\s+помня,?\s+че|` +
		`i['’]ll\s+remember\s+(?:it|that|this))(?:[^\p{L}]|$)`)
	// rememberFigure: what is "remembered" is the moment, not a fact: "И аз ще запомня този смях!" saved an
	// invented fact about him, 2 of 2 times (P190, 2026-12-23).
	rememberFigure = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:запомня|запомням|запомних)\s+(?:завинаги\s+|задълго\s+)?(?:този|тази|тези|това)\s+(?:\p{L}+\s+)?` +
		`(?:смях|усмивк\p{L}*|момент\p{L}*|миг\p{L}*|вечер|нощ|ден|разговор\p{L}*|дум\p{L}*|чувств\p{L}*|настроение|виц\p{L}*|шег\p{L}*|реплик\p{L}*)(?:[^\p{L}]|$)`)
	// rememberIntoMemory: "запазих го в паметта си", "ще я запазя в паметта си", "записвам я тук в паметта
	// си" - a save into her memory, said done or promised now; up to four words between.
	rememberIntoMemory = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:запазих|записах|съхраних|запазвам|записвам|съхранявам|` +
		`ще\s+(?:го\s+|я\s+|ги\s+|това\s+)?(?:запазя|запиша|съхраня|пазя))(?:\s+\p{L}+){0,4}\s+в\s+паметта\s+си(?:[^\p{L}]|$)`)
	// notIntoMemory: "ще го запиша във файл вместо в паметта си" - the memory is what it is not put into.
	notIntoMemory = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:вместо|не)\s+(?:\p{L}+\s+){0,3}?в\s+паметта`)
)

// MemoryFixCorrection goes under "Разбрах, коригирам веднага" right after a memory was saved: "Запомни, че
// пия кафето с мед", "Не, сбърках, без мед го пия" - and the memory stayed "с мед" (P179, 2026-12-22, 3
// times of 3).
const MemoryFixCorrection = "⚠️ Поправка: споменът не е променен. Кажи ми вярното с „запомни, че …“, а старото махни със „Забрави, че …“."

// correctsIt: "коригирам веднага", "поправих го".
var correctsIt = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(не\s+(?:го\s+|я\s+)?)?(?:коригирам|коригираме|коригирах|(?:поправям|поправих|променям|промених|обновявам|обнових|актуализирам|актуализирах)\s+` +
	`(?:го|я|това|веднага|информацията|записа|спомена)|(?:го|я)\s+(?:поправям|поправих|променям|промених|обнових))(?:[^\p{L}]|$)`)

// CorrectsIt tells whether an answer says that what was noted is corrected. Meant for an answer right
// after a memory was saved, in a turn that saved nothing.
func CorrectsIt(answer string) bool {
	for _, m := range correctsIt.FindAllStringSubmatch(answer, -1) {
		if m[1] == "" {
			return true
		}
	}
	return false
}

// ToRemember tells whether an answer says it has remembered or saved something, or will
// remember it now. Meant for a turn that did not call create_memory. A plain filter: a false alarm
// costs one more request to the model, and that request must call create_memory, so it saves a
// fact (review 2026-12-19, #23). A fact kept already is merged by the memory job; the words are
// narrow so that such alarms stay rare.
func ToRemember(answer string) bool {
	answer = strings.TrimSpace(answer)
	offer := strings.HasSuffix(answer, "?")
	for _, sentence := range sentenceEnd.Split(answer, -1) {
		sentence = rememberFigure.ReplaceAllString(sentence, " ")
		for _, m := range rememberClaimDone.FindAllStringSubmatch(sentence, -1) {
			if m[1] == "" {
				return true
			}
		}
		if at := rememberClaimWill.FindStringIndex(sentence); at != nil && !offer && !offeredBefore(sentence[:at[0]]) {
			return true
		}
		if at := rememberIntoMemory.FindStringIndex(sentence); at != nil && !notIntoMemory.MatchString(sentence) {
			// A save said done is one in any sentence; a promise only where it is no offer.
			m := strings.TrimLeftFunc(sentence[at[0]:at[1]], func(r rune) bool { return !unicode.IsLetter(r) })
			if !strings.HasPrefix(strings.ToLower(m), "ще") || !offer && !offeredBefore(sentence[:at[0]]) {
				return true
			}
		}
	}
	return false
}

// offeredBefore tells whether the words before a promise make it an offer or a condition: "Ако
// искаш, ще го запомня", "Кажи ми какво да запиша и аз ще го съхраня в паметта си". A condition
// after it ("ще помня, че е твоят цвят, когато планираме нещо") does not.
func offeredBefore(before string) bool {
	return lookupCondition.MatchString(before) || asksTheUser.MatchString(before)
}
