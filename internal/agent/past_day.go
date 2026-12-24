package agent

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/pastday"
	"go-monolith/metrics"
)

// "Какво си говорихме вчера?", "Какво правих вчера?", "А завчера говорихме ли си?" (P179, package G).
// "Вчера" was a word without a subject for the search of the earlier conversations, and the note held
// the newest archived ones: a talk of nine days before was told as yesterday's, 3 times of 3. Now the
// code reads the day (internal/pastday) and gives what the two said on it, in every conversation, with
// the hours; a day without a word is said to be one, with the days around it.

const (
	// pastDayNoteStart begins as every note about an earlier conversation does (archiveNoteStart).
	pastDayNoteStart = "[Note for the answer: the person asks about an earlier conversation, of a time he names: "
	// pastDayRows is the most messages of a day (or a month) the code reads.
	pastDayRows = 2000
	// pastDayRunes is the room of the lines of the note; what he said gets three quarters of it.
	pastDayRunes = 4400
	// pastDayLineMin and pastDayLineMax are the bounds of one line of his, pastDayOwnMax of one of hers.
	pastDayLineMin, pastDayLineMax, pastDayOwnMax = 90, 320, 140
	// pastDayAfter: what he said of the day afterwards is looked for on so many days after it.
	pastDayAfter = 3
	// pastDayAfterLines is the most such lines.
	pastDayAfterLines = 3
)

var (
	// whatHeDid: a question about what he, or the two of them, did or said: a question word and a
	// verb of the first person in the past ("какво правих", "къде бях", "за какво се оплаквах"), or
	// "ходих ли". Told and not asked, it is none ("Вчера гледах един хубав филм").
	whatHeDid = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:(?:какво|какви|какъв|каква|къде|кога|как|кого|кой|коя|кое|кои|колко|защо)\s+(?:\p{L}+\s+){0,5}?\p{L}+[аяеиоъ]х(?:ме)?` +
		`|\p{L}+[аяеиоъ]х(?:ме)?\s+ли|(?:what|where|when|how|who|whom)\s+(?:\p{L}+\s+)?(?:did|was|were)\s+(?:i|we)|did\s+(?:i|we))(?:[^\p{L}]|$)`)
	// notVerbs end as such a verb does and are none.
	notVerbs = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:страх|прах|смях|грях|успех|мях|техен|тях|дъх|мъх|лъх|въздух|стих|техния)(?:[^\p{L}]|$)`)
)

// asksWhatHeDid tells whether a message asks what he, or the two of them, did or said.
func asksWhatHeDid(message string) bool {
	return whatHeDid.MatchString(notVerbs.ReplaceAllString(message, " "))
}

// pastDayNote is what the two said in the time a message names. With a subject in the message, the
// messages about it come first.
func (o *Orchestrator) pastDayNote(ctx context.Context, ask pastAsk, span pastday.Span) string {
	if words := pastTalkWords(ask.message); len(words) > 0 && (ask.place != anyTalk || asksAboutPastTalk(ask.message)) {
		if note := o.pastDaySubjectNote(ctx, ask, span, words); note != "" {
			return note
		}
	}
	rows, elsewhere, err := o.spokenOfDay(ctx, ask, span)
	if err != nil {
		slog.WarnContext(ctx, "could not read what was said on a day", "err", err)
		metrics.ArchiveRecall.WithLabelValues("error").Inc()
		return ""
	}
	later := o.saidOfTheDayLater(ctx, ask, span)
	when := spanName(ask, span)
	var b strings.Builder
	b.WriteString(pastDayNoteStart)
	fmt.Fprintf(&b, "%s. Now it is %s. ", when, pastday.Name(ask.now, ask.now, ask.loc))
	if len(rows) == 0 {
		metrics.ArchiveRecall.WithLabelValues("empty_day").Inc()
		b.WriteString("The code read every conversation: the two of you did not say a word to each other then.")
		if around, err := o.db.Queries.SpokenAround(ctx, db.SpokenAroundParams{UserID: ask.userID, Since: span.From, Until: span.To, Before: ask.now}); err == nil {
			if around.LastBefore.Unix() > 0 {
				fmt.Fprintf(&b, " The last time you spoke before it was %s.", pastday.Name(around.LastBefore, ask.now, ask.loc))
			}
			if around.FirstAfter.Unix() > 0 {
				fmt.Fprintf(&b, " The first time after it was %s.", pastday.Name(around.FirstAfter, ask.now, ask.loc))
			}
		}
		b.WriteString(later)
		b.WriteString(" Say plainly that you did not talk then; tell nothing of another day as if it were from it." + archiveSearchDone + "]")
		return b.String()
	}
	metrics.ArchiveRecall.WithLabelValues("day").Inc()
	if elsewhere {
		fmt.Fprintf(&b, "In %s the two of you did not say a word then: say so. What was said then was elsewhere, in the conversation named below:\n", namedTalkTitle(ask.place))
	} else {
		fmt.Fprintf(&b, "The code read everything the two of you said then, in %s:\n", namedTalkTitle(ask.place))
	}
	b.WriteString(dayLines(rows, ask, span.Days > 1))
	b.WriteString(later)
	b.WriteString("\nAnswer from these lines alone: what he did, what he told you, what you talked about - the few things that matter, in your " +
		"own words, as one who was there, not the whole list and not the hours. What is not here was not said then: take nothing from " +
		"another day, and add nothing of your own." + archiveSearchDone + "]")
	return b.String()
}

// spanName names the time as a person would: one day, or the first and the last.
func spanName(ask pastAsk, span pastday.Span) string {
	from := pastday.Name(span.From, ask.now, ask.loc)
	if span.Days == 1 || span.To.Sub(span.From) < 24*time.Hour {
		return from
	}
	return "from " + from + " to " + pastday.Name(span.To.Add(-time.Minute), ask.now, ask.loc)
}

// pastDaySubjectNote is the note for "Какво ти казах вчера за обяда?": the messages of that time about
// the subject; found only on other days, it says so. "" when nothing anywhere holds the words: then the
// day itself is told.
func (o *Orchestrator) pastDaySubjectNote(ctx context.Context, ask pastAsk, span pastday.Span, words []string) string {
	rows, elsewhere, err := o.spokenAbout(ctx, ask, words)
	if err != nil {
		return ""
	}
	var then []db.SearchSpokenMessagesRow
	for _, r := range rows {
		if !r.CreatedAt.Before(span.From) && r.CreatedAt.Before(span.To) {
			then = append(then, r)
		}
	}
	hits, where := bestArchiveHits(then, words), "What was said about it then, newest first:\n"
	if len(hits) == 0 {
		if hits = bestArchiveHits(rows, words); len(hits) == 0 {
			return ""
		}
		where = "Nothing was said about it then. It was spoken of on other days, newest first:\n"
	}
	metrics.ArchiveRecall.WithLabelValues("found").Inc()
	var b strings.Builder
	b.WriteString(pastDayNoteStart)
	fmt.Fprintf(&b, "%s. The code searched everything the two of you have said for %s. %s%s", spanName(ask, span), quotedWords(words), elsewhere, where)
	writeSpokenHits(&b, hits, ask)
	b.WriteString("\nAnswer from these passages, in your own words, and when the day is not the one he named, say which it was. " +
		"What is not here you do not know: say so, and never invent what was said." + archiveSearchDone + "]")
	return b.String()
}

// dayLines are the lines of what was said, by conversation (and by day, of a longer time), cut to
// pastDayRunes: of many messages the longest of his, which hold what was told, in their order.
func dayLines(rows []db.ListSpokenMessagesRow, ask pastAsk, byDay bool) string {
	type block struct {
		title string
		rows  []db.ListSpokenMessagesRow
	}
	var blocks []*block
	at := map[string]*block{}
	for _, r := range rows {
		title := talkTitle(r.SessionID, r.Name, ask.session)
		if byDay {
			title = pastday.Name(r.CreatedAt, ask.now, ask.loc) + ", " + title
		}
		if at[title] == nil {
			at[title] = &block{title: title}
			blocks = append(blocks, at[title])
		}
		at[title].rows = append(at[title].rows, r)
	}
	his, hers := 0, 0
	for _, r := range rows {
		if r.Role == openai.ChatMessageRoleUser {
			his++
		} else {
			hers++
		}
	}
	room := pastDayRunes * 3 / 4
	keep, line := his, pastDayLineMax
	if his > 0 {
		line = min(max(room/his, pastDayLineMin), pastDayLineMax)
	}
	if his*line > room {
		keep = max(room/pastDayLineMin/len(blocks), 1) // of each block
	}
	own := 0
	if hers > 0 && (pastDayRunes-room)/hers >= pastDayLineMin/2 {
		own = min((pastDayRunes-room)/hers, pastDayOwnMax)
	}
	var b strings.Builder
	for _, bl := range blocks {
		chosen := longest(bl.rows, keep)
		if len(chosen) == 0 && own == 0 {
			continue
		}
		fmt.Fprintf(&b, "— %s:\n", bl.title)
		for i, r := range bl.rows {
			switch {
			case r.Role == openai.ChatMessageRoleUser && chosen[i]:
				fmt.Fprintf(&b, "%s he: %s\n", r.CreatedAt.In(ask.loc).Format("15:04"), archiveLine(r.Content, line))
			case r.Role != openai.ChatMessageRoleUser && own > 0:
				fmt.Fprintf(&b, "%s you: %s\n", r.CreatedAt.In(ask.loc).Format("15:04"), archiveLine(r.Content, own))
			}
		}
	}
	return b.String()
}

// longest are the places of his longest n messages among rows.
func longest(rows []db.ListSpokenMessagesRow, n int) map[int]bool {
	var his []int
	for i, r := range rows {
		if r.Role == openai.ChatMessageRoleUser {
			his = append(his, i)
		}
	}
	slices.SortStableFunc(his, func(a, b int) int {
		return utf8.RuneCountInString(rows[b].Content) - utf8.RuneCountInString(rows[a].Content)
	})
	out := map[int]bool{}
	for _, i := range his[:min(n, len(his))] {
		out[i] = true
	}
	return out
}

// saidOfTheDayLater is what he said of one day on the days after it: "вчера бях на работа, но вечерта си
// починах", written on the 20th, tells of the 19th, a day on which the two did not speak.
func (o *Orchestrator) saidOfTheDayLater(ctx context.Context, ask pastAsk, span pastday.Span) string {
	if span.Days != 1 {
		return ""
	}
	before := span.To.AddDate(0, 0, pastDayAfter)
	if ask.now.Before(before) {
		before = ask.now
	}
	rows, err := o.db.Queries.ListSpokenMessages(ctx, db.ListSpokenMessagesParams{UserID: ask.userID, Since: span.To, Before: before, RowLimit: pastDayRows})
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := 0
	for _, r := range rows {
		if r.Role != openai.ChatMessageRoleUser || n == pastDayAfterLines || asksAboutPastTalk(r.Content) || asksWhatHeDid(r.Content) {
			continue
		}
		of, ok := pastday.Read(r.Content, r.CreatedAt, ask.loc)
		if !ok || of.Days != 1 || of.From.Before(span.From) || !of.From.Before(span.To) {
			continue
		}
		if n == 0 {
			b.WriteString("\nWhat he told you of that day afterwards:\n")
		}
		fmt.Fprintf(&b, "- on %s: %s\n", pastday.Name(r.CreatedAt, ask.now, ask.loc), archiveLine(r.Content, pastDayLineMax))
		n++
	}
	return b.String()
}
