package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	openai "github.com/sashabaranov/go-openai"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// wayWriteTimeout bounds the write of a passport: the end of the stream waits for it.
const wayWriteTimeout = 2 * time.Second

// WithPassports keeps the passport of every answer (turn_way.go). settings are the switched-on
// settings of the server (config.SwitchedOn); with the commit of the build they name the version.
func (o *Orchestrator) WithPassports(settings []string) *Orchestrator {
	v := codeVersion(settings)
	o.version = &v
	return o
}

// codeVersion is the version of the running program: the commit go build stamped into it and the
// settings.
func codeVersion(settings []string) db.CodeVersion {
	v := db.CodeVersion{Settings: settings}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				v.Commit = s.Value
			case "vcs.modified":
				v.Uncommitted = s.Value == "true"
			}
		}
	}
	return withVersionID(v)
}

// withVersionID gives v the hash of the rest of it.
func withVersionID(v db.CodeVersion) db.CodeVersion {
	sum := sha256.Sum256([]byte(v.Commit + "\n" + strconv.FormatBool(v.Uncommitted) + "\n" + strings.Join(v.Settings, "\n")))
	v.ID = hex.EncodeToString(sum[:8])
	return v
}

// startWay starts the passport of a turn when they are kept; else the turn has none (nil).
func (o *Orchestrator) startWay(ctx context.Context) (context.Context, *turnWay) {
	if o.version == nil {
		return ctx, nil
	}
	return withWay(ctx)
}

// keepWay writes the passport of a stored answer (uuid.Nil: it was not stored). The person has the
// answer already: a failure is only logged.
func (o *Orchestrator) keepWay(answerID uuid.UUID, way *turnWay, turn *turnState) {
	if way == nil || o.version == nil || o.db == nil || answerID == uuid.Nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), wayWriteTimeout)
	defer cancel()
	record, err := json.Marshal(way.finish(o, turn))
	if err == nil {
		err = o.db.KeepAnswerWay(ctx, answerID, *o.version, record)
	}
	if err != nil {
		slog.WarnContext(ctx, "the passport of an answer could not be kept", "message_id", answerID, "err", err)
	}
}

// streamSeen watches one request to the model for the passport of the turn.
type streamSeen struct {
	way       *turnWay
	start     time.Time
	first     time.Time
	firstText time.Time
	model     string
	round     wayRound
}

// newStreamSeen begins with the request; nil when the turn has no passport.
func newStreamSeen(ctx context.Context, o *Orchestrator, req openai.ChatCompletionRequest) *streamSeen {
	way := wayFrom(ctx)
	if way == nil {
		return nil
	}
	way.notes(req.Messages, o.curiousReplies)
	thinking, _ := req.ChatTemplateKwargs["enable_thinking"].(bool)
	return &streamSeen{way: way, start: time.Now(), round: wayRound{
		Offered: len(req.Tools), Must: req.ToolChoice == "required", Thinking: thinking,
	}}
}

// chunk looks at a piece of the stream.
func (s *streamSeen) chunk(resp openai.ChatCompletionStreamResponse) {
	if s == nil {
		return
	}
	if resp.Model != "" {
		s.model = resp.Model
	}
	if resp.Usage != nil {
		s.round.TokensIn, s.round.TokensOut = resp.Usage.PromptTokens, resp.Usage.CompletionTokens
	}
	if s.first.IsZero() && bringsProgress(resp) {
		s.first = time.Now()
	}
	if len(resp.Choices) == 0 {
		return
	}
	if s.firstText.IsZero() && strings.TrimSpace(resp.Choices[0].Delta.Content) != "" {
		s.firstText = time.Now()
	}
	if reason := resp.Choices[0].FinishReason; reason != "" {
		s.round.End = string(reason)
	}
}

// done keeps the round.
func (s *streamSeen) done(result streamResult, err error) {
	if s == nil {
		return
	}
	s.round.MS = time.Since(s.start).Milliseconds()
	if !s.first.IsZero() {
		s.round.FirstMS = s.first.Sub(s.start).Milliseconds()
	}
	for _, c := range result.toolCalls {
		s.round.Calls = append(s.round.Calls, toolLabel(c.Function.Name))
	}
	switch {
	case errors.Is(err, errSilentStream):
		s.round.End = "silent"
	case errors.Is(err, errRunawayCall):
		s.round.End = "runaway"
	case errors.Is(err, errLoopedAnswer):
		s.round.End = "looped"
	case errors.Is(err, errWornOpening):
		s.round.End = "opening"
		s.firstText = time.Time{} // nothing of it was shown
	case err != nil:
		s.round.End = "error"
	}
	s.way.round(s.round, s.model, s.firstText)
}

// shownStep is a step as the client gets it: with its names.
type shownStep struct {
	wayStepState
	Title string `json:"title"`
	Part  string `json:"part"`
	// WhatTitle is the name of What.
	WhatTitle string `json:"what_title,omitempty"`
}

// shownFact is a fact of the turn with its name.
type shownFact struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// shownTool is a call of a tool with its name.
type shownTool struct {
	wayTool
	Title string `json:"title"`
}

// shownPart is a part of the path with its steps.
type shownPart struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Steps []shownStep `json:"steps"`
}

// shownWay is what GET /messages/{id}/way returns.
type shownWay struct {
	Version db.CodeVersion `json:"version"`
	At      time.Time      `json:"at"`
	Parts   []shownPart    `json:"parts"`
	wayRecord
	// Steps of the record are in Parts; the facts and the tools get their names.
	Steps []wayStepState `json:"steps,omitempty"`
	Facts []shownFact    `json:"facts,omitempty"`
	Tools []shownTool    `json:"tools,omitempty"`
	// Mistake is what the card needs for "Тук сбърка" (answer_mistake.go).
	Mistake shownMistake `json:"mistake"`
}

// showWay puts the steps of a record in their parts, with the names of today. A step the code has no
// more keeps its id for a name; one that is newer than the record is not in it.
func showWay(v db.CodeVersion, at time.Time, rec wayRecord) shownWay {
	known := map[wayStepID]wayStep{}
	for _, s := range waySteps {
		known[s.id] = s
	}
	out := shownWay{Version: v, At: at, wayRecord: rec}
	for _, f := range rec.Facts {
		out.Facts = append(out.Facts, shownFact{ID: f, Title: wayTitle(f)})
	}
	for _, t := range rec.Tools {
		out.Tools = append(out.Tools, shownTool{wayTool: t, Title: wayTitle(t.Name)})
	}
	place := map[string]int{}
	for _, s := range rec.Steps {
		step, ok := known[s.ID]
		if !ok {
			step = wayStep{id: s.ID, part: "gone", title: string(s.ID)}
		}
		i, ok := place[step.part]
		if !ok {
			i = len(out.Parts)
			place[step.part] = i
			title := wayPartTitles[step.part]
			if title == "" {
				title = "Стъпки, които вече ги няма"
			}
			out.Parts = append(out.Parts, shownPart{ID: step.part, Title: title})
		}
		out.Parts[i].Steps = append(out.Parts[i].Steps, shownStep{wayStepState: s, Title: step.title, Part: step.part, WhatTitle: wayTitle(s.What)})
	}
	return out
}

// RegisterWayRoutes adds the passport of an answer and the map of the tools (tool_map.go) to a mux whose
// requests already carry the user:
//
//	GET /messages/{id}/way              200 the passport; 404 for an answer without one
//	PUT /messages/{id}/mistake          204 {"what": …, "kind": …}: what was wrong in it; both "" take it back
//	GET /ways/map?days=30               200 everything she works with, how often and how well
//	GET /ways?kind=tool&id=web_search   200 the newest answers with a passport, all or of one entry
func (o *Orchestrator) RegisterWayRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /messages/{id}/way", o.HandleAnswerWay)
	mux.HandleFunc("PUT /messages/{id}/mistake", o.HandleMistake)
	mux.HandleFunc("GET /ways/map", o.HandleToolMap)
	mux.HandleFunc("GET /ways", o.HandleWays)
}

// passport reads the passport of an answer of the user, with the record in it; db.ErrNoWay for none.
func (o *Orchestrator) passport(ctx context.Context, userID, id uuid.UUID) (rec wayRecord, stored db.StoredWay, err error) {
	stored, err = o.db.AnswerWay(ctx, userID, id)
	if err == nil {
		err = json.Unmarshal(stored.Way, &rec)
	}
	return rec, stored, err
}

// HandleAnswerWay returns the passport of an answer of the user.
func (o *Orchestrator) HandleAnswerWay(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "the id of a message is required", http.StatusBadRequest)
		return
	}
	rec, stored, err := o.passport(r.Context(), userID, id)
	if errors.Is(err, db.ErrNoWay) {
		http.Error(w, "this answer has no passport", http.StatusNotFound)
		return
	}
	var marked db.Mistake
	if err == nil {
		marked, err = o.db.MistakeOf(r.Context(), userID, id)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "the passport of an answer could not be read", "message_id", id, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	shown := showWay(stored.Version, stored.At, rec)
	shown.Mistake = showMistake(marked, rec)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(shown); err != nil {
		slog.WarnContext(r.Context(), "the passport of an answer was not sent", "err", err)
	}
}
