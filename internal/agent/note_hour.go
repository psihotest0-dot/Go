package agent

import (
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"
)

// The hour stands under the person's message, not in the system prompt (2026-12-26, asked for by the owner).
//
// It stood in the line of the date, before the summary, the rules, the tools and the history. The local model
// reuses a request only up to the first difference, so every changed hour made it read the whole talk again:
// 12 of 61 answers, 2.3 to 5 s to the first word instead of 0.45. Ten turns of a real talk with the hour
// changed at each: read whole 9 of 9, with the hour under the message 0 of 9, the first word 2640 -> 469 ms
// (go-monolith-backups\measurements\hour_out_2026-12-26). In a system message before the person's, where the
// memories go (turn_context.go), it read 27 % more in every turn, under it 5 %.
//
// The day stays in the prompt: it changes once a day, and the weekday is what the model counts from.
//
// It is in every request, as the date is, so it is no step of the passport (package passport) and does not open
// like the notes that are. A message with the note of a pause, or with the hours the code counted for it
// (note_counted.go), has the time to the minute in it already.
const hourNoteStart = "\n\n[Time now, not from the user: about "

const hourNoteEnd = ":00.]"

// withHourNote is content, the last message of the request, with the hour of now under it.
func withHourNote(content string, now time.Time) string {
	if _, _, ok := timeGapNoteSpan(content); ok || hasExactTime(content) {
		return content
	}
	return content + hourNoteStart + now.Format("15") + hourNoteEnd
}

// withoutHourNote is content without the note withHourNote added to it.
func withoutHourNote(content string) string {
	i := strings.LastIndex(content, hourNoteStart)
	if i < 0 {
		return content
	}
	end := i + len(hourNoteStart) + len("15") + len(hourNoteEnd)
	if end > len(content) || !strings.HasSuffix(content[:end], hourNoteEnd) {
		return content
	}
	return content[:i] + content[end:]
}

// hourGoesBelow tells whether history ends with the person's message, under which the hour can stand; else it
// stays in the system prompt.
func hourGoesBelow(history []openai.ChatCompletionMessage) bool {
	return len(history) > 0 && history[len(history)-1].Role == openai.ChatMessageRoleUser
}
