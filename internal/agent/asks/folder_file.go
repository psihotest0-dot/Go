package asks

import (
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A file of the folder spoken of without its name (P176, package E, 2026-12-22): "сложи и яйца в списъка
// за пазаруване" is списък.txt, "погледни си бележките" is бележки.md. Until then the first was answered
// "Добавих яйца към списъка" with nothing written (3 of 3), and the second "Проверих записите" with
// nothing opened.
//
// Only a noun for something written ("списъка", "бележките", "дневника", "плана") that is spoken of as a
// thing one has - "в списъка", "бележките ти", "прочети дневника" - and only when it is in the name of
// exactly one file: a file that is not there stays with the model, which may mean the list it wrote in
// the answer before.

// written are the nouns for something written, by their base, and the words by which a file of it may be
// named too.
var written = map[string][]string{
	"списък": {"list", "spisak", "spisuk"}, "бележк": {"notes", "note", "belezhki", "zapiski", "записк"}, "записк": {"notes", "note", "бележк"},
	"дневник": {"diary", "journal", "dnevnik"}, "план": {"plan"}, "график": {"schedule", "grafik"}, "програм": {"schedule", "program", "programa"},
	"рецепт": {"recipes", "recipe", "recepti"}, "задач": {"tasks", "todo", "zadachi"}, "иде": {"ideas", "idei"}, "бюджет": {"budget", "budjet"},
	"разход": {"expenses", "razhodi"}, "таблиц": {"table", "tablica"}, "чернов": {"draft"}, "чернова": {"draft"}, "отчет": {"report", "otchet"},
	"покупк": {"shopping", "groceries", "pokupki"}, "речник": {"glossary", "rechnik"},
	"list": {"списък"}, "notes": {"бележк", "записк", "note"}, "diary": {"дневник", "journal"}, "journal": {"дневник", "diary"}, "plan": {"план"},
	"schedule": {"график", "програм"}, "recipes": {"рецепт", "recipe"}, "tasks": {"задач", "todo"}, "ideas": {"иде"}, "budget": {"бюджет"},
	"expenses": {"разход"}, "draft": {"чернов", "чернова"}, "report": {"отчет"},
}

// moreForms are other words for what a list is about: "за пазаруване" is "покупки".
var moreForms = map[string][]string{
	"пазаруване": {"покупк", "shopping", "groceries", "магазин"}, "покупк": {"пазаруване", "shopping", "groceries", "магазин"}, "магазин": {"покупк", "пазаруване", "shopping"},
	"shopping": {"покупк", "пазаруване", "groceries"}, "groceries": {"покупк", "пазаруване", "shopping"},
}

var (
	nounWord = regexp.MustCompile(`[\p{L}\p{N}-]+`)
	// ownThing before or after the noun makes it a thing one has.
	ownBefore = regexp.MustCompile(`(?i)(?:^|\P{L})(?:в|във|от|към|на|из|през|твоите|моите|нашите|твоя|моя|нашия|твоята|моята|нашата|(?:прочети|прочетеш|отвори|отвориш|покажи|покажеш|виж|видиш|погледни|погледнеш|провери|провериш|разгледай|обобщи|преведи|припомни|допълни|дай)(?:\s+(?:ми|си|ни|го|я|пак))?|(?:my|your|our|the)(?:\s+[a-z]+)?|in|into|to|from|(?:read|open|show|check|look\s+at)(?:\s+me)?)\s+(?:\p{L}+(?:ия|ият|ата|ото|ите)\s+)?$`)
	// intoBefore: something goes in it.
	intoBefore = regexp.MustCompile(`(?i)(?:^|\P{L})(?:в|във|към|на|in|into|to|on)\s+(?:(?:my|your|our|the)(?:\s+[a-z]+)?\s+|\p{L}+(?:ия|ият|ата|ото|ите)\s+)?$`)
	ownAfter   = regexp.MustCompile(`(?i)^\s+(?:ти|си|ми|ни)(?:\P{L}|$)`)
	// aboutAfter is what the thing is about: "за пазаруване", "с рецептите".
	aboutAfter = regexp.MustCompile(`(?i)^\s+(?:(?:ти|си|ми|ни)\s+)?(?:за|със|с|на|от|for|of|with)\s+([\p{L}\p{N}-]+)`)
	// definiteForm ends a noun that means a certain thing: "списъка", "бележките". "Ще направя списък" and
	// "в план" name none.
	definiteForm = regexp.MustCompile(`(?i)(?:а|ът|я|ят|та|то|те)$`)
	// aboutBefore is that in English: "the shopping list".
	aboutBefore = regexp.MustCompile(`(?i)(?:^|\P{L})(?:my|your|our|the)\s+([a-z]+)\s+$`)
	latinOnly   = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
)

// nounEndings are the endings of a Bulgarian noun: the article and the plural.
var nounEndings = []string{"овете", "евете", "ове", "еве", "ите", "ете", "ата", "ята", "ото", "ето", "ъкът", "ът", "ят", "та", "то", "те", "ия", "а", "я", "о", "е", "и"}

// bases are what a word may be without its ending, itself among them: "списъците" - "списък", "бюджета"
// - "бюджет".
func bases(word string) []string {
	out := []string{word}
	for _, e := range nounEndings {
		if b, ok := strings.CutSuffix(word, e); ok && utf8.RuneCountInString(b) >= 3 {
			out = append(out, b)
			if c, ok := strings.CutSuffix(b, "ц"); ok {
				out = append(out, c+"к")
			}
		}
	}
	return out
}

// SameNoun tells whether two words in lower case are one noun with another ending: "хляб" and "хляба",
// "кола" and "колата".
func SameNoun(a, b string) bool { return shareBase(a, b) }

func shareBase(a, b string) bool {
	if a == b {
		return true
	}
	of := bases(b)
	return slices.ContainsFunc(bases(a), func(x string) bool { return utf8.RuneCountInString(x) >= 3 && slices.Contains(of, x) })
}

// sameThing tells whether a word of a file's name is a word of the message, or another word for it.
func sameThing(inName, inMessage string) bool {
	if shareBase(inName, inMessage) {
		return true
	}
	for _, b := range bases(inMessage) {
		for _, other := range append(slices.Clone(written[b]), moreForms[b]...) {
			if shareBase(inName, other) {
				return true
			}
		}
	}
	return false
}

func isWritten(word string) bool {
	return slices.ContainsFunc(bases(word), func(b string) bool { return written[b] != nil })
}

// nameWords are the words of the name of a file, without its extension.
func nameWords(name string) []string {
	return strings.FieldsFunc(strings.ToLower(strings.TrimSuffix(name, path.Ext(name))), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// FolderFile is the file among known that a message speaks of without its name, "" when it speaks of none
// or of more than one.
func FolderFile(message string, known []string) string {
	return folderFile(message, known, ownBefore, true)
}

// FileToAddTo is the file something is to be put in: "добави бележките ти към плана" is the plan.
func FileToAddTo(message string, known []string) string {
	return folderFile(message, known, intoBefore, false)
}

func folderFile(message string, known []string, beforeNoun *regexp.Regexp, orAfter bool) string {
	if message == "" || len(known) == 0 || MentionsFileName(message) {
		return ""
	}
	for _, thing := range writtenThings(message, beforeNoun, orAfter) {
		if name := fileOf(thing.noun, thing.about, known); name != "" {
			return name
		}
	}
	return ""
}

// SpeaksOfWritten tells whether a message speaks of something written that one has: "погледни си
// бележките", "какво има в списъка".
func SpeaksOfWritten(message string) bool { return len(writtenThings(message, ownBefore, true)) > 0 }

// ThingsToAddTo are the nouns for something written that a message puts something in: "списъка".
func ThingsToAddTo(message string) []string {
	if MentionsFileName(message) {
		return nil
	}
	var out []string
	for _, thing := range writtenThings(message, intoBefore, false) {
		out = append(out, thing.noun)
	}
	return out
}

// SpeaksOf tells whether a text has one of the nouns, in any form.
func SpeaksOf(text string, nouns []string) bool {
	for _, word := range nounWord.FindAllString(strings.ToLower(text), -1) {
		if slices.ContainsFunc(nouns, func(n string) bool { return shareBase(word, n) }) {
			return true
		}
	}
	return false
}

// writtenThing is such a thing in a message: "списъка", about "пазаруване" or "".
type writtenThing struct{ noun, about string }

// writtenThings are the written things the message names ("плана", "the list") next to a word beforeNoun or,
// with orAfter, ownAfter asks for, each with what it is about when the message says it.
func writtenThings(message string, beforeNoun *regexp.Regexp, orAfter bool) []writtenThing {
	var out []writtenThing
	lower := strings.ToLower(URLPattern.ReplaceAllString(message, " "))
	for _, at := range nounWord.FindAllStringIndex(lower, -1) {
		word := lower[at[0]:at[1]]
		if !isWritten(word) || !definiteForm.MatchString(word) && !latinOnly.MatchString(word) {
			continue
		}
		before, after := lower[:at[0]], lower[at[1]:]
		if !beforeNoun.MatchString(before) && (!orAfter || !ownAfter.MatchString(after)) {
			continue
		}
		thing := writtenThing{noun: word}
		if m := aboutAfter.FindStringSubmatch(after); m != nil {
			thing.about = m[1]
		} else if m := aboutBefore.FindStringSubmatch(before); m != nil {
			thing.about = m[1]
		}
		out = append(out, thing)
	}
	return out
}

// nounScore and aboutScore are what a name gets for the noun and for what the thing is about: the noun
// says more ("рецептите за супа" is "рецепти.md", not "супа.md").
const nounScore, aboutScore = 3, 2

// fileOf is the one file whose name has the noun; about, what the thing is about, chooses among several
// and refuses a file about something else: "списъка за пазаруване" is "списък.txt" or "покупки.txt", not
// "списък задачи.txt".
func fileOf(noun, about string, known []string) string {
	best, score, tie := "", 0, false
	for _, name := range known {
		s, others := 0, 0
		for _, w := range nameWords(name) {
			switch {
			case sameThing(w, noun):
				s += nounScore
			case about != "" && sameThing(w, about):
				s += aboutScore
			case utf8.RuneCountInString(w) >= 3 && w != "за" && w != "моя" && w != "мои" && w != "моите" && !allDigits(w):
				others++
			}
		}
		if s == 0 || about != "" && others > 0 && s < nounScore+aboutScore {
			continue
		}
		switch {
		case s > score:
			best, score, tie = name, s, false
		case s == score:
			tie = true
		}
	}
	if tie {
		return ""
	}
	return best
}

func allDigits(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsDigit(r) })
}
