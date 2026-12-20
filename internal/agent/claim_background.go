package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/api"
)

// Work said to go on after the answer (plan item P152): the words are in claims/background.go,
// with the story of 2026-12-12. Here is what the turn did and whether the library is busy.

// lookOnlyTools only look, or start nothing: a turn that called nothing else has started no work
// that could go on after it. The plan of a task is a note of the steps (plan_set, plan_update):
// the server walks a task only after the person's yes, and then taskRunningNow says so - in the
// live check of 17:40 "Ще оставя всичко да се обработи до утре" came after a plan_set. A write, a
// page saved, a link added to the library (its processing does go on), a memory or a note kept are
// work.
var lookOnlyTools = map[string]bool{
	filesStubTool: true, listFilesTool: true, readFileTool: true, listDocumentsTool: true,
	searchDocumentsTool: true, readAttachmentTool: true, researchPageTool: true, planStubTool: true,
	planSetTool: true, planUpdateTool: true,
	"web_search": true, "web_fetch": true, "search": true, "search_memories": true, "search_knowledge_base": true,
}

// noteLastWords keeps what the model wrote in the round that ended the turn.
func (t *turnState) noteLastWords(words string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lastWords = words
}

// lastRoundWords is what the model wrote in the round that ended the turn, "" when it is not
// known (no turn, or the rounds ran out).
func (t *turnState) lastRoundWords() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastWords
}

// onlyLooked tells whether every call of the turn only looked (none at all included).
func onlyLooked(calls []openai.ToolCall) bool {
	for _, c := range calls {
		if !lookOnlyTools[c.Function.Name] {
			return false
		}
	}
	return true
}

// libraryBusy tells whether a file of the person is being processed now (cut into passages or
// distilled): then the code does work on, and sends a notice to Telegram when a file is done
// (4fa9b95), so "кодът обработва книгата" is true. Unknown counts as busy: no false correction.
func (o *Orchestrator) libraryBusy(ctx context.Context) bool {
	if o.distillation == nil {
		return false
	}
	userID, ok := ctx.Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		return true
	}
	files, err := o.distillation(ctx, userID, time.Now())
	if err != nil {
		slog.WarnContext(ctx, "the processing of the files could not be read; work said to go on is not corrected", "error", err)
		return true
	}
	for _, f := range files {
		if f.Job != "" || f.Status == "pending" || f.Status == "processing" {
			return true
		}
	}
	return false
}
