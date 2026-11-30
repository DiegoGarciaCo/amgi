package handlers

import (
	"net/http"
	"strings"

	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
)

type signInRequest struct {
	IdentityToken string `json:"identity_token"` // Sign in with Apple
	DevKey        string `json:"dev_key"`        // simulator/tests, AUTH_DEV_ENABLED only
	DeviceName    string `json:"device_name"`
	accounts.Profile
}

type signInResponse struct {
	Token string `json:"token"`
	User  meView `json:"user"`
	IsNew bool   `json:"is_new"`
}

// HandleSignInApple exchanges an Apple identity token for a session token.
func (cfg *apiCfg) HandleSignInApple(w http.ResponseWriter, r *http.Request) {
	var req signInRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	res, err := cfg.Accounts.SignInApple(r.Context(), req.IdentityToken, req.Profile, req.DeviceName)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, signInResponse{Token: res.Token, User: toMeView(res.User), IsNew: res.IsNew})
}

// HandleSignInDev signs in with a dev key (404 unless AUTH_DEV_ENABLED).
func (cfg *apiCfg) HandleSignInDev(w http.ResponseWriter, r *http.Request) {
	var req signInRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	res, err := cfg.Accounts.SignInDev(r.Context(), req.DevKey, req.Profile, req.DeviceName)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, signInResponse{Token: res.Token, User: toMeView(res.User), IsNew: res.IsNew})
}

// HandleSignOut ends the current session.
func (cfg *apiCfg) HandleSignOut(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err := cfg.Accounts.SignOut(r.Context(), token); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
