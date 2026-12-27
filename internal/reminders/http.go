package reminders

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/metrics"
)

// ReminderDTO is a kept reminder as the clients see it (P102): Next is when it is sent next, in
// words as the chat says it; Repeat is "" for a reminder sent once; Early marks a sending ahead of
// its day ("ден преди това", "седмица предварително"), which Next already says ("… (седмица преди
// 12.12)"), so a client adds no label of its own (Flet Ф6).
type ReminderDTO struct {
	ID        int64     `json:"id"`
	SessionID string    `json:"session_id"`
	Text      string    `json:"text"`
	NextAt    time.Time `json:"next_at"`
	Next      string    `json:"next"`
	Repeat    string    `json:"repeat"`
	Early     bool      `json:"early"`
}

// Routes are the endpoints of the reminders:
//
//	GET    /v1/reminders              the kept reminders of the user, the next first
//	DELETE /v1/reminders/{id}         cancel one (as "махни напомнянето" in the chat does)
//	GET    /v1/reminders/removed      the ones taken away in the last RestoreDays whose time has not
//	                                  come, the newest change first (Flet Ф2)
//	POST   /v1/reminders/{id}/restore bring one of those back (as "върни напомнянето" in the chat,
//	                                  P120; the undo of the app after a removal)
//
// A reminder is made in the chat, where the person says yes to it, never here.
type Routes struct {
	store *Store
	loc   *time.Location
	now   func() time.Time
}

// NewRoutes returns the endpoints of the reminders kept in store; loc is the zone the times are
// said in.
func NewRoutes(store *Store, loc *time.Location) *Routes {
	return &Routes{store: store, loc: loc, now: time.Now}
}

// Register adds the endpoints to a mux whose requests already carry the user.
func (h *Routes) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/reminders", h.list)
	mux.HandleFunc("DELETE /v1/reminders/{id}", h.cancel)
	mux.HandleFunc("GET /v1/reminders/removed", h.removed)
	mux.HandleFunc("POST /v1/reminders/{id}/restore", h.restore)
}

// RestoreDays is how far back a reminder taken away is offered back.
const RestoreDays = 30

// removed lists the reminders taken away in the last RestoreDays that can still come.
func (h *Routes) removed(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	now := h.now()
	gone, err := h.store.Restorable(r.Context(), userID, now, now.AddDate(0, 0, -RestoreDays))
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list the reminders taken away", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	out := make([]ReminderDTO, 0, len(gone))
	for _, rem := range gone {
		out = append(out, ReminderDTO{
			ID: rem.ID, SessionID: rem.Session, Text: rem.Text, NextAt: rem.Next,
			Next: NextText(rem, now, h.loc), Repeat: RepeatText(rem.Rule), Early: rem.Early,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the reminders taken away", "err", err)
	}
}

// restore brings back one reminder taken away: 204, or 404 when there is none such (never taken
// away, its time has passed, or of someone else).
func (h *Routes) restore(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid reminder id", http.StatusBadRequest)
		return
	}
	found, err := h.store.Restore(r.Context(), userID, id, h.now())
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to restore a reminder", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "reminder not found", http.StatusNotFound)
		return
	}
	metrics.Reminders.WithLabelValues("restored").Inc()
	slog.InfoContext(r.Context(), "reminder restored from the app", "id", id, "user_id", userID.String())
	w.WriteHeader(http.StatusNoContent)
}

// list gives the active reminders of the person.
func (h *Routes) list(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	active, err := h.store.Active(r.Context(), userID)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to list the reminders", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	now := h.now()
	out := make([]ReminderDTO, 0, len(active))
	for _, rem := range active {
		out = append(out, ReminderDTO{
			ID: rem.ID, SessionID: rem.Session, Text: rem.Text, NextAt: rem.Next,
			Next: NextText(rem, now, h.loc), Repeat: RepeatText(rem.Rule), Early: rem.Early,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the reminders", "err", err)
	}
}

// cancel removes one kept reminder of the user: 204, or 404 when there is none such (cancelled
// already, sent for the last time, or of someone else).
func (h *Routes) cancel(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid reminder id", http.StatusBadRequest)
		return
	}
	found, err := h.store.Cancel(r.Context(), userID, id)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to cancel a reminder", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !found {
		http.Error(w, "reminder not found", http.StatusNotFound)
		return
	}
	metrics.Reminders.WithLabelValues("cancelled").Inc()
	slog.InfoContext(r.Context(), "reminder cancelled from the app", "id", id, "user_id", userID.String())
	w.WriteHeader(http.StatusNoContent)
}
