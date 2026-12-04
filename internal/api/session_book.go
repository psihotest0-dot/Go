package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// The book a conversation is pinned to (plan item R4; agent/session_book.go): the button of Flet
// pins and unpins it here, the words of the chat do the same through the code of the agent.
//
//	GET    /chat/sessions/{id}/book  {"book": null} or {"book": {...}}
//	PUT    /chat/sessions/{id}/book  {"file_id": "<uuid>"} -> {"book": {...}}; 404 for a file that is
//	                                 not a live, completed file of the user
//	DELETE /chat/sessions/{id}/book  204, also when none was pinned

// SessionBookDTO is the pinned book of a conversation.
type SessionBookDTO struct {
	FileID   uuid.UUID `json:"file_id"`
	FileName string    `json:"file_name"`
	PinnedAt time.Time `json:"pinned_at"`
}

// SessionBookResponse is the body of GET and PUT: Book is null when no book is pinned.
type SessionBookResponse struct {
	Book *SessionBookDTO `json:"book"`
}

// PinSessionBookRequest is the body of PUT.
type PinSessionBookRequest struct {
	FileID string `json:"file_id"`
}

func (a *API) registerSessionBookRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /chat/sessions/{id}/book", a.GetSessionBookHandler)
	mux.HandleFunc("PUT /chat/sessions/{id}/book", a.PinSessionBookHandler)
	mux.HandleFunc("DELETE /chat/sessions/{id}/book", a.UnpinSessionBookHandler)
}

// sessionOf is the user and the session id of a request to /chat/sessions/{id}/…; false when the
// response is written already (401, 400).
func sessionOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, string, bool) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return uuid.Nil, "", false
	}
	sessionID := r.PathValue("id")
	if !db.ValidSessionID(sessionID) || strings.HasPrefix(sessionID, db.RetiredSessionPrefix) {
		http.Error(w, "invalid session id", http.StatusBadRequest)
		return uuid.Nil, "", false
	}
	return userID, sessionID, true
}

// writeSessionBook writes the pinned book of the session (or null).
func (a *API) writeSessionBook(w http.ResponseWriter, r *http.Request, userID uuid.UUID, sessionID string) {
	out := SessionBookResponse{}
	row, err := a.db.Queries.GetSessionBook(r.Context(), db.GetSessionBookParams{UserID: userID, SessionID: sessionID})
	switch {
	case err == nil:
		out.Book = &SessionBookDTO{FileID: row.FileID, FileName: row.FileName, PinnedAt: row.PinnedAt}
	case !errors.Is(err, sql.ErrNoRows):
		writeInternalError(w, r, "failed to read the pinned book", err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the pinned book", slog.Any("error", err))
	}
}

// GetSessionBookHandler returns the book the conversation is pinned to.
func (a *API) GetSessionBookHandler(w http.ResponseWriter, r *http.Request) {
	userID, sessionID, ok := sessionOf(w, r)
	if !ok {
		return
	}
	a.writeSessionBook(w, r, userID, sessionID)
}

// PinSessionBookHandler pins a file of the user's library to the conversation, in the place of the
// one pinned before.
func (a *API) PinSessionBookHandler(w http.ResponseWriter, r *http.Request) {
	userID, sessionID, ok := sessionOf(w, r)
	if !ok {
		return
	}
	var body PinSessionBookRequest
	if !decodeJSON(w, r, &body) {
		return
	}
	fileID, err := uuid.Parse(strings.TrimSpace(body.FileID))
	if err != nil {
		http.Error(w, "file_id must be the id of a file", http.StatusBadRequest)
		return
	}
	if _, err := a.db.Queries.PinSessionBook(r.Context(), db.PinSessionBookParams{SessionID: sessionID, FileID: fileID, UserID: userID}); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Not the user's, deleted, or not processed yet: one answer for all, so that the ids of
			// other users' files tell nothing.
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
		writeInternalError(w, r, "failed to pin the book", err)
		return
	}
	metrics.SessionBookPins.WithLabelValues("pinned").Inc()
	a.writeSessionBook(w, r, userID, sessionID)
}

// UnpinSessionBookHandler unpins the book of the conversation.
func (a *API) UnpinSessionBookHandler(w http.ResponseWriter, r *http.Request) {
	userID, sessionID, ok := sessionOf(w, r)
	if !ok {
		return
	}
	n, err := a.db.Queries.UnpinSessionBook(r.Context(), db.UnpinSessionBookParams{UserID: userID, SessionID: sessionID})
	if err != nil {
		writeInternalError(w, r, "failed to unpin the book", err)
		return
	}
	if n > 0 {
		metrics.SessionBookPins.WithLabelValues("unpinned").Inc()
	}
	w.WriteHeader(http.StatusNoContent)
}
