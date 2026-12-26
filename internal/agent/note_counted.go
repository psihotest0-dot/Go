package agent

import (
	"strings"
	"time"

	"go-monolith/internal/daycount"
	"go-monolith/internal/reminders"
)

// Days and hours counted by the code, next to a question that asks for them (2026-12-26, asked for by the owner).
//
// "Кой ден е вдругиден?" was told today's day 10 times of 10, "Колко дни остават до 15 януари?" 11 for 20, and
// at 17:10 a dough set at 15:00 for four hours was ready. With what the code counted next to the question: days
// 34 of 75 -> 75 of 75, hours 31 of 54 -> 54 of 54, and none of his 444 kept messages gets the note
// (go-monolith-backups\measurements\days_by_code_2026-12-26).

// countedNoteStart opens the note; withoutClosingNote finds it by it.
const (
	countedNoteStart = "\n\n[Note for the answer, not from the user: the server counted this by the calendar and the clock, so it is exact. " +
		"Take the day, the date or the time from it and do not count yourself:\n"
	countedNoteEnd = "Answer only what he asks, in your own words, in the language of his message.]"
)

// countedNote is the note with what the code counted for a message, "" for one that asks to count nothing;
// whole tells that nothing else has to be looked up for it.
func countedNote(message string, now time.Time) (note string, whole bool) {
	lines, whole := daycount.Read(strings.TrimSpace(withoutClosingNote(message)), now, reminders.Location())
	if len(lines) == 0 {
		return "", false
	}
	return countedNoteStart + "- " + strings.Join(lines, "\n- ") + "\n" + countedNoteEnd, whole
}

// hasExactTime tells that the note next to content has the time to the minute: the rounded hour under the
// message made "Имам влак в 18:40" at 17:10 one hour and 40 minutes, 4 times of 4.
func hasExactTime(content string) bool {
	return strings.Contains(content, countedNoteStart+"- "+daycount.Now)
}

// withoutCountedNote is content without the note.
func withoutCountedNote(content string) string {
	from := strings.LastIndex(content, countedNoteStart)
	if from < 0 {
		return content
	}
	end := strings.Index(content[from:], countedNoteEnd)
	if end < 0 {
		return content[:from]
	}
	return content[:from] + content[from+end+len(countedNoteEnd):]
}
