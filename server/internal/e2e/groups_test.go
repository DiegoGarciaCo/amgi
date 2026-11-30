package e2e

import (
	"strings"
	"testing"

	"github.com/DiegoGarciaCo/amgi/server/internal/auth/appletest"
)

type groupDetail struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	OwnerID    string `json:"owner_id"`
	InviteCode string `json:"invite_code"`
	MyRole     string `json:"my_role"`
	Members    []struct {
		ID   string `json:"id"`
		Name string `json:"display_name"`
		Role string `json:"role"`
	} `json:"members"`
}

func TestAppleSignIn(t *testing.T) {
	reset(t)
	w := newWorld(t)
	api := newAPI(t, w.opt)

	tok := w.apple.Token(t, appletest.Claims{Sub: "001.diego", Aud: testBundleID})
	var first struct {
		Token string `json:"token"`
		IsNew bool   `json:"is_new"`
		User  struct {
			DisplayName string `json:"display_name"`
			Timezone    string `json:"timezone"`
		} `json:"user"`
	}
	api.must(200, "POST", "/v1/auth/apple", "", map[string]any{
		"identity_token": tok, "display_name": "Diego", "timezone": "America/Chicago", "device_name": "iPhone",
		"accept_terms": true,
	}, &first)
	if !first.IsNew || first.User.DisplayName != "Diego" || !strings.HasPrefix(first.Token, "tg_") {
		t.Fatalf("first sign-in = %+v", first)
	}

	// Same Apple account again: same user, profile kept, time zone follows the phone.
	var again struct {
		IsNew bool `json:"is_new"`
		User  struct {
			DisplayName string `json:"display_name"`
			Timezone    string `json:"timezone"`
		} `json:"user"`
	}
	api.must(200, "POST", "/v1/auth/apple", "", map[string]any{
		"identity_token": w.apple.Token(t, appletest.Claims{Sub: "001.diego", Aud: testBundleID}),
		"display_name":   "Someone else", "timezone": "Asia/Jerusalem",
	}, &again)
	if again.IsNew || again.User.DisplayName != "Diego" || again.User.Timezone != "Asia/Jerusalem" {
		t.Fatalf("second sign-in = %+v", again)
	}

	// A token for another app is refused.
	if code := api.call("POST", "/v1/auth/apple", "", map[string]any{
		"identity_token": w.apple.Token(t, appletest.Claims{Sub: "x", Aud: "com.other"}),
	}, nil); code != 400 {
		t.Fatalf("wrong audience = %d", code)
	}

	api.must(200, "GET", "/v1/me", first.Token, nil, nil)
	if code := api.call("GET", "/v1/me", "tg_nope", nil, nil); code != 401 {
		t.Fatalf("bad token = %d", code)
	}
	api.must(204, "POST", "/v1/auth/signout", first.Token, nil, nil)
	if code := api.call("GET", "/v1/me", first.Token, nil, nil); code != 401 {
		t.Fatalf("after sign-out = %d", code)
	}
}

func TestDevSignInDisabled(t *testing.T) {
	reset(t)
	w := newWorld(t)
	w.opt.Accounts.DevOK = false
	api := newAPI(t, w.opt)
	if code := api.call("POST", "/v1/auth/dev", "", map[string]any{"dev_key": "x"}, nil); code != 404 {
		t.Fatalf("dev sign-in with DevOK=false = %d", code)
	}
}

func TestProfileValidation(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	tok, _ := api.signIn("diego", "Diego")
	var me struct {
		Emoji    string `json:"emoji"`
		Rollover int    `json:"day_rollover_hour"`
	}
	api.must(200, "PATCH", "/v1/me", tok, map[string]any{"emoji": "🦁", "day_rollover_hour": 5}, &me)
	if me.Emoji != "🦁" || me.Rollover != 5 {
		t.Fatalf("me = %+v", me)
	}
	for _, bad := range []map[string]any{
		{"timezone": "Mars/Olympus"},
		{"display_name": "   "},
		{"day_rollover_hour": 24},
		{"nickname": "typo field"},
	} {
		if code := api.call("PATCH", "/v1/me", tok, bad, nil); code != 400 {
			t.Errorf("PATCH %v = %d, want 400", bad, code)
		}
	}
}

func TestGroupLifecycle(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	diego, diegoID := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	ben, benID := api.signIn("ben", "Ben")
	outsider, _ := api.signIn("eve", "Eve")

	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "  Hebrew   crew ", "emoji": "🇮🇱"}, &g)
	if g.Name != "Hebrew crew" || g.MyRole != "owner" || len(g.InviteCode) != 8 || len(g.Members) != 1 {
		t.Fatalf("created = %+v", g)
	}

	// Codes are forgiving about case and dashes; joining twice is a no-op.
	code := strings.ToLower(g.InviteCode[:4] + "-" + g.InviteCode[4:])
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": code}, nil)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": code}, nil)
	api.must(200, "POST", "/v1/groups/join", ben, map[string]any{"code": g.InviteCode}, &g)
	if len(g.Members) != 3 || g.MyRole != "member" {
		t.Fatalf("after joins = %+v", g)
	}
	if code := api.call("POST", "/v1/groups/join", ben, map[string]any{"code": "ZZZZZZZZ"}, nil); code != 404 {
		t.Fatalf("unknown code = %d", code)
	}

	var list struct {
		Groups []struct {
			ID          string `json:"id"`
			Role        string `json:"role"`
			MemberCount int    `json:"member_count"`
		} `json:"groups"`
	}
	api.must(200, "GET", "/v1/groups", maya, nil, &list)
	if len(list.Groups) != 1 || list.Groups[0].MemberCount != 3 || list.Groups[0].Role != "member" {
		t.Fatalf("maya's groups = %+v", list)
	}

	// Outsiders can't see the group; members can't run owner actions.
	if code := api.call("GET", "/v1/groups/"+g.ID, outsider, nil, nil); code != 404 {
		t.Fatalf("outsider get = %d", code)
	}
	if code := api.call("DELETE", "/v1/groups/"+g.ID+"/members/"+benID, maya, nil, nil); code != 403 {
		t.Fatalf("member removing member = %d", code)
	}
	if code := api.call("PATCH", "/v1/groups/"+g.ID, maya, map[string]any{"name": "mine now"}, nil); code != 403 {
		t.Fatalf("member rename = %d", code)
	}

	// Rotating the invite kills the old code.
	var rot struct {
		InviteCode string `json:"invite_code"`
	}
	api.must(200, "POST", "/v1/groups/"+g.ID+"/invite/rotate", diego, nil, &rot)
	if rot.InviteCode == g.InviteCode {
		t.Fatal("code did not change")
	}
	if code := api.call("POST", "/v1/groups/join", outsider, map[string]any{"code": g.InviteCode}, nil); code != 404 {
		t.Fatalf("old code = %d", code)
	}

	// Owner removes Ben.
	api.must(204, "DELETE", "/v1/groups/"+g.ID+"/members/"+benID, diego, nil, nil)
	if code := api.call("GET", "/v1/groups/"+g.ID, ben, nil, nil); code != 404 {
		t.Fatalf("removed member get = %d", code)
	}

	// Owner leaves: Maya (longest-standing) becomes owner.
	api.must(204, "POST", "/v1/groups/"+g.ID+"/leave", diego, nil, nil)
	api.must(200, "GET", "/v1/groups/"+g.ID, maya, nil, &g)
	if g.OwnerID != mayaID || g.MyRole != "owner" || len(g.Members) != 1 {
		t.Fatalf("after owner left = %+v", g)
	}
	_ = diegoID

	// Last member deletes their account: the empty group goes with them.
	api.must(204, "DELETE", "/v1/me", maya, nil, nil)
	if code := api.call("GET", "/v1/me", maya, nil, nil); code != 401 {
		t.Fatalf("deleted account token = %d", code)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM groups WHERE id = $1`, g.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("group still exists: n=%d err=%v", n, err)
	}
}

func TestDeleteAccountHandsOffOwnership(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	diego, _ := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": g.InviteCode}, nil)

	api.must(204, "DELETE", "/v1/me", diego, nil, nil)
	api.must(200, "GET", "/v1/groups/"+g.ID, maya, nil, &g)
	if g.OwnerID != mayaID || len(g.Members) != 1 {
		t.Fatalf("after owner deleted account = %+v", g)
	}
}
