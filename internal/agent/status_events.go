package agent

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"

	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/agent/asks"
	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/llm"
	"go-monolith/internal/textutil"
)

// What Lili is doing while the person sees no text (P101): a search of the books before the
// answer, a page read, the parts of a long file. The client asked for it with status_events and
// gets "event: status" with {"status": "Търся в книгите…"}; the next text, or the next status,
// takes its place. A client that does not know the frame does not ask for it, and a turn without
// a client (Telegram) has no stream to say it in: sayStatus does nothing there.
//
// The same writer sends "event: replace" (replace_events): the answer that is stored, after a
// turn that was asked again, or in which the model answered twice, showed the person an answer it did
// not keep.

// Words of the statuses. They are what the person reads, so they are in Bulgarian.
const (
	statusThinkingOver     = "Обмислям намереното…"
	statusCheckingExcerpts = "Преценявам дали откъсите са по темата…"
	statusWaitingForModel  = "Чакам модела — зает е с друга работа…"
	statusSearchingBooks   = "Търся книги по темата…"
	statusReadingTopic     = "Чета за какво е „%s“…"
	statusReadingPart      = "Чета част %d от %d на „%s“…"
	statusCheckingLinks    = "Проверявам линковете: %d от %d…"
	// statusDetailRunes bounds a query or a name inside a status: the line is one line.
	statusDetailRunes = 60
)

// streamAsks are the frames of this file a client asked for: "status" (status_events), "replace"
// (replace_events) and "awaits_yes" (yes_events).
type streamAsks struct {
	status, replace, yes bool
}

// streamOut is the one writer of a chat turn's event stream. The statuses come from wherever the
// work is - the link checks from several goroutines at once - so every frame is written under one
// lock, and nothing is written once the stream has ended: the response writer is gone then.
type streamOut struct {
	mu      sync.Mutex
	w       http.ResponseWriter
	flusher http.Flusher
	// asks is what the client asked for. Set when the turn starts, never changed.
	asks  streamAsks
	begun bool
	ended bool
	// last is the status shown now; the same one is not sent twice in a row. Text clears it.
	last string
}

func newStreamOut(w http.ResponseWriter, asks streamAsks) *streamOut {
	flusher, _ := w.(http.Flusher)
	return &streamOut{w: w, flusher: flusher, asks: asks}
}

// beginLocked sets the headers of the event stream before its first frame.
func (s *streamOut) beginLocked() {
	if s.begun {
		return
	}
	s.w.Header().Set("Content-Type", "text/event-stream")
	s.w.Header().Set("Cache-Control", "no-cache")
	s.w.Header().Set("Connection", "keep-alive")
	s.begun = true
}

// writeLocked writes one frame and flushes it, beginning the stream when it has not begun. Through
// Write, as fmt.Fprintf did: io.WriteString would take a WriteString of the writer and pass by a
// wrapper that sees only Write (the test that finds the answer stored at [DONE] has one).
func (s *streamOut) writeLocked(frame string) {
	if s.ended || s.flusher == nil {
		return
	}
	s.beginLocked()
	_, _ = s.w.Write([]byte(frame))
	s.flusher.Flush()
}

// send writes a frame that is not text of the answer (sources, proposals, model, plan, queued).
func (s *streamOut) send(frame string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeLocked(frame)
}

// sendData writes a "data:" frame with v as JSON. Text of the answer (content) ends the status
// shown, so the same status may come again after it.
func (s *streamOut) sendData(v map[string]string) {
	b, _ := json.Marshal(v)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, text := v["content"]; text {
		s.last = ""
	}
	s.writeLocked("data: " + string(b) + "\n\n")
}

// begin sends the headers of the stream without a frame (streamResponse begins with its own).
func (s *streamOut) begin() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beginLocked()
}

// say sends a status, when the client asked for them and it is not the one shown now.
func (s *streamOut) say(text string) {
	if s == nil || !s.asks.status || text == "" {
		return
	}
	b, err := json.Marshal(map[string]string{"status": text})
	if err != nil {
		// Only a string inside; not expected.
		slog.Error("failed to marshal a status frame", "err", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || text == s.last {
		return
	}
	s.writeLocked("event: status\ndata: " + string(b) + "\n\n")
	s.last = text
}

// replaceWith gives a client that asked the answer that is stored, to show in place of what it was
// sent (see ChatRequest.ReplaceEvents): "event: replace" with {"content": "..."}.
func (s *streamOut) replaceWith(content string) {
	if !s.asks.replace {
		return
	}
	b, err := json.Marshal(map[string]string{"content": content})
	if err != nil {
		// Only a string inside; not expected.
		slog.Error("failed to marshal a replace frame", "err", err)
		return
	}
	s.send("event: replace\ndata: " + string(b) + "\n\n")
}

// awaitsYesFrame tells a client that the answer waits for "да" or "не" (P137).
const awaitsYesFrame = "event: awaits_yes\ndata: {\"awaits_yes\":true}\n\n"

// sayAwaitsYes sends awaitsYesFrame when the client asked for it and the answer, as it is stored,
// closes with a question of the code that waits for a yes (AwaitsYes: the rule of the Telegram
// buttons, so the two clients never differ). The client puts "Да" and "Не" under the answer, and
// each sends exactly the word: "Добре се справяш" is never taken for a yes there (P133).
func (s *streamOut) sayAwaitsYes(answer string) {
	if !s.asks.yes || !codeanswers.AwaitsYes(answer) {
		return
	}
	s.send(awaitsYesFrame)
}

// fail ends the stream with an "error" frame.
func (s *streamOut) fail(message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failLocked(message)
}

func (s *streamOut) failLocked(message string) {
	b, err := json.Marshal(map[string]string{"error": message})
	if err != nil {
		// Only a string inside; not expected.
		slog.Error("failed to marshal stream error payload", "err", err)
	} else {
		s.writeLocked("event: error\ndata: " + string(b) + "\n\n")
	}
	s.ended = true
}

// done ends the stream with "[DONE]".
func (s *streamOut) done() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writeLocked("data: [DONE]\n\n")
	s.ended = true
}

// end makes every later frame a no-op; the handler calls it before it returns, so work that
// outlives the turn (a goroutine that still holds its context) never writes to a finished response.
func (s *streamOut) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
}

// failure reports a failure of a turn: as an HTTP status while the response has not begun, as the
// terminal "error" frame once it has (a "queued" or a "status" frame went out). The check and the
// write are one step under the lock: a status said in between would put frames before the status
// line of the refusal.
func (s *streamOut) failure(status int, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.begun {
		s.failLocked(message)
		return
	}
	s.ended = true
	http.Error(s.w, message, status)
}

// streamOutKey keeps in the context of a turn the stream to its client.
type streamOutKey struct{}

// withStreamOut puts the turn's stream in ctx, for the statuses of the work the turn does. A wait
// for a slot of the model is said too (llm.WithSlotWaitNotice).
func withStreamOut(ctx context.Context, out *streamOut) context.Context {
	ctx = context.WithValue(ctx, streamOutKey{}, out)
	if out != nil && out.asks.status {
		ctx = llm.WithSlotWaitNotice(ctx, func() { out.say(statusWaitingForModel) })
	}
	return ctx
}

// streamOutFrom is the stream withStreamOut put in ctx, nil outside a streamed turn.
func streamOutFrom(ctx context.Context) *streamOut {
	out, _ := ctx.Value(streamOutKey{}).(*streamOut)
	return out
}

// sayStatus tells the person what the turn does now; nothing when nobody asked.
func sayStatus(ctx context.Context, text string) {
	streamOutFrom(ctx).say(text)
}

// statusDetail is a query or a name cut to fit in a status, on one line.
func statusDetail(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > statusDetailRunes {
		return textutil.Fit(s, statusDetailRunes)
	}
	return s
}

// toolStatus is what a tool call is doing, in the words of the person: the query of a search, the
// site of a page, the name of a file. A tool the person would not care about (a stub that unlocks
// a group, a plan, a memory saved) has none.
func toolStatus(name string, args map[string]interface{}) string {
	arg := func(key string) string {
		v, _ := stringArg(args, key)
		return statusDetail(v)
	}
	with := func(base, detail string) string {
		if detail == "" {
			return base + "…"
		}
		return base + ": „" + detail + "“…"
	}
	switch name {
	case searchDocumentsTool, "search_knowledge_base":
		return with("Търся в книгите", arg("query"))
	case listDocumentsTool:
		return "Гледам списъка на библиотеката…"
	case "search_memories":
		return with("Търся в спомените си", arg("query"))
	case "web_search":
		return with("Търся в интернет", arg("query"))
	case "web_fetch", savePageTool:
		base := "Чета страницата"
		if name == savePageTool {
			base = "Запазвам страницата"
		}
		link, _ := stringArg(args, "url")
		return with(base, siteOf(link))
	case readAttachmentTool:
		return with("Чета прикачения файл", arg("name"))
	case addToLibraryTool:
		return "Добавям в библиотеката…"
	case listFilesTool:
		return "Гледам папката си…"
	case readFileTool:
		return with("Чета файла", arg("name"))
	case writeFileTool, appendFileTool:
		return with("Пиша във файла", arg("name"))
	}
	return ""
}

// forcedStatus is the status of a round that must call one tool: the model writes the call, which
// shows nothing, and the tool runs after it (its own status follows, with the query). A round that
// must call one of the tools of one place says the place: the buttons "Книги" (search_documents or
// list_documents) and "Интернет" (web_search or web_fetch) require two (P116; before it they said
// nothing for 0.7-2 s). Tools of different places say nothing yet.
func forcedStatus(tools []openai.Tool) string {
	if len(tools) == 1 && tools[0].Function != nil {
		return toolStatus(tools[0].Function.Name, nil)
	}
	status := ""
	for _, tool := range tools {
		if tool.Function == nil {
			return ""
		}
		place := forcedPlace[tool.Function.Name]
		if place == "" || (status != "" && place != status) {
			return ""
		}
		status = place
	}
	return status
}

// forcedPlace is the place a required tool looks in, for a round that must call one of several.
var forcedPlace = map[string]string{
	searchDocumentsTool:     "Търся в книгите…",
	"search_knowledge_base": "Търся в книгите…",
	listDocumentsTool:       "Търся в книгите…",
	"web_search":            "Търся в интернет…",
	"web_fetch":             "Търся в интернет…",
}

// siteOf is the site of a link for a status ("bg.wikipedia.org"); "" when it is not a link.
func siteOf(link string) string {
	return statusDetail(strings.TrimPrefix(asks.HostOf(link), "www."))
}
