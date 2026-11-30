package handlers

import (
	"net/http"
	"strings"

	"github.com/DiegoGarciaCo/amgi/server/internal/legal"
)

// HandlePage serves /privacy, /terms and /support (public; linked from the
// App Store listing and the app).
func (cfg *apiCfg) HandlePage(page string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		html, err := legal.Render(page, cfg.legal)
		if err != nil {
			respondInternalError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(html)
	}
}

type metaView struct {
	AppName            string `json:"app_name"`
	OrgName            string `json:"org_name"`
	ContactEmail       string `json:"contact_email"`
	PrivacyURL         string `json:"privacy_url"`
	TermsURL           string `json:"terms_url"`
	SupportURL         string `json:"support_url"`
	SourceURL          string `json:"source_url"`
	TermsVersion       string `json:"terms_version"`
	AccessCodeRequired bool   `json:"access_code_required"`
}

// HandleMeta tells the app who runs this server, where the policies are, and
// whether sign-up needs an access code. Public: the sign-in screen needs it.
func (cfg *apiCfg) HandleMeta(w http.ResponseWriter, r *http.Request) {
	base := strings.TrimRight(baseURL(r), "/")
	respondWithJSON(w, http.StatusOK, metaView{
		AppName: cfg.legal.AppName, OrgName: cfg.legal.OrgName, ContactEmail: cfg.legal.ContactEmail,
		PrivacyURL: base + "/privacy", TermsURL: base + "/terms", SupportURL: base + "/support",
		SourceURL: cfg.legal.SourceURL, TermsVersion: legal.Version, AccessCodeRequired: cfg.accessCodeRequired,
	})
}

// baseURL is the public origin of this request (the tunnel sets X-Forwarded-*).
func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	return scheme + "://" + host
}

// HandleAcceptTerms records the caller's agreement to the terms and guidelines.
func (cfg *apiCfg) HandleAcceptTerms(w http.ResponseWriter, r *http.Request) {
	u, err := cfg.Accounts.AcceptTerms(r.Context(), currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, toMeView(u))
}
