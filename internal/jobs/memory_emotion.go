package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/riverqueue/river"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/db"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
	"go-monolith/metrics"
)

// MemoryEmotionArgs is the periodic job of P155 (MEMORY_EMOTION_ENABLED): the local model says how
// emotionally strong every memory is for him (1-10) and its tone (painful, warm, neutral). The
// weight takes part in which memories come into the profile and in the memory search; the nightly
// facts stored every memory with importance 1, so a fear of his weighed as much as a food he likes.
// Measured before the code (go-monolith-backups\measurements\p155_2026-12-20, prompt v2 of
// weigh.py): his 3 heavy memories 3/3 at 7+, his 14 light ones 14/14 at 3 or less, tone 20/20, the
// same answer on every repeat, 0.56 s a memory.
type MemoryEmotionArgs struct{}

func (MemoryEmotionArgs) Kind() string { return "memory_emotion" }

const (
	// memoryEmotionInterval is how often the job looks for memories without a weight.
	memoryEmotionInterval = 5 * time.Minute
	// memoryEmotionPerRun bounds the memories one run weighs, one short request each.
	memoryEmotionPerRun = 10
	// memoryEmotionSourceRunes bounds his message that goes with a memory.
	memoryEmotionSourceRunes = 1200
	// Results of a memory, the labels of the metric memory_emotion_total.
	emotionStored  = "weighed"
	emotionChanged = "changed" // the text changed or the memory went while the model worked
	emotionFailed  = "failed"  // the model failed or answered nonsense; the next run tries again
)

// memoryEmotionPrompt is the measured prompt v2 of weigh.py (2026-12-20). The sentence on plain
// facts and tastes is what moved his light memories from 11/14 to 14/14.
const memoryEmotionPrompt = "You read one stored memory about a man (and, if given, the message he wrote when it was saved). " +
	"Judge how emotionally strong this memory is FOR HIM: how much feeling it carries in his life, not how important the fact is. " +
	"Plain facts, tastes, likes, hobbies and small pleasures are weak (1-3), even when they are pleasant. " +
	"Things that touch fear, loss, health, loneliness, shame, love, pride or deep joy are strong (7-10). " +
	"Also say the tone: painful (fear, loss, worry, sadness, struggle), warm (joy, love, pride, closeness) or neutral. " +
	"Answer only with the JSON."

// memoryEmotionTones are the tones the model may give, the CHECK of the column.
var memoryEmotionTones = []string{"painful", "warm", "neutral"}

var memoryEmotionSchema = func() json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"type": "object",
		"properties": map[string]any{
			"weight": map[string]any{"type": "integer", "minimum": 1, "maximum": 10},
			"tone":   map[string]any{"type": "string", "enum": memoryEmotionTones},
		},
		"required":             []string{"weight", "tone"},
		"additionalProperties": false,
	})
	return raw
}()

// memoryEmotionAnswer is the model's answer.
type memoryEmotionAnswer struct {
	Weight int    `json:"weight"`
	Tone   string `json:"tone"`
}

// MemoryEmotionWorker weighs memories; see MemoryEmotionArgs.
type MemoryEmotionWorker struct {
	river.WorkerDefaults[MemoryEmotionArgs]
	dbClient  *db.Database
	llmClient llm.LLMClient
}

func NewMemoryEmotionWorker(dbClient *db.Database, llmClient llm.LLMClient) *MemoryEmotionWorker {
	return &MemoryEmotionWorker{dbClient: dbClient, llmClient: llmClient}
}

func (w *MemoryEmotionWorker) Timeout(*river.Job[MemoryEmotionArgs]) time.Duration {
	return 10 * time.Minute
}

// Work weighs the next memories without a weight. A failure is logged and counted, and the job
// itself succeeds: the memory keeps no weight and the next run takes it again.
func (w *MemoryEmotionWorker) Work(ctx context.Context, _ *river.Job[MemoryEmotionArgs]) error {
	// Background work: the chat keeps its slot of the model.
	ctx = llm.WithBackground(ctx)
	rows, err := w.dbClient.Queries.GetMemoriesWithoutEmotion(ctx, memoryEmotionPerRun)
	if err != nil {
		return fmt.Errorf("failed to read the memories without a weight: %w", err)
	}
	weighed := 0
	for _, row := range rows {
		if ctx.Err() != nil {
			return nil
		}
		answer, err := w.weigh(ctx, row.Content, row.SourceText)
		if err != nil {
			slog.Error("the model gave no weight for a memory; the next run tries again", "memory_id", row.ID, "error", err)
			metrics.MemoryEmotion.WithLabelValues(emotionFailed).Inc()
			continue
		}
		n, err := w.dbClient.Queries.SetMemoryEmotion(ctx, db.SetMemoryEmotionParams{
			EmotionWeight: int16(answer.Weight), EmotionTone: answer.Tone,
			ID: row.ID, UserID: row.UserID, ContentHash: row.ContentHash,
		})
		switch {
		case err != nil:
			slog.Error("could not store the weight of a memory", "memory_id", row.ID, "error", err)
			metrics.MemoryEmotion.WithLabelValues(emotionFailed).Inc()
		case n == 0:
			metrics.MemoryEmotion.WithLabelValues(emotionChanged).Inc()
		default:
			metrics.MemoryEmotion.WithLabelValues(emotionStored).Inc()
			weighed++
		}
	}
	if len(rows) > 0 {
		slog.Info("memory weights", "memories", len(rows), "weighed", weighed)
	}
	return nil
}

// memoryEmotionMessage is the user message of the request: the memory and, when there is one, the
// message he wrote when it was saved, as in the measurement.
func memoryEmotionMessage(content, source string) string {
	msg := "Memory: " + strings.Join(strings.Fields(content), " ")
	if source = strings.Join(strings.Fields(source), " "); source != "" {
		msg += "\nHis message when it was saved: " + textutil.Fit(source, memoryEmotionSourceRunes)
	}
	return msg
}

// weigh asks the model for the weight and tone of one memory and checks the answer.
func (w *MemoryEmotionWorker) weigh(ctx context.Context, content, source string) (memoryEmotionAnswer, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	resp, err := w.llmClient.ChatWithJSONSchema(reqCtx, openai.ChatCompletionRequest{
		Messages: []openai.ChatCompletionMessage{
			{Role: openai.ChatMessageRoleSystem, Content: memoryEmotionPrompt},
			{Role: openai.ChatMessageRoleUser, Content: memoryEmotionMessage(content, source)},
		},
		//lint:ignore SA1019 llama-server reads max_tokens; max_completion_tokens is OpenAI's own name.
		MaxTokens:   60,
		Temperature: 0,
		// As measured: thinking off, the answer is the JSON alone.
		ChatTemplateKwargs: map[string]any{"enable_thinking": false},
	}, memoryEmotionSchema)
	if err != nil {
		return memoryEmotionAnswer{}, err
	}
	if len(resp.Choices) == 0 {
		return memoryEmotionAnswer{}, fmt.Errorf("the model gave no answer")
	}
	return parseMemoryEmotion(resp.Choices[0].Message.Content)
}

// parseMemoryEmotion reads the model's answer; a weight outside 1-10 or an unknown tone is an error,
// not a guess.
func parseMemoryEmotion(content string) (memoryEmotionAnswer, error) {
	var answer memoryEmotionAnswer
	if err := json.Unmarshal([]byte(textutil.StripCodeFence(content)), &answer); err != nil {
		return answer, fmt.Errorf("the answer is not the JSON asked for (%d characters): %w", len(content), err)
	}
	if answer.Weight < 1 || answer.Weight > 10 {
		return answer, fmt.Errorf("weight %d is outside 1-10", answer.Weight)
	}
	answer.Tone = strings.ToLower(strings.TrimSpace(answer.Tone))
	for _, t := range memoryEmotionTones {
		if answer.Tone == t {
			return answer, nil
		}
	}
	return answer, fmt.Errorf("unknown tone %q", answer.Tone)
}

// memoryEmotionJob is the periodic job (every five minutes).
func memoryEmotionJob() *river.PeriodicJob {
	return river.NewPeriodicJob(
		river.PeriodicInterval(memoryEmotionInterval),
		func() (river.JobArgs, *river.InsertOpts) {
			return MemoryEmotionArgs{}, &river.InsertOpts{
				Queue: "memory",
				UniqueOpts: river.UniqueOpts{
					ByArgs:  true,
					ByState: uniqueWhileInFlightStates(),
				},
			}
		},
		nil,
	)
}
