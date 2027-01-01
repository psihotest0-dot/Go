package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"go-monolith/internal/db"
)

// relationThoughtsLimit is how many of her thoughts GET /relation returns, the newest first.
const relationThoughtsLimit = 60

// relationZone is the person's clock: reminders.Zone (that package imports this one).
const relationZone = "Europe/Berlin"

// RelationDTO is the relationship as the app shows it (P163): the level and since when, the switch
// of the reproaches, her picture of him and her thoughts (in English, as she writes them).
type RelationDTO struct {
	// Enabled is false while RELATION_THOUGHTS_ENABLED is off: nothing new is written.
	Enabled  bool                 `json:"enabled"`
	Level    int                  `json:"level"`
	Since    string               `json:"since,omitempty"`
	Reproach bool                 `json:"reproach"`
	Picture  *RelationPictureDTO  `json:"picture,omitempty"`
	Thoughts []RelationThoughtDTO `json:"thoughts"`
	// Closer are the days that brought the person closer to her, the newest first, with her reasons
	// (RELATION_CHARACTERS_ENABLED; in Bulgarian); they move the level up.
	Closer []RelationCloserDTO `json:"closer"`
}

// RelationCloserDTO is a day that brought him closer: his words and what they mean to her.
type RelationCloserDTO struct {
	Day   string `json:"day"`
	Words string `json:"words"`
	Why   string `json:"why"`
}

// RelationPictureDTO is what she thinks of the person as a whole, and the day it was made.
type RelationPictureDTO struct {
	MadeOn string `json:"made_on"`
	Text   string `json:"text"`
}

// RelationThoughtDTO is one thought about the person, with its day.
type RelationThoughtDTO struct {
	Day  string `json:"day"`
	Text string `json:"text"`
}

// RegisterRelationRoutes adds the endpoints of the relationship to a mux whose requests already
// carry the user:
//
//	GET  /relation           the level, the switch, her picture and her thoughts
//	PUT  /relation/reproach  {"on": true|false} - the switch of the reproaches
//	POST /relation/reset     start again: the level, the days, the thoughts and the pictures go
//
// The thoughts are written by the nightly job (jobs/relation_thoughts.go), never here. enabled says
// whether RELATION_THOUGHTS_ENABLED is on.
func (a *API) RegisterRelationRoutes(mux *http.ServeMux, enabled bool) {
	mux.HandleFunc("GET /relation", func(w http.ResponseWriter, r *http.Request) { a.relationHandler(w, r, enabled) })
	mux.HandleFunc("PUT /relation/reproach", a.relationReproachHandler)
	mux.HandleFunc("POST /relation/reset", a.relationResetHandler)
}

func relationUserOf(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		slog.WarnContext(r.Context(), "unauthorized access attempt", slog.String("path", r.URL.Path))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
	return userID, ok
}

// relationHandler gives the state of the relationship: its level and since when, the switch of the
// reproaches, the picture and the thoughts.
func (a *API) relationHandler(w http.ResponseWriter, r *http.Request, enabled bool) {
	userID, ok := relationUserOf(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	out := RelationDTO{Enabled: enabled, Level: 1, Thoughts: []RelationThoughtDTO{}, Closer: []RelationCloserDTO{}}
	level, err := a.db.Queries.GetRelationLevel(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		writeInternalError(w, r, "failed to read the level", err)
		return
	default:
		out.Level, out.Since = int(level.Level), level.Since.Format(time.DateOnly)
	}
	reproach, err := a.db.Queries.GetRelationReproach(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		writeInternalError(w, r, "failed to read the switch of the reproaches", err)
		return
	default:
		out.Reproach = reproach
	}
	picture, err := a.db.Queries.GetLatestLiliPicture(ctx, userID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		writeInternalError(w, r, "failed to read her picture", err)
		return
	default:
		out.Picture = &RelationPictureDTO{MadeOn: picture.MadeOn.Format(time.DateOnly), Text: picture.Text}
	}
	thoughts, err := a.db.Queries.ListLiliThoughts(ctx, db.ListLiliThoughtsParams{UserID: userID, MaxRows: relationThoughtsLimit})
	if err != nil {
		writeInternalError(w, r, "failed to read her thoughts", err)
		return
	}
	for _, t := range thoughts {
		out.Thoughts = append(out.Thoughts, RelationThoughtDTO{Day: t.Day.Format(time.DateOnly), Text: t.Text})
	}
	closer, err := a.db.Queries.ListCloserRelationDays(ctx, db.ListCloserRelationDaysParams{UserID: userID, MaxRows: relationThoughtsLimit})
	if err != nil {
		writeInternalError(w, r, "failed to read the days that brought him closer", err)
		return
	}
	for _, c := range closer {
		out.Closer = append(out.Closer, RelationCloserDTO{Day: c.Day.Format(time.DateOnly), Words: c.CloserWords, Why: c.CloserWhy})
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(out); err != nil {
		slog.ErrorContext(ctx, "failed to write the relationship", slog.Any("error", err))
	}
}

// relationReproachHandler turns the reproaches on or off.
func (a *API) relationReproachHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := relationUserOf(w, r)
	if !ok {
		return
	}
	var body struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil || body.On == nil {
		http.Error(w, `the body must be {"on": true|false}`, http.StatusBadRequest)
		return
	}
	if err := a.db.Queries.SetRelationReproach(r.Context(), db.SetRelationReproachParams{UserID: userID, Reproach: *body.On}); err != nil {
		writeInternalError(w, r, "failed to set the switch of the reproaches", err)
		return
	}
	slog.InfoContext(r.Context(), "the switch of the reproaches was set (P163)", slog.Bool("on", *body.On))
	w.WriteHeader(http.StatusNoContent)
}

// relationResetHandler starts the relationship anew, from today.
func (a *API) relationResetHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := relationUserOf(w, r)
	if !ok {
		return
	}
	loc, err := time.LoadLocation(relationZone)
	if err != nil {
		writeInternalError(w, r, "failed to load the zone", err)
		return
	}
	y, m, d := time.Now().In(loc).Date()
	if err := a.db.ResetRelation(r.Context(), userID, time.Date(y, m, d, 0, 0, 0, 0, time.UTC)); err != nil {
		writeInternalError(w, r, "failed to reset the relationship", err)
		return
	}
	slog.InfoContext(r.Context(), "the relationship was reset by the person (P163)")
	w.WriteHeader(http.StatusNoContent)
}
