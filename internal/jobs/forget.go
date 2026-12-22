package jobs

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// "Забрави, че …" (plan item P103): the person asks that a memory be forgotten. The chat answers it
// in code (agent/codeanswers/memory_forget.go): it shows the memories that match and deletes the one the person
// confirms. This job must not read such a message as a fact: "забрави, че пия кафе" would teach it
// the very thing it was asked to forget, so the message is marked as read without a fact.

// forgetMaxRunes: a request to forget is a sentence, not a story.
const forgetMaxRunes = 300

const (
	forgetVerb = `(?:(?:лили|моля|please)[\s,!.]+){0,2}(?:забрави|забравете|изтрий|изтрийте|махни|махнете|премахни|изчисти|заличи|forget|delete|remove|erase)\s+`
	fromMemory = `(?:от|from)\s+(?:(?:твоята|your)\s+)?(?:паметта|спомените|memory|memories)(?:\s+(?:си|ти))?`
)

var (
	// forgetThat: "забрави, че …", "не помни, че …", "спри да помниш, че …", "forget that …", with
	// "Лили," or "моля" before it. "Забрави за …" is left out: it also means "never mind".
	forgetThat = regexp.MustCompile(`(?is)^(?:(?:лили|моля|please)[\s,!.]+){0,2}(?:забрави|забравете|не\s+помни|не\s+помнете|спри\s+да\s+помниш|forget)\s*,?\s+(?:че|that)\s+(.+)$`)
	// forgetMemory: "изтрий спомена за …", "махни спомена, че …", "забрави спомена за …".
	forgetMemory = regexp.MustCompile(`(?is)^(?:(?:лили|моля|please)[\s,!.]+){0,2}(?:забрави|забравете|изтрий|изтрийте|махни|махнете|премахни|forget|delete|remove)\s+(?:(?:този|тоя|твоя|моя|си|ми|the|my|your)\s+)?(?:спомен(?:а|ът|ите)?|memory|memories)\s*,?\s+(?:за|че|about|that)\s+(.+)$`)
	// forgetFromMemory: "изтрий от паметта си това за граха", "махни от паметта си, че …" (P179,
	// 2026-12-22: the model said "Вече го премахнах от паметта си", and the memory stayed).
	// thisFromMemory: the same with the memory named last, "изтрий това за граха от паметта си".
	forgetFromMemory = regexp.MustCompile(`(?is)^` + forgetVerb + `(?:(?:го|я|това)\s+)?` + fromMemory + `\s*[,:]?\s+(?:(?:това|онова|всичко|нещата|каквото\s+знаеш)\s*,?\s+)?(?:(?:за|че|about|that)\s+)?(.+)$`)
	thisFromMemory   = regexp.MustCompile(`(?is)^` + forgetVerb + `(?:(?:това|онова|всичко|нещата)\s*,?\s+)?(?:(?:за|че|about|that)\s+)?(.+?)\s+` + fromMemory + `[\s.!]*$`)
	// forgetStopWords are the words of a request that do not tell which memory it is.
	forgetStopWords = map[string]bool{
		"забрави": true, "забравиш": true, "спомен": true, "спомена": true, "спомените": true, "спомени": true,
		"това": true, "онова": true, "моля": true, "повече": true, "вече": true, "искам": true, "просто": true,
		"само": true, "още": true, "него": true, "нея": true, "тях": true, "който": true, "която": true,
		"което": true, "които": true, "мен": true, "мой": true, "моя": true, "моят": true, "мое": true,
		"мои": true, "твоя": true, "твоят": true, "the": true, "that": true, "about": true, "and": true,
	}
)

// ForgetRequest reads a request to forget: what is to be forgotten, and whether the message is such
// a request at all (it needs at least one word that can name a memory).
func ForgetRequest(message string) (string, bool) {
	message = strings.TrimSpace(message)
	if message == "" || utf8.RuneCountInString(message) > forgetMaxRunes {
		return "", false
	}
	m := forgetThat.FindStringSubmatch(message)
	for _, words := range []*regexp.Regexp{forgetMemory, forgetFromMemory, thisFromMemory} {
		if m == nil {
			m = words.FindStringSubmatch(message)
		}
	}
	if m == nil {
		return "", false
	}
	what := strings.TrimRightFunc(strings.TrimSpace(m[1]), func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSpace(r) })
	if len(ForgetWords(what)) == 0 {
		return "", false
	}
	return what, true
}

// ForgetWords are the words of a text that can name a memory: lower case, three letters or more,
// without the words of the request itself.
func ForgetWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if utf8.RuneCountInString(w) >= 3 && !forgetStopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

// Retracts tells whether a message of the person says what a request to forget names (its words,
// ForgetWords of the request): each word of four letters or more of the request is in the message in
// some form (SameWord); a request of shorter words only needs them all. "пуша по кутия на ден" is
// retracted by "забрави, че пуша" said before the job read it (review 2026-12-19, #9).
func Retracts(forget []string, message string) bool {
	var long []string
	for _, w := range forget {
		if utf8.RuneCountInString(w) >= 4 {
			long = append(long, w)
		}
	}
	if len(long) == 0 {
		long = forget
	}
	if len(long) == 0 {
		return false
	}
	words := ForgetWords(message)
	for _, w := range long {
		found := false
		for _, m := range words {
			if SameWord(w, m) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// SameWord tells whether two words are one word in another form: "обичам" and "обича", "кафе" and
// "кафето", "пуша" and "пуши". Their first five letters are the same; of a shorter word, all but the
// last, where the ending changes, and at least three. It errs towards a match ("кафе" and "кафяв"):
// a memory it finds is only shown, and deleted after the person's yes.
func SameWord(a, b string) bool {
	ra, rb := []rune(a), []rune(b)
	shorter := min(len(ra), len(rb))
	k := min(5, shorter)
	if k == shorter && k > 3 {
		k--
	}
	return k >= 3 && string(ra[:k]) == string(rb[:k])
}
