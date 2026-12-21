package codeanswers

import (
	"strings"
)

// ToolLogSeparator joins the lines of a record when it is stored.
const ToolLogSeparator = "\n"

// toolLogNotePrefix starts the note; an answer of the model that copies it is cut there
// (sanitizeAssistantText), so the model cannot write a record of its own.
const toolLogNotePrefix = "[System record of the tools of this answer"

// ToolLogNoteHead is the note up to the record itself (see HistoryToolNote).
const ToolLogNoteHead = toolLogNotePrefix + ", not written by you and not seen by the user: "

// CodeAnswerLog is the record of an answer the code wrote with no model (turnState.statusAnswerText:
// a kept bill, "платих 1", a reminder, "успя ли?"). "Регенерирай" on such an answer says it again
// instead of running the message through the code a second time (HandleRegenerate): on 2026-11-26
// the regeneration of "платих 1" marked the next unpaid bill, which had become the first. The
// model does not see it: the prompt stays what it was (HistoryToolNote).
const CodeAnswerLog = "code: answered by the server, no model"

// HistoryToolNote is what the model reads after one of its answers in the history: what the tools
// of that turn did. log is the stored record ("" when the turn called no tool). An answer stored
// before the record existed has none (NULL) and gets no note: what its tools did is not known.
// An answer without tools gets none either: a note "no tool was called" under every answer was
// measured (2026-11-21) and helped one of six points, on a small sample, for the room of the
// history it takes; the empty record is kept so that it can be shown later.
func HistoryToolNote(log string) string {
	log = strings.TrimSpace(log)
	if log == "" || log == CodeAnswerLog {
		return ""
	}
	return "\n\n" + ToolLogNoteHead + strings.Join(strings.Split(log, ToolLogSeparator), "; ") + ".]"
}
