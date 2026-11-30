package handlers

import (
	"net/http"
	"strconv"

	"github.com/DiegoGarciaCo/amgi/server/internal/accountability"
)

// HandleGetNotificationPrefs returns the caller's notification settings.
func (cfg *apiCfg) HandleGetNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	respondWithJSON(w, http.StatusOK, accountability.PrefsOf(currentUser(r)))
}

// HandleUpdateNotificationPrefs changes the fields that are set.
func (cfg *apiCfg) HandleUpdateNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	var p accountability.Prefs
	if err := decodeJSON(w, r, &p); err != nil {
		respondError(w, r, err)
		return
	}
	out, err := cfg.Accountability.UpdatePrefs(r.Context(), currentUser(r), p)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, out)
}

type deviceRequest struct {
	Token       string `json:"token"`
	Environment string `json:"environment"` // sandbox (Xcode builds) | production (TestFlight/App Store)
}

// HandleRegisterDevice stores the phone's APNs token.
func (cfg *apiCfg) HandleRegisterDevice(w http.ResponseWriter, r *http.Request) {
	var req deviceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Accountability.RegisterDevice(r.Context(), currentUser(r).ID, req.Token, req.Environment); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleUnregisterDevice forgets a token (signing out on that phone).
func (cfg *apiCfg) HandleUnregisterDevice(w http.ResponseWriter, r *http.Request) {
	if err := cfg.Accountability.UnregisterDevice(r.Context(), currentUser(r).ID, r.PathValue("token")); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleGroupSummary is the group home: who's done today, group streak, weekly goal.
func (cfg *apiCfg) HandleGroupSummary(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	s, err := cfg.Accountability.Summary(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, s)
}

type goalRequest struct {
	WeeklyReviews *int `json:"weekly_reviews"` // null clears the goal
}

// HandleSetGoal sets the weekly group goal (owner only).
func (cfg *apiCfg) HandleSetGoal(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req goalRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Accountability.SetGoal(r.Context(), id, currentUser(r).ID, req.WeeklyReviews); err != nil {
		respondError(w, r, err)
		return
	}
	cfg.HandleGroupSummary(w, r)
}

// HandleFeed pages through the group's activity (?before=<id>&limit=50).
func (cfg *apiCfg) HandleFeed(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		if before, err = strconv.ParseInt(v, 10, 64); err != nil {
			respondError(w, r, badRequest("before must be a number"))
			return
		}
	}
	limit, err := intQuery(r, "limit", 50)
	if err != nil {
		respondError(w, r, err)
		return
	}
	items, err := cfg.Accountability.Feed(r.Context(), id, currentUser(r).ID, before, limit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"items": items})
}

// HandleNudge pokes a groupmate who hasn't studied today.
func (cfg *apiCfg) HandleNudge(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	target, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Accountability.Nudge(r.Context(), id, currentUser(r), target); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type cheerRequest struct {
	Emoji string `json:"emoji"`
}

// HandleCheer sends a groupmate an emoji cheer.
func (cfg *apiCfg) HandleCheer(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	target, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req cheerRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Accountability.Cheer(r.Context(), id, currentUser(r), target, req.Emoji); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleLatestRecap returns the group's newest weekly recap.
func (cfg *apiCfg) HandleLatestRecap(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	data, err := cfg.Accountability.LatestRecap(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, data)
}
