package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/days"
)

func deviceToken(name string) string { return fmt.Sprintf("%-64s", name+"-token-")[:64] }

// noQuiet turns quiet hours off so tests don't depend on the clock.
func noQuiet(api *apiServer, tok string) {
	api.must(200, "PATCH", "/v1/me/notifications", tok, map[string]any{"quiet_start": "00:00", "quiet_end": "00:00"}, nil)
}

func (w *world) deliver(t *testing.T) {
	t.Helper()
	if _, err := w.svc.Accountability.DeliverDue(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (w *world) sentTo(token string) []string {
	var out []string
	for _, s := range w.push.Sent() {
		if s.Token == token {
			out = append(out, s.Title+" | "+s.Body)
		}
	}
	return out
}

// midDayZone is a fixed-offset zone where it's currently early afternoon, so
// reminder tests never run into the 4am rollover.
func midDayZone() string {
	off := 14 - time.Now().UTC().Hour() // hours ahead of UTC
	if off > 14 {
		off -= 24
	}
	if off < -12 {
		off += 24
	}
	if off == 0 {
		return "Etc/UTC"
	}
	if off > 0 {
		return fmt.Sprintf("Etc/GMT-%d", off) // POSIX sign is inverted
	}
	return fmt.Sprintf("Etc/GMT+%d", -off)
}

func TestNotificationPrefs(t *testing.T) {
	reset(t)
	api := newAPI(t, newWorld(t).opt)
	tok, _ := api.signIn("diego", "Diego")
	var p struct {
		ReminderTime string `json:"reminder_time"`
		QuietStart   string `json:"quiet_start"`
		Nudges       bool   `json:"nudges"`
	}
	api.must(200, "GET", "/v1/me/notifications", tok, nil, &p)
	if p.ReminderTime != "20:00" || p.QuietStart != "22:00" || !p.Nudges {
		t.Fatalf("defaults = %+v", p)
	}
	api.must(200, "PATCH", "/v1/me/notifications", tok, map[string]any{"reminder_time": "19:30", "nudges": false}, &p)
	if p.ReminderTime != "19:30" || p.Nudges {
		t.Fatalf("after patch = %+v", p)
	}
	if code := api.call("PATCH", "/v1/me/notifications", tok, map[string]any{"reminder_time": "25:00"}, nil); code != 400 {
		t.Fatalf("bad time = %d", code)
	}
	if code := api.call("PUT", "/v1/me/devices", tok, map[string]any{"token": "short"}, nil); code != 400 {
		t.Fatalf("bad token = %d", code)
	}
}

func TestAccountability(t *testing.T) {
	reset(t)
	w := newWorld(t)
	api := newAPI(t, w.opt)
	diego, diegoID := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	ben, benID := api.signIn("ben", "Ben")
	for name, tok := range map[string]string{"diego": diego, "maya": maya, "ben": ben} {
		noQuiet(api, tok)
		api.must(204, "PUT", "/v1/me/devices", tok, map[string]any{"token": deviceToken(name), "environment": "sandbox"}, nil)
	}
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": g.InviteCode}, nil)
	api.must(200, "POST", "/v1/groups/join", ben, map[string]any{"code": g.InviteCode}, nil)
	gp := "/v1/groups/" + g.ID

	// Weekly goal: owner only.
	if code := api.call("PUT", gp+"/goal", maya, map[string]any{"weekly_reviews": 5}, nil); code != 403 {
		t.Fatalf("member sets goal = %d", code)
	}
	api.must(200, "PUT", gp+"/goal", diego, map[string]any{"weekly_reviews": 5}, nil)

	// Maya studied the two previous days; today makes a 3-day streak (a milestone).
	for ago := 2; ago >= 1; ago-- {
		b, _ := batch(ev{ago: ago, guid: "m", rating: 3})
		api.must(200, "POST", "/v1/reviews", maya, b, nil)
	}
	b, _ := batch(ev{guid: "m", rating: 3}, ev{guid: "m2", rating: 3}, ev{guid: "m3", rating: 3})
	b["day"] = map[string]any{"local_day": todayStr(), "remaining_due": 0}
	api.must(200, "POST", "/v1/reviews", maya, b, nil)
	w.deliver(t)
	// The goal push only fires here if Maya's earlier days fall in this week, so only the streak is certain.
	if got := strings.Join(w.sentTo(deviceToken("diego")), "\n"); !strings.Contains(got, "Maya hit a 3-day streak") {
		t.Fatalf("diego's pushes = %v", got)
	}
	if got := strings.Join(w.sentTo(deviceToken("maya")), "\n"); strings.Contains(got, "streak") {
		t.Fatalf("maya was told about her own streak: %v", got)
	}

	// Ben hasn't studied: Diego nudges him (once a day). Maya already studied: can't be nudged.
	api.must(204, "POST", gp+"/members/"+benID+"/nudge", diego, nil, nil)
	if code := api.call("POST", gp+"/members/"+benID+"/nudge", diego, nil, nil); code != 429 {
		t.Fatalf("second nudge = %d", code)
	}
	if code := api.call("POST", gp+"/members/"+mayaID+"/nudge", diego, nil, nil); code != 409 {
		t.Fatalf("nudge someone who studied = %d", code)
	}
	if code := api.call("POST", gp+"/members/"+diegoID+"/nudge", diego, nil, nil); code != 400 {
		t.Fatalf("nudge self = %d", code)
	}

	// Cheers: allowed emojis only, five a day per pair.
	if code := api.call("POST", gp+"/members/"+mayaID+"/cheer", ben, map[string]any{"emoji": "💩"}, nil); code != 400 {
		t.Fatalf("bad emoji = %d", code)
	}
	for range 5 {
		api.must(204, "POST", gp+"/members/"+mayaID+"/cheer", ben, map[string]any{"emoji": "🔥"}, nil)
	}
	if code := api.call("POST", gp+"/members/"+mayaID+"/cheer", ben, map[string]any{"emoji": "🔥"}, nil); code != 429 {
		t.Fatalf("sixth cheer = %d", code)
	}
	w.deliver(t)
	if got := strings.Join(w.sentTo(deviceToken("ben")), "\n"); !strings.Contains(got, "Diego nudged you") {
		t.Fatalf("ben's pushes = %v", got)
	}
	cheers := 0
	for _, s := range w.sentTo(deviceToken("maya")) {
		if strings.Contains(s, "Ben cheered you on") {
			cheers++
		}
	}
	if cheers != 5 {
		t.Fatalf("maya got %d cheers", cheers)
	}

	// Summary: who's done today, group streak (Ben hasn't studied ever → 0), goal progress.
	var sum struct {
		GroupStreak int `json:"group_streak"`
		Studied     int `json:"studied_today"`
		Members     []struct {
			UserID  string `json:"user_id"`
			Studied bool   `json:"studied"`
			Cleared bool   `json:"cleared"`
			Streak  int    `json:"streak"`
		} `json:"members"`
		Goal struct {
			Target *int `json:"target"`
			Done   int  `json:"done"`
		} `json:"goal"`
	}
	api.must(200, "GET", gp+"/summary", ben, nil, &sum)
	if sum.Studied != 1 || sum.GroupStreak != 0 || sum.Goal.Target == nil || *sum.Goal.Target != 5 || sum.Goal.Done < 3 {
		t.Fatalf("summary = %+v", sum)
	}
	if sum.Members[0].Studied { // not-yet-studied people come first
		t.Fatalf("order = %+v", sum.Members)
	}

	// Feed has the story so far, newest first.
	var feed struct {
		Items []struct {
			ID    int64  `json:"id"`
			Kind  string `json:"kind"`
			Actor *struct {
				Name string `json:"display_name"`
			} `json:"actor"`
		} `json:"items"`
	}
	api.must(200, "GET", gp+"/feed?limit=100", ben, nil, &feed)
	kinds := map[string]int{}
	for _, it := range feed.Items {
		kinds[it.Kind]++
	}
	if kinds["joined"] != 3 || kinds["streak"] != 1 || kinds["cleared"] != 1 || kinds["nudge"] != 1 || kinds["cheer"] != 5 {
		t.Fatalf("feed kinds = %v", kinds)
	}
	if feed.Items[0].ID < feed.Items[len(feed.Items)-1].ID {
		t.Fatal("feed is not newest first")
	}
	var page struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	api.must(200, "GET", fmt.Sprintf("%s/feed?before=%d&limit=2", gp, feed.Items[1].ID), ben, nil, &page)
	if len(page.Items) != 2 || page.Items[0].ID != feed.Items[2].ID {
		t.Fatalf("paging = %+v", page)
	}

	// A dead device token gets removed on first failure.
	api.must(204, "PUT", "/v1/me/devices", ben, map[string]any{"token": deviceToken("dead-ben"), "environment": "production"}, nil)
	api.must(204, "POST", gp+"/members/"+benID+"/cheer", maya, map[string]any{"emoji": "💪"}, nil)
	w.deliver(t)
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM devices WHERE token = $1`, deviceToken("dead-ben")).Scan(&n); err != nil || n != 0 {
		t.Fatalf("dead token still stored: %d %v", n, err)
	}

	// Evening reminder: Ben (in a zone where it's ~2pm, reminder at 00:00) hasn't studied.
	api.must(200, "PATCH", "/v1/me", ben, map[string]any{"timezone": midDayZone()}, nil)
	api.must(200, "PATCH", "/v1/me/notifications", ben, map[string]any{"reminder_time": "00:00"}, nil)
	queued, err := w.svc.Accountability.RunReminders(context.Background())
	if err != nil || queued != 1 {
		t.Fatalf("reminders queued = %d, %v", queued, err)
	}
	if again, _ := w.svc.Accountability.RunReminders(context.Background()); again != 0 {
		t.Fatalf("second reminder pass queued %d", again)
	}
	w.deliver(t)
	got := w.sentTo(deviceToken("ben"))
	if last := got[len(got)-1]; !strings.Contains(last, "Time for today's reviews") || !strings.Contains(last, "Maya already studied today") {
		t.Fatalf("reminder = %q", last)
	}

	// Sunday recap at 6pm group time: written once, pushed to everyone, readable from the API.
	if code := api.call("GET", gp+"/recap", ben, nil, nil); code != 404 {
		t.Fatalf("recap before Sunday = %d", code)
	}
	chi, _ := time.LoadLocation("America/Chicago")
	sunday := days.Add(days.WeekStart(days.For(time.Now(), "America/Chicago", 4)), 6)
	w.svc.Accountability.Now = func() time.Time { return time.Date(sunday.Year(), sunday.Month(), sunday.Day(), 19, 0, 0, 0, chi) }
	defer func() { w.svc.Accountability.Now = time.Now }()
	if n, err := w.svc.Accountability.RunRecaps(context.Background()); err != nil || n != 1 {
		t.Fatalf("recaps = %d, %v", n, err)
	}
	if n, _ := w.svc.Accountability.RunRecaps(context.Background()); n != 0 {
		t.Fatalf("recap written twice")
	}
	var recap struct {
		TotalReviews   int `json:"total_reviews"`
		MostConsistent *struct {
			UserID string `json:"user_id"`
		} `json:"most_consistent"`
		Members []any `json:"members"`
	}
	api.must(200, "GET", gp+"/recap", ben, nil, &recap)
	if recap.TotalReviews < 3 || recap.MostConsistent == nil || recap.MostConsistent.UserID != mayaID || len(recap.Members) != 3 {
		t.Fatalf("recap = %+v", recap)
	}
	// One recap push per member (queued for the simulated Sunday evening).
	var recapPushes int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE kind = 'recap' AND title = 'Hebrew: your week'`).Scan(&recapPushes); err != nil || recapPushes != 3 {
		t.Fatalf("recap pushes = %d %v", recapPushes, err)
	}
}

func TestQuietHoursHoldNudges(t *testing.T) {
	reset(t)
	w := newWorld(t)
	api := newAPI(t, w.opt)
	diego, _ := api.signIn("diego", "Diego")
	maya, mayaID := api.signIn("maya", "Maya")
	api.must(204, "PUT", "/v1/me/devices", maya, map[string]any{"token": deviceToken("maya"), "environment": "sandbox"}, nil)
	// Quiet all day except one minute: the nudge waits; a group update would be dropped.
	now := time.Now().In(time.UTC)
	start := fmt.Sprintf("%02d:%02d", now.Hour(), now.Minute())
	end := now.Add(-2 * time.Minute)
	api.must(200, "PATCH", "/v1/me", maya, map[string]any{"timezone": "Etc/UTC"}, nil)
	api.must(200, "PATCH", "/v1/me/notifications", maya, map[string]any{"quiet_start": start, "quiet_end": fmt.Sprintf("%02d:%02d", end.Hour(), end.Minute())}, nil)
	var g groupDetail
	api.must(201, "POST", "/v1/groups", diego, map[string]any{"name": "Hebrew"}, &g)
	api.must(200, "POST", "/v1/groups/join", maya, map[string]any{"code": g.InviteCode}, nil)
	api.must(204, "POST", "/v1/groups/"+g.ID+"/members/"+mayaID+"/nudge", diego, nil, nil)
	w.deliver(t)
	if got := w.sentTo(deviceToken("maya")); len(got) != 0 {
		t.Fatalf("pushed during quiet hours: %v", got)
	}
	var pending int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE status = 'pending' AND send_after > now()`).Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("held nudges = %d %v", pending, err)
	}
}
