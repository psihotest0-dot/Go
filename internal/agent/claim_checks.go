package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/claims"
	"go-monolith/internal/agent/passport"
	"go-monolith/metrics"
)

// The checks of a finished answer: the line the server puts under an answer that says what the
// tools of its turn did not do. They are one ordered list. Each looks at the same facts of the
// turn, and the first one that finds the answer wrong puts its line under it; the rest are not
// asked, so an answer gets at most one "⚠️", the one that matters most coming first. A check is
// added, measured or taken out on its own.
//
// Before the checks the turn may have been asked again (answer_retries.go: an answer that claimed a
// write, a look or a memory, with no tool called, is retried with the tools for it); the checks
// see the answer that is kept. After them comes the list of the links that were not added to the
// library (libraryReport), which is a report, not a correction, and is there whatever they say.

// answerFacts is what the checks of an answer look at.
type answerFacts struct {
	content  string
	executed []openai.ToolCall
	// userMessage is the person's last message, as written (without the notes for the model).
	userMessage string
	// userNamedFile: the message names a file.
	userNamedFile bool
	// before is the answer the message follows, with the record of its tools.
	before string
	turn   *turnState
}

// answerCheck is one check of a finished answer.
type answerCheck struct {
	name string
	// fileTools: a check of what is said about the user's files; it runs only when the file
	// tools are on (with them off there is nothing such an answer could have done).
	fileTools bool
	// note is the line under an answer the check finds wrong, "" when it passes.
	note func(ctx context.Context, o *Orchestrator, f answerFacts) string
	// logMsg, op and result are what is logged and counted (user_files_operations_total) when
	// the check puts its line under an answer.
	logMsg     string
	op, result string
}

// answerChecks are the checks, in the order they are asked.
var answerChecks = []answerCheck{
	{
		// "Записах правилото" over a proposal that waits for his yes (P176). Not when the answer says
		// that it waits.
		name: "waits", op: "claim", result: "corrected",
		logMsg: "the answer says that what waits for a yes is saved; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if len(f.turn.madeProposals()) > 0 && claims.SaysSaved(f.content) && !asksToConfirm.MatchString(f.content) {
				return claims.WaitsCorrection
			}
			return ""
		},
	},
	{
		// "Записах го" / "изтрих го" and no file tool wrote (see guard_files.go). A write left for the
		// person to confirm is no false claim: "Подготвих резюме в резюмета.md - потвърди" got the
		// correction "не е извикан инструмент" four times in the live check of 2026-11-28.
		name: "claim", fileTools: true, op: "claim", result: "corrected",
		logMsg: "the answer claims a change of the files that did not happen; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			note := claims.FileChange(f.content, f.turn.writeBacked(), f.userNamedFile && len(f.executed) == 0)
			if note == "" && len(f.executed) == 0 && !asksToRemember(f.userMessage) && claims.SavedToNotes(f.content) {
				note = claims.WriteCorrection
			}
			if note == "" && fileLeftOut(f.userMessage, f.content, f.executed, f.turn) {
				note = claims.WriteCorrection
			}
			if note == claims.RemovalCorrection && f.turn.writeBacked() && asks.ToTakeOutOfFile(f.userMessage) {
				return "" // "изтрих хляба от списъка": a part of the file, in the text that is proposed
			}
			return note
		},
	},
	{
		// Work promised for later or said to be going on, and no tool of any kind called (P53).
		name: "stall", fileTools: true, op: "stall", result: "corrected",
		logMsg: "the answer promises work for later and no tool was called; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			// While the server walks a task of the conversation, work does go on (task_run.go).
			if len(f.executed) == 0 && (claims.PromisesWork(f.content) || claims.PromisesFile(f.content)) && !f.turn.taskRunningNow() {
				return claims.StallCorrection
			}
			return ""
		},
	},
	{
		// Work said to go on after the answer, in any words, or a promise to tell later how far it
		// is, after a turn that only looked (P152, claim_background.go): "в момента обработвам
		// файловете" after a list_files of the retry, "кодът работи върху библиотеката" with no call.
		// Not while the server walks a task or a file of the person is being processed.
		name: "background", fileTools: true, op: "stall", result: "corrected",
		logMsg: "the answer says work goes on after it and the turn only looked; a correction is added",
		note: func(ctx context.Context, o *Orchestrator, f answerFacts) string {
			if !onlyLooked(f.executed) || f.turn.taskRunningNow() {
				return ""
			}
			// The words after the last tools: "Проверявам библиотеката…" before a call of the same
			// turn was true (the live check of 17:40, "Ще започна веднага с изброяването на книгите").
			words := f.turn.lastRoundWords()
			if strings.TrimSpace(words) == "" {
				words = f.content
			}
			if !claims.PromisesWork(words) && !claims.PromisesFile(words) && !claims.BackgroundWork(words) {
				return ""
			}
			// The library may be processed for hours: only words about it are let be then.
			if claims.AboutTheLibrary(words) && o.libraryBusy(ctx) {
				return ""
			}
			return claims.BackgroundCorrection
		},
	},
	{
		// A request to change a file, no tool called, and an answer that neither asks nor
		// refuses: the retry could not be made, or made no call. Nothing was written.
		name: "ignored", fileTools: true, op: "stall", result: "corrected",
		logMsg: "the message asked for a file change and the answer did nothing about it; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if len(f.executed) == 0 && !asks.ForStatus(f.userMessage) && asks.ToWrite(f.userMessage) && claims.LeavesTheWork(f.content) {
				return claims.WriteCorrection
			}
			return ""
		},
	},
	{
		// "Успя ли?" - "Да, успях", and no file was changed since the person's earlier messages (P54).
		name: "status", fileTools: true, op: "status", result: "corrected",
		logMsg: "the answer to a question about the work says it is done and no file was changed; a correction is added",
		note: func(ctx context.Context, o *Orchestrator, f answerFacts) string {
			if o.statusClaimUnbacked(ctx, f.turn, f.userMessage, f.content, len(f.executed) > 0) {
				return claims.StatusCorrection
			}
			return ""
		},
	},
	{
		// "Махни го" and "изтривам го веднага": no tool of the model removes anything (claim_remove.go).
		name: "remove_claim", op: "remove_claim", result: "corrected",
		logMsg: "the answer says it removes something and no tool removes anything; a correction is added",
		note: func(_ context.Context, o *Orchestrator, f answerFacts) string {
			if asksToRemoveIt(f.userMessage) && claims.ToRemove(f.content) {
				return claims.RemoveCorrection
			}
			return falseRemoval(f, o.hasFileGroup())
		},
	},
	{
		// "Търсих в библиотеката…" with no tool called, where the turn could not be asked again
		// with the tools of that place (guard_lookup.go).
		name: "lookup", op: "lookup", result: "corrected",
		logMsg: "the answer says it looked somewhere and no tool was called; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if len(f.executed) == 0 {
				switch lookupClaim(f.content, f.userMessage) {
				case "":
				case claims.IntoLibrary:
					return claims.AddCorrection
				default:
					return claims.LookupCorrection
				}
			}
			return ""
		},
	},
	{
		// "Запомних го" and nothing saved, where the turn could not be asked again with create_memory
		// (claim_memory.go).
		name: "memory_claim", op: "memory_claim", result: "corrected",
		logMsg: "the answer says it remembered something and nothing was saved; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			// With a rule or a note proposed, "Запомних го" is of that one (the check "waits").
			if len(f.turn.madeProposals()) == 0 && unbackedMemoryClaim(f.content, f.userMessage, f.executed) {
				return claims.MemoryCorrection
			}
			return ""
		},
	},
	{
		// "Не, сбърках, без мед го пия" right after a memory was saved, and "коригирам веднага" with nothing
		// saved (claims/memory.go).
		name: "memory_fix", op: "memory_claim", result: "corrected",
		logMsg: "the answer says it corrected a memory and nothing was changed; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if len(f.executed) == 0 && savedMemory.MatchString(f.before) && claims.CorrectsIt(f.content) {
				return claims.MemoryFixCorrection
			}
			return ""
		},
	},
	{
		// "Пуснах го и работи" about attached code nobody ran (attachment_run.go).
		name: "code_run", op: "code_run", result: "corrected",
		logMsg: "the answer says the attached code was run and it was not; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if f.turn.saysRunUnbacked(f.content) {
				return notRunCorrection
			}
			return ""
		},
	},
	{
		// "Записах в базата", "ще те напомня седмица преди": the model keeps no bill and sets no
		// reminder, the code does (claims/bill.go).
		name: "bill_claim", op: "bill_claim", result: "corrected",
		logMsg: "the answer says a bill or a reminder was kept, and the model keeps neither; a correction is added",
		note: func(_ context.Context, o *Orchestrator, f answerFacts) string {
			if f.turn.hasAgenda() {
				// The answer tells of what is kept; only "Записах го" with a day is no telling.
				if !claims.NotedFor(f.content) && (len(f.executed) > 0 || !claims.AtAnHour(f.content)) {
					return ""
				}
				return claims.BillCorrection
			}
			if claims.OnlyNotedFor(f.content) && o.keepsEventOf(f.userMessage) {
				return ""
			}
			if claims.BillOrReminder(f.content, len(f.executed) > 0) && !(removedByTheCode.MatchString(f.before) && claims.RemovesIt(f.content)) {
				// "Сложи и яйца в списъка" is no bill, and a list the answer shows has what it says.
				if o.hasFileGroup() && claims.AboutList(f.userMessage, f.content) {
					if claims.ShowsList(f.content) {
						return ""
					}
					return claims.ListCorrection
				}
				return claims.BillCorrection
			}
			return ""
		},
	},
	{
		// "Около 12 евро" after a search that gave no price, still there in the second answer or where it
		// could not be asked for again, and "180 градуса" that no passage of the books says (guard_numbers.go).
		name: "numbers", op: "numbers", result: "corrected",
		logMsg: "the answer gives a number that is not in what was read; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			if numbers := numbersOfTheWeb(f.turn, f.content, f.executed).Unfounded; len(numbers) > 0 {
				return fmt.Sprintf(numbersCorrection, named(numbers))
			}
			if numbers := numbersOfTheBooks(f.turn, f.content, f.executed).Unfounded; len(numbers) > 0 {
				return fmt.Sprintf(bookNumbersCorrection, named(numbers))
			}
			return ""
		},
	},
	{
		// "Днес е неделя" on a Saturday (claims/weekday.go).
		name: "weekday", op: "weekday", result: "corrected",
		logMsg: "the answer names another day of the week as today; a correction is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			return claims.WrongWeekday(f.content, time.Now())
		},
	},
	{
		// An "extraction" of a source no tool opened (claim_extraction.go). Not under an answer
		// that has a "⚠️" of its own already.
		name: "extraction", op: "extraction", result: "noted",
		logMsg: "the answer delivers an extraction of a source and the turn opened none; a note is added",
		note: func(_ context.Context, _ *Orchestrator, f answerFacts) string {
			return unbackedExtraction(f.content, f.executed, strings.Contains(f.content, "⚠️"))
		},
	},
}

// checkAnswer is the line of the first check that finds the answer wrong, or "" when none does.
func (o *Orchestrator) checkAnswer(ctx context.Context, f answerFacts) string {
	fileTools := o.hasFileGroup()
	for _, c := range answerChecks {
		if c.fileTools && !fileTools {
			continue
		}
		if note := c.note(ctx, o, f); note != "" {
			slog.WarnContext(ctx, c.logMsg, "check", c.name,
				"answer_runes", utf8.RuneCountInString(f.content), "tools_called", len(f.executed))
			metrics.UserFileOps.WithLabelValues(c.op, c.result).Inc()
			passport.From(ctx).Used(passport.StepCheck, c.name)
			return note
		}
	}
	passport.From(ctx).No(passport.StepCheck, time.Time{})
	return ""
}
