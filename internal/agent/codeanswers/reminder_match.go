package codeanswers

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/reminders"
)

// Which kept reminder the words of a message name.

// reminderStopWords are the words of a request to remove or to change that do not name a reminder.
var reminderStopWords = map[string]bool{"махни": true, "изтрий": true, "премахни": true, "отмени": true, "откажи": true, "спри": true,
	"моля": true, "напомнянето": true, "напомнянията": true, "напомняне": true, "напомняния": true, "искам": true, "повече": true,
	"трябва": true, "нужно": true, "това": true, "онова": true, "всички": true,
	"промени": true, "променя": true, "промениш": true, "смени": true, "сменя": true, "смениш": true, "премести": true,
	"преместя": true, "преместиш": true, "измени": true, "поправи": true, "промяна": true, "можеш": true, "едно": true,
	"някое": true, "мое": true, "моето": true,
	"отложи": true, "отложа": true, "отложиш": true, "пренасрочи": true, "пренасрочиш": true, "вече": true, "напомняй": true, "лили": true}

// stemRunes is how many letters of two long words must be the same: "срещата" is "среща".
const stemRunes = 5

// stemOf are the first letters of a word.
func stemOf(word string) string {
	r := []rune(word)
	return string(r[:min(stemRunes, len(r))])
}

// reminderNames are the words of s that may name a reminder, one of a stem: no word of two letters, no
// word of a request to remove or change one (reminderStopWords).
func reminderNames(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if utf8.RuneCountInString(w) < 3 || reminderStopWords[w] || seen[stemOf(w)] {
			continue
		}
		seen[stemOf(w)] = true
		out = append(out, w)
	}
	return out
}

// sameName tells whether two words are one in another form: by their first five letters, or as a noun
// with another ending. By the letters alone "хляб" was not "хляба", nor "наем" "наема": "махни
// напомнянето за хляба" got "Не намерих такова напомняне" over a list with "да купя хляб" in it (P179,
// 2026-12-22). A word that says when is itself only: "махни напомнянето за 2 часа" is not for "час при
// зъболекаря".
func sameName(a, b string) bool {
	return stemOf(a) == stemOf(b) || !whenWords[a] && !whenWords[b] && asks.SameNoun(a, b)
}

func hasName(words []string, name string) bool {
	for _, w := range words {
		if sameName(w, name) {
			return true
		}
	}
	return false
}

// matchingReminders are the reminders that have the most words of the message; whole tells that every
// word of the message that names a reminder is in them.
func matchingReminders(active []reminders.Reminder, message string) (best []reminders.Reminder, whole bool) {
	names := reminderNames(message)
	// "Часа при зъболекаря" is named by the dentist.
	if rest := slices.DeleteFunc(slices.Clone(names), func(w string) bool { return stemOf(w) == "часа" || stemOf(w) == "часът" }); len(rest) > 0 {
		names = rest
	}
	return remindersNamed(active, names)
}

// remindersNamed are the reminders that have the most of the wanted words; whole tells whether they have all
// of them.
func remindersNamed(active []reminders.Reminder, want []string) (best []reminders.Reminder, whole bool) {
	bestScore := 0
	for _, r := range active {
		score, has := 0, reminderNames(r.Text)
		for _, w := range want {
			if hasName(has, w) {
				score++
			}
		}
		switch {
		case score == 0:
		case score > bestScore:
			best, bestScore = []reminders.Reminder{r}, score
		case score == bestScore:
			best = append(best, r)
		}
	}
	return best, bestScore == len(want)
}

// agendaCommon are the stems (stemOf) of an entry that do not name it.
var agendaCommon = map[string]bool{"час": true, "часа": true, "часът": true, "ден": true, "деня": true, "денят": true, "запаз": true,
	"имам": true, "има": true, "утре": true, "днес": true, "кога": true, "колко": true, "всеки": true, "всяка": true, "ново": true, "нещо": true,
	"напом": true, "отида": true, "ходя": true, "взема": true, "купя": true, "пари": true, "сметк": true, "лили": true, "още": true,
	"дата": true, "път": true, "при": true, "след": true, "преди": true, "годин": true, "месец": true, "седми": true}

// NamesEntry tells whether the message has a word that names the text of an entry ("зъболекар").
func NamesEntry(message, text string) bool {
	said := reminderNames(message)
	for _, w := range reminderNames(text) {
		if !agendaCommon[stemOf(w)] && hasName(said, w) {
			return true
		}
	}
	return false
}
