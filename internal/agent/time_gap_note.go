package agent

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// How long ago the conversation was last spoken in (plan item P161).
//
// The messages of the history carry no time, and the date of the system prompt is only "about
// 21:00". So a message written in the morning after an evening talk reads to the model as the
// next line of that talk: on 2026-12-14 the owner wrote in Telegram the day after, and Lili went
// on as if no time had passed. When the person's message comes timeGapNoteAfter or more after
// the message before it, the code says so next to it: when the one before was, how long ago, and
// the time now to the minute (the prompt's date is only the hour: "около 20:00" for a show that
// had started at 20:15, P161). With only "that moment is over" she dropped the old moment
// altogether (live, 3 of 3); the owner wanted her to ask how it went, so the note allows that.
//
// Only a greeting gets those two sentences ("that moment is over", "you may ask how it went"). A
// message with news of its own read them as being about ITSELF: after a pause, "Утре в 11 водя
// котката на ветеринар" was answered "Надявам се, че всичко е минало добре при ветеринара", 16 of
// 20 made-up messages; with both times ("the message before was yesterday at 21:20; now it is…")
// still 2-3 of 20, with the time now alone 0 of 20, and yesterday's moment taken as still going on
// 1 of 20 (measured 2026-12-18, go-monolith-backups\measurements\ahead_2026-12-18, runs 8-9). Such
// a message gets the time now alone (timeNowNoteStart).
//
// Like the closing note it is added to the copy of the message that goes to the model and never
// stored, and it stands after the history, so the cached start of the prompt does not change.
const timeGapNoteAfter = 3 * time.Hour

// timeGapNoteStart opens the note; withoutClosingNote finds it by it.
const timeGapNoteStart = "\n\n[Note for the answer, not from the user: time has passed. "

// timeNowNoteStart opens the note of a message with news after a pause: the time now alone.
const timeNowNoteStart = "\n\n[Note for the answer, not from the user: it is now "

// timeGapNote is the note for message, written at at, after one written at before, answered at
// now: "" when the two messages are less than timeGapNoteAfter apart (or a time is unknown).
// The days are counted in now's location.
func timeGapNote(message string, before, at, now time.Time) string {
	if before.IsZero() || at.IsZero() || now.IsZero() || at.Sub(before) < timeGapNoteAfter {
		return ""
	}
	if !isGreeting(message) {
		return timeNowNoteStart + now.Format("Monday, 02.01.2006, 15:04") + ".]"
	}
	before = before.In(now.Location())
	days := dayNumber(now) - dayNumber(before)
	var when string
	switch {
	case days == 0:
		when = "earlier today at " + before.Format("15:04")
	case days == 1:
		when = "yesterday (" + before.Format("Monday") + ") at " + before.Format("15:04")
	case days < 7:
		when = "on " + before.Format("Monday, 02.01") + ", at " + before.Format("15:04")
	default:
		when = "on " + before.Format("02.01.2006") + ", at " + before.Format("15:04")
	}
	gap := now.Sub(before)
	var ago string
	if gap < 48*time.Hour {
		ago = fmt.Sprintf("about %d hours ago", int(math.Round(gap.Hours())))
	} else {
		ago = fmt.Sprintf("%d days ago", days)
	}
	times := fmt.Sprintf("The message before this one was %s, %s; now it is %s.", when, ago, now.Format("Monday, 02.01.2006, 15:04"))
	return timeGapNoteStart + times + " " +
		"What was going on then is over unless the person says otherwise: do not carry on that moment as if it were still happening. " +
		"If something was going on or about to happen then, you may ask how it went or say you hope it went well.]"
}

// greetingMaxWords: a message this short with no word of a time or a plan only opens the talk
// ("Лили", "Ехо", "Оп, добър вечер").
const greetingMaxWords = 4

// timeOrPlanWords: a short message that says when something is, or what he is about to do, brings
// news ("утре съм на зъболекар"), not a greeting.
var timeOrPlanWords = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ще|утре|днес|довечера|вдругиден|вчера|сега|отивам|тръгвам|излизам|понеделник|вторник|сряда|четвъртък|петък|събота|неделя)(?:[^\p{L}]|$)|\d`)

// isGreeting tells whether message only opens the talk after a pause: light talk, or a few words
// with no time or plan in them.
func isGreeting(message string) bool {
	if isLightTalk(message) {
		return true
	}
	return len(strings.Fields(message)) <= greetingMaxWords && !timeOrPlanWords.MatchString(message)
}

// dayNumber is the calendar day of t in its location, as a count of days.
func dayNumber(t time.Time) int {
	y, m, d := t.Date()
	return int(time.Date(y, m, d, 12, 0, 0, 0, time.UTC).Unix() / 86400)
}

// timeGapNoteSpan is where the note timeGapNote added to content is, ok false when it has none.
func timeGapNoteSpan(content string) (from, to int, ok bool) {
	i := max(strings.LastIndex(content, timeGapNoteStart), strings.LastIndex(content, timeNowNoteStart))
	if i < 0 {
		return 0, 0, false
	}
	end := strings.Index(content[i:], ".]")
	if end < 0 {
		return 0, 0, false
	}
	return i, i + end + len(".]"), true
}

// withoutTimeGapNote is content without the note timeGapNote added to it.
func withoutTimeGapNote(content string) string {
	if from, to, ok := timeGapNoteSpan(content); ok {
		return content[:from] + content[to:]
	}
	return content
}

// timeGapNoteIn is the note timeGapNote added to content, "" when it has none.
func timeGapNoteIn(content string) string {
	if from, to, ok := timeGapNoteSpan(content); ok {
		return content[from:to]
	}
	return ""
}

// withTimeGapNote puts the note next to the last message of the history when it is the person's
// and came timeGapNoteAfter or more after the message before it. A regeneration gets the same
// note as the answer it replaces, with the time of now.
func withTimeGapNote(c chatContext, now time.Time) chatContext {
	last := len(c.History) - 1
	if last < 1 || c.History[last].Role != openai.ChatMessageRoleUser || len(c.HistoryAt) != len(c.History) {
		return c
	}
	at := c.HistoryAt[last]
	if at.IsZero() {
		at = now
	}
	if note := timeGapNote(c.History[last].Content, c.HistoryAt[last-1], at, now); note != "" {
		c.History[last].Content += note
	}
	return c
}
