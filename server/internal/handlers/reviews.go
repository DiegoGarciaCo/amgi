package handlers

import (
	"net/http"
	"strconv"

	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

// HandleUploadReviews takes a batch from the phone's outbox.
func (cfg *apiCfg) HandleUploadReviews(w http.ResponseWriter, r *http.Request) {
	var b reviews.Batch
	if err := decodeJSON(w, r, &b); err != nil {
		respondError(w, r, err)
		return
	}
	res, err := cfg.Reviews.Ingest(r.Context(), currentUser(r), b)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, res)
}

// HandleMyStats returns the caller's streak, today and recent history (?days=30).
func (cfg *apiCfg) HandleMyStats(w http.ResponseWriter, r *http.Request) {
	n := 30
	if v := r.URL.Query().Get("days"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil {
			respondError(w, r, badRequest("days must be a number"))
			return
		}
	}
	m, err := cfg.Stats.Me(r.Context(), currentUser(r), n)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, m)
}

// HandleLeaderboard ranks a group (?period=week|month|all&metric=consistency|reviews|time|streak|retention).
func (cfg *apiCfg) HandleLeaderboard(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	q := r.URL.Query()
	b, err := cfg.Stats.Leaderboard(r.Context(), id, currentUser(r).ID, stats.Period(q.Get("period")), stats.Metric(q.Get("metric")))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, b)
}
