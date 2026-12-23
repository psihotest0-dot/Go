package agent

import (
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

const (
	// maxChatBodyBytes bounds the chat and regenerate request bodies before they
	// are decoded, so a malformed client cannot make the process allocate an
	// arbitrarily large buffer.
	maxChatBodyBytes = 1 << 20

	// maxUserMessageTokens bounds a single user turn, measured with the same
	// estimateTokens used by the history budget. Anything larger than the whole
	// context budget is pruned before it can be answered, so rejecting it up
	// front is clearer than silently dropping the question.
	maxUserMessageTokens = 4000
)

// ChatRequest defines the expected payload for the stream chat endpoint.
type ChatRequest struct {
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
	// UsePaid is the owner's choice of the model for this turn: true - the paid one (the
	// button "cloud" of the client), false - the local one even for a library question, left
	// out - the default (the local model; library questions follow LIBRARY_LLM). It does
	// nothing while the paid provider is off.
	UsePaid *bool `json:"use_paid,omitempty"`
	// QueueEvents asks for the frame "event: queued" when the conversation is taken by another
	// reply and this turn has to wait. A client that does not know the frame must not ask for
	// it: it would take the frame for text.
	QueueEvents bool `json:"queue_events,omitempty"`
	// PlanEvents asks for the frame "event: plan" (data: {"remembered": [...]}) after the text of
	// an answer that used the person's memories (П55, step 2.5), for the line "Лили си спомни".
	// A client that does not know the frame must not ask for it.
	PlanEvents bool `json:"plan_events,omitempty"`
	// NotedEvents asks for the frame "event: noted" (data: {"noted": "📅 Запомних: …"}) after the
	// text of an answer whose message told an event of the future that was kept (P154). A client
	// that does not know the frame must not ask for it.
	NotedEvents bool `json:"noted_events,omitempty"`
	// StatusEvents asks for the frames "event: status" (data: {"status": "Търся в книгите…"}):
	// what the turn does while there is no text to show - a search, a page read, the parts of a
	// long file (P101). A client that does not know the frame must not ask for it.
	StatusEvents bool `json:"status_events,omitempty"`
	// ReplaceEvents asks for the frame "event: replace" (data: {"content": "..."}): when the turn
	// was asked again (an answer that claimed a write or a search no tool made), the person saw the
	// first answer, a line under it and the second; the frame gives the answer that is stored, to
	// show in place of all three (P101). A client that does not know the frame must not ask for it.
	ReplaceEvents bool `json:"replace_events,omitempty"`
	// YesEvents asks for the frame "event: awaits_yes" (data: {"awaits_yes": true}) before the end
	// of an answer that closes with a question of the code waiting for "да" or "не" (AwaitsYes, the
	// rule of the Telegram buttons of P100), for buttons that send exactly the word (P137). A client
	// that does not know the frame must not ask for it.
	YesEvents bool `json:"yes_events,omitempty"`
	// Mode is the button the person chose for this message (turn_mode.go): "books", "web",
	// "library", "files", "memory" or "style" - the turn must call a tool of it. Left out: none.
	Mode string `json:"mode,omitempty"`
	// AfterUpload is set by Telegram for the message that comes right after a document was
	// attached there (P164): its caption, or "обобщи го" typed next. Such a message is about that
	// file even without a word for one, and a file the prompt does not show is read first
	// (attachment_force.go). Not part of the API.
	AfterUpload bool `json:"-"`
	// Replaced is the answer that a regeneration replaces (note_again.go). Not part of the API.
	Replaced string `json:"-"`
}

type chatContext struct {
	Memories []string
	// MemoryHits are the memories the search found for the message, the ones of the profile
	// (TopMemories) too: the plan of an answer (answer_plan.go) chooses among them, and the
	// memory that fits "уморен съм" best may well be one the prompt already holds as a profile.
	MemoryHits []uuid.UUID
	Chunks     []string
	Sources    []api.SourceInfo
	Rules      []string
	// StyleNotes are the confirmed notes on how the user likes to be talked to.
	StyleNotes []string
	// Diary are the newest entries of Lili's diary (P112, diaryPromptItems): what she learned
	// about herself from his praise and corrections.
	Diary       []string
	TopMemories []string
	History     []openai.ChatCompletionMessage
	// HistoryAt holds the creation time of each History message, index for
	// index. It tells the rolling summary where the prompt begins.
	HistoryAt  []time.Time
	RollingSum string
	// Attachments are the files the user attached to the conversation, as the
	// system prompt shows them.
	Attachments []promptFile
	// EarlierAnswer is the last answer of the conversation that rested on passages of the
	// library (earlier_answer.go).
	EarlierAnswer codeanswers.EarlierAnswer
	// LastAnswer is the newest answer of the conversation before the message, with its record and
	// sources ("откъде знаеш?", codeanswers/whence.go); nil for none.
	LastAnswer *db.Message
	// Book is the book the conversation is pinned to, when HasBook (books_pinned.go).
	Book    codeanswers.SessionBook
	HasBook bool
	// Curious chooses the rule of the prompt for livelier replies (note_curious.go, P173).
	Curious bool
}
