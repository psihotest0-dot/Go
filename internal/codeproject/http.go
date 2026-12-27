package codeproject

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"go-monolith/internal/api"
	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// maxBodyBytes bounds a request: a client may write every non-ASCII letter as a six-byte \u escape, and the parts
// of the files come on top of the text.
const maxBodyBytes = 3*MaxBytes + 4<<20

// Response is the body of GET and PUT: Project is null when none is attached.
type Response struct {
	Project *Info `json:"project"`
}

// RegisterRoutes adds the endpoints to a mux whose requests already carry the user (api.UserMiddleware):
//
//	GET    /chat/sessions/{id}/project  {"project": null} or {"project": {...}}, without the files
//	PUT    /chat/sessions/{id}/project  the project as the app read it, in the place of the one before
//	DELETE /chat/sessions/{id}/project  204, also when none was attached
func (s *Store) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /chat/sessions/{id}/project", s.getHandler)
	mux.HandleFunc("PUT /chat/sessions/{id}/project", s.putHandler)
	mux.HandleFunc("DELETE /chat/sessions/{id}/project", s.deleteHandler)
}

func sessionOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, string, bool) {
	userID, ok := r.Context().Value(api.ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return uuid.Nil, "", false
	}
	session := r.PathValue("id")
	if !db.WritableSessionID(session) {
		http.Error(w, "invalid session id", http.StatusBadRequest)
		return uuid.Nil, "", false
	}
	return userID, session, true
}

func (s *Store) getHandler(w http.ResponseWriter, r *http.Request) {
	userID, session, ok := sessionOf(w, r)
	if !ok {
		return
	}
	info, err := s.Info(r.Context(), userID, session)
	if err != nil {
		internalError(w, r, "failed to read the attached project", err)
		return
	}
	writeProject(w, r, info)
}

// putHandler attaches a project of code to a conversation, or replaces the one that is there.
func (s *Store) putHandler(w http.ResponseWriter, r *http.Request) {
	userID, session, ok := sessionOf(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	api.SetJSONReadDeadline(w)
	var p Project
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			metrics.CodeProjects.WithLabelValues("refused").Inc()
			http.Error(w, ErrTooLarge.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	info, err := s.Put(r.Context(), userID, session, &p)
	switch {
	case err == nil:
		metrics.CodeProjects.WithLabelValues("attached").Inc()
		slog.InfoContext(r.Context(), "a project of code is attached", slog.Int("files", info.Files), slog.Int("bytes", info.Bytes), slog.Int("left_out", info.LeftOut))
		writeProject(w, r, info)
	case errors.Is(err, ErrTooLarge), errors.Is(err, ErrTooManyDefs):
		metrics.CodeProjects.WithLabelValues("refused").Inc()
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
	case errors.Is(err, ErrBadSession), errors.Is(err, ErrBadName), errors.Is(err, ErrNoFiles), errors.Is(err, ErrBadFile):
		metrics.CodeProjects.WithLabelValues("refused").Inc()
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		internalError(w, r, "failed to attach a project", err)
	}
}

func (s *Store) deleteHandler(w http.ResponseWriter, r *http.Request) {
	userID, session, ok := sessionOf(w, r)
	if !ok {
		return
	}
	gone, err := s.Delete(r.Context(), userID, session)
	if err != nil {
		internalError(w, r, "failed to take a project away", err)
		return
	}
	if gone {
		metrics.CodeProjects.WithLabelValues("removed").Inc()
	}
	w.WriteHeader(http.StatusNoContent)
}

func internalError(w http.ResponseWriter, r *http.Request, what string, err error) {
	slog.ErrorContext(r.Context(), what, "err", err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}

func writeProject(w http.ResponseWriter, r *http.Request, info *Info) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(Response{Project: info}); err != nil {
		slog.ErrorContext(r.Context(), "failed to write the attached project", "err", err)
	}
}
