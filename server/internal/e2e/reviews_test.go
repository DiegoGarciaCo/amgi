package e2e

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/days"
)

// ev builds one review event on a study day (n days ago in Chicago, rollover 4).
type ev struct {
	ago      int
	guid     string
	rating   int
	kind     string
	interval int
	ms       int
}

func (e ev) json(id uuid.UUID) map[string]any {
	day := days.Add(days.For(time.Now(), "America/Chicago", 4), -e.ago)
	at := time.Now().Add(-time.Duration(e.ago) * 24 * time.Hour).Add(-time.Minute)
	kind := e.kind
	if kind == "" {
		kind = "review"
	}
	ms := e.ms
	if ms == 0 {
		ms = 6000
	}
	return map[string]any{
		"id": id, "reviewed_at": at, "local_day": day.Format(days.Layout),
		"note_guid": e.guid, "card_ord": 0, "deck_id": 1, "rating": e.rating,
		"kind": kind, "duration_ms": ms, "interval_days": e.interval,
	}
}

func batch(events ...ev) (map[string]any, []uuid.UUID) {
	var out []map[string]any
	var ids []uuid.UUID
	for _, e := range events {
		id := uuid.New()
		ids = append(ids, id)
		out = append(out, e.json(id))
	}
	return map[string]any{"events": out}, ids
}

func todayStr() string { return days.For(time.Now(), "America/Chicago", 4).Format(days.Layout) }

type uploadResult struct {
	Accepted   int `json:"accepted"`
	Duplicates int `json:"duplicates"`
	Undone     int `json:"undone"`
}

func TestReviewUploadIdempotentAndUndo(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	tok, _ := api.signIn("diego", "Diego")

	b, ids := batch(ev{guid: "n1", rating: 3}, ev{guid: "n2", rating: 1}, ev{guid: "n3", rating: 3, kind: "new"})
	var res uploadResult
	api.must(200, "POST", "/v1/reviews", tok, b, &res)
	if res.Accepted != 3 || res.Duplicates != 0 {
		t.Fatalf("first upload = %+v", res)
	}
	// The phone retries after a timeout: nothing double-counts.
	api.must(200, "POST", "/v1/reviews", tok, b, &res)
	if res.Accepted != 0 || res.Duplicates != 3 {
		t.Fatalf("retry = %+v", res)
	}

	var me struct {
		Today struct {
			Reviews int  `json:"reviews"`
			Studied bool `json:"studied"`
			Cleared bool `json:"cleared"`
		} `json:"today"`
		CurrentStreak int `json:"current_streak"`
		Last          struct {
			Reviews  int `json:"reviews"`
			NewCards int `json:"new_cards"`
		} `json:"last"`
	}
	api.must(200, "GET", "/v1/me/stats?days=7", tok, nil, &me)
	if me.Today.Reviews != 3 || !me.Today.Studied || me.Today.Cleared || me.CurrentStreak != 1 || me.Last.NewCards != 1 {
		t.Fatalf("stats after upload = %+v", me)
	}

	// Undo the "again", then report that nothing is left due: the day is cleared.
	api.must(200, "POST", "/v1/reviews", tok, map[string]any{
		"undone": []uuid.UUID{ids[1]},
		"day":    map[string]any{"local_day": todayStr(), "remaining_due": 0},
	}, &res)
	if res.Undone != 1 {
		t.Fatalf("undo = %+v", res)
	}
	api.must(200, "GET", "/v1/me/stats?days=7", tok, nil, &me)
	if me.Today.Reviews != 2 || !me.Today.Cleared {
		t.Fatalf("stats after undo = %+v", me)
	}

	// Validation.
	bad := []map[string]any{
		{"events": []map[string]any{{"id": uuid.New(), "reviewed_at": time.Now(), "local_day": todayStr(), "note_guid": "x", "rating": 5, "kind": "review"}}},
		{"events": []map[string]any{{"id": uuid.New(), "reviewed_at": time.Now().Add(time.Hour), "local_day": todayStr(), "note_guid": "x", "rating": 3, "kind": "review"}}},
		{"events": []map[string]any{{"id": uuid.New(), "reviewed_at": time.Now(), "local_day": "2020-01-01", "note_guid": "x", "rating": 3, "kind": "review"}}},
		{"events": []map[string]any{{"id": uuid.New(), "reviewed_at": time.Now(), "local_day": todayStr(), "note_guid": "", "rating": 3, "kind": "review"}}},
		{"events": []map[string]any{{"id": uuid.New(), "reviewed_at": time.Now(), "local_day": todayStr(), "note_guid": "x", "rating": 3, "kind": "cram"}}},
	}
	for i, body := range bad {
		if code := api.call("POST", "/v1/reviews", tok, body, nil); code != 400 {
			t.Errorf("bad batch %d = %d, want 400", i, code)
		}
	}
}

func TestLeaderboard(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	diego, diegoID := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	ben, _ := api.signIn("ben", "Ben")
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": g.InviteCode}, nil)
	api.must(200, "POST", "/v1/groups/join", ben, map[string]any{"code": g.InviteCode}, nil)

	// Diego crams: 30 reviews today, nothing before, still has cards due.
	var cram []ev
	for range 30 {
		cram = append(cram, ev{guid: "d", rating: 3})
	}
	b, _ := batch(cram...)
	b["day"] = map[string]any{"local_day": todayStr(), "remaining_due": 12}
	api.must(200, "POST", "/v1/reviews", diego, b, nil)

	// Maya studies a little every day this week and clears each day.
	for ago := 0; ago < 3; ago++ {
		b, _ := batch(ev{ago: ago, guid: "m", rating: 3}, ev{ago: ago, guid: "m2", rating: 3})
		day := days.Add(days.For(time.Now(), "America/Chicago", 4), -ago).Format(days.Layout)
		b["day"] = map[string]any{"local_day": day, "remaining_due": 0}
		api.must(200, "POST", "/v1/reviews", maya, b, nil)
	}

	type board struct {
		Entries []struct {
			Rank        int    `json:"rank"`
			UserID      string `json:"user_id"`
			Reviews     int    `json:"reviews"`
			DaysCleared int    `json:"days_cleared"`
			Streak      int    `json:"streak"`
			Today       struct {
				Studied bool `json:"studied"`
			} `json:"today"`
		} `json:"entries"`
		Group struct {
			Reviews int `json:"reviews"`
		} `json:"group"`
	}
	// "all" so the test doesn't depend on which weekday it runs.
	var cons board
	api.must(200, "GET", "/v1/groups/"+g.ID+"/leaderboard?period=all", ben, nil, &cons)
	if len(cons.Entries) != 3 || cons.Entries[0].UserID != mayaID || cons.Entries[0].Streak != 3 || cons.Entries[0].DaysCleared != 3 {
		t.Fatalf("consistency board = %+v", cons)
	}
	if cons.Group.Reviews != 36 {
		t.Fatalf("group reviews = %d", cons.Group.Reviews)
	}
	var vol board
	api.must(200, "GET", "/v1/groups/"+g.ID+"/leaderboard?period=all&metric=reviews", ben, nil, &vol)
	if vol.Entries[0].UserID != diegoID || vol.Entries[0].Reviews != 30 || !vol.Entries[0].Today.Studied {
		t.Fatalf("reviews board = %+v", vol)
	}
	last := vol.Entries[2]
	if last.Reviews != 0 || last.Today.Studied || last.Rank != 3 {
		t.Fatalf("ben = %+v", last)
	}

	api.must(200, "GET", "/v1/groups/"+g.ID+"/leaderboard", ben, nil, nil) // default week
	if code := api.call("GET", "/v1/groups/"+g.ID+"/leaderboard?metric=vibes", ben, nil, nil); code != 400 {
		t.Fatalf("bad metric = %d", code)
	}
	outsider, _ := api.signIn("eve", "Eve")
	if code := api.call("GET", "/v1/groups/"+g.ID+"/leaderboard", outsider, nil, nil); code != 404 {
		t.Fatalf("outsider = %d", code)
	}
}
