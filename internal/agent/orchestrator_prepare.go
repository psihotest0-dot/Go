package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/future"
	"go-monolith/internal/reminders"
	"go-monolith/internal/taskplan"
	"go-monolith/metrics"
)

// preparedTurn is everything the model call of one chat turn needs. prepareTurn builds it
// for the three ways a turn starts (the chat stream, regenerate and Telegram), which
// differ only in what comes before (the HTTP request, the user message) and after (the
// stream, replacing the old answer, the returned answer).
type preparedTurn struct {
	// ctx carries the state of the turn (see withTurn); the model call and the tools run with it.
	ctx  context.Context
	turn *turnState
	// messages are the system prompt followed by the pruned history.
	messages []openai.ChatCompletionMessage
	tools    []openai.Tool
	// sources are the passages the prompt itself contains, for the sources the client shows.
	sources []api.SourceInfo
	// userMessageID is the person's message stored for this turn; uuid.Nil for a regeneration.
	userMessageID uuid.UUID
}

// turnPrep is the turn while prepareTurn builds it: what came in, what was found for it, and what the
// roads (turn_roads.go) leave for one another.
type turnPrep struct {
	o          *Orchestrator
	ctx        context.Context
	userID     uuid.UUID
	req        ChatRequest
	regenerate bool

	// files are the files attached to the conversation, with the room they leave for the rest.
	files     attachmentPlan
	chat      chatContext
	memoryIDs []string
	turn      *turnState
	way       *passport.Way

	// askAbout is the event of his whose day has passed and that the closing note asks about.
	askAbout *future.Event
	// taskPlan is the plan of the model in the conversation; statusPlan is that one, or the one the server walks.
	taskPlan, statusPlan *taskplan.Plan
	planToolTokens       int

	// The names of the attached files, and of those whose text is not in the prompt.
	attached, hidden []string
	// justShown are the files attached a moment ago whose text is in the prompt.
	justShown []promptFile

	tools         []openai.Tool
	historyTokens int

	// ofFile: the message is for the attached files, so the roads of a plain message are closed.
	ofFile bool
	// agenda is the list of what he has ahead, past what was found of what was said or is known of him.
	agenda, past string
	// counted: the code counted the days or the hours he asks for, and nothing has to be looked up.
	counted bool
	// pasted is code of the conversation this message commands to run (pasted_code.go), nil for none.
	pasted *pasted
	// taskNotes are the notes that go out with the message when it is a task for the paid model (paid_task.go).
	taskNotes []string
	// reproach: the note of the relationship is a reproach, which has its own ending.
	reproach bool
}

// note puts a note of the server next to the person's message.
func (p *turnPrep) note(text string) { p.chat.History = withNoteOnLastUser(p.chat.History, text) }

// prepareTurn builds the prompt of one turn: the files attached to the conversation, the
// context (rules, memories, history), the turn state, the pruned history, the
// rolling summary and the system prompt, with the trace steps of each stage.
//
// The user message of the turn must already be stored: the history is read back from the
// database. With regenerate the answer being replaced is left out of the prompt, because
// the model must write a new reply, not read (and copy) the one it replaces.
//
// A failure means that no model call was made; the caller reports it its own way (an HTTP
// error before the stream starts, or a returned error).
func (o *Orchestrator) prepareTurn(ctx context.Context, userID uuid.UUID, req ChatRequest, regenerate bool) (preparedTurn, error) {
	p := &turnPrep{o: o, ctx: ctx, userID: userID, req: req, regenerate: regenerate, way: passport.From(ctx)}
	if err := p.load(); err != nil {
		return preparedTurn{}, err
	}
	p.addNotes()
	// The tools of this turn share its state: what untrusted text it has read and
	// which proposals it made (see turnState).
	p.ctx, p.turn = withTurn(ctx, req.SessionID)
	p.readMessage()
	p.findPasted()
	p.answerByCode()
	p.keepFacts()
	p.offerTools()
	p.chooseRoad()
	return p.finish()
}

// load reads what the prompt of the turn holds.
func (p *turnPrep) load() (err error) {
	// The room for the files attached to the conversation comes out of the history and
	// the dynamic part of the prompt.
	p.files = p.o.planAttachments(p.ctx, p.userID, p.req.SessionID, p.o.limits())
	p.chat, p.memoryIDs, err = p.o.loadContextWithLimits(p.ctx, p.userID, p.req, p.files.limits)
	p.chat.Attachments = p.files.files
	if err != nil {
		return fmt.Errorf("failed to load context: %w", err)
	}

	if p.regenerate {
		p.chat.History = dropTrailingAssistantMessages(p.chat.History)
		if len(p.chat.HistoryAt) > len(p.chat.History) {
			p.chat.HistoryAt = p.chat.HistoryAt[:len(p.chat.History)]
		}
	}

	p.way.Fact(passport.FactRegen, p.regenerate)
	p.way.Count(passport.StepFiles, len(p.files.files))
	p.way.Count(passport.StepRules, len(p.chat.Rules)+len(p.chat.StyleNotes))
	p.way.Count(passport.StepProfile, len(p.chat.TopMemories))
	p.way.Count(passport.StepMemories, len(p.chat.Memories))
	p.way.Count(passport.StepDiary, len(p.chat.Diary))
	if p.chat.Character != nil {
		p.way.Used(passport.StepCharacter, p.chat.Character.Name)
	}
	return nil
}

// addNotes puts the notes about the talk itself next to the message.
func (p *turnPrep) addNotes() {
	// The dose of questions (P49): a note next to the message, in the copy the model reads.
	// It goes in before the history is pruned, so that its tokens come out of the history
	// budget, not out of the room of the answer.
	//
	// A conversation with a plan in progress has the plan next to the message too (tool_plan.go),
	// and no question to end with: it is a task, not a talk.
	//
	// A message that comes hours after the one before it says so first (P161, note_time_gap.go).
	p.chat = p.o.withStillAhead(p.ctx, p.userID, withTimeGapNote(p.chat, promptClock()), promptClock())
	// An event he told of with its day has passed: Lili asks once how it went (P154, note_future.go).
	p.chat, p.askAbout = p.o.withFutureNote(p.ctx, p.userID, p.chat, p.regenerate)
	p.chat, p.taskPlan, p.planToolTokens = p.o.withPlanNote(p.ctx, p.userID, p.req.SessionID, p.chat)
	p.chat = p.o.withClosingNote(p.ctx, p.userID, p.req.SessionID, p.chat, len(p.files.files) > 0 || p.taskPlan != nil)
	// "Опитай отново": what the reply it replaces said (note_again.go).
	p.chat = withAgainNote(p.chat, p.req.Replaced)

	// The notes above are seen in the request to the model (passport.Way.Notes); without one the step had
	// nothing to do.
	for _, s := range []passport.StepID{passport.StepTimeGap, passport.StepFutureAsk, passport.StepTaskPlan, passport.StepClosing} {
		if p.o.stepOn(s) {
			p.way.No(s, time.Time{})
		}
	}
}

// readMessage looks at what the message is about: a file, a book to explain or to go on with, a task.
func (p *turnPrep) readMessage() {
	p.turn.setEarlierAnswer(p.chat.EarlierAnswer)
	p.turn.setPinnedBook(p.chat.Book, p.chat.HasBook)
	p.readBooksOfTalk()
	for _, f := range p.files.files {
		p.attached = append(p.attached, f.Name)
		if f.Inline == "" {
			p.hidden = append(p.hidden, f.Name)
		}
	}
	// The message right after an upload is about it (attachment_just.go): in Telegram the bot says so, in
	// Flet the times do.
	afterUpload := p.req.AfterUpload
	if mayBeAboutJustAttached(p.req.Content) {
		for _, f := range justAttached(p.files.files, p.chat.History, p.chat.HistoryAt) {
			afterUpload = true
			if f.Inline != "" {
				p.justShown = append(p.justShown, f)
			}
		}
	}
	p.turn.setHiddenAttachments(p.hidden, afterUpload)
	p.turn.setCodeLanguage(attachedCodeLanguage(p.attached))
	// An explanation from the library (step 2.8): its search is forced, gathered by the code, and
	// answered by the model EXPLAIN_LLM names. In a mode only the books may explain.
	if p.req.Mode == "" || p.req.Mode == ModeBooks {
		subject := p.o.explainSubjectFor(p.req.Content)
		p.turn.setExplain(subject)
		p.turn.setExplainHealth(p.o.aboutHealth(p.ctx, p.userID, subject))
	}
	// "Успя ли?" about work on the files or a plan: the code answers from the folder and the plan
	// (the model's plan, else the one the server walks: codeanswers/task_run.go).
	p.statusPlan = p.taskPlan
	if running := p.o.runningPlan(p.ctx, p.userID, p.req.SessionID); running != nil {
		p.turn.markTaskRunning()
		if p.statusPlan == nil {
			p.statusPlan = running
		}
	}
	// "Още", "Няма ли повече подробности?" right after an answer from the library: the book is
	// searched, or read on from where the answer was (books_more.go). A task in progress has
	// its own "продължи".
	if (p.req.Mode == "" || p.req.Mode == ModeBooks) && p.statusPlan == nil {
		p.turn.setMore(moreOf(p.req.Content, p.chat.EarlierAnswer))
	}
}

// answerByCode asks the answers of the code whether one of them takes the message.
func (p *turnPrep) answerByCode() {
	// The messages the code answers instead of the model, in their order (codeanswers/codeanswers.go). In a
	// mode the person asked for the road: none of them (turn_mode.go).
	// Nor for a command to run code that stands in the message: what is in the code is no request.
	if p.req.Mode == "" && !p.runsPastedOnly() {
		answers := p.o.codeAnswers()
		answers.BookSummary = func(ctx context.Context, in codeanswers.Input) string {
			return p.o.bookSummaryByWords(ctx, in.UserID, in.SessionID, in.Message, p.files.files, p.turn)
		}
		usePaid, chosen := llmChoice(p.ctx)
		answers.StaysHome = chosen && !usePaid
		answers.PaidAnswered = p.answeredByPaid
		answers.CodeOfTalk = p.codeToKeep
		answers.PastedCode = func(message string) (string, bool) {
			code := pastedCode(withoutClosingNote(message))
			if code == nil {
				return "", false
			}
			return code.words, true
		}
		name, text := answers.First(p.ctx, codeanswers.Input{
			UserID:    p.userID,
			SessionID: p.req.SessionID,
			Message:   p.req.Content,
			History:   asWritten(p.chat.History),
			HistoryAt: p.chat.HistoryAt,
			Earlier:   p.chat.EarlierAnswer,
			Last:      p.chat.LastAnswer,
			Plan:      p.statusPlan,
		})
		p.turn.setStatusAnswer(text)
		p.turn.setCodeAnswer(name)
		p.way.No(passport.StepCodeAnswer, time.Time{})
	}
}

// answeredByPaid notes that an answer of the code is the work of the paid model.
func (p *turnPrep) answeredByPaid(task string) {
	metrics.ChatRoutes.WithLabelValues("paid", task).Inc()
	p.way.Used(passport.StepPaidModel, task)
	p.turn.setAnsweredBy(answeredBy{Provider: "deepseek", Model: p.o.paidName})
}

// keepFacts keeps what is known of the turn before its road is chosen.
func (p *turnPrep) keepFacts() {
	p.way.Fact(passport.FactTask, p.statusPlan != nil)
	p.way.Fact(passport.FactBook, p.chat.HasBook)
	p.way.Fact(passport.FactExplain, p.turn.explaining())
	p.way.Fact(passport.FactMore, p.turn.asksMoreOfBook())
	p.way.Fact(passport.FactLight, isLightTalk(p.req.Content))
	if p.req.Mode != "" {
		p.way.Used(passport.StepMode, p.req.Mode)
	}
	// The event is asked about only when the model answers; a message the code answers leaves it
	// for the next one.
	if p.askAbout != nil && p.turn.codeAnswerName() == "" {
		p.o.markFutureAsked(p.ctx, p.userID, p.askAbout)
	}
	p.turn.setNotedEvents(p.req.NotedEvents)
	// A thing she raised that he mentions himself may be raised again (note_raise.go, P155).
	if !p.regenerate {
		lastAnswer := ""
		if p.chat.LastAnswer != nil {
			lastAnswer = p.chat.LastAnswer.Content
		}
		p.o.reopenRaised(p.ctx, p.userID, p.req.Content, lastAnswer)
	}
	if p.files.hasText() {
		p.turn.markExternal(sourceAttachments)
	}
	// For a question about how far some work is: since when a change of a file counts (P54).
	p.turn.setRequestSince(requestSince(p.chat.History, p.chat.HistoryAt))

	p.o.trace(p.ctx, p.userID, p.req.SessionID, "search", map[string]interface{}{
		"query":      p.req.Content,
		"memory_ids": p.memoryIDs,
	})
}

// offerTools chooses the tools of the turn and the room that is left for the history.
func (p *turnPrep) offerTools() {
	// The window keeps its start from turn to turn and is cut in steps (P51), so that the
	// prompt only grows in between and the model server can reuse its start.
	//
	// A conversation with a link the person wrote offers one more tool (add_to_library, plan
	// item P53); its definition is taken out of the room of the history, so that the prompt
	// does not grow past its budget. A turn without a link has the budgets it always had.
	userURLs := userURLKeys(p.chat.History)
	p.tools = p.o.turnTools()
	if len(p.chat.Attachments) == 0 {
		// Without an attached file the tool that reads one is of no use (255 tokens a turn). Part
		// of the lean prompt (P129 made it the only one; the template lost the tone examples, the
		// list of the tools and the second description of the web tools): measured on 2026-11-22
		// (go-monolith-backups\measurements\prompt_modules_2026-11-22), the 90 cases of the tools
		// and the books 177 of 180 instead of 171, the web after a read file 0 of 6 instead of 4
		// of 6, about 15 % faster; the owner's blind test of the tone 5 : 5.
		p.tools = slices.DeleteFunc(p.tools, func(t openai.Tool) bool { return t.Function != nil && t.Function.Name == readAttachmentTool })
	}
	p.historyTokens = p.files.limits.historyTokens
	if p.taskPlan != nil {
		// The tools of the plan are on offer from the start, in the place of their stub; the note
		// is part of the last message and is counted with the history.
		p.tools = replaceTool(p.tools, planStubTool, planToolDefinitions())
		p.historyTokens = max(0, p.historyTokens-p.planToolTokens)
		p.turn.markPlanActive()
	}
	p.turn.setUserURLs(userURLs)
	// "Струва ли си да добавя това в библиотеката?" is a question: she must not add it (P176).
	if p.o.offersLibraryAdd(userURLs) && !asks.WhetherToAdd(withoutLinks(p.req.Content)) {
		p.tools = append(p.tools, addToLibraryDefinition())
		p.historyTokens = max(0, p.historyTokens-libraryAddTokens)
	}
}

// chooseRoad sends the message where its button says or, without one, along the roads of turn_roads.go.
func (p *turnPrep) chooseRoad() {
	// The button of the message: its tools must be on offer, or the code says why not.
	switch {
	case p.req.Mode == ModeReminder:
		// The button of the reminders has no tools: the code reads the request (codeanswers/reminder.go).
		text := p.o.codeAnswers().ReminderAnswer(p.ctx, p.userID, p.req.SessionID, p.req.Content, asWritten(p.chat.History), true)
		if text == "" {
			text = modeOffText(p.req.Mode)
		} else {
			p.turn.setCodeAnswer("reminder")
		}
		p.turn.setStatusAnswer(text)
	case p.req.Mode == ModeAnalyze:
		// The button of the analysis has no tool to require: the code finds the document and the
		// books of its subject and gives them to the model next to the message (analyze.go).
		p.analyse(false)
		if p.turn.statusAnswerText() == "" {
			p.runCode(true)
		}
	case p.req.Mode != "":
		if _, required := p.o.modeTools(p.tools, p.req.Mode, p.turn); len(required) > 0 {
			p.turn.setMode(p.req.Mode)
		} else {
			p.turn.setStatusAnswer(modeOffText(p.req.Mode))
		}
	case p.turn.statusAnswerText() != "":
	case p.pasted != nil:
		p.runPasted()
	default:
		p.takeRoads()
		p.promiseOwnRun()
		p.noteMendedBefore()
	}
}

// analyse gives the model the attached document and the books of its subject.
func (p *turnPrep) analyse(byWords bool) {
	before := p.chat.History
	p.chat.History = p.o.analyse(p.ctx, p.userID, p.req.SessionID, p.req.Content, p.files.files, byWords, p.turn, before)
	if n := len(before); n > 0 && len(p.chat.History) == n {
		// The note is the task itself (paid_task.go).
		if note := strings.TrimPrefix(p.chat.History[n-1].Content, before[n-1].Content); note != "" {
			p.taskNotes = append(p.taskNotes, strings.TrimSpace(note))
		}
	}
}

// finish cuts the history to its room and writes the request to the model.
func (p *turnPrep) finish() (preparedTurn, error) {
	// Everything that reads her old replies as they were stored is above; the model reads them
	// without the line of the code that asks for a yes (codeanswers/proposal_yes.go), the one of a run
	// (attachment_run.go), and without her stock phrases (note_curious.go, P173).
	p.chat.History = withoutRunLines(withoutConfirmLines(p.chat.History))
	if p.o.curiousReplies {
		p.chat.Curious = true
		p.way.Used(passport.StepStockPhrases, "")
		p.chat.History = withoutStockPhrases(p.chat.History)
	}
	windowKey := summaryKey(p.userID, p.req.SessionID)
	prevStart, hasPrev := p.o.windows.get(windowKey)
	history, start := pruneHistorySteady(p.chat.History, p.chat.HistoryAt, prevStart, hasPrev,
		p.historyTokens, p.files.limits.historyMessages)
	if !start.IsZero() {
		p.o.windows.put(windowKey, start)
	}
	// What has left the window and the summary does not have yet goes after it, in the room
	// the window does not use (summary.go, withGap).
	summary, gap := p.o.summaryAndGap(p.ctx, p.userID, p.req.SessionID, p.chat.windowStart(len(history)), p.chat.Since)
	summary = overDays(summary, reminders.DayOf(promptClock(), reminders.Location()))
	p.way.Count(passport.StepHistory, len(history))
	if summary != "" {
		p.way.Count(passport.StepSummary, 1)
	} else {
		p.way.Count(passport.StepSummary, 0)
	}
	p.chat.RollingSum = withGap(summary, gap, p.historyTokens-historyTokensOf(history))
	// search_memories looks there too: an empty search outweighed the summary in the prompt.
	p.turn.setConversation(conversationLines(summary, gap))

	// The memories of the turn after the history, for the prompt cache
	// (turn_context.go). The pruned history ends with the person's message as the full one does.
	turnContext, err := takeTurnContext(&p.chat, history)
	if err != nil {
		return preparedTurn{}, fmt.Errorf("failed to render the context of the turn: %w", err)
	}

	// The hour under the person's message, for the prompt cache too (note_hour.go).
	p.chat.HourBelow = hourGoesBelow(history)
	systemMessage, err := buildSystemPrompt(p.chat)
	if err != nil {
		return preparedTurn{}, fmt.Errorf("failed to render system prompt: %w", err)
	}

	messages := make([]openai.ChatCompletionMessage, 0, len(history)+2)
	messages = append(messages, systemMessage)
	messages = append(messages, history...)
	messages = withTurnContext(messages, turnContext)
	if last := len(messages) - 1; p.chat.HourBelow {
		messages[last].Content = withHourNote(messages[last].Content, promptClock())
	}
	p.turn.setPaidTask(p.paidTask(messages))

	p.o.trace(p.ctx, p.userID, p.req.SessionID, "prune", map[string]interface{}{
		"total_messages": len(p.chat.History) + 1,
		"pruned_to":      len(messages),
	})

	p.way.Ready()
	return preparedTurn{ctx: p.ctx, turn: p.turn, messages: messages, tools: p.tools, sources: p.chat.Sources}, nil
}
