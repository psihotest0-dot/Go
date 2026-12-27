package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"go-monolith/internal/db"
	"go-monolith/metrics"
)

// 👍/👎 under an answer (P167): data for the tone adapter (P162). Telegram rates through the same
// db.RateAnswer (package telegram).

// RegisterRatingRoutes adds the rating of an answer to a mux whose requests already carry the user:
//
//	PUT /messages/{id}/rating  {"rating": 1 | -1 | 0}  204; 0 takes the rating back
//
// GET /messages gives each rated answer its "rating".
func (a *API) RegisterRatingRoutes(mux *http.ServeMux) {
	mux.HandleFunc("PUT /messages/{id}/rating", a.RateAnswerHandler)
}

// rateRequest is the body of a rating: 1, -1, or 0 to take it back.
type rateRequest struct {
	Rating *int `json:"rating"`
}

// RateAnswerHandler keeps the 👍 (1) or 👎 (-1) of an answer of the user, or takes it back (0).
func (a *API) RateAnswerHandler(w http.ResponseWriter, r *http.Request) {
	userID, ok := r.Context().Value(ParsedUserIDKey).(uuid.UUID)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "the id of a message is required", http.StatusBadRequest)
		return
	}
	var req rateRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Rating == nil || *req.Rating < -1 || *req.Rating > 1 {
		http.Error(w, "rating must be 1, -1 or 0", http.StatusBadRequest)
		return
	}
	err = a.db.RateAnswer(r.Context(), userID, id, *req.Rating, db.RatingFromApp)
	switch {
	case errors.Is(err, db.ErrNoSuchAnswer):
		http.Error(w, "answer not found", http.StatusNotFound)
		return
	case err != nil:
		writeInternalError(w, r, "failed to rate an answer", err)
		return
	}
	metrics.AnswerRatings.WithLabelValues(RatingLabel(*req.Rating), db.RatingFromApp).Inc()
	slog.InfoContext(r.Context(), "an answer was rated", "rating", *req.Rating, "channel", db.RatingFromApp)
	w.WriteHeader(http.StatusNoContent)
}

// RatingLabel is the label of a rating in the metric: up, down or cleared.
func RatingLabel(rating int) string {
	switch rating {
	case 1:
		return "up"
	case -1:
		return "down"
	}
	return "cleared"
}
