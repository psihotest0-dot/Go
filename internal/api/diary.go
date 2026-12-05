package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// diaryListLimit is how many entries GET /diary returns, the newest first.
const diaryListLimit = 200

// DiaryEntryDTO is an entry of Lili's diary (P112) as the clients see it: what he wrote, as he
// wrote it, what happened and what she concluded about herself. Kind is "praise" or "correction".
type DiaryEntryDTO struct {
	ID        uuid.UUID `json:"id"`
	SessionID string    `json:"session_id"`
	Kind      string    `json:"kind"`
	HisWords  string    `json:"his_words"`
	Event     string    `json:"event"`
	Lesson    string    `json:"lesson"`
	CreatedAt time.Time `json:"created_at"`
}

// RegisterDiaryRoutes adds the endpoints of Lili's diary to a mux whose requests already carry
// the user:
//
//	GET    /diary       the entries of the user, the newest first
//	DELETE /diary/{id}  remove one entry for good
//
// An entry is written by the diary job (jobs/diary.go), never here.
func (a *API) RegisterDiaryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /diary", a.ListDiaryHandler)
	mux.HandleFunc("DELETE /diary/{id}", a.DeleteDiaryEntryHandler)
}

// ListDiaryHandler returns the entries of the user's diary, the newest first.
func (a *API) ListDiaryHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	entries, err := a.db.Queries.ListDiaryEntries(r.Context(), db.ListDiaryEntriesParams{UserID: userID, MaxRows: diaryListLimit})
	if err != nil {
		writeInternalError(w, r, "failed to list the diary", err)
		return
	}
	dtos := make([]DiaryEntryDTO, 0, len(entries))
	for _, e := range entries {
		dtos = append(dtos, DiaryEntryDTO{
			ID: e.ID, SessionID: e.SessionID, Kind: e.Kind, HisWords: e.HisWords,
			Event: e.Event, Lesson: e.Lesson, CreatedAt: e.CreatedAt,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(dtos); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the diary", slog.Any("error", err))
	}
}

// DeleteDiaryEntryHandler removes one entry of the user's diary for good. An entry that does not
// exist (or belongs to someone else) is a 404.
func (a *API) DeleteDiaryEntryHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "invalid diary entry id", http.StatusBadRequest)
		return
	}
	deleted, err := a.db.Queries.DeleteDiaryEntry(r.Context(), db.DeleteDiaryEntryParams{ID: id, UserID: userID})
	if err != nil {
		writeInternalError(w, r, "failed to delete a diary entry", err)
		return
	}
	if deleted == 0 {
		http.Error(w, "diary entry not found", http.StatusNotFound)
		return
	}
	slog.Info("diary entry deleted", slog.String("id", id.String()), slog.String("user_id", userID.String()))
	w.WriteHeader(http.StatusNoContent)
}
