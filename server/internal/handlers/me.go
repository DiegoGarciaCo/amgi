package handlers

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
)

// meView is the signed-in user's own profile (never the Apple subject).
type meView struct {
	ID              uuid.UUID `json:"id"`
	DisplayName     string    `json:"display_name"`
	Emoji           string    `json:"emoji"`
	Timezone        string    `json:"timezone"`
	DayRolloverHour int16     `json:"day_rollover_hour"`
	ShareStruggles  bool      `json:"share_struggles"`
	TermsAccepted   bool      `json:"terms_accepted"`
	CreatedAt       time.Time `json:"created_at"`
}

func toMeView(u database.User) meView {
	return meView{
		ID: u.ID, DisplayName: u.DisplayName, Emoji: u.Emoji, Timezone: u.Timezone,
		DayRolloverHour: u.DayRolloverHour, ShareStruggles: u.ShareStruggles,
		TermsAccepted: u.TermsAcceptedAt != nil, CreatedAt: u.CreatedAt,
	}
}

// HandleGetMe returns the signed-in user's profile.
func (cfg *apiCfg) HandleGetMe(w http.ResponseWriter, r *http.Request) {
	respondWithJSON(w, http.StatusOK, toMeView(currentUser(r)))
}

// HandleUpdateMe edits the profile; fields left out stay as they are.
func (cfg *apiCfg) HandleUpdateMe(w http.ResponseWriter, r *http.Request) {
	var p accounts.Profile
	if err := decodeJSON(w, r, &p); err != nil {
		respondError(w, r, err)
		return
	}
	u, err := cfg.Accounts.Update(r.Context(), currentUser(r), p)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, toMeView(u))
}

// HandleDeleteMe deletes the account and all its data (App Store requirement).
func (cfg *apiCfg) HandleDeleteMe(w http.ResponseWriter, r *http.Request) {
	if err := cfg.Accounts.Delete(r.Context(), currentUser(r)); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
