package agent

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/agent/passport"
	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// "Тук сбърка" in the card of an answer (2026-12-26, asked for by the owner): he says what was wrong, or what
// kind of message his was. The kinds are those the gate of the books reads (booksLiftKinds, booksLiftOther), so
// every mark is a true example next to what was read (table answer_mistakes, migration 62).

// mistakeChoice is something he can choose in the card, with its name.
type mistakeChoice struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// mistakeKinds are what can be wrong with an answer, as he sees them. An id is kept in the database.
var mistakeKinds = []mistakeChoice{
	{"misread", "Не ме разбра"},
	{"false", "Грешно или измислено"},
	{"not_done", "Не направи каквото поисках"},
	{"books", "Книгите не бяха на място"},
	{"no_search", "Трябваше да потърси"},
	{"search", "Търси излишно"},
	{"tone", "Не този тон"},
	{"repeats", "Повтаря се"},
}

// shownMistake is what the card of an answer needs to mark it: the choices, what the server took his message
// for ("" when it did not read it), and the mark there is.
type shownMistake struct {
	What     string          `json:"what"`
	Kind     string          `json:"kind"`
	ReadKind string          `json:"read_kind"`
	Whats    []mistakeChoice `json:"whats"`
	Kinds    []mistakeChoice `json:"kinds"`
}

func showMistake(m db.Mistake, rec passport.Record) shownMistake {
	out := shownMistake{What: m.What, Kind: m.Kind, ReadKind: readKind(rec), Whats: mistakeKinds}
	for _, kind := range slices.Concat(booksLiftKinds, booksLiftOther) {
		out.Kinds = append(out.Kinds, mistakeChoice{ID: kind, Title: passport.Title(passport.FactKind + kind)})
	}
	return out
}

// readKind is the kind of the message the passport of its answer keeps, "" for none.
func readKind(rec passport.Record) string {
	for _, f := range rec.Facts {
		if kind, ok := strings.CutPrefix(f, passport.FactKind); ok {
			return kind
		}
	}
	return ""
}

// mistakeRequest is the body of the request that marks an answer as a mistake: what was wrong and of which
// kind the message was.
type mistakeRequest struct {
	What string `json:"what"`
	Kind string `json:"kind"`
}

// HandleMistake keeps what the user marked as wrong in an answer of theirs; both "" take it back.
func (o *Orchestrator) HandleMistake(w http.ResponseWriter, r *http.Request) {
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
	var req mistakeRequest
	if !readJSONBody(w, r, &req) {
		return
	}
	if req.What != "" && !slices.ContainsFunc(mistakeKinds, func(k mistakeChoice) bool { return k.ID == req.What }) ||
		req.Kind != "" && !slices.Contains(booksLiftKinds, req.Kind) && !slices.Contains(booksLiftOther, req.Kind) {
		http.Error(w, "unknown what or kind", http.StatusBadRequest)
		return
	}
	// The card that marks is the card of a passport: an answer without one has nothing to mark it from.
	rec, _, err := o.passport(r.Context(), userID, id)
	if err == nil {
		err = o.db.MarkMistake(r.Context(), userID, id, db.Mistake{What: req.What, Kind: req.Kind}, readKind(rec))
	}
	switch {
	case errors.Is(err, db.ErrNoWay), errors.Is(err, db.ErrNoSuchAnswer):
		http.Error(w, "answer not found", http.StatusNotFound)
		return
	case err != nil:
		slog.ErrorContext(r.Context(), "a mistake could not be marked", "message_id", id, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	slog.InfoContext(r.Context(), "a mistake was marked", "message_id", id, "what", req.What, "kind", req.Kind, "read_kind", readKind(rec))
	w.WriteHeader(http.StatusNoContent)
}
