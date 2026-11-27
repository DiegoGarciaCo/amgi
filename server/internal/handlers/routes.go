package handlers

import "net/http"

// RegisterRoutes wires every route onto mux. main.go calls this so the whole
// API surface lives in one place.
//
// Uses Go 1.22+ enhanced ServeMux patterns: "METHOD /path/{param}".
func (cfg *apiCfg) RegisterRoutes(mux *http.ServeMux) {
	// ── Health ────────────────────────────────────────────────────────────────
	mux.HandleFunc("GET /healthz", cfg.HandleHealthz)

	if cfg.Accounts == nil || cfg.Groups == nil {
		return
	}

	// ── Sign in (public) ──────────────────────────────────────────────────────
	mux.HandleFunc("POST /v1/auth/apple", cfg.HandleSignInApple)
	mux.HandleFunc("POST /v1/auth/dev", cfg.HandleSignInDev)

	// Everything else needs a session token.
	authed := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, cfg.requireUser(h)) }

	// ── Me (Phase 1) ──────────────────────────────────────────────────────────
	authed("POST /v1/auth/signout", cfg.HandleSignOut)
	authed("GET /v1/me", cfg.HandleGetMe)
	authed("PATCH /v1/me", cfg.HandleUpdateMe)
	authed("DELETE /v1/me", cfg.HandleDeleteMe)

	// ── Groups (Phase 1) ──────────────────────────────────────────────────────
	authed("GET /v1/groups", cfg.HandleListGroups)
	authed("POST /v1/groups", cfg.HandleCreateGroup)
	authed("POST /v1/groups/join", cfg.HandleJoinGroup)
	authed("GET /v1/groups/{id}", cfg.HandleGetGroup)
	authed("PATCH /v1/groups/{id}", cfg.HandleUpdateGroup)
	authed("DELETE /v1/groups/{id}", cfg.HandleDeleteGroup)
	authed("POST /v1/groups/{id}/leave", cfg.HandleLeaveGroup)
	authed("POST /v1/groups/{id}/invite/rotate", cfg.HandleRotateInvite)
	authed("DELETE /v1/groups/{id}/members/{userID}", cfg.HandleRemoveMember)

	// ── Reviews + leaderboards (Phase 2) ──────────────────────────────────────
	if cfg.Reviews != nil && cfg.Stats != nil {
		authed("POST /v1/reviews", cfg.HandleUploadReviews)
		authed("GET /v1/me/stats", cfg.HandleMyStats)
		authed("GET /v1/groups/{id}/leaderboard", cfg.HandleLeaderboard)
	}
}
