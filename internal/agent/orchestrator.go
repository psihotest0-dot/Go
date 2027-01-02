package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/places"
	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/bills"
	"go-monolith/internal/coderun"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
	"go-monolith/internal/future"
	"go-monolith/internal/llm"
	"go-monolith/internal/proposals"
	"go-monolith/internal/retrieval"
	"go-monolith/internal/taskplan"
)

// persistTimeout bounds the writes after an answer (storing it, the trace). Each
// such context is started when the answer is complete: one made before the
// generation would expire during a long answer and the answer would be lost.
// It is a variable so a test can shorten it.
var persistTimeout = 30 * time.Second

// chatRequestTimeout bounds one chat request (a new turn or a regeneration):
// preparing the prompt, every tool round and the streamed answer. A cancelled
// client ends it sooner; storing the answer has its own persistTimeout.
const chatRequestTimeout = 5 * time.Minute

// The answers to a chat request without a valid conversation id (db.WritableSessionID: 1 to 128
// characters, not only spaces, no control character, not archived or kept for the memory
// analysis) or without content.
const (
	sessionAndContentRequired = "session_id (1 to 128 characters, no control characters, not archived) and content are required"
	sessionIDRequired         = "session_id (1 to 128 characters, no control characters, not archived) is required"
)

// Orchestrator orchestrates the main agent pipeline.
type Orchestrator struct {
	db        *db.Database
	retrieval *retrieval.RetrievalService
	llmClient llm.LLMClient
	tools     ToolRegistry
	// summaryRuns and summaryWG track the background passes that update the
	// rolling summary: one per session at a time, and a wait group so tests (and
	// a future graceful shutdown) can wait for them.
	summaryRuns summaryRuns
	summaryWG   sync.WaitGroup
	// windows remembers where each session's history window began, so that it
	// is cut in steps and not slid on every turn (see historyWindows).
	windows historyWindows
	// sessions gives each conversation one turn at a time (see sessionLocks).
	sessions sessionLocks
	// mirror repeats the answers given in the app to a conversation shared with Telegram in the
	// Telegram chat (see ReplyMirror); nothing while it is not set.
	mirror atomic.Pointer[ReplyMirror]
	// outside tells the other channel of a shared conversation what the server did on its own (the
	// report of a task it walked, a reminder); see NotifyOutside.
	outside atomic.Pointer[OutsideNotifier]
	// paperSender sends a document to the Telegram chat of a person (paper_send.go); nil while the bot is not there.
	paperSender atomic.Pointer[PaperSender]
	// pendingOutside holds such texts while nobody is set to send them (outside_queue.go).
	pendingOutside outsideQueue
	// budgets are the token limits requests are built with; the zero value
	// means the built-in ones (see limits).
	budgets budgets
	// adaptiveSkip is ENABLE_ADAPTIVE_SKIP, read once when the orchestrator is built
	// (it used to be read from the environment on every chat request).
	adaptiveSkip bool
	// attachments holds the files attached to a conversation; nil means none can be.
	attachments *attachments.Service
	// codeRuns runs attached code in the closed place; nil: it is only read (attachment_run.go).
	codeRuns *coderun.Runner
	// projects are the projects of code attached to the conversations, projectModel the paid model that answers
	// about them, nil: off (codeanswers/code_project.go).
	projects     codeanswers.ProjectShelf
	projectModel llm.LLMClient
	// partNotes are the notes on the parts of long files read lately (part_notes.go).
	partNotes partNotes
	// groups are the tools that are not on offer until the model asks for them (see
	// toolGroup).
	groups []toolGroup
	// plans keeps the plan of the task of a conversation; nil means no plans (see tool_plan.go).
	plans *taskplan.Store
	// paid is the paid model of the chat (nil: none), paidName its name; libraryPaid says that
	// the questions to the library go to it on their own. See model_routing.go.
	paid        llm.LLMClient
	paidName    string
	libraryPaid bool
	// explainCloud is EXPLAIN_LLM=deepseek: an explanation from the library (explain.go) goes to
	// the paid model.
	explainCloud bool
	// explainHealth is EXPLAIN_LLM=health: only the explanations about health go there (explain_health.go).
	explainHealth bool
	// paidTasks are the single functions of the chat the paid model answers (paid_task.go).
	paidTasks PaidTasks
	// distillation reads how far the distillation of the files is (codeanswers/distillation.go); nil: the
	// model answers.
	distillation codeanswers.DistillationReader
	// diaryOn: the diary job writes new entries (DIARY_ENABLED, codeanswers/diary.go); the entries
	// there are read and used either way.
	diaryOn bool
	// booksLift: the code puts passages of the books next to a message they can lift (BOOKS_LIFT_ENABLED,
	// books_lift.go, P153).
	booksLift bool
	// booksRerank chooses those passages when set (BOOKS_LIFT_RERANK_MODEL, books_lift.go, P165);
	// nil: the order of the search.
	booksRerank passageReranker
	// booksSift lets the local model choose the ideas of the map, or none (BOOKS_LIFT_SIFT_ENABLED,
	// books_sift.go, P198).
	booksSift bool
	// placeRank finds the place of a question in a page that does not fit (page_view.go, P176).
	placeRank places.Ranker
	// thinkAhead: a plan he tells gets the note "picture him a little later" when the local model says
	// it is one (THINK_AHEAD_ENABLED, think_ahead.go, P157).
	thinkAhead bool
	// toneNotes: a wish for the way she talks is read by the local model and proposed as a note
	// (TONE_NOTES_ENABLED, tone_note.go, P176).
	toneNotes bool
	// routeByModel: the local model chooses where the first round of a candidate message goes - the
	// books, the internet, the list of the library or nowhere (ROUTE_BY_MODEL_ENABLED,
	// route_by_model.go, P171).
	routeByModel bool
	// rulesCountry: the country whose rules are looked up when he tells of a step they decide, "" for off
	// (RULES_LOOKUP_ENABLED, rules_lookup.go).
	rulesCountry string
	// relationLevels: a chat message no tool takes gets a note of the level of the relationship
	// (RELATION_LEVELS_ENABLED, relation_level.go, P163).
	relationLevels bool
	// relationCharacters: each level has its own character in the system prompt instead of the note
	// (RELATION_CHARACTERS_ENABLED, relation_character.go).
	relationCharacters bool
	// relationThoughts: her thoughts about him and the reproaches by the person's switch
	// (RELATION_THOUGHTS_ENABLED, relation_thoughts.go, P163).
	relationThoughts bool
	// memoryRaise: she raises a light thing of his herself, once, until he mentions it
	// (MEMORY_RAISE_ENABLED, note_raise.go, P155).
	memoryRaise bool
	// curiousReplies: livelier replies - another rule in the prompt, a question asked for by the code
	// after two replies without one, and a history without her stock phrases
	// (CURIOUS_REPLIES_ENABLED, note_curious.go, P173).
	curiousReplies bool
	// variedOpenings: an answer that begins as two of her last five did is asked for again
	// (VARIED_OPENINGS_ENABLED, worn_opening.go).
	variedOpenings bool
	// version is the code and the settings the passports of the answers name (turn_way.go,
	// P174); nil: no passports are kept.
	version *db.CodeVersion
	// future keeps the events of the person's future and futureReader reads them in a message
	// (P154, note_future.go); nil: off.
	future       *future.Store
	futureReader *future.Reader
	// bot answers "какво прави ботът?" (codeanswers/bot.go, Р4); nil: the model answers.
	bot codeanswers.BotReporter
	// papers makes documents and letters with them (codeanswers/papers.go); nil means off.
	papers *codeanswers.PaperDesk
	// letters sends the letters after a yes (codeanswers/letter.go); nil: they are opened in the browser.
	letters *codeanswers.LetterDesk
	// reminders: the reminders of the chat (codeanswers/reminder.go); nil means off.
	reminders *codeanswers.ReminderDesk
	// bills: the answers of the code about the bills (codeanswers/bill.go); nil means off.
	bills *bills.Service
	// runPlans keeps the plans of the tasks the server walks itself and runner walks them
	// (codeanswers/task_run.go); nil: off (the folder of the files cannot be opened, or a test).
	runPlans *taskplan.Store
	runner   codeanswers.TaskRunWaker
	// questionEvery is CHAT_QUESTION_EVERY: every this-many-th reply of a conversation ends
	// with a question; 0, the value of an Orchestrator built without NewOrchestrator, puts
	// the dose off. See note_closing.go.
	questionEvery int
}

// WithFileTools offers the tools for the user's own files (plan item P44) as a group:
// their stub is on offer in every turn, the tools themselves after the model called it.
// The registry must have the folder (DefaultToolRegistry.WithFiles).
func (o *Orchestrator) WithFileTools() *Orchestrator {
	o.groups = append(o.groups, filesGroup())
	return o
}

// WithAttachments lets the chat show the files attached to a conversation.
func (o *Orchestrator) WithAttachments(s *attachments.Service) *Orchestrator {
	o.attachments = s
	return o
}

// WithCodeProjects lets the chat answer about a project of code attached to a conversation; model is the paid model
// that does it, nil: Lili says that it is off.
func (o *Orchestrator) WithCodeProjects(shelf codeanswers.ProjectShelf, model llm.LLMClient) *Orchestrator {
	o.projects, o.projectModel = shelf, model
	return o
}

// Attachments are the files attached to the conversations (nil: off); Telegram attaches the
// documents sent to it there (P164).
func (o *Orchestrator) Attachments() *attachments.Service { return o.attachments }

// NewOrchestrator creates a new Orchestrator.
func NewOrchestrator(database *db.Database, r *retrieval.RetrievalService, l llm.LLMClient, t ToolRegistry) *Orchestrator {
	cfg := config.Load()
	b := newBudgets(cfg)
	b.log()

	return &Orchestrator{
		db:           database,
		retrieval:    r,
		llmClient:    l,
		tools:        t,
		budgets:      b,
		adaptiveSkip: cfg.EnableAdaptiveSkip,

		questionEvery: cfg.ChatQuestionEvery,
	}
}

// limits returns the token budgets in effect. An Orchestrator built without
// NewOrchestrator (tests) has none configured and uses the built-in ones.
func (o *Orchestrator) limits() budgets {
	if o.budgets == (budgets{}) {
		return legacyBudgets()
	}
	return o.budgets
}

// HandleStreamChat handles incoming chat messages and streams the response.
func (o *Orchestrator) HandleStreamChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), chatRequestTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(ctx, "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req ChatRequest
	if !readJSONBody(w, r, &req) {
		return
	}

	// The rules of a new turn's request (turnRequestProblem), the same as Telegram's.
	if problem := turnRequestProblem(req); problem != "" {
		slog.WarnContext(ctx, "the request of the turn is not valid", slog.String("problem", problem), slog.String("path", r.URL.Path))
		http.Error(w, problem, http.StatusBadRequest)
		return
	}

	if err := validateUserMessage(req.Content); err != nil {
		slog.WarnContext(ctx, "message too long",
			slog.Any("error", err),
			slog.String("session_id", req.SessionID))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// One turn at a time in a conversation, from the question to the stored answer: the
	// next one (the app and Telegram share a conversation) reads the history only after this
	// answer is in it. The wait is part of the request's time.
	out := newStreamOut(w, streamAsks{status: req.StatusEvents, replace: req.ReplaceEvents, yes: req.YesEvents})
	defer out.end()
	unlock, err := o.sessions.lock(ctx, userID, req.SessionID, func() {
		if req.QueueEvents {
			out.send(queuedFrame)
		}
	})
	if err != nil {
		o.refuseBusy(ctx, out, err, req.SessionID)
		return
	}
	defer unlock()
	// The work before the answer (a link checked, a file read in parts) says what it does (P101).
	r = r.WithContext(withStreamOut(r.Context(), out))

	// The answer is stored before the final [DONE] frame (see streamResponse). A conversation
	// shared with Telegram has the question and the answer repeated in the chat.
	_, err = o.runTurn(r.Context(), userID, turnRun{req: req, stream: o.streamTo(w, r), mirror: true})
	o.reportTurnFailure(ctx, out, err, req.SessionID)
}

// streamTo is the stream of a turn that came over HTTP: the answer goes to w as Server-Sent Events.
func (o *Orchestrator) streamTo(w http.ResponseWriter, r *http.Request) func(preparedTurn, func(string, []openai.ToolCall)) (string, error) {
	return func(prep preparedTurn, keep func(string, []openai.ToolCall)) (string, error) {
		return o.streamResponse(w, r.WithContext(prep.ctx), prep.turn.sessionID, prep.messages, prep.tools, prep.sources, keep)
	}
}

// reportTurnFailure tells the client of a stream that its turn failed. Before the model was asked
// the stream has not started (unless the client waited in a queue or was told what the turn does,
// and was told so), so the client still gets a normal HTTP error instead of a "200 OK" with an
// empty body that leaves it waiting for events that never come. A failed stream has sent the
// reason as an error frame already: it is only logged.
func (o *Orchestrator) reportTurnFailure(ctx context.Context, out *streamOut, err error, sessionID string) {
	switch {
	case err == nil:
	case errors.Is(err, errTurnNotStarted):
		slog.ErrorContext(ctx, "failed to prepare the chat turn", "err", err, "session_id", sessionID)
		out.failure(http.StatusInternalServerError, "internal server error")
	default:
		slog.ErrorContext(ctx, "stream failed", "err", err, "session_id", sessionID)
	}
}

// RegenerateRequest is the body of the request for another answer to the last question of a conversation.
type RegenerateRequest struct {
	SessionID string `json:"session_id"`
	// UsePaid is the same choice as in ChatRequest.
	UsePaid *bool `json:"use_paid,omitempty"`
	// QueueEvents is the same as in ChatRequest.
	QueueEvents bool `json:"queue_events,omitempty"`
	// NotedEvents is taken as in ChatRequest; a regeneration keeps no new event (P154), so it
	// sends no "event: noted".
	NotedEvents bool `json:"noted_events,omitempty"`
	// StatusEvents, ReplaceEvents and YesEvents are the same as in ChatRequest.
	StatusEvents  bool `json:"status_events,omitempty"`
	ReplaceEvents bool `json:"replace_events,omitempty"`
	YesEvents     bool `json:"yes_events,omitempty"`
}

// regeneratedCodeNote follows an answer of the code said again by "Регенерирай" (it is shown, not
// stored).
const regeneratedCodeNote = "\n\n(Този отговор е на кода, не на модела: регенерирането не го сменя и не повтаря действието. " +
	"Ако нещо в него не е вярно, кажи ми го с думи.)"

// HandleRegenerate handles regenerating the last assistant response.
func (o *Orchestrator) HandleRegenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		slog.WarnContext(r.Context(), "method not allowed", slog.String("method", r.Method), slog.String("path", r.URL.Path))
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), chatRequestTimeout)
	defer cancel()
	r = r.WithContext(ctx)

	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(ctx, "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var regenReq RegenerateRequest
	if !readJSONBody(w, r, &regenReq) {
		return
	}

	if !db.WritableSessionID(regenReq.SessionID) {
		slog.WarnContext(ctx, "missing or invalid session_id", slog.String("path", r.URL.Path))
		http.Error(w, sessionIDRequired, http.StatusBadRequest)
		return
	}

	// Like a new turn, a regeneration has the conversation to itself: the answer it replaces
	// is picked out below, and a turn that came in meanwhile must not lose its answer to it.
	out := newStreamOut(w, streamAsks{status: regenReq.StatusEvents, replace: regenReq.ReplaceEvents, yes: regenReq.YesEvents})
	defer out.end()
	unlock, err := o.sessions.lock(ctx, userID, regenReq.SessionID, func() {
		if regenReq.QueueEvents {
			out.send(queuedFrame)
		}
	})
	if err != nil {
		o.refuseBusy(ctx, out, err, regenReq.SessionID)
		return
	}
	defer unlock()
	r = r.WithContext(withStreamOut(r.Context(), out))

	dbMsgs, err := o.db.Queries.GetMessagesBySession(r.Context(), db.GetMessagesBySessionParams{
		UserID:    userID,
		SessionID: regenReq.SessionID,
		Limit:     int32(o.limits().historyMessages),
	})
	if err != nil {
		slog.ErrorContext(ctx, "failed to get messages", "err", err)
		out.failure(http.StatusInternalServerError, "internal server error")
		return
	}

	// The newest messages come first. The answers after the last question are the ones
	// the regeneration replaces (and leaves out of the prompt, see prepareTurn); none when
	// the turn had failed. They are taken by id now, so that a turn sent meanwhile does
	// not lose its answer at the end. A reminder, a monthly report or the report of a task the
	// server wrote after the answer is no part of it: it stays (the code review of 2026-11-27 -
	// it was deleted with the answer).
	var lastUserContent, lastUserMode, codeAnswer, lastAnswer string
	var replaced []uuid.UUID
	for _, m := range dbMsgs {
		if m.Role == "user" {
			lastUserContent, lastUserMode = m.Content, m.Mode.String
			break
		}
		if m.Role == "assistant" && !codeanswers.IsServerNotice(m.ToolLog.String) {
			replaced = append(replaced, m.ID)
			if lastAnswer == "" {
				lastAnswer = m.Content
			}
			if codeAnswer == "" && m.ToolLog.String == codeanswers.CodeAnswerLog {
				codeAnswer = m.Content
			}
		}
	}

	if lastUserContent == "" {
		slog.WarnContext(ctx, "no user message found to regenerate from", slog.String("session_id", regenReq.SessionID))
		out.failure(http.StatusBadRequest, "no user message found to regenerate from")
		return
	}

	// An answer of the code (codeanswers.CodeAnswerLog) is said again as it is: what it did (a bill kept, one
	// marked paid, a reminder removed) is done, and the same message through the code once more
	// would do it again or to another one; the model would answer a "да" it cannot act on.
	if codeAnswer != "" {
		slog.InfoContext(ctx, "the answer to regenerate is the code's; it is said again", "session_id", regenReq.SessionID)
		codeCtx, turn := withTurn(r.Context(), regenReq.SessionID)
		turn.setStatusAnswer(codeAnswer + regeneratedCodeNote)
		// Nothing is stored: the answer in the conversation stays the one it was.
		if _, err := o.streamResponse(w, r.WithContext(codeCtx), regenReq.SessionID, nil, nil, nil, nil); err != nil {
			slog.ErrorContext(ctx, "stream failed", "err", err, "session_id", regenReq.SessionID)
		}
		return
	}

	// The button the question was sent with is pressed again (the code review of 2026-11-27: the
	// regeneration of a turn in a mode ran with none); one no longer known is left out.
	if !validMode(lastUserMode) {
		slog.WarnContext(ctx, "the mode of the question is not known any more; it is regenerated without one", "mode", lastUserMode)
		lastUserMode = ""
	}
	req := ChatRequest{
		SessionID: regenReq.SessionID,
		Content:   lastUserContent,
		UsePaid:   regenReq.UsePaid,
		Mode:      lastUserMode,
		Replaced:  lastAnswer,
	}

	// The new answer takes the place of the old ones only when it is complete; a failed one
	// leaves the conversation as it was. Repeated in Telegram, as on the ordinary path (P69).
	_, err = o.runTurn(r.Context(), userID, turnRun{req: req, regenerate: true, replaced: replaced, stream: o.streamTo(w, r), mirror: true})
	o.reportTurnFailure(ctx, out, err, req.SessionID)
}

// refuseBusy answers a request that waited for its conversation and ran out of time. A client
// that has left (cancelled) is owed nothing.
func (o *Orchestrator) refuseBusy(ctx context.Context, out *streamOut, err error, sessionID string) {
	if errors.Is(err, context.Canceled) {
		slog.InfoContext(ctx, "the client left while it waited for its conversation", "session_id", sessionID)
		return
	}
	slog.WarnContext(ctx, "the conversation stayed busy", "err", err, "session_id", sessionID)
	out.failure(http.StatusServiceUnavailable, busyMessage)
}

// ChatTurn is the outcome of a chat turn run without HTTP.
type ChatTurn struct {
	// Answer has the hidden reasoning and the tool markup already removed.
	Answer string
	// Proposals are the writes the model asked for in this turn that wait for the
	// user's confirmation.
	Proposals []proposals.Proposal
	// Books are the books the answer rested on, the titles as "откъде знаеш?" gives them; nil for
	// none. The answer names no book (P159) and Telegram shows no sources, so it shows these.
	Books []string
	// Noted is the line "📅 Запомних: …" when the message told an event of the future that was
	// kept (P154); "" for none.
	Noted string
	// Papers are the files to send after the answer: the documents made in the turn, or one that was asked for (P202).
	Papers []codeanswers.ChatPaper
}

// ProcessChat executes the chat pipeline without HTTP dependencies and returns
// the answer with hidden reasoning and tool markup already removed.
func (o *Orchestrator) ProcessChat(ctx context.Context, userID uuid.UUID, req ChatRequest) (string, error) {
	turn, err := o.ProcessChatTurn(ctx, userID, req)
	return turn.Answer, err
}

// ProcessChatTurn is ProcessChat that also reports the proposals of the turn, so
// a caller without an event stream (Telegram) can ask the user about them.
func (o *Orchestrator) ProcessChatTurn(ctx context.Context, userID uuid.UUID, req ChatRequest) (ChatTurn, error) {
	ctx = context.WithValue(ctx, api.ParsedUserIDKey, userID)

	// The rules of the chat stream (P96: Telegram did not check the button).
	if problem := turnRequestProblem(req); problem != "" {
		return ChatTurn{}, errors.New(problem)
	}

	// See HandleStreamChat: one turn at a time in a conversation. The caller's time
	// (Telegram: chatTurnTimeout) covers the wait; when it ends first nothing was stored.
	unlock, err := o.sessions.lock(ctx, userID, req.SessionID, nil)
	if err != nil {
		slog.WarnContext(ctx, "the conversation stayed busy", "err", err, "session_id", req.SessionID)
		return ChatTurn{}, fmt.Errorf("%w: %v", ErrConversationBusy, err)
	}
	defer unlock()

	ctx, papers := codeanswers.WithPaperTray(ctx)
	// The answer is made whole and given back; it is not repeated in Telegram, where it goes anyway.
	res, err := o.runTurn(ctx, userID, turnRun{req: req})
	if err != nil {
		if errors.Is(err, errTurnNotStarted) {
			slog.ErrorContext(ctx, "failed to prepare the chat turn", "err", err, "session_id", req.SessionID)
		}
		return ChatTurn{}, err
	}
	return ChatTurn{Answer: res.reply, Proposals: res.turn.madeProposals(), Books: res.books, Noted: res.noted, Papers: papers()}, nil
}
