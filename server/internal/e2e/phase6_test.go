package e2e

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestLegalPagesAndMeta(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	for path, want := range map[string]string{
		"/privacy": "Sign in with Apple identifier",
		"/terms":   "no tolerance for objectionable content",
		"/support": "study@example.org",
	} {
		resp, err := http.Get(api.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(body), want) {
			t.Fatalf("%s = %d %s, missing %q", path, resp.StatusCode, resp.Header.Get("Content-Type"), want)
		}
	}
	var meta struct {
		AppName      string `json:"app_name"`
		ContactEmail string `json:"contact_email"`
		PrivacyURL   string `json:"privacy_url"`
		CodeRequired bool   `json:"access_code_required"`
	}
	api.must(200, "GET", "/v1/meta", "", nil, &meta)
	if meta.AppName != "Study Together" || meta.ContactEmail != "study@example.org" ||
		!strings.HasSuffix(meta.PrivacyURL, "/privacy") || meta.CodeRequired {
		t.Fatalf("meta = %+v", meta)
	}
}

func TestSignUpNeedsTermsAndAccessCode(t *testing.T) {
	reset(t)
	w := newWorld(t)
	w.opt.Accounts.AccessCode = "Grace 2027"
	w.opt.AccessCodeRequired = true
	api := newAPI(t, w.opt)

	var meta struct {
		CodeRequired bool `json:"access_code_required"`
	}
	api.must(200, "GET", "/v1/meta", "", nil, &meta)
	if !meta.CodeRequired {
		t.Fatal("meta should say a code is required")
	}
	body := func(extra map[string]any) map[string]any {
		b := map[string]any{"dev_key": "new", "display_name": "New", "timezone": "America/Chicago"}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	if code := api.call("POST", "/v1/auth/dev", "", body(map[string]any{"accept_terms": true}), nil); code != 403 {
		t.Fatalf("no code = %d", code)
	}
	if code := api.call("POST", "/v1/auth/dev", "", body(map[string]any{"accept_terms": true, "access_code": "nope"}), nil); code != 403 {
		t.Fatalf("wrong code = %d", code)
	}
	if code := api.call("POST", "/v1/auth/dev", "", body(map[string]any{"access_code": "grace2027"}), nil); code != 400 {
		t.Fatalf("terms not accepted = %d", code)
	}
	var ok struct {
		Token string `json:"token"`
		User  struct {
			TermsAccepted bool `json:"terms_accepted"`
		} `json:"user"`
	}
	// Codes are forgiving about case and spaces.
	api.must(200, "POST", "/v1/auth/dev", "", body(map[string]any{"accept_terms": true, "access_code": " grace 2027 "}), &ok)
	if !ok.User.TermsAccepted {
		t.Fatal("terms not recorded")
	}
	// Signing in again later doesn't need the code (or the box ticked) again.
	api.must(200, "POST", "/v1/auth/dev", "", body(nil), nil)
}

func TestPostingNeedsTheGuidelines(t *testing.T) {
	reset(t)
	w := newWorld(t)
	w.opt.Accounts.RequireTerms = false // an account from before the terms existed
	api := newAPI(t, w.opt)
	var old struct {
		Token string `json:"token"`
		User  struct {
			TermsAccepted bool `json:"terms_accepted"`
		} `json:"user"`
	}
	api.must(200, "POST", "/v1/auth/dev", "", map[string]any{"dev_key": "old", "display_name": "Old", "timezone": "America/Chicago"}, &old)
	if old.User.TermsAccepted {
		t.Fatal("should not be accepted yet")
	}
	var g groupDetail
	api.must(201, "POST", "/v1/groups", old.Token, map[string]any{"name": "Hebrew"}, &g)
	var deck struct {
		ID string `json:"id"`
	}
	api.must(201, "POST", "/v1/groups/"+g.ID+"/decks", old.Token, map[string]any{"name": "Hebrew 1000"}, &deck)
	api.must(200, "PUT", "/v1/group-decks/"+deck.ID+"/notes", old.Token, map[string]any{"notes": []map[string]any{{"guid": "g1", "label": "שָׁלוֹם", "cards": 1}}}, nil)

	tip := map[string]any{"note_guid": "g1", "body": "Shall-om"}
	if code := api.call("PUT", "/v1/group-decks/"+deck.ID+"/tips", old.Token, tip, nil); code != 403 {
		t.Fatalf("tip before accepting = %d", code)
	}
	if code := api.call("POST", "/v1/group-decks/"+deck.ID+"/help", old.Token, map[string]any{"note_guids": []string{"g1"}}, nil); code != 403 {
		t.Fatalf("help before accepting = %d", code)
	}
	var me struct {
		TermsAccepted bool `json:"terms_accepted"`
	}
	api.must(200, "POST", "/v1/me/accept-terms", old.Token, nil, &me)
	if !me.TermsAccepted {
		t.Fatal("accept-terms didn't stick")
	}
	api.must(200, "PUT", "/v1/group-decks/"+deck.ID+"/tips", old.Token, tip, nil)
}
