package handlers

import (
	"context"
	"net/http"
	"time"
)

// HandleHealthz is a liveness/readiness probe. Pings the DB so the tunnel and
// uptime checks can tell if the service is actually healthy.
func (cfg *apiCfg) HandleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	now, err := cfg.DB.DatabaseNow(ctx)
	if err != nil {
		cfg.log.Error("health check failed", "err", err)
		respondWithError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"ok": true, "time": now})
}
