package handlers

import "net/http"

// RegisterRoutes wires every route onto mux. main.go calls this so the whole
// API surface lives in one place.
//
// Uses Go 1.22+ enhanced ServeMux patterns: "METHOD /path/{param}".
func (cfg *apiCfg) RegisterRoutes(mux *http.ServeMux) {
	// ── Health ────────────────────────────────────────────────────────────────
	mux.HandleFunc("GET /healthz", cfg.HandleHealthz)

	// ── Public pages for the App Store listing (Phase 6) ──────────────────────
	mux.HandleFunc("GET /privacy", cfg.HandlePage("privacy"))
	mux.HandleFunc("GET /terms", cfg.HandlePage("terms"))
	mux.HandleFunc("GET /support", cfg.HandlePage("support"))
	mux.HandleFunc("GET /v1/meta", cfg.HandleMeta)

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
	authed("POST /v1/me/accept-terms", cfg.HandleAcceptTerms)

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

	// ── Shared group decks (Phase 3) ──────────────────────────────────────────
	if cfg.Decks != nil {
		authed("GET /v1/groups/{id}/decks", cfg.HandleListDecks)
		authed("POST /v1/groups/{id}/decks", cfg.HandleCreateDeck)
		authed("GET /v1/group-decks/{deckID}", cfg.HandleGetDeck)
		authed("PATCH /v1/group-decks/{deckID}", cfg.HandleUpdateDeck)
		authed("DELETE /v1/group-decks/{deckID}", cfg.HandleDeleteDeck)
		authed("PUT /v1/group-decks/{deckID}/package", cfg.HandleUploadPackage)
		authed("GET /v1/group-decks/{deckID}/package", cfg.HandleDownloadPackage)
		authed("PUT /v1/group-decks/{deckID}/notes", cfg.HandleSetNotes)
		authed("GET /v1/group-decks/{deckID}/hard-words", cfg.HandleHardWords)
		authed("GET /v1/group-decks/{deckID}/members/{userID}/struggling", cfg.HandleMemberStruggles)
	}

	// ── Accountability + push (Phase 4) ───────────────────────────────────────
	if cfg.Accountability != nil {
		authed("GET /v1/me/notifications", cfg.HandleGetNotificationPrefs)
		authed("PATCH /v1/me/notifications", cfg.HandleUpdateNotificationPrefs)
		authed("PUT /v1/me/devices", cfg.HandleRegisterDevice)
		authed("DELETE /v1/me/devices/{token}", cfg.HandleUnregisterDevice)
		authed("GET /v1/groups/{id}/summary", cfg.HandleGroupSummary)
		authed("PUT /v1/groups/{id}/goal", cfg.HandleSetGoal)
		authed("GET /v1/groups/{id}/feed", cfg.HandleFeed)
		authed("GET /v1/groups/{id}/recap", cfg.HandleLatestRecap)
		authed("POST /v1/groups/{id}/members/{userID}/nudge", cfg.HandleNudge)
		authed("POST /v1/groups/{id}/members/{userID}/cheer", cfg.HandleCheer)
	}

	// ── Helping each other, pace, deck updates (Phase 5) ──────────────────────
	if cfg.Help != nil && cfg.Decks != nil {
		authed("PUT /v1/group-decks/{deckID}/target", cfg.HandleSetDeckTarget)
		authed("PUT /v1/group-decks/{deckID}/installed", cfg.HandleMarkInstalled)
		authed("GET /v1/group-decks/{deckID}/tips", cfg.HandleWordTips)
		authed("PUT /v1/group-decks/{deckID}/tips", cfg.HandleSaveTip)
		authed("DELETE /v1/tips/{tipID}", cfg.HandleDeleteTip)
		authed("PUT /v1/tips/{tipID}/helpful", cfg.HandleTipHelpful)
		authed("POST /v1/tips/{tipID}/report", cfg.HandleReportTip)
		authed("GET /v1/group-decks/{deckID}/help", cfg.HandleOpenHelp)
		authed("POST /v1/group-decks/{deckID}/help", cfg.HandleAskForHelp)
		authed("POST /v1/help/{helpID}/resolve", cfg.HandleResolveHelp)
		authed("GET /v1/groups/{id}/suggestions", cfg.HandleSuggestions)
		authed("GET /v1/me/blocks", cfg.HandleListBlocks)
		authed("PUT /v1/blocks/{userID}", cfg.HandleBlock)
		authed("DELETE /v1/blocks/{userID}", cfg.HandleUnblock)
	}
}
