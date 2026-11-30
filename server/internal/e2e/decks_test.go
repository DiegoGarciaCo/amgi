package e2e

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

func (s *apiServer) raw(method, path, token string, body []byte) (int, []byte, http.Header) {
	s.t.Helper()
	req, err := http.NewRequest(method, s.URL+path, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

type person struct {
	UserID string `json:"user_id"`
	Name   string `json:"display_name"`
}

type hardWords struct {
	Words []struct {
		NoteGUID   string   `json:"note_guid"`
		Label      string   `json:"label"`
		Agains     int      `json:"agains"`
		Struggling []person `json:"struggling"`
		Strong     []person `json:"strong"`
	} `json:"words"`
	Hidden bool `json:"hidden"`
}

func TestGroupDecks(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	diego, diegoID := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	ben, benID := api.signIn("ben", "Ben")
	outsider, _ := api.signIn("eve", "Eve")
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": g.InviteCode}, nil)
	api.must(200, "POST", "/v1/groups/join", ben, map[string]any{"code": g.InviteCode}, nil)

	// Word-level sharing is opt-in (Phase 5): new accounts start with it off.
	var me struct {
		ShareStruggles bool `json:"share_struggles"`
	}
	api.must(200, "GET", "/v1/me", diego, nil, &me)
	if me.ShareStruggles {
		t.Fatal("share_struggles should default to false")
	}
	for _, tok := range []string{diego, maya, ben} {
		api.must(200, "PATCH", "/v1/me", tok, map[string]any{"share_struggles": true}, nil)
	}

	var deck struct {
		ID        string `json:"id"`
		NoteCount int    `json:"note_count"`
		CardCount int    `json:"card_count"`
		Version   int    `json:"version"`
	}
	api.must(201, "POST", "/v1/groups/"+g.ID+"/decks", diego, map[string]any{"name": "Hebrew 1000", "description": "Most common words"}, &deck)
	base := "/v1/group-decks/" + deck.ID

	// Package: must be a zip, must fit, round-trips byte for byte.
	apkg := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("x"), 2048)...)
	if code, _, _ := api.raw("PUT", base+"/package", diego, []byte("not a zip")); code != 400 {
		t.Fatalf("non-zip upload = %d", code)
	}
	if code, _, _ := api.raw("PUT", base+"/package", diego, append([]byte("PK\x03\x04"), make([]byte, 2<<20)...)); code != 400 {
		t.Fatalf("oversized upload = %d", code)
	}
	if code, _, _ := api.raw("PUT", base+"/package", maya, apkg); code != 403 {
		t.Fatalf("member upload = %d", code)
	}
	if code, b, _ := api.raw("PUT", base+"/package", diego, apkg); code != 200 {
		t.Fatalf("upload = %d %s", code, b)
	}
	code, got, hdr := api.raw("GET", base+"/package", maya, nil)
	if code != 200 || !bytes.Equal(got, apkg) || hdr.Get("ETag") == "" || hdr.Get("X-Deck-Version") != "1" {
		t.Fatalf("download = %d len=%d headers=%v", code, len(got), hdr)
	}
	if code, _, _ := api.raw("GET", base+"/package", outsider, nil); code != 404 {
		t.Fatalf("outsider download = %d", code)
	}

	api.must(200, "PUT", base+"/notes", diego, map[string]any{"notes": []map[string]any{
		{"guid": "g-shalom", "label": "<b>שָׁלוֹם</b> &amp; hello", "cards": 2},
		{"guid": "g-toda", "label": "תּוֹדָה", "cards": 2},
		{"guid": "g-ken", "label": "כֵּן", "cards": 2},
		{"guid": "g-ken", "label": "duplicate", "cards": 2},
	}}, &deck)
	if deck.NoteCount != 3 || deck.CardCount != 6 {
		t.Fatalf("deck counts = %+v", deck)
	}

	// Diego knows shalom well; Maya keeps forgetting shalom and toda; Ben forgets shalom.
	b, _ := batch(ev{guid: "g-shalom", rating: 3, interval: 30})
	api.must(200, "POST", "/v1/reviews", diego, b, nil)
	b, _ = batch(ev{guid: "g-shalom", rating: 1}, ev{guid: "g-shalom", rating: 1}, ev{guid: "g-shalom", rating: 1},
		ev{guid: "g-toda", rating: 1}, ev{guid: "g-toda", rating: 1}, ev{guid: "g-ken", rating: 3, interval: 3})
	api.must(200, "POST", "/v1/reviews", maya, b, nil)
	b, _ = batch(ev{guid: "g-shalom", rating: 1}, ev{guid: "g-shalom", rating: 1}, ev{guid: "not-in-deck", rating: 1}, ev{guid: "not-in-deck", rating: 1})
	api.must(200, "POST", "/v1/reviews", ben, b, nil)

	var hw hardWords
	api.must(200, "GET", base+"/hard-words", ben, nil, &hw)
	if len(hw.Words) != 2 || hw.Words[0].NoteGUID != "g-shalom" || len(hw.Words[0].Struggling) != 2 || hw.Words[0].Agains != 5 {
		t.Fatalf("hard words = %+v", hw)
	}
	if hw.Words[0].Label != "שָׁלוֹם & hello" {
		t.Fatalf("label = %q", hw.Words[0].Label)
	}
	if len(hw.Words[0].Strong) != 1 || hw.Words[0].Strong[0].UserID != diegoID {
		t.Fatalf("strong for shalom = %+v", hw.Words[0].Strong)
	}

	var mine hardWords
	api.must(200, "GET", base+"/members/"+mayaID+"/struggling", diego, nil, &mine)
	if len(mine.Words) != 2 || mine.Words[0].NoteGUID != "g-shalom" || len(mine.Words[0].Strong) != 1 {
		t.Fatalf("maya's struggles = %+v", mine)
	}

	var detail struct {
		CanEdit    bool `json:"can_edit"`
		HasPackage bool `json:"has_package"`
		Members    []struct {
			UserID    string `json:"user_id"`
			Seen      int    `json:"seen"`
			Young     int    `json:"young"`
			Mature    int    `json:"mature"`
			Unseen    int    `json:"unseen"`
			Reviews7d int    `json:"reviews_7d"`
			Started   bool   `json:"started"`
		} `json:"members"`
	}
	api.must(200, "GET", base, maya, nil, &detail)
	prog := map[string]int{}
	for _, m := range detail.Members {
		prog[m.UserID] = m.Seen
		if m.UserID == diegoID && (m.Mature != 1 || m.Unseen != 5) {
			t.Fatalf("diego progress = %+v", m)
		}
		if m.UserID == mayaID && (m.Seen != 3 || m.Young != 1 || m.Reviews7d != 6) {
			t.Fatalf("maya progress = %+v", m)
		}
		if m.UserID == benID && m.Seen != 1 { // the card outside the deck doesn't count
			t.Fatalf("ben progress = %+v", m)
		}
	}
	if detail.CanEdit || !detail.HasPackage || len(prog) != 3 {
		t.Fatalf("detail = %+v", detail)
	}

	// Ben opts out of sharing: he drops out of the hard-word list and his own list is hidden from others.
	api.must(200, "PATCH", "/v1/me", ben, map[string]any{"share_struggles": false}, nil)
	api.must(200, "GET", base+"/hard-words", maya, nil, &hw)
	if len(hw.Words[0].Struggling) != 1 || hw.Words[0].Struggling[0].UserID != mayaID {
		t.Fatalf("after opt-out = %+v", hw.Words[0])
	}
	api.must(200, "GET", base+"/members/"+benID+"/struggling", maya, nil, &mine)
	if !mine.Hidden || len(mine.Words) != 0 {
		t.Fatalf("ben's list seen by maya = %+v", mine)
	}
	api.must(200, "GET", base+"/members/"+benID+"/struggling", ben, nil, &mine)
	if mine.Hidden || len(mine.Words) != 1 {
		t.Fatalf("ben's own list = %+v", mine)
	}

	// Permissions.
	if code := api.call("DELETE", base, maya, nil, nil); code != 403 {
		t.Fatalf("member delete = %d", code)
	}
	if code := api.call("GET", base, outsider, nil, nil); code != 404 {
		t.Fatalf("outsider get = %d", code)
	}
	api.must(204, "DELETE", base, diego, nil, nil)
	if code, _, _ := api.raw("GET", base+"/package", maya, nil); code != 404 {
		t.Fatalf("package after delete = %d", code)
	}
}
