package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/answerplan"
	"go-monolith/internal/api"
	"go-monolith/internal/attachments"
	"go-monolith/internal/bills"
	"go-monolith/internal/config"
	"go-monolith/internal/db"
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
	// groups are the tools that are not on offer until the model asks for them (see
	// toolGroup).
	groups []toolGroup
	// addToLibrary: the tool add_to_library is offered in a turn whose conversation has a
	// link the person wrote (see offersLibraryAdd).
	addToLibrary bool
	// plans keeps the plan of the task of a conversation; nil means no plans (see plan_tool.go).
	plans *taskplan.Store
	// paid is the paid model of the chat (nil: none), paidName its name; libraryPaid says that
	// the questions to the library go to it on their own. See model_routing.go.
	paid        llm.LLMClient
	paidName    string
	libraryPaid bool
	// answerPlanner makes the plan of an answer to a personal message; nil: off (answer_plan.go).
	answerPlanner *answerplan.Planner
	// leanPrompt is LEAN_PROMPT_ENABLED: the prompt without the parts that the measurement of
	// 2026-11-22 found to be of no use (WithLeanPrompt).
	leanPrompt bool
	// contextAfterHistory is CONTEXT_AFTER_HISTORY_ENABLED: the memories and the summaries of a
	// turn go after the history, for the prompt cache of the model servers (turn_context.go).
	contextAfterHistory bool
	// explainDossier is EXPLAIN_DOSSIER_ENABLED: the explanation from the library (explain.go);
	// explainCloud is EXPLAIN_LLM=deepseek: such a turn goes to the paid model.
	explainDossier, explainCloud bool
	// statusAnswer is STATUS_ANSWER_ENABLED: "успя ли?" is answered by the code (status_answer.go).
	statusAnswer bool
	// distillation reads how far the distillation of the files is (distillation_answer.go); nil: the
	// model answers.
	distillation distillationReader
	// helpAnswer is HELP_ANSWER_ENABLED: "какво можеш?" is answered by the code (help_answer.go).
	helpAnswer bool
	// diaryOn: the diary job writes new entries (DIARY_ENABLED, diary_answer.go); the entries
	// there are read and used either way.
	diaryOn bool
	// reminders: the reminders of the chat (reminder_answer.go); nil means off.
	reminders *reminderDesk
	// bills: the answers of the code about the bills (bill_answer.go); nil means off.
	bills *bills.Service
	// runPlans keeps the plans of the tasks the server walks itself and runner walks them
	// (TASK_RUN_ENABLED, task_run.go); nil: off.
	runPlans *taskplan.Store
	runner   taskRunWaker
	// questionEvery is CHAT_QUESTION_EVERY: every this-many-th reply of a conversation ends
	// with a question; 0, the value of an Orchestrator built without NewOrchestrator, puts
	// the dose off. See closing_note.go.
	questionEvery int
}

// WithFileTools offers the tools for the user's own files (plan item P44) as a group:
// their stub is on offer in every turn, the tools themselves after the model called it.
// The registry must have the folder (DefaultToolRegistry.WithFiles).
func (o *Orchestrator) WithFileTools() *Orchestrator {
	o.groups = append(o.groups, filesGroup())
	return o
}

// WithLibraryAdd offers the tool add_to_library (plan item P53) in a conversation where the
// person wrote a link. The registry must have its fetcher and adder
// (DefaultToolRegistry.WithLibraryAdd).
func (o *Orchestrator) WithLibraryAdd() *Orchestrator {
	o.addToLibrary = true
	return o
}

// WithLeanPrompt sends the lean prompt: without the tone examples, the list of the tools (their
// definitions name them) and the second description of the web tools with its example, and
// without read_attachment in a conversation that has no attached file. Measured on 2026-11-22
// (go-monolith-backups\measurements\prompt_modules_2026-11-22): the 90 cases of the tools and
// the books 177 of 180 instead of 171 - the web after a read file 0 of 6 instead of 4 of 6 -
// about 15 % faster, ~1130 tokens less; the owner's blind test of the tone 5 : 5 (and 5 for the
// same at temperature 1.0).
func (o *Orchestrator) WithLeanPrompt() *Orchestrator {
	o.leanPrompt = true
	return o
}

// WithAttachments lets the chat show the files attached to a conversation.
func (o *Orchestrator) WithAttachments(s *attachments.Service) *Orchestrator {
	o.attachments = s
	return o
}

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

	// The one rule of a conversation's id (db.ValidSessionID, P97): before, the chat took any
	// id that was not empty, the other endpoints at most 128 characters without control ones.
	// Nothing is written into an archived conversation (P107) or one kept for the memory analysis.
	if !db.WritableSessionID(req.SessionID) || req.Content == "" {
		slog.WarnContext(ctx, "missing or invalid session_id, or no content", slog.String("path", r.URL.Path))
		http.Error(w, sessionAndContentRequired, http.StatusBadRequest)
		return
	}

	if !validMode(req.Mode) {
		http.Error(w, "mode must be one of "+strings.Join(knownModes(), ", "), http.StatusBadRequest)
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
	out := newStreamOut(w, streamAsks{status: req.StatusEvents, replace: req.ReplaceEvents})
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

type RegenerateRequest struct {
	SessionID string `json:"session_id"`
	// UsePaid is the same choice as in ChatRequest.
	UsePaid *bool `json:"use_paid,omitempty"`
	// QueueEvents is the same as in ChatRequest.
	QueueEvents bool `json:"queue_events,omitempty"`
	// PlanEvents is the same as in ChatRequest (P69: the client sent it and the contract
	// promised it, but the regeneration dropped it).
	PlanEvents bool `json:"plan_events,omitempty"`
	// StatusEvents and ReplaceEvents are the same as in ChatRequest.
	StatusEvents  bool `json:"status_events,omitempty"`
	ReplaceEvents bool `json:"replace_events,omitempty"`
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
	out := newStreamOut(w, streamAsks{status: regenReq.StatusEvents, replace: regenReq.ReplaceEvents})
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
	var lastUserContent, lastUserMode, codeAnswer string
	var replaced []uuid.UUID
	for _, m := range dbMsgs {
		if m.Role == "user" {
			lastUserContent, lastUserMode = m.Content, m.Mode.String
			break
		}
		if m.Role == "assistant" && !isServerNotice(m.ToolLog.String) {
			replaced = append(replaced, m.ID)
			if codeAnswer == "" && m.ToolLog.String == codeAnswerLog {
				codeAnswer = m.Content
			}
		}
	}

	if lastUserContent == "" {
		slog.WarnContext(ctx, "no user message found to regenerate from", slog.String("session_id", regenReq.SessionID))
		out.failure(http.StatusBadRequest, "no user message found to regenerate from")
		return
	}

	// An answer of the code (codeAnswerLog) is said again as it is: what it did (a bill kept, one
	// marked paid, a reminder removed) is done, and the same message through the code once more
	// would do it again or to another one; the model would answer a "да" it cannot act on.
	if codeAnswer != "" {
		slog.InfoContext(ctx, "the answer to regenerate is the code's; it is said again", "session_id", regenReq.SessionID)
		codeCtx, turn := withTurn(r.Context(), regenReq.SessionID, false)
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
		SessionID:  regenReq.SessionID,
		Content:    lastUserContent,
		UsePaid:    regenReq.UsePaid,
		Mode:       lastUserMode,
		PlanEvents: regenReq.PlanEvents,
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
	// Remembered are the memories a planned answer used (П55, step 2.5); nil for most turns.
	Remembered []string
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

	if !db.WritableSessionID(req.SessionID) || req.Content == "" {
		return ChatTurn{}, errors.New(sessionAndContentRequired)
	}

	// See HandleStreamChat: one turn at a time in a conversation. The caller's time
	// (Telegram: chatTurnTimeout) covers the wait; when it ends first nothing was stored.
	unlock, err := o.sessions.lock(ctx, userID, req.SessionID, nil)
	if err != nil {
		slog.WarnContext(ctx, "the conversation stayed busy", "err", err, "session_id", req.SessionID)
		return ChatTurn{}, fmt.Errorf("%w: %v", ErrConversationBusy, err)
	}
	defer unlock()

	// The answer is made whole and given back; it is not repeated in Telegram, where it goes anyway.
	res, err := o.runTurn(ctx, userID, turnRun{req: req})
	if err != nil {
		if errors.Is(err, errTurnNotStarted) {
			slog.ErrorContext(ctx, "failed to prepare the chat turn", "err", err, "session_id", req.SessionID)
		}
		return ChatTurn{}, err
	}
	return ChatTurn{Answer: res.reply, Proposals: res.turn.madeProposals(), Remembered: res.turn.remembered()}, nil
}
