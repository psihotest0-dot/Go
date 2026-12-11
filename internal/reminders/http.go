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
//	GET    /v1/reminders       the kept reminders of the user, the next first
//	DELETE /v1/reminders/{id}  cancel one (as "махни напомнянето" in the chat does)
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
}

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
