// Package bookmap is the map of the library (P146, the owner on 2026-12-11: the library as one
// "brain"). The map of a book is made once from the summaries of its distillation, in parts of about
// 12 000 characters; for every part the local model writes a few lines of its themes and, for a book
// that is not fiction or history, the advice and rules the book recommends there. Each line is
// embedded on its own (migration 50), so the code can find the books, and their rules, for a
// question or a function of code.
//
// What the model writes is checked by the code, not by the prompt (measured 2026-12-11,
// go-monolith-backups\measurements\p146_map_2026-12-11, Gemma 4 12B):
//   - on a novel the model turned the plot into "rules" in 7 of 12 parts although the prompt said
//     that events are not rules, so a book of the categories of fiction and history is asked for its
//     themes only, and a rule line of such a book is dropped (RulesFor, Parse);
//   - it wrote up to 14 rules for "от 0 до 8", so the code keeps the first MaxRules of a part.
//
// The same measurement chose this variant: parts of 6 000 characters were no better at twice the
// time, and DeepSeek was no better than the local model.
package bookmap

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// PromptVersion changes when what the map holds changes (the prompts below, Parse): a map of another
// version is made again.
const PromptVersion = 1

const (
	// PartRunes is the size of a part, as the summary of a book (taskrun.BookPartRunes).
	PartRunes = 12000
	// MaxThemes and MaxRules bound the lines of one part.
	MaxThemes = 5
	MaxRules  = 8
	// MaxLineRunes bounds a line (the column holds 400).
	MaxLineRunes = 300
)

// The kinds of the lines (the column book_map_lines.kind).
const (
	KindTheme = "theme"
	KindRule  = "rule"
)

// RulesPrompt is asked of a part of a book that may recommend something.
const RulesPrompt = `Четеш ЕДНА ЧАСТ от кратките бележки за книга от библиотеката на потребителя (бележките са по реда на книгата). Направи картата на тази част.
Отговори точно в този вид:
Теми:
- от 2 до 5 реда: за какво е тази част — темите и понятията, кратко.
Правила:
- от 0 до 8 реда: съветите, правилата и принципите, които книгата препоръчва в тази част. Всеки ред е едно кратко изречение, което може да се приложи, например „Предпочитай auto пред изрично написания тип.“
Правила за отговора:
- Само от текста на частта. Не добавяй нищо от своите знания.
- Ако частта няма съвети или правила (разказ, събития, описание), под „Правила:“ напиши само НЯМА. Събитията и постъпките на героите не са правила.
- Всяко число препиши точно както е в текста.
- На български. Без увод и без заключение.`

// ThemesPrompt is asked of a part of a book of fiction or history.
const ThemesPrompt = `Четеш ЕДНА ЧАСТ от кратките бележки за книга от библиотеката на потребителя (бележките са по реда на книгата). Направи картата на тази част.
Отговори точно в този вид:
Теми:
- от 2 до 5 реда: за какво е тази част — темите, понятията, героите и местата, кратко.
Правила за отговора:
- Само от текста на частта. Не добавяй нищо от своите знания.
- Всяко число препиши точно както е в текста.
- На български. Без увод и без заключение.`

// noRules are the categories (config.FileCategories) of books whose map holds no rules.
var noRules = map[string]bool{"literature": true, "history": true}

// RulesFor reports whether the map of a book of the category may hold rules.
func RulesFor(category string) bool { return !noRules[strings.TrimSpace(category)] }

// PromptFor is the prompt for a part of a book of the category.
func PromptFor(category string) string {
	if RulesFor(category) {
		return RulesPrompt
	}
	return ThemesPrompt
}

// Line is one line of the map of a part.
type Line struct {
	Kind string
	Text string
}

var (
	listLine = regexp.MustCompile(`^\s*(?:[-*•]|\d{1,2}[.)])\s+(.*\S)\s*$`)
	// A heading needs its colon: "Темите на книгата…" in a sentence is not one.
	heading = regexp.MustCompile(`(?i)^\s*\**\s*(теми|правила)\s*\**\s*:\s*\**\s*(.*)$`)
)

// Parse takes the lines of the map out of the model's answer for a part: the list lines under
// "Теми:" and "Правила:", at most MaxThemes and MaxRules, none of a "НЯМА", no rule when rules is
// false (a book of fiction or history), each cut to MaxLineRunes, each once.
func Parse(answer string, rules bool) []Line {
	var out []Line
	section := ""
	count := map[string]int{}
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(answer, "\r\n", "\n"), "\n") {
		if m := heading.FindStringSubmatch(raw); m != nil && !listLine.MatchString(raw) {
			section = KindTheme
			if strings.EqualFold(m[1], "правила") {
				section = KindRule
			}
			continue
		}
		m := listLine.FindStringSubmatch(raw)
		if m == nil || section == "" {
			continue
		}
		text := strings.Trim(strings.TrimSpace(m[1]), "*")
		text = strings.TrimSpace(text)
		if text == "" || isNone(text) {
			continue
		}
		if section == KindRule && !rules {
			continue
		}
		limit := MaxThemes
		if section == KindRule {
			limit = MaxRules
		}
		if count[section] >= limit {
			continue
		}
		text = cut(text, MaxLineRunes)
		key := section + "\x00" + strings.ToLower(text)
		if seen[key] {
			continue
		}
		seen[key] = true
		count[section]++
		out = append(out, Line{Kind: section, Text: text})
	}
	return out
}

func isNone(s string) bool {
	s = strings.Trim(strings.TrimSpace(s), ".!\"„“ ")
	return strings.EqualFold(s, "НЯМА")
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n-1])) + "…"
}

// Parts cuts the summaries of a book into parts of at most PartRunes characters, a summary never
// cut (a longer one is a part of its own) - the same parts as taskrun.BookParts, so the part numbers
// of the map are those of the summary of the book.
func Parts(summaries []string) []string {
	var parts []string
	var cur strings.Builder
	size := 0
	for _, s := range summaries {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		n := utf8.RuneCountInString(s)
		if size > 0 && size+n > PartRunes {
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
			size = 0
		}
		cur.WriteString(s)
		cur.WriteString("\n\n")
		size += n + 2
	}
	if size > 0 {
		parts = append(parts, strings.TrimSpace(cur.String()))
	}
	return parts
}
