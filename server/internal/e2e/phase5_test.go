package e2e

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
)

type tipView struct {
	ID       string `json:"id"`
	Body     string `json:"body"`
	Helpful  int    `json:"helpful"`
	IFound   bool   `json:"i_found_helpful"`
	Mine     bool   `json:"mine"`
	CanDel   bool   `json:"can_delete"`
	NoteGUID string `json:"note_guid"`
	Author   person `json:"author"`
}

type tipsList struct {
	Tips []tipView `json:"tips"`
}

func TestPhase5(t *testing.T) {
	reset(t)
	w := newWorld(t)
	api := newAPI(t, w.opt)
	diego, diegoID := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	ben, benID := api.signIn("ben", "Ben")
	eve, _ := api.signIn("eve", "Eve")
	for name, tok := range map[string]string{"diego": diego, "maya": maya, "ben": ben, "eve": eve} {
		noQuiet(api, tok)
		api.must(204, "PUT", "/v1/me/devices", tok, map[string]any{"token": deviceToken(name), "environment": "sandbox"}, nil)
	}
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	for _, tok := range []string{maya, ben, eve} {
		api.must(200, "POST", "/v1/groups/join", tok, map[string]any{"code": g.InviteCode}, nil)
	}
	// Diego and Ben share word-level progress; Maya keeps the private default.
	api.must(200, "PATCH", "/v1/me", diego, map[string]any{"share_struggles": true}, nil)
	api.must(200, "PATCH", "/v1/me", ben, map[string]any{"share_struggles": true}, nil)

	var deck struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	api.must(201, "POST", "/v1/groups/"+g.ID+"/decks", diego, map[string]any{"name": "Hebrew 1000"}, &deck)
	base := "/v1/group-decks/" + deck.ID
	v1 := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("a"), 500)...)
	if code, b, _ := api.raw("PUT", base+"/package", diego, v1); code != 200 {
		t.Fatalf("upload v1 = %d %s", code, b)
	}
	// A guid with characters that would break a URL path.
	const odd = "g/ken#1?"
	api.must(200, "PUT", base+"/notes", diego, map[string]any{"notes": []map[string]any{
		{"guid": "g-shalom", "label": "שָׁלוֹם", "cards": 2},
		{"guid": "g-toda", "label": "תּוֹדָה", "cards": 2},
		{"guid": odd, "label": "כֵּן", "cards": 2},
	}}, nil)

	// Diego knows shalom and ken well. Maya keeps missing shalom and toda.
	// Ben keeps missing ken.
	b, _ := batch(ev{guid: "g-shalom", rating: 3, interval: 30}, ev{guid: odd, rating: 3, interval: 40})
	api.must(200, "POST", "/v1/reviews", diego, b, nil)
	b, _ = batch(ev{guid: "g-shalom", rating: 1}, ev{guid: "g-shalom", rating: 1}, ev{guid: "g-toda", rating: 1}, ev{guid: "g-toda", rating: 1})
	api.must(200, "POST", "/v1/reviews", maya, b, nil)
	b, _ = batch(ev{guid: odd, rating: 1}, ev{guid: odd, rating: 1})
	api.must(200, "POST", "/v1/reviews", ben, b, nil)

	t.Run("privacy-first", func(t *testing.T) {
		var hw hardWords
		api.must(200, "GET", base+"/hard-words", eve, nil, &hw)
		for _, word := range hw.Words {
			for _, p := range word.Struggling {
				if p.UserID == mayaID {
					t.Fatalf("Maya (not sharing) is listed: %+v", hw)
				}
			}
		}
		if len(hw.Words) != 1 || hw.Words[0].NoteGUID != odd {
			t.Fatalf("hard words = %+v", hw)
		}
		var mine hardWords
		api.must(200, "GET", base+"/members/"+mayaID+"/struggling", diego, nil, &mine)
		if !mine.Hidden {
			t.Fatal("Maya's struggles should be hidden by default")
		}
	})

	t.Run("pace and target", func(t *testing.T) {
		if code := api.call("PUT", base+"/target", maya, map[string]any{"target_date": "2030-01-01"}, nil); code != 403 {
			t.Fatalf("member sets target = %d", code)
		}
		if code := api.call("PUT", base+"/target", diego, map[string]any{"target_date": "2020-01-01"}, nil); code != 400 {
			t.Fatalf("past target = %d", code)
		}
		var d struct {
			TargetDate *string `json:"target_date"`
			Members    []struct {
				UserID string `json:"user_id"`
				Pace   struct {
					NewPerDay       float64  `json:"new_per_day"`
					Remaining       int      `json:"remaining"`
					ProjectedFinish *string  `json:"projected_finish"`
					RequiredPerDay  *float64 `json:"required_per_day"`
					OnTrack         *bool    `json:"on_track"`
				} `json:"pace"`
			} `json:"members"`
		}
		api.must(200, "PUT", base+"/target", diego, map[string]any{"target_date": "2030-01-01"}, &d)
		if d.TargetDate == nil {
			t.Fatal("target not set")
		}
		for _, m := range d.Members {
			if m.UserID == mayaID {
				// 2 cards first seen in the last 14 days, 4 of 6 left.
				if m.Pace.Remaining != 4 || m.Pace.NewPerDay != 0.1 || m.Pace.ProjectedFinish == nil ||
					m.Pace.RequiredPerDay == nil || m.Pace.OnTrack == nil || !*m.Pace.OnTrack {
					t.Fatalf("maya's pace = %+v", m.Pace)
				}
			}
			if m.UserID == benID && m.Pace.Remaining != 5 {
				t.Fatalf("ben's pace = %+v", m.Pace)
			}
		}
		api.must(200, "PUT", base+"/target", diego, map[string]any{"target_date": nil}, &d)
		if d.TargetDate != nil {
			t.Fatal("target not cleared")
		}
	})

	t.Run("deck updates", func(t *testing.T) {
		type detail struct {
			Version            int  `json:"version"`
			MyInstalledVersion int  `json:"my_installed_version"`
			UpdateAvailable    bool `json:"update_available"`
		}
		var d detail
		api.must(204, "PUT", base+"/installed", maya, map[string]any{"version": 1}, nil)
		if code := api.call("PUT", base+"/installed", maya, map[string]any{"version": 9}, nil); code != 400 {
			t.Fatalf("future version = %d", code)
		}
		api.must(200, "GET", base, maya, nil, &d)
		if d.UpdateAvailable || d.MyInstalledVersion != 1 {
			t.Fatalf("before update = %+v", d)
		}
		v2 := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("b"), 500)...)
		api.raw("PUT", base+"/package", diego, v2)
		api.raw("PUT", base+"/package", diego, v2) // same bytes: no v3
		api.must(200, "GET", base, maya, nil, &d)
		if d.Version != 2 || !d.UpdateAvailable {
			t.Fatalf("after update = %+v", d)
		}
		var mine detail
		api.must(200, "GET", base, diego, nil, &mine)
		if mine.UpdateAvailable || mine.MyInstalledVersion != 2 {
			t.Fatalf("uploader = %+v", mine)
		}
		w.deliver(t)
		if got := strings.Join(w.sentTo(deviceToken("maya")), "\n"); !strings.Contains(got, "Hebrew 1000 was updated") {
			t.Fatalf("maya's pushes = %s", got)
		}
		if got := strings.Join(w.sentTo(deviceToken("diego")), "\n"); strings.Contains(got, "was updated") {
			t.Fatal("uploader was told about their own update")
		}
		api.must(204, "PUT", base+"/installed", maya, map[string]any{"version": 2}, nil)
		api.must(200, "GET", base, maya, nil, &d)
		if d.UpdateAvailable {
			t.Fatal("still flagged after installing v2")
		}
	})

	var diegoTip tipView
	t.Run("memory tricks", func(t *testing.T) {
		if code := api.call("PUT", base+"/tips", diego, map[string]any{"note_guid": "g-shalom", "body": "this word is shit"}, nil); code != 400 {
			t.Fatalf("filtered tip = %d", code)
		}
		if code := api.call("PUT", base+"/tips", diego, map[string]any{"note_guid": "nope", "body": "hi"}, nil); code != 404 {
			t.Fatalf("unknown word = %d", code)
		}
		api.must(200, "PUT", base+"/tips", diego, map[string]any{"note_guid": "g-shalom", "body": "Sounds like 'shall om': peace shall come"}, &diegoTip)
		api.must(200, "PUT", base+"/tips", diego, map[string]any{"note_guid": "g-shalom", "body": "Shall-om: peace shall come 🕊️"}, nil) // edit: no second push
		w.deliver(t)
		// Maya isn't sharing but is stuck on shalom: she still gets the private push, once.
		pushes := 0
		for _, s := range w.sentTo(deviceToken("maya")) {
			if strings.Contains(s, "Diego shared a memory trick") {
				pushes++
			}
		}
		if pushes != 1 {
			t.Fatalf("maya got %d tip pushes", pushes)
		}
		var list tipsList
		api.must(200, "GET", base+"/tips?guid=g-shalom", maya, nil, &list)
		if len(list.Tips) != 1 || !strings.Contains(list.Tips[0].Body, "🕊️") || list.Tips[0].Mine {
			t.Fatalf("tips = %+v", list)
		}
		var votes struct {
			Helpful int `json:"helpful"`
		}
		api.must(200, "PUT", "/v1/tips/"+diegoTip.ID+"/helpful", maya, map[string]any{"helpful": true}, &votes)
		api.must(200, "PUT", "/v1/tips/"+diegoTip.ID+"/helpful", ben, map[string]any{"helpful": true}, &votes)
		if votes.Helpful != 2 {
			t.Fatalf("votes = %d", votes.Helpful)
		}
		if code := api.call("PUT", "/v1/tips/"+diegoTip.ID+"/helpful", diego, map[string]any{"helpful": true}, nil); code != 400 {
			t.Fatalf("self vote = %d", code)
		}
		// The odd guid works through the query string.
		api.must(200, "PUT", base+"/tips", ben, map[string]any{"note_guid": odd, "body": "Ken = 'yes', like Barbie's Ken always agrees"}, nil)
		api.must(200, "GET", base+"/tips?guid="+url.QueryEscape(odd), diego, nil, &list)
		if len(list.Tips) != 1 {
			t.Fatalf("odd guid tips = %+v", list)
		}
		var hw hardWords
		api.must(200, "GET", base+"/hard-words", eve, nil, &hw)
		if len(hw.Words) != 1 {
			t.Fatalf("hard words = %+v", hw)
		}
	})

	t.Run("report and moderate", func(t *testing.T) {
		var list tipsList
		api.must(200, "GET", base+"/tips?guid="+url.QueryEscape(odd), maya, nil, &list)
		benTip := list.Tips[0].ID
		if code := api.call("DELETE", "/v1/tips/"+benTip, maya, nil, nil); code != 403 {
			t.Fatalf("member deletes someone else's tip = %d", code)
		}
		var rep struct {
			Hidden bool `json:"hidden"`
		}
		api.must(200, "POST", "/v1/tips/"+benTip+"/report", maya, map[string]any{"reason": "not nice"}, &rep)
		api.must(200, "POST", "/v1/tips/"+benTip+"/report", maya, map[string]any{}, &rep) // twice by one person counts once
		api.must(200, "POST", "/v1/tips/"+benTip+"/report", eve, map[string]any{}, &rep)
		if rep.Hidden {
			t.Fatal("hidden after 2 reporters")
		}
		api.must(200, "POST", "/v1/tips/"+benTip+"/report", diego, map[string]any{}, &rep)
		if !rep.Hidden {
			t.Fatal("not hidden after 3 reporters")
		}
		api.must(200, "GET", base+"/tips?guid="+url.QueryEscape(odd), eve, nil, &list)
		if len(list.Tips) != 0 {
			t.Fatalf("hidden tip still listed: %+v", list)
		}
		w.deliver(t)
		if got := strings.Join(w.sentTo(deviceToken("diego")), "\n"); !strings.Contains(got, "A memory trick was reported in Hebrew") {
			t.Fatalf("owner not alerted: %s", got)
		}
		api.must(204, "DELETE", "/v1/tips/"+benTip, diego, nil, nil) // the owner can remove anything
	})

	t.Run("block", func(t *testing.T) {
		api.must(200, "PUT", base+"/tips", ben, map[string]any{"note_guid": "g-toda", "body": "Toda: 'toe-dah', say thanks with your toes"}, nil)
		api.must(204, "PUT", "/v1/blocks/"+benID, maya, nil, nil)
		var list tipsList
		api.must(200, "GET", base+"/tips?guid=g-toda", maya, nil, &list)
		if len(list.Tips) != 0 {
			t.Fatalf("blocked author's tip visible: %+v", list)
		}
		if code := api.call("POST", "/v1/groups/"+g.ID+"/members/"+mayaID+"/nudge", ben, nil, nil); code != 403 {
			t.Fatalf("blocked nudge = %d", code)
		}
		if code := api.call("POST", "/v1/groups/"+g.ID+"/members/"+benID+"/cheer", maya, map[string]any{"emoji": "🔥"}, nil); code != 403 {
			t.Fatalf("blocker cheering = %d", code)
		}
		var feed struct {
			Items []struct {
				Actor *struct {
					ID string `json:"id"`
				} `json:"actor"`
			} `json:"items"`
		}
		api.must(200, "GET", "/v1/groups/"+g.ID+"/feed?limit=100", maya, nil, &feed)
		for _, it := range feed.Items {
			if it.Actor != nil && it.Actor.ID == benID {
				t.Fatal("blocked person in feed")
			}
		}
		var blocks struct {
			Blocked []person `json:"blocked"`
		}
		api.must(200, "GET", "/v1/me/blocks", maya, nil, &blocks)
		if len(blocks.Blocked) != 1 || blocks.Blocked[0].UserID != benID {
			t.Fatalf("blocks = %+v", blocks)
		}
		api.must(204, "DELETE", "/v1/blocks/"+benID, maya, nil, nil)
		api.must(200, "GET", base+"/tips?guid=g-toda", maya, nil, &list)
		if len(list.Tips) != 1 {
			t.Fatal("tip still hidden after unblock")
		}
	})

	t.Run("help requests and suggestions", func(t *testing.T) {
		type req struct {
			ID    string `json:"id"`
			Mine  bool   `json:"mine"`
			Words []struct {
				NoteGUID string `json:"note_guid"`
				Label    string `json:"label"`
				Tips     int    `json:"tips"`
				IKnowIt  bool   `json:"i_know_it"`
			} `json:"words"`
		}
		// Maya isn't sharing, but asking is her choice: her current struggles go out.
		var r req
		api.must(201, "POST", base+"/help", maya, map[string]any{"message": "These two keep beating me"}, &r)
		if len(r.Words) != 2 || !r.Mine {
			t.Fatalf("help request = %+v", r)
		}
		if code := api.call("POST", base+"/help", maya, map[string]any{}, nil); code != 429 {
			t.Fatalf("second request today = %d", code)
		}
		if code := api.call("POST", base+"/help", eve, map[string]any{}, nil); code != 400 {
			t.Fatalf("request with no struggles = %d", code)
		}
		w.deliver(t)
		if got := strings.Join(w.sentTo(deviceToken("diego")), "\n"); !strings.Contains(got, "Maya asked for help") {
			t.Fatalf("strong helper not pinged: %s", got)
		}
		var open struct {
			Requests []req `json:"requests"`
		}
		api.must(200, "GET", base+"/help", diego, nil, &open)
		if len(open.Requests) != 1 {
			t.Fatalf("open = %+v", open)
		}
		known := 0
		for _, wd := range open.Requests[0].Words {
			if wd.IKnowIt {
				known++
			}
		}
		if known != 1 { // shalom
			t.Fatalf("diego knows %d of maya's words", known)
		}

		// Diego already left a trick for shalom, so Maya's request has nothing new for him,
		// but Ben (sharing) is stuck on ken, which Diego knows and hasn't tipped.
		var sug struct {
			Suggestions []struct {
				Kind   string `json:"kind"`
				Person person `json:"person"`
				Words  []struct {
					NoteGUID string `json:"note_guid"`
				} `json:"words"`
				Message string `json:"message"`
			} `json:"suggestions"`
		}
		api.must(200, "GET", "/v1/groups/"+g.ID+"/suggestions", diego, nil, &sug)
		if len(sug.Suggestions) != 1 || sug.Suggestions[0].Kind != "rescue" || sug.Suggestions[0].Person.UserID != benID ||
			sug.Suggestions[0].Words[0].NoteGUID != odd {
			t.Fatalf("suggestions = %+v", sug)
		}

		if code := api.call("POST", "/v1/help/"+r.ID+"/resolve", diego, nil, nil); code != 403 {
			t.Fatalf("someone else resolves = %d", code)
		}
		api.must(204, "POST", "/v1/help/"+r.ID+"/resolve", maya, nil, nil)
		api.must(200, "GET", base+"/help", diego, nil, &open)
		if len(open.Requests) != 0 {
			t.Fatal("resolved request still open")
		}

		// Turning tip pushes off stops them.
		api.must(200, "PATCH", "/v1/me/notifications", ben, map[string]any{"tips": false}, nil)
		before := len(w.sentTo(deviceToken("ben")))
		api.must(200, "PUT", base+"/tips", eve, map[string]any{"note_guid": odd, "body": "Ken sounds like 'can': yes you can"}, nil)
		w.deliver(t)
		if len(w.sentTo(deviceToken("ben"))) != before {
			t.Fatal("tip push sent with tips turned off")
		}
	})
	_ = diegoID
}
