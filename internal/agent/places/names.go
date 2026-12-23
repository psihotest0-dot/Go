package places

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The names of a long text in a question (P190, 2026-12-23). "Кой е Филби?" next to an attached novel was
// taken for a question about somebody else: the model that decides sees how the text begins, not that
// Filby is in it. A name in a question is looked for in the text as it is written and, across the two
// alphabets, as it sounds.

const (
	// nameRunes is the shortest name that is looked for; soundsNear is from which length one sound may differ.
	nameRunes  = 4
	soundsNear = 5
	// nameTimes: a word of the text with a capital letter so many times inside a sentence is a name.
	nameTimes = 2
)

var capitalWord = regexp.MustCompile(`\p{Lu}\p{Ll}{2,}`)

// insideSentence tells whether the word that begins at i stands inside a sentence: after a small letter,
// a comma or a semicolon.
func insideSentence(text string, i int) bool {
	before := strings.TrimRight(text[max(0, i-8):i], " \n\r\t\"“„'‘(")
	last, _ := utf8.DecodeLastRuneInString(before)
	return len(before) < min(i, 8) && (unicode.IsLower(last) || last == ',' || last == ';')
}

// NamesIn are the names of a text a question mentions, as the text writes them.
func NamesIn(question, text string) []string {
	var asked []string
	for i, w := range strings.FieldsFunc(question, func(r rune) bool { return !unicode.IsLetter(r) }) {
		first, _ := utf8.DecodeRuneInString(w)
		// "Филби кой е?" and "кой е филби?": only the sound of a real name decides then.
		if utf8.RuneCountInString(w) >= nameRunes && !noPlace[strings.ToLower(w)] && (unicode.IsUpper(first) || i > 0) {
			asked = append(asked, w)
		}
	}
	if len(asked) == 0 {
		return nil
	}
	times := map[string]int{}
	for _, at := range capitalWord.FindAllStringIndex(text, -1) {
		if insideSentence(text, at[0]) {
			times[text[at[0]:at[1]]]++
		}
	}
	var out []string
	for name, n := range times {
		if n < nameTimes || utf8.RuneCountInString(name) < nameRunes {
			continue
		}
		for _, w := range asked {
			if sameName(w, name) {
				out = append(out, name)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

// sameName tells whether a word of a question is a name of a text.
func sameName(word, name string) bool {
	first, _ := utf8.DecodeRuneInString(word)
	if isCyrillic(word) == isCyrillic(name) {
		// One alphabet: "договор" is no name because a text has "Договор"; "Иванов" is.
		return unicode.IsUpper(first) && strings.EqualFold(word, name)
	}
	a, b := sound(word), sound(name)
	if len(a) < 3 || len(b) < 3 {
		return false
	}
	return a == b || len(a) >= soundsNear && len(b) >= soundsNear && a[0] == b[0] && oneApart(a, b)
}

func isCyrillic(w string) bool {
	r, _ := utf8.DecodeRuneInString(w)
	return unicode.Is(unicode.Cyrillic, r)
}

var (
	cyrillicSounds = map[rune]string{'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ж': "j", 'з': "z", 'и': "i", 'й': "i", 'к': "k",
		'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "h", 'ц': "ts", 'ч': "c", 'ш': "s",
		'щ': "st", 'ъ': "a", 'ь': "", 'ю': "iu", 'я': "ia"}
	// The groups first: "ph" before "h".
	latinSounds = strings.NewReplacer("sch", "s", "tch", "c", "ph", "f", "th", "t", "sh", "s", "ch", "c", "ck", "k", "wh", "v", "ee", "i", "ea", "i", "oo", "u", "ou", "u",
		"ge", "je", "gi", "ji", "ce", "se", "ci", "si", "cy", "si", "c", "k", "q", "k", "x", "ks", "w", "v", "y", "i")
)

// sound is roughly how a name sounds, in Latin letters, each doubled letter once.
func sound(name string) string {
	name = strings.ToLower(name)
	var s string
	if isCyrillic(name) {
		// "Уина" is Weena, "Уелс" Wells.
		if rest, ok := strings.CutPrefix(name, "у"); ok && strings.ContainsAny(string([]rune(rest)[:min(1, utf8.RuneCountInString(rest))]), "аеиоъ") {
			name = "в" + rest
		}
		var b strings.Builder
		for _, r := range name {
			b.WriteString(cyrillicSounds[r])
		}
		s = b.String()
	} else {
		s = latinSounds.Replace(name)
	}
	var b strings.Builder
	var before rune
	for _, r := range s {
		if r != before && r < utf8.RuneSelf {
			b.WriteRune(r)
		}
		before = r
	}
	return b.String()
}

// oneApart tells whether two strings differ in one letter at most: another, one more or one less.
func oneApart(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) == len(b) {
		return i == len(a) || a[i+1:] == b[i+1:]
	}
	return a[i:] == b[i+1:]
}
