package bills

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
)

// RegisterRoutes adds POST /v1/bills: a multipart form with "file" (the PDF or the picture of a
// bill) and "session_id" (the conversation the answer goes into). The answer is
// {"message": "..."}: what was read and the question whether to keep it; the upload and the
// message are in the conversation too, so a reload shows them. GET /v1/bills lists the kept and
// the standing bills (list.go, P102). POST /v1/bills/standing/{id}/reminder with {"on": true|false}
// turns the reminder of a standing bill on or off (the switch of the tab, Flet Ф2): the change the
// words "<име> - без напомняне" make after the yes, done at once - the switch is the yes. The answer
// is {"message": "...", "changed": bool}; 404 for a standing bill the person does not have.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/bills", s.uploadHandler)
	mux.HandleFunc("GET /v1/bills", s.listHandler)
	mux.HandleFunc("POST /v1/bills/standing/{id}/reminder", s.standingReminderHandler)
}

// standingReminderRequest is the body of POST /v1/bills/standing/{id}/reminder.
type standingReminderRequest struct {
	On *bool `json:"on"`
}

// standingReminderHandler turns the reminder of a standing bill on or off.
func (s *Service) standingReminderHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid standing bill id", http.StatusBadRequest)
		return
	}
	var req standingReminderRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || req.On == nil {
		http.Error(w, `a JSON body {"on": true|false} is required`, http.StatusBadRequest)
		return
	}
	turn := EditOff
	if *req.On {
		turn = EditOn
	}
	plan, err := s.PlanStandingEdit(r.Context(), userID, id, turn)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to plan the reminder of a standing bill", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !plan.Found {
		http.Error(w, "standing bill not found", http.StatusNotFound)
		return
	}
	message, err := s.ApplyFromApp(r.Context(), userID, plan)
	if err != nil {
		slog.ErrorContext(r.Context(), "failed to change the reminder of a standing bill", "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	slog.InfoContext(r.Context(), "the reminder of a standing bill was set from the app", "id", id, "on", *req.On, "changed", plan.Change)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"message": message, "changed": plan.Change})
}

// uploadHandler reads an uploaded bill and writes what was read, with the question whether to keep it, into
// the conversation (POST /v1/bills).
func (s *Service) uploadHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// A slow client does not hold the connection for ever (P73).
	api.SetUploadReadDeadline(w)
	r.Body = http.MaxBytesReader(w, r.Body, MaxFileBytes+1<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "a multipart form with file and session_id is required", http.StatusBadRequest)
		return
	}
	var session, name string
	var data []byte
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid multipart form", http.StatusBadRequest)
			return
		}
		switch part.FormName() {
		case "session_id":
			// Room for the longest valid id in any script, and a byte more: a longer one stays too long
			// after the cut, so the check below refuses it (P73; 200 bytes cut 129 Cyrillic letters to 100).
			b, _ := io.ReadAll(io.LimitReader(part, 4*db.MaxSessionIDRunes+1))
			session = strings.TrimSpace(string(b))
		case "file":
			name = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, MaxFileBytes+1))
			if err != nil {
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "invalid multipart form", http.StatusBadRequest)
				return
			}
		}
		_ = part.Close()
	}
	if session == "" || data == nil {
		http.Error(w, "file and session_id are required", http.StatusBadRequest)
		return
	}
	// The rule of every endpoint (P73): a bad id would only fail when the conversation is written.
	if !db.ValidSessionID(session) {
		http.Error(w, "session_id must be 1 to 128 characters without control characters", http.StatusBadRequest)
		return
	}
	// A file over the limit but inside the room left for the form (20-21 MB) is too large as well,
	// and is said so as one over the form's room is (P73; before, a 200 with the answer of Read).
	if len(data) > MaxFileBytes {
		http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
		return
	}
	message, err := s.Read(r.Context(), userID, session, name, data)
	if err != nil {
		slog.ErrorContext(r.Context(), "a bill was read but not written into the conversation", "err", err)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
}
