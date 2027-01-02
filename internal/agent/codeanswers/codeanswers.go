package codeanswers

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/attachments"
	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/future"
	"go-monolith/internal/llm"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
)

// Answers is what the answers of the code work with. The agent makes one for the turn from what it
// has now; nil or false is off, and an answer that needs it leaves the message to the model.
type Answers struct {
	DB        *db.Database
	Retrieval *retrieval.RetrievalService
	// LLM is the local model: it reads a reference of a source for the search (research.go).
	LLM llm.LLMClient
	// Tools are the tools of the turn. An answer that opens links, searches the internet or lists
	// files asks them whether they can (linkProber, webSearcher, scholarSearcher, filesLister,
	// folderLister).
	Tools       any
	Attachments *attachments.Service
	// Bot answers "какво прави ботът?" (bot.go).
	Bot BotReporter
	// Distillation reads how far the distillation of the files is (distillation.go).
	Distillation DistillationReader
	Bills        *bills.Service
	Reminders    *ReminderDesk
	// Future keeps the events of the person's future (future.go).
	Future *future.Store
	// Proposals decides the writes the model proposed (proposal_yes.go).
	Proposals ProposalDesk
	// RunPlans keeps the plans of the tasks the server walks, and Runner walks them (task_run.go).
	RunPlans *taskplan.Store
	Runner   TaskRunWaker
	// Papers makes documents and letters with them, nil when it is off (papers.go).
	Papers *PaperDesk
	// Letters sends the letters after a yes, nil when she cannot: they are then opened in the browser (letter.go).
	Letters *LetterDesk
	// PaperKind is the ending of the document a message wants its text to be, "" for none (agent/paper_kind.go).
	PaperKind func(message string) string
	// Rank is the second model of the search in the library, nil without it (whence_sure.go).
	Rank passageRanker
	// Say tells the person what is done now, while an answer takes its time.
	Say func(ctx context.Context, status string)
	// BookSummary proposes the summary of a book ("обобщи книгата …"); it knows the attached files of the turn.
	BookSummary func(ctx context.Context, in Input) string
	// CodeOfTalk finds the code of the conversation a message is about, nil for none; try: it is run once too
	// (program_keep.go).
	CodeOfTalk func(ctx context.Context, message string, try bool) *TalkCode
	// PastedCode tells whether code stands in a message, and gives the words around it (program_change.go).
	PastedCode func(message string) (words string, pasted bool)

	// Projects are the projects of code attached to the conversations, and ProjectModel the paid model that answers
	// about them, nil when it is off (code_project.go).
	Projects     ProjectShelf
	ProjectModel llm.LLMClient
	// StaysHome: the button of the conversation keeps it on this computer.
	StaysHome bool
	// PaidAnswered is told that the paid model gave the answer, and to what.
	PaidAnswered func(task string)

	// Files: the file tools are on.
	Files bool
	// DiaryOn: the diary job writes new entries (diary.go).
	DiaryOn bool
	// RelationThoughts: her thoughts about the person, and the switch of the reproaches (relation.go).
	RelationThoughts bool

	// What is on besides, for the list of what she can do (help.go).
	BooksLift, RulesLookup, MemoryRaise, ThinkAhead, ToneNotes, RelationLevels, RelationCharacters, PaidModel, Passports, CodeRuns bool
}

func (a *Answers) say(ctx context.Context, status string) {
	if a.Say != nil {
		a.Say(ctx, status)
	}
}

// Input is what an answer of the code reads: the message of the turn as the person wrote it and the
// conversation before it (the oldest first, the message last).
type Input struct {
	UserID    uuid.UUID
	SessionID string
	Message   string
	History   []openai.ChatCompletionMessage
	HistoryAt []time.Time
	// Earlier is the last answer of the conversation from the library ("закачи тази книга").
	Earlier EarlierAnswer
	// Last is the newest answer before the message, with its record of tools and its sources; nil
	// for none.
	Last *db.Message
	// Plan is the plan a question about the work is answered from: the model's, else the one the
	// server walks (task_run.go); nil for none.
	Plan *taskplan.Plan
}

// codeAnswer is a message the code answers instead of the model: answer gives the text, "" for a
// message that is not its own. Some act as they answer (a bill kept, a reminder made, a task
// started), so an answer is asked only when none before it answered.
type codeAnswer struct {
	// name is what the log says answered (P96).
	name   string
	answer func(a *Answers, ctx context.Context, in Input) string
}

// codeAnswers are asked in this order and the first that answers is the answer of the turn. The
// order is part of the rules: each one notes what it must come before. A turn with a button asks
// none of them (turn_mode.go): the person asked for the road.
var codeAnswers = []codeAnswer{
	// "Махни го" right after "📅 Запомних …" (P154, future.go): the whole message is that, so
	// it goes first.
	{"future_remove", func(a *Answers, ctx context.Context, in Input) string {
		return a.futureRemoveAnswer(ctx, in.UserID, in.SessionID, in.Message, in.Last)
	}},
	// "Закачи книгата …", "откачи книгата", "коя книга е закачена?" (pinned_book.go).
	{"book_pin", func(a *Answers, ctx context.Context, in Input) string {
		return a.bookPinAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History, in.Earlier)
	}},
	// "Забрави, че …" and the answer to its question (memory_forget.go). Before the task the
	// server walks, which would take the yes as one for itself.
	{"memory_forget", func(a *Answers, ctx context.Context, in Input) string {
		return a.memoryForgetAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History)
	}},
	// The yes, the no or a change right under a letter that is shown (letter.go). Before every other yes: the line of
	// the letter was the last one.
	{"letter", func(a *Answers, ctx context.Context, in Input) string {
		return a.letterAnswer(ctx, in)
	}},
	// A yes after a reminder or a report the server wrote while a proposal waited: the code asks
	// again which question it is for (waiting.go).
	{"yes_after_notice", func(a *Answers, ctx context.Context, in Input) string {
		return a.yesAfterServerNotice(ctx, in.UserID, in.SessionID, in.Message, in.History)
	}},
	// A yes or a no right after the question whether the code of a project may go to the paid model
	// (code_project.go): the whole of that answer is the question, so nothing else asked for it.
	{"code_project_yes", func(a *Answers, ctx context.Context, in Input) string {
		return a.projectYesAnswer(ctx, in)
	}},
	// A yes or a no right after an answer that left a write to confirm (proposal_yes.go). Before every
	// answer that takes a yes for a question of its own: the line of the code was the last one.
	{"proposal_yes", func(a *Answers, ctx context.Context, in Input) string {
		return a.proposalYesAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History)
	}},
	// "Не" right after "Започнах …" (task_run.go). Before the programs, which would read "не го прави" as a change.
	{"task_taken_back", func(a *Answers, ctx context.Context, in Input) string {
		return a.takenBackAnswer(ctx, in)
	}},
	// A question about the project of code attached to the conversation (code_project.go). Before the programs,
	// which would read "искам значката да се обновява по-често, къде?" as a change of a program of hers.
	{CodeProjectAnswer, func(a *Answers, ctx context.Context, in Input) string {
		return a.codeProjectAnswer(ctx, in)
	}},
	// "Направи ми бизнес план за …": the questions, the answers to them and the proposal (project.go). Before
	// the bills and the reminders: the answers have amounts and days.
	{"project", func(a *Answers, ctx context.Context, in Input) string {
		return a.projectAnswer(ctx, in)
	}},
	// "Направи ми програма, която …": the list of what it will do and the proposal (program.go). After the plan
	// of a business: "бизнес план за приложение" is that one.
	{"program", func(a *Answers, ctx context.Context, in Input) string {
		return a.programAnswer(ctx, in)
	}},
	// "До къде стигна дистилацията на файловете?": before "докъде стигна" of other work
	// (distillation.go).
	{"distillation", func(a *Answers, ctx context.Context, in Input) string {
		return a.distillationAnswer(ctx, in.UserID, in.Message, in.History)
	}},
	// "Успя ли?" about work on the files or a plan: answered from the folder and the plan
	// (status.go).
	{"work_status", func(a *Answers, ctx context.Context, in Input) string {
		if text := a.statusAnswerFor(ctx, in.UserID, in.Message, in.History, in.HistoryAt, in.Plan); text != "" {
			return text
		}
		return a.nothingBegan(ctx, in)
	}},
	// A task over many documents, its yes and its stop (task_run.go).
	{"task_run", func(a *Answers, ctx context.Context, in Input) string {
		return a.taskRunAnswer(ctx, in.UserID, in.SessionID, in.Message, historyStart(in.History, in.HistoryAt), in.History)
	}},
	// "Обобщи книгата …": the summary of a whole book is proposed as with the button "Анализ"
	// (agent/books_summary.go, P190). After the task: "обобщи всяка книга" is one.
	{"book_summary", func(a *Answers, ctx context.Context, in Input) string {
		if a.BookSummary == nil {
			return ""
		}
		return a.BookSummary(ctx, in)
	}},
	// "Запази го в библиотеката": a file of the folder, or an attached text, goes into the library
	// (library_save.go, P190). After the task: "за всеки файл в папката …" is one.
	{"library_save", func(a *Answers, ctx context.Context, in Input) string {
		return a.librarySaveAnswer(ctx, in)
	}},
	// "Направи го на PDF", "махни страница 3", "прати го по имейл": a document is made, changed or put in a letter
	// (papers.go, P202). After the plans and the programs, which have words for a file too; before the bills, whose
	// "махни …" is another.
	{"paper", func(a *Answers, ctx context.Context, in Input) string {
		return a.paperAnswer(ctx, in)
	}},
	// "Какво са тези линкове и колко са големи?": the code opens them (link_probe.go).
	{"link_probe", func(a *Answers, ctx context.Context, in Input) string {
		return a.linkProbeAnswer(ctx, in.UserID, in.Message, in.History)
	}},
	// "Опитай да изтеглиш от тях" right after an answer from the internet with no link of the
	// person's: how the library takes a document (download.go, P119.0).
	{"download_how", func(a *Answers, _ context.Context, in Input) string {
		return a.downloadAfterWebAnswer(in.Message, in.History)
	}},
	// "От кои книги използва идеи?": the books of the whole conversation (whence_conversation.go).
	// Before "whence": "откъде знаеш всичко това в разговора?" is about the conversation.
	{"conversation_books", func(a *Answers, ctx context.Context, in Input) string {
		return a.conversationBooksAnswer(ctx, in.UserID, in.SessionID, in.Message)
	}},
	// "Откъде знаеш?": where the last answer came from, from its record (whence.go, P122).
	{"whence", func(a *Answers, ctx context.Context, in Input) string {
		return a.whenceAnswer(ctx, in.UserID, in.Message, in.Last, in.Earlier, questionBeforeLast(in.History))
	}},
	// "Сигурна ли си, че го пише там?": quotes of the passages (whence_sure.go).
	{"sure", func(a *Answers, ctx context.Context, in Input) string {
		return a.sureAnswer(ctx, in.UserID, in.Message, in.Last, in.Earlier, questionBeforeLast(in.History))
	}},
	// "Имаш ли книга на Сенека?", "кои от книгите са на български?": the books that are asked for
	// (library_books.go, P179). Before the overview: "кои книги имам на български" is not about all.
	{"library_books", func(a *Answers, ctx context.Context, in Input) string {
		return a.libraryBooksAnswer(ctx, in.UserID, in.Message, in.History)
	}},
	// "Какви книги имам?" and "какви спомени имаш за мен?": the overview from the tables
	// (own_things.go, P130). A question about a topic stays with the model and its search.
	{"library_overview", func(a *Answers, ctx context.Context, in Input) string {
		return a.libraryOverviewAnswer(ctx, in.UserID, in.Message)
	}},
	{"memory_overview", func(a *Answers, ctx context.Context, in Input) string {
		return a.memoryOverviewAnswer(ctx, in.UserID, in.Message)
	}},
	// "Какво прави ботът?": when the trading bot last called and what the Oracle answered it
	// (bot.go, Р4).
	{"bot", func(a *Answers, ctx context.Context, in Input) string {
		return a.botAnswerFor(ctx, in.Message)
	}},
	// "Какво можеш?": what is on now, by the same road (help.go).
	{"help", func(a *Answers, _ context.Context, in Input) string {
		return a.helpAnswerFor(in.Message)
	}},
	// "Какво си записала в дневника си?": the entries (diary.go).
	{"diary", func(a *Answers, ctx context.Context, in Input) string {
		return a.diaryAnswerFor(ctx, in.UserID, in.Message)
	}},
	// "Включи упреците", "изключи упреците", "нулирай връзката" and the yes to its question
	// (relation.go, P163). Before "bill", whose yes would take the yes of the reset.
	{"relation", func(a *Answers, ctx context.Context, in Input) string {
		return a.relationSwitchAnswer(ctx, in.UserID, in.Message, in.Last)
	}},
	// The yes to a bill that was read, and "платих …" (bill.go).
	{"bill", func(a *Answers, ctx context.Context, in Input) string {
		return a.billAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History)
	}},
	// The reminder of a kept bill on or off, "върни напомнянето за …", and the yes to its question
	// (bill_edit.go, P120). After "bill": "X - без напомняне" while a new bill waits is an answer to
	// that proposal. Before "reminder": "махни напомнянето за <сметка>" turns the bill's reminder off
	// with the reminders of its payments to come, where the reminders would take away only the next.
	{"bill_edit", func(a *Answers, ctx context.Context, in Input) string {
		return a.billEditAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History)
	}},
	// A reminder, its yes, its correction, the list and "махни …" (reminder.go).
	{"reminder", func(a *Answers, ctx context.Context, in Input) string {
		return a.ReminderAnswer(ctx, in.UserID, in.SessionID, in.Message, in.History, false)
	}},
	// "Махни го" under an answer that speaks of an event noted a few turns before: the code asks
	// whether it goes (future.go). After the bills and the reminders, whose "махни …" is theirs.
	{"future_remove_ask", func(a *Answers, ctx context.Context, in Input) string {
		return a.futureRemoveAsk(ctx, in.UserID, in.SessionID, in.Message, in.Last)
	}},
	// A name no book has, after "Коя книга да закача?" (pinned_book.go).
	{"pin_not_found", func(a *Answers, _ context.Context, in Input) string {
		return a.pinNameNotFound(in.Message, in.History)
	}},
}

// Names are the names of the answers in their order.
func Names() []string {
	names := make([]string, len(codeAnswers))
	for i, one := range codeAnswers {
		names[i] = one.name
	}
	return names
}

// First asks the answers of the code in their order and returns the first one given,
// with the name of the answer; "" for a message the model answers.
func (a *Answers) First(ctx context.Context, in Input) (name, text string) {
	for _, one := range codeAnswers {
		if text := one.answer(a, ctx, in); text != "" {
			slog.InfoContext(ctx, "the code answers the message", slog.String("by", one.name), slog.String("session_id", in.SessionID))
			return one.name, text
		}
	}
	return "", ""
}
