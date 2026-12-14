package agent

import (
	"fmt"
	"math"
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
// Like the closing note it is added to the copy of the message that goes to the model and never
// stored, and it stands after the history, so the cached start of the prompt does not change.
const timeGapNoteAfter = 3 * time.Hour

// timeGapNoteStart opens the note; withoutClosingNote finds it by it.
const timeGapNoteStart = "\n\n[Note for the answer, not from the user: time has passed. "

// timeGapNote is the note for a message written at at, after one written at before, answered
// at now: "" when the two messages are less than timeGapNoteAfter apart (or a time is unknown).
// The days are counted in now's location.
func timeGapNote(before, at, now time.Time) string {
	if before.IsZero() || at.IsZero() || now.IsZero() || at.Sub(before) < timeGapNoteAfter {
		return ""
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
	return timeGapNoteStart + fmt.Sprintf("The message before this one was %s, %s; now it is %s. "+
		"What was going on then is over unless the person says otherwise: do not carry on that moment as if it were still happening. "+
		"If something was going on or about to happen then, you may ask how it went or say you hope it went well.]",
		when, ago, now.Format("Monday, 02.01.2006, 15:04"))
}

// dayNumber is the calendar day of t in its location, as a count of days.
func dayNumber(t time.Time) int {
	y, m, d := t.Date()
	return int(time.Date(y, m, d, 12, 0, 0, 0, time.UTC).Unix() / 86400)
}

// timeGapNoteSpan is where the note timeGapNote added to content is, ok false when it has none.
func timeGapNoteSpan(content string) (from, to int, ok bool) {
	i := strings.LastIndex(content, timeGapNoteStart)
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
	if note := timeGapNote(c.HistoryAt[last-1], at, now); note != "" {
		c.History[last].Content += note
	}
	return c
}
