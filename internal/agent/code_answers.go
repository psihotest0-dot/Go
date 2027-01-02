package agent

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/bills"
	"go-monolith/internal/db"
	"go-monolith/internal/reminders"
	"go-monolith/internal/userfiles"
)

// The answers the code gives instead of the model are in internal/agent/codeanswers. Here is what
// the agent gives them, and what a turn keeps of the answer.

// codeAnswers are the answers of the code with what is on now.
func (o *Orchestrator) codeAnswers() *codeanswers.Answers {
	return &codeanswers.Answers{
		DB:                 o.db,
		Retrieval:          o.retrieval,
		LLM:                o.llmClient,
		Tools:              o.tools,
		Attachments:        o.attachments,
		Bot:                o.bot,
		Distillation:       o.distillation,
		Bills:              o.bills,
		Reminders:          o.reminders,
		Future:             o.future,
		Proposals:          proposalDeskOf(o.tools),
		Papers:             o.papers,
		Letters:            o.letters,
		PaperKind:          o.paperKind(),
		RunPlans:           o.runPlans,
		Runner:             o.runner,
		Rank:               o.passageRank(),
		Say:                sayStatus,
		Files:              o.hasFileGroup(),
		DiaryOn:            o.diaryOn,
		RelationThoughts:   o.relationThoughts,
		BooksLift:          o.booksLift,
		RulesLookup:        o.rulesCountry != "",
		MemoryRaise:        o.memoryRaise,
		ThinkAhead:         o.thinkAhead,
		ToneNotes:          o.toneNotes,
		RelationLevels:     o.relationLevels,
		RelationCharacters: o.relationCharacters,
		PaidModel:          o.paid != nil,
		Passports:          o.version != nil,
		CodeRuns:           o.codeRuns != nil,
		Projects:           o.projects,
		ProjectModel:       o.projectModel,
	}
}

// passageRank is the second model of the search in the library, else the one of the books next to the
// message; nil when both are off.
func (o *Orchestrator) passageRank() passageReranker {
	if r, ok := o.tools.(*DefaultToolRegistry); ok && r.libraryRerank != nil {
		return r.libraryRerank
	}
	return o.booksRerank
}

// proposalDeskOf is where the writes the tools proposed are decided, nil when the tools have none.
func proposalDeskOf(tools ToolRegistry) codeanswers.ProposalDesk {
	if r, ok := tools.(*DefaultToolRegistry); ok && r.proposals != nil {
		return r.proposals
	}
	return nil
}

// asWritten is the history with the message of the turn as the person wrote it: the notes the server
// put next to it are for the model (note_closing.go). The history given is not changed.
func asWritten(history []openai.ChatCompletionMessage) []openai.ChatCompletionMessage {
	last := len(history) - 1
	if last < 0 || history[last].Role != openai.ChatMessageRoleUser {
		return history
	}
	out := slices.Clone(history)
	out[last].Content = withoutClosingNote(out[last].Content)
	return out
}

// ModeReminder is the button of the reminders: the message is a request for one, whatever it says.
const ModeReminder = "reminder"

// WithBills turns on the answers of the code about bills.
func (o *Orchestrator) WithBills(s *bills.Service) *Orchestrator {
	o.bills = s
	return o
}

// Bills is the service of the bills, nil when they are off (the Telegram bot reads the documents
// sent to it with it).
func (o *Orchestrator) Bills() *bills.Service { return o.bills }

// WithBot gives the answer to "какво прави ботът?"; without it the model answers.
func (o *Orchestrator) WithBot(r codeanswers.BotReporter) *Orchestrator {
	o.bot = r
	return o
}

// WithDiary says that the diary job writes new entries (DIARY_ENABLED): the help lists the diary
// and an empty diary is explained as one that fills.
func (o *Orchestrator) WithDiary() *Orchestrator {
	o.diaryOn = true
	return o
}

// WithDistillationStatus turns on the answer of the code to how far the distillation is.
func (o *Orchestrator) WithDistillationStatus(read codeanswers.DistillationReader) *Orchestrator {
	o.distillation = read
	return o
}

// WithReminders turns the reminders on: store keeps them, extractor reads a request, wake tells the
// sender that one was kept.
func (o *Orchestrator) WithReminders(store *reminders.Store, extractor *reminders.Extractor, wake func()) *Orchestrator {
	o.reminders = &codeanswers.ReminderDesk{Store: store, Extractor: extractor, Wake: wake, Now: time.Now, Loc: reminders.Location()}
	return o
}

// ListUserFiles is the user's files; none when the file tools are off.
func (r *DefaultToolRegistry) ListUserFiles(userID uuid.UUID) ([]userfiles.Info, error) {
	if r.files == nil {
		return nil, nil
	}
	return r.files.List(userID)
}

// CanFillLibrary, FileToLibrary and TextToLibrary put a file of the folder, or a text, into the library
// (codeanswers/library_save.go), by the road of the button of the app.
func (r *DefaultToolRegistry) CanFillLibrary() bool { return r.files != nil && r.files.HasLibrary() }

func (r *DefaultToolRegistry) FileToLibrary(ctx context.Context, userID uuid.UUID, name string) (api.AddedFile, error) {
	return r.files.ToLibrary(ctx, userID, name)
}

func (r *DefaultToolRegistry) TextToLibrary(ctx context.Context, userID uuid.UUID, name, text string) (api.AddedFile, error) {
	return r.files.TextToLibrary(ctx, userID, name, text)
}

// lastAnswerOf is the newest answer of the conversation before the message (dbMsgs come newest
// first, the message of this turn first): not a message the server wrote on its own (a reminder, a
// report), which no question is about. nil when the conversation has none.
func lastAnswerOf(dbMsgs []db.Message) *db.Message {
	for i := range dbMsgs {
		m := &dbMsgs[i]
		if m.Role == "assistant" && !codeanswers.IsServerNotice(m.ToolLog.String) {
			return m
		}
	}
	return nil
}

func (t *turnState) setStatusAnswer(text string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.statusText = text
}

// statusAnswerText is the answer of the code for this turn, "" when the model answers.
func (t *turnState) statusAnswerText() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.statusText
}

// setCodeAnswer names the answer of the code that answered the turn (code_answers.go).
func (t *turnState) setCodeAnswer(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.codeAnswer = name
}

// codeAnswerName is the name setCodeAnswer gave, "" when the model answers.
func (t *turnState) codeAnswerName() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.codeAnswer
}

// notForMemory are the answers of the code whose message is no fact to remember: the reminder or
// the bill is kept in its own table, and a memory of it repeats it, goes stale once its day has
// passed and contradicts a change ("час за зъболекар в 9:00" and "в 10:30" were both active
// memories while the reminder said 10:30; the owner, 2026-12-06: no such memories).
var notForMemory = map[string]bool{"reminder": true, "bill": true, "future_remove": true, "proposal_yes": true, "letter": true}
