package agent

import (
	"context"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
)

// The old year in a search (№8 of the plan, 2026-12-24).
//
// "Колко е минималната заплата в България сега?", asked in December 2026, was searched as "минимална
// заплата България 2024 2025": the model puts the years it knows best after a query about how things are now,
// although the date is in its prompt. In the recorded searches 19 of 342 had such years, every one of them two
// or three years in a row, and never one that the person had named.
//
// So the code takes the old years out of such a row, and puts the present one when nothing is left. What it
// leaves alone: one year by itself (the year of an event: "Олимпиада Токио 2021"), a row the person spoke of,
// a row that ends long ago ("2019 2020"), a season ("2025/2026"), and a question about the past or about how
// something changed.

var (
	// yearRow: two or more years with nothing but spaces, commas or "и" between them.
	yearRow   = regexp.MustCompile(`\b20\d\d(?:(?:\s*,\s*|\s+)(?:(?:и|или|and|or)\s+)?20\d\d)+\b`)
	yearInRow = regexp.MustCompile(`20\d\d`)
	// pastYears: the message asks about years that have passed, or how something changed over them.
	pastYears = regexp.MustCompile(`(?i)(?:^|\P{L})(?:(?:последн|изминал|минал|предишн|предходн)\p{L}*\s+(?:[\p{L}\d]+\s+){0,2}?(?:годин|сезон|зима|лято|пролет|есен|век)\p{L}*|` +
		`преди\s+(?:[\p{L}\d]+\s+){0,2}?годин\p{L}*|(?:през|по)\s+години(?:те)?|досега|тогава|истори\p{L}*|сравн\p{L}*|се\s+(?:е\s+|са\s+)?промен\p{L}*|` +
		`last\s+(?:[\p{L}\d]+\s+){0,2}?years?|years?\s+ago|over\s+the\s+years|previous|since|history|compar\p{L}*|changed)(?:\P{L}|$)`)
)

const (
	// lastYearCounts: in the first weeks of a year the pages of the one before are still the newest.
	lastYearCounts = 60 * 24 * time.Hour
	// yearsSaidBack is how many of their messages back the person may have named the year.
	yearsSaidBack = 4
	// barePhraseRunes: a message this short ("потърси в интернет") goes on with the one before it.
	barePhraseRunes = 40
)

// searchForNow is the query without the old years the model added; said is what the person has said of it. The
// second result tells whether anything changed.
func searchForNow(query, said string, now time.Time) (string, bool) {
	if pastYears.MatchString(said) {
		return query, false
	}
	oldest := now.Add(-lastYearCounts).Year()
	out := yearRow.ReplaceAllStringFunc(query, func(row string) string {
		years := yearInRow.FindAllString(row, -1)
		var kept []string
		before := 0
		for _, y := range years {
			n, _ := strconv.Atoi(y)
			if before != 0 && n != before+1 {
				return row
			}
			before = n
			if n >= oldest {
				kept = append(kept, y)
			} else if strings.Contains(said, y) {
				return row
			}
		}
		switch {
		case len(kept) == len(years) || before < oldest-1:
			return row
		case len(kept) == 0:
			return strconv.Itoa(now.Year())
		}
		return strings.Join(kept, " ")
	})
	return out, out != query
}

// correctSearchYears puts the query of a web_search right before it is run, so that the search, the record of
// the turn and the check for a repeated call all see the same words.
func correctSearchYears(ctx context.Context, tool string, args map[string]interface{}) {
	query, ok := args["query"].(string)
	if tool != "web_search" || !ok {
		return
	}
	read, _ := turnFrom(ctx).whatWasRead()
	fixed, changed := searchForNow(query, saidOfSearch(currentQuery(ctx), read), promptClock())
	if !changed {
		return
	}
	args["query"] = fixed
	slog.InfoContext(ctx, "old years taken out of a search")
}

// saidOfSearch is the text a year in the query may come from: the message; the years of the messages of the
// person before it, and the whole of the last one when this one is short; and, for a "yes", what was offered.
func saidOfSearch(message string, read []openai.ChatCompletionMessage) string {
	said := []string{withoutClosingNote(message)}
	bare := utf8.RuneCountInString(strings.TrimSpace(said[0])) <= barePhraseRunes
	yes, theirs := asks.IsYes(said[0]), 0
	for i := len(read) - 1; i >= 0 && theirs <= yearsSaidBack; i-- {
		content := withoutClosingNote(read[i].Content)
		switch read[i].Role {
		case openai.ChatMessageRoleUser:
			// The first one met is the message of this turn, with what the server put next to it.
			if theirs == 1 && bare {
				said = append(said, content)
			} else if theirs > 0 {
				said = append(said, yearInRow.FindAllString(content, -1)...)
			}
			theirs++
		case openai.ChatMessageRoleAssistant:
			if theirs == 1 && yes {
				said = append(said, content)
			}
		}
	}
	return strings.Join(said, "\n")
}
