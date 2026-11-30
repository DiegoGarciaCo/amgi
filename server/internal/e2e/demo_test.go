package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/demo"
)

// The reviewer's view: a fresh account joins the demo group and finds
// everything populated.
func TestDemoSeed(t *testing.T) {
	reset(t)
	w := newWorld(t)
	api := newAPI(t, w.opt)
	db := database.New(pool)
	r, err := demo.Seed(context.Background(), w.svc, db, time.Now())
	if err != nil || !r.Created {
		t.Fatalf("seed = %+v, %v", r, err)
	}
	again, err := demo.Seed(context.Background(), w.svc, db, time.Now())
	if err != nil || again.Created || again.InviteCode != r.InviteCode {
		t.Fatalf("second seed = %+v, %v", again, err)
	}

	reviewer, _ := api.signIn("app-review", "Reviewer")
	api.must(200, "POST", "/v1/groups/join", reviewer, map[string]any{"code": r.InviteCode}, nil)
	gp := "/v1/groups/" + r.GroupID.String()

	var board struct {
		Entries []struct {
			Reviews int `json:"reviews"`
			Streak  int `json:"streak"`
		} `json:"entries"`
	}
	api.must(200, "GET", gp+"/leaderboard?period=all", reviewer, nil, &board)
	if len(board.Entries) != 4 || board.Entries[0].Reviews == 0 || board.Entries[0].Streak == 0 {
		t.Fatalf("board = %+v", board)
	}
	var decks struct {
		Decks []struct {
			ID string `json:"id"`
		} `json:"decks"`
	}
	api.must(200, "GET", gp+"/decks", reviewer, nil, &decks)
	if len(decks.Decks) != 1 {
		t.Fatalf("decks = %+v", decks)
	}
	base := "/v1/group-decks/" + decks.Decks[0].ID
	var hw hardWords
	api.must(200, "GET", base+"/hard-words", reviewer, nil, &hw)
	if len(hw.Words) == 0 {
		t.Fatal("no hard words in the demo")
	}
	var help struct {
		Requests []any `json:"requests"`
	}
	api.must(200, "GET", base+"/help", reviewer, nil, &help)
	if len(help.Requests) != 1 {
		t.Fatalf("help = %+v", help)
	}
	var feed struct {
		Items []any `json:"items"`
	}
	api.must(200, "GET", gp+"/feed", reviewer, nil, &feed)
	if len(feed.Items) < 5 {
		t.Fatalf("feed has %d items", len(feed.Items))
	}
	var today struct {
		GroupStreak int `json:"group_streak"`
		Goal        struct {
			Target *int `json:"target"`
		} `json:"goal"`
	}
	api.must(200, "GET", gp+"/summary", reviewer, nil, &today)
	if today.Goal.Target == nil {
		t.Fatal("goal not set")
	}

	n, err := demo.Remove(context.Background(), w.svc, db)
	if err != nil || n != 3 {
		t.Fatalf("remove = %d, %v", n, err)
	}
	if code := api.call("GET", gp, reviewer, nil, nil); code != 200 {
		t.Fatalf("group should pass to the reviewer, got %d", code)
	}
}
