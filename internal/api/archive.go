package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// The archive of the conversations (P107, the owner on 2026-12-04): "Изтрий" in the app puts a
// conversation here instead of deleting it; "Изтрий завинаги" is DELETE /chat/sessions/{id}, of the
// conversation or of its archived id.

// ArchiveSessionRequest is the body of POST /chat/sessions/{id}/archive: the name the app showed
// for the conversation ("Чат 3", "Telegram"), kept with it for the list of the archive.
type ArchiveSessionRequest struct {
	Name string `json:"name"`
}

// ArchiveSessionResponse is the answer of POST /chat/sessions/{id}/archive. A conversation without
// messages is not archived: Archived is false and ArchiveID empty.
type ArchiveSessionResponse struct {
	Archived  bool   `json:"archived"`
	ArchiveID string `json:"archive_id,omitempty"`
	Messages  int64  `json:"messages"`
}

// ArchivedConversationDTO is one archived conversation as the app lists it. Its messages are read
// with GET /messages?session_id=<archive_id>.
type ArchivedConversationDTO struct {
	ArchiveID         string    `json:"archive_id"`
	Name              string    `json:"name"`
	OriginalSessionID string    `json:"original_session_id"`
	ArchivedAt        time.Time `json:"archived_at"`
	LastMessageAt     time.Time `json:"last_message_at"`
	Messages          int64     `json:"messages"`
	FirstMessage      string    `json:"first_message"`
}

// ArchiveResponse is the body of GET /chat/archive.
type ArchiveResponse struct {
	Conversations []ArchivedConversationDTO `json:"conversations"`
}

const (
	// defaultArchiveLimit and maxArchiveLimit are how many archived conversations one list has.
	defaultArchiveLimit = 100
	maxArchiveLimit     = 500
	// archivePreviewChars is how much of the first message of the person the list shows.
	archivePreviewChars = 160
)

// ArchiveSessionHandler puts a conversation of the user in the archive (db.ArchiveSession): its
// messages and summary stay, under an id of their own, and the conversation starts empty. An id that
// is archived already or kept for the memory analysis is refused (400).
func (a *API) ArchiveSessionHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	sessionID := r.PathValue("id")
	if !db.WritableSessionID(sessionID) {
		http.Error(w, "invalid session id", http.StatusBadRequest)
		return
	}
	var req ArchiveSessionRequest
	if !decodeJSON(w, r, &req) {
		return
	}

	res, err := a.db.ArchiveSession(r.Context(), userID, sessionID, req.Name)
	if err != nil {
		writeInternalError(w, r, "failed to archive a chat session", err)
		return
	}
	slog.InfoContext(r.Context(), "chat session archived",
		slog.Bool("archived", res.ID != ""), slog.Int64("messages", res.Messages), slog.Int64("summaries", res.Summaries),
		slog.Int64("attachments", res.Attachments), slog.Int64("traces", res.Traces), slog.Int64("pinned_books", res.Books))

	w.Header().Set("Content-Type", "application/json")
	out := ArchiveSessionResponse{Archived: res.ID != "", ArchiveID: res.ID, Messages: res.Messages}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the archive answer", slog.Any("error", err))
	}
}

// ListArchiveHandler lists the archived conversations of the user, newest first, at most "limit"
// (default 100, at most 500).
func (a *API) ListArchiveHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	limit := defaultArchiveLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			http.Error(w, "limit must be a positive integer", http.StatusBadRequest)
			return
		}
		limit = min(n, maxArchiveLimit)
	}

	rows, err := a.db.Queries.ListArchivedSessions(r.Context(), db.ListArchivedSessionsParams{
		UserID: userID, PreviewChars: archivePreviewChars, RowLimit: int32(limit),
	})
	if err != nil {
		writeInternalError(w, r, "failed to list the archive", err)
		return
	}
	out := ArchiveResponse{Conversations: make([]ArchivedConversationDTO, 0, len(rows))}
	for _, row := range rows {
		out.Conversations = append(out.Conversations, ArchivedConversationDTO{
			ArchiveID: row.SessionID, Name: row.Name, OriginalSessionID: row.OriginalSessionID,
			ArchivedAt: row.ArchivedAt, LastMessageAt: row.LastMessageAt, Messages: row.Messages, FirstMessage: row.FirstMessage,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the archive", slog.Any("error", err))
	}
}
