package agent

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/agent/codeanswers"
	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// RegisterWayRoutes adds the passport of an answer and the map of the tools to a mux whose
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

// shownWay is what GET /messages/{id}/way returns.
type shownWay struct {
	passport.Shown
	// Mistake is what the card needs for "Тук сбърка" (answer_mistake.go).
	Mistake shownMistake `json:"mistake"`
}

// passport reads the passport of an answer of the user, with the record in it; db.ErrNoWay for none.
func (o *Orchestrator) passport(ctx context.Context, userID, id uuid.UUID) (rec passport.Record, stored db.StoredWay, err error) {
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
	shown := shownWay{Shown: passport.Show(stored.Version, stored.At, rec), Mistake: showMistake(marked, rec)}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(shown); err != nil {
		slog.WarnContext(r.Context(), "the passport of an answer was not sent", "err", err)
	}
}

// buildMap is the map of the tools of this server with the counts.
func (o *Orchestrator) buildMap(days int, c db.WayCounts) passport.Map {
	return passport.BuildMap(days, c, passport.Server{Codes: codeanswers.Names(), Offered: o.toolsOnOffer(), On: o.entryOn})
}

// toolsOnOffer are the tools a turn of this server can offer: always, once their stub is called, or with
// a link in the message.
func (o *Orchestrator) toolsOnOffer() map[string]bool {
	out := map[string]bool{addToLibraryTool: true}
	defs := toolDefinitions()
	for _, g := range o.groups {
		defs = append(append(defs, g.stub), g.tools...)
	}
	for _, t := range defs {
		if t.Function != nil {
			out[toolLabel(t.Function.Name)] = true
		}
	}
	return out
}

const (
	// maxMapDays: a longer window is a mistake of the caller; without days the whole time is counted.
	maxMapDays = 3650
	// wayListDefault and wayListMost are how many answers the list gives.
	wayListDefault = 30
	wayListMost    = 100
)

// numberParam is the number the request gives under name, or def without one; ok is false for one that is
// not between least and most.
func numberParam(r *http.Request, name string, def, least, most int) (n int, ok bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil && n >= least && n <= most
}

// HandleToolMap returns the map of the tools with the counts of the user.
func (o *Orchestrator) HandleToolMap(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	days, ok := numberParam(r, "days", 0, 1, maxMapDays)
	if !ok {
		http.Error(w, "days must be a number between 1 and 3650", http.StatusBadRequest)
		return
	}
	since := time.Time{}
	if days > 0 {
		since = time.Now().AddDate(0, 0, -days)
	}
	counts, err := o.db.CountWays(r.Context(), userID, since)
	if err != nil {
		slog.ErrorContext(r.Context(), "the map of the tools could not be counted", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	sendJSON(w, r, o.buildMap(days, counts))
}

// shownLine is an answer in the list of GET /ways.
type shownLine struct {
	MessageID uuid.UUID `json:"message_id"`
	SessionID string    `json:"session_id"`
	At        time.Time `json:"at"`
	Question  string    `json:"question"`
	// CodeTitle is the answer of the code that gave it, "" for the model; Tools are the names of the
	// tools it called, each once.
	CodeTitle string   `json:"code_title,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	WholeMS   int64    `json:"whole_ms"`
}

// HandleWays returns the newest answers of the user that have a passport: all of them, or those of one
// entry of the map (?kind=tool&id=web_search).
func (o *Orchestrator) HandleWays(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	kind, id := r.URL.Query().Get("kind"), r.URL.Query().Get("id")
	switch kind {
	case "", db.WaysOfTool, db.WaysOfCode, db.WaysOfStep:
	default:
		http.Error(w, "kind must be tool, code or step", http.StatusBadRequest)
		return
	}
	if (kind == "") != (id == "") {
		http.Error(w, "kind and id go together", http.StatusBadRequest)
		return
	}
	limit, ok := numberParam(r, "limit", wayListDefault, 1, wayListMost)
	if !ok {
		http.Error(w, "limit must be a number between 1 and 100", http.StatusBadRequest)
		return
	}
	lines, err := o.db.Ways(r.Context(), userID, kind, id, limit)
	if err != nil {
		slog.ErrorContext(r.Context(), "the answers of the map could not be read", "kind", kind, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	out := make([]shownLine, len(lines))
	for i, l := range lines {
		out[i] = shownLine{MessageID: l.MessageID, SessionID: l.SessionID, At: l.At, Question: l.Question, WholeMS: l.WholeMS}
		if l.Code != "" {
			out[i].CodeTitle = passport.Title(l.Code)
		}
		seen := map[string]bool{}
		for _, t := range l.Tools {
			if !seen[t] {
				seen[t] = true
				out[i].Tools = append(out[i].Tools, passport.Title(t))
			}
		}
	}
	sendJSON(w, r, map[string][]shownLine{"answers": out})
}

func sendJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.WarnContext(r.Context(), "an answer was not sent", "path", r.URL.Path, "err", err)
	}
}
