package handlers

import "net/http"

// RegisterRoutes wires every route onto mux. main.go calls this so the whole
// API surface lives in one place.
//
// Uses Go 1.22+ enhanced ServeMux patterns: "METHOD /path/{param}".
func (cfg *apiCfg) RegisterRoutes(mux *http.ServeMux) {
	// ── Health ────────────────────────────────────────────────────────────────
	mux.HandleFunc("GET /healthz", cfg.HandleHealthz)
}
