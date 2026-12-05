package agent

import (
	"go-monolith/internal/db"
)

// Lili's diary in her prompt (P112 B3). The diary job (jobs/diary.go) writes what she learns about
// herself from his praise and corrections; the newest entries stand in the system prompt next to
// the notes on how we talk, as her own notes: the lesson first (it is what changes how she
// answers), then the event, so that she can mention it in her words when it fits (the owner's
// decision 2 of 2026-12-05). The section changes only when an entry is written, so the shared
// beginning of the prompt stays the same from turn to turn.

// diaryPromptEntries is how many of the newest entries the prompt holds.
const diaryPromptEntries = 3

// diaryPromptItems are the entries as the prompt lists them, the newest first (the budget keeps a
// prefix: the newest stay).
func diaryPromptItems(entries []db.LiliDiary) []string {
	items := make([]string, 0, len(entries))
	for _, e := range entries {
		items = append(items, e.Lesson+" (случка: "+e.Event+")")
	}
	return items
}
