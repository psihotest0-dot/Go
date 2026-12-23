package codeanswers

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/jobs"
	"go-monolith/metrics"
)

// "Успя ли?" when no work was begun: the model said "Успях, разбира се! Натоварих всичко, за да си готов
// за следващата стъпка" (P176, 2026-12-22). It sees a question about its work and says that the work is
// done. Whether there was any is known: the last answer has the record of its tools, and there is the
// message it answered. Only the bare question is answered so; "успя ли да си починеш?" is talk.

// bareStatusQuestion is a question about the work that names none.
var bareStatusQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:е|ами|и|а|хей|лили|кажи)[,\s]+){0,2}` +
	`(?:успя(?:ла)?\s+ли|стана\s+ли|готово\s+ли(?:\s+е)?|свърши\s+ли|приключи\s+ли|докъде\s+(?:стигна|си)|до\s+къде\s+(?:стигна|си)|` +
	`did\s+you\s+(?:finish|manage)(?:\s+it)?|is\s+it\s+(?:done|ready))(?:[,\s]+лили)?\s*[?!.\s]*$`)

// planStatusQuestion asks how far "the plan" is and names no other: with no plan in the conversation she
// told of a plan of his for the holidays, made up from the talk before, 2 times of 2 (P182, 2026-12-23).
var planStatusQuestion = regexp.MustCompile(`(?i)^\s*(?:(?:е|ами|и|а|хей|лили|кажи)[,\s]+){0,2}(?:докъде|до\s+къде)\s+` +
	`(?:(?:стигна(?:ла)?|стигнахме|си|сме)\s+с(?:ъс)?\s+(?:плана|задачата)|е\s+(?:планът|плана|задачата))(?:[,\s]+лили)?\s*[?!.\s]*$`)

// noPlanText is the answer to it.
const noPlanText = "Кое имаш предвид? В този разговор нямам започнат план или задача. Кажи ми какво да направя и започвам."

// nothingBegan is the answer of the code to a bare "успя ли?" with no work behind it, "" when there was
// some, or when it cannot be told.
func (a *Answers) nothingBegan(ctx context.Context, in Input) string {
	if in.Plan == nil && planStatusQuestion.MatchString(in.Message) {
		metrics.UserFileOps.WithLabelValues("status", "none").Inc()
		return noPlanText
	}
	if in.Plan != nil || !bareStatusQuestion.MatchString(in.Message) {
		return ""
	}
	// A book he sent may be on its way into the library: that is work, and no answer tells of it.
	if a.libraryWorks(ctx, in.UserID) {
		return ""
	}
	if in.Last == nil {
		metrics.UserFileOps.WithLabelValues("status", "none").Inc()
		return "Кое имаш предвид? В този разговор още не съм започвала нищо. Кажи ми какво ти трябва и започвам."
	}
	// A tool, an answer of the code or an answer from before the records: something was done, or it is not
	// known that nothing was. Passages of the books alone are no work: the code put them next to talk of a
	// feeling (books_lift.go), and "Стана ли?" after "Днес съм малко уморен" got "Да, стана!" (2026-12-23).
	if !in.Last.ToolLog.Valid || strings.TrimSpace(in.Last.ToolLog.String) != "" {
		return ""
	}
	said, asked := in.Last.Content, questionBeforeLast(in.History)
	if claims.PromisesWork(said) || claims.MentionsFile(said) || claims.BackgroundWork(said) || asks.ToWrite(asked) || asks.ForManySteps(asked) || asksToDo.MatchString(asked) {
		return ""
	}
	metrics.UserFileOps.WithLabelValues("status", "none").Inc()
	return "Кое имаш предвид? Не съм започвала нищо, което да довърша — последно само си говорихме. Кажи ми какво ти трябва и започвам."
}

// libraryWorks tells whether a file of the person is being processed now, or that it cannot be read.
func (a *Answers) libraryWorks(ctx context.Context, userID uuid.UUID) bool {
	if a.Distillation == nil {
		return false
	}
	files, err := a.Distillation(ctx, userID, time.Now())
	if err != nil {
		slog.WarnContext(ctx, "the processing of the files could not be read; the model answers", "err", err)
		return true
	}
	return slices.ContainsFunc(files, func(f jobs.DistillationFile) bool {
		return f.Job != "" || f.Status == "pending" || f.Status == "processing"
	})
}

// asksToDo: the message before asked for something to be done, so "успя ли?" is about that.
var asksToDo = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:направи|намери|потърси|провери|виж|изчисли|сметни|преведи|прочети|отвори|добави|свали|изтегли|пусни|спри|включи|изключи|опитай|пробвай|` +
	`можеш\s+ли\s+да|искам\s+да\s+ми|find|search|check|look|translate|read|open|download|try|can\s+you)(?:[^\p{L}]|$)`)
