// Package demo creates a sample study group for App Review (and for trying
// the app): three members with two weeks of history on a shared Hebrew deck,
// struggles, memory tricks, a help request and a weekly goal. The reviewer
// signs in with their own Apple account and joins with the printed code.
package demo

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/app"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
)

// GroupName marks the demo group.
const GroupName = "App Review Demo"

// keyPrefix marks demo accounts (dev keys can't be used to sign in unless
// AUTH_DEV_ENABLED, so these accounts are inert).
const keyPrefix = "demo-seed-"

var words = []decks.Note{
	{GUID: "demo-shalom", Label: "שָׁלוֹם (shalom), peace / hello", Cards: 2},
	{GUID: "demo-toda", Label: "תּוֹדָה (todah), thank you", Cards: 2},
	{GUID: "demo-ken", Label: "כֵּן (ken), yes", Cards: 2},
	{GUID: "demo-lo", Label: "לֹא (lo), no", Cards: 2},
	{GUID: "demo-boker", Label: "בֹּקֶר טוֹב (boker tov), good morning", Cards: 2},
	{GUID: "demo-mayim", Label: "מַיִם (mayim), water", Cards: 2},
	{GUID: "demo-lechem", Label: "לֶחֶם (lechem), bread", Cards: 2},
	{GUID: "demo-bayit", Label: "בַּיִת (bayit), house", Cards: 2},
	{GUID: "demo-sefer", Label: "סֵפֶר (sefer), book", Cards: 2},
	{GUID: "demo-ahava", Label: "אַהֲבָה (ahavah), love", Cards: 2},
	{GUID: "demo-emet", Label: "אֱמֶת (emet), truth", Cards: 2},
	{GUID: "demo-or", Label: "אוֹר (or), light", Cards: 2},
}

type member struct {
	key, name, emoji string
	share            bool
	dailyNew         int     // new cards a day
	missRate         float64 // chance of "again"
	skipEvery        int     // skips every Nth day (0 = never)
	stuck            []string
}

var members = []member{
	{key: "maya", name: "Maya", emoji: "🌿", share: true, dailyNew: 2, missRate: 0.1, stuck: []string{"demo-toda", "demo-ahava"}},
	{key: "ben", name: "Ben", emoji: "🎸", share: true, dailyNew: 1, missRate: 0.25, skipEvery: 4, stuck: []string{"demo-ahava", "demo-emet"}},
	{key: "sara", name: "Sara", emoji: "☀️", share: false, dailyNew: 1, missRate: 0.15, skipEvery: 6},
}

// Result is what to put in the App Review notes.
type Result struct {
	GroupID    uuid.UUID
	InviteCode string
	Created    bool
}

// Seed creates the demo group, or returns the existing one.
func Seed(ctx context.Context, svc *app.Services, db *database.Queries, now time.Time) (Result, error) {
	owner, err := db.GetUserByDevKey(ctx, ptr(keyPrefix+members[0].key))
	if err == nil {
		groups, err := db.ListUserGroups(ctx, owner.ID)
		if err != nil {
			return Result{}, err
		}
		for _, g := range groups {
			if g.Name == GroupName {
				return Result{GroupID: g.ID, InviteCode: g.InviteCode}, nil
			}
		}
	} else if !dbx.IsNoRows(err) {
		return Result{}, err
	}

	rng := rand.New(rand.NewPCG(42, 7))
	var users []database.User
	for _, m := range members {
		u, err := db.GetUserByDevKey(ctx, ptr(keyPrefix+m.key))
		if dbx.IsNoRows(err) {
			u, err = db.CreateUser(ctx, database.CreateUserParams{
				DevKey: ptr(keyPrefix + m.key), DisplayName: m.name, Emoji: m.emoji,
				Timezone: "America/Chicago", DayRolloverHour: 4,
			})
		}
		if err != nil {
			return Result{}, err
		}
		if u, err = db.AcceptTerms(ctx, u.ID); err != nil {
			return Result{}, err
		}
		if u, err = db.SetShareStruggles(ctx, database.SetShareStrugglesParams{ID: u.ID, ShareStruggles: m.share}); err != nil {
			return Result{}, err
		}
		users = append(users, u)
	}

	g, err := svc.Groups.Create(ctx, users[0], GroupName, "📖")
	if err != nil {
		return Result{}, err
	}
	for _, u := range users[1:] {
		if _, err := svc.Groups.Join(ctx, u, g.InviteCode); err != nil {
			return Result{}, err
		}
	}
	goal := 120
	if err := svc.Accountability.SetGoal(ctx, g.ID, users[0].ID, &goal); err != nil {
		return Result{}, err
	}
	deck, err := svc.Decks.Create(ctx, g.ID, users[0].ID, "Hebrew Basics", "Twelve everyday words to start with.")
	if err != nil {
		return Result{}, err
	}
	if _, err := svc.Decks.SetNotes(ctx, deck.ID, users[0].ID, words); err != nil {
		return Result{}, err
	}
	target := days.Add(days.For(now, "America/Chicago", 4), 45).Format(days.Layout)
	if _, err := svc.Decks.SetTarget(ctx, deck.ID, users[0].ID, &target); err != nil {
		return Result{}, err
	}

	// Two weeks of reviews, ending yesterday so "today" is open for the reviewer to watch.
	for i, m := range members {
		var events []reviews.Event
		seen := 0
		interval := map[string]int32{}
		for ago := 14; ago >= 1; ago-- {
			if m.skipEvery > 0 && ago%m.skipEvery == 0 {
				continue
			}
			day := days.Add(days.For(now, "America/Chicago", 4), -ago)
			at := time.Date(day.Year(), day.Month(), day.Day(), 19, 30, 0, 0, time.FixedZone("CST", -6*3600))
			seen = min(seen+m.dailyNew, len(words))
			for _, w := range words[:seen] {
				rating := int16(3)
				if contains(m.stuck, w.GUID) || rng.Float64() < m.missRate {
					rating = 1
				}
				ivl := interval[w.GUID]
				kind := "review"
				if ivl == 0 {
					kind = "new"
				}
				switch {
				case rating == 1:
					ivl = 0
				case ivl == 0:
					ivl = 1
				default:
					ivl = min(ivl*3, 60)
				}
				if i == 0 && !contains(m.stuck, w.GUID) && ago < 4 {
					ivl = max(ivl, 25) // Maya knows the early words well
				}
				interval[w.GUID] = ivl
				events = append(events, reviews.Event{
					ID: uuid.New(), ReviewedAt: at, LocalDay: day.Format(days.Layout), NoteGUID: w.GUID,
					Rating: rating, Kind: kind, DurationMs: int32(3000 + rng.IntN(6000)), IntervalDays: ivl,
				})
				at = at.Add(20 * time.Second)
			}
		}
		for start := 0; start < len(events); start += reviews.MaxBatch {
			batch := reviews.Batch{Events: events[start:min(start+reviews.MaxBatch, len(events))]}
			if _, err := svc.Reviews.Ingest(ctx, users[i], batch); err != nil {
				return Result{}, fmt.Errorf("reviews for %s: %w", m.name, err)
			}
		}
	}
	// Yesterday's due counts were cleared by Maya and Sara.
	yesterday := days.Add(days.For(now, "America/Chicago", 4), -1).Format(days.Layout)
	for _, i := range []int{0, 2} {
		if _, err := svc.Reviews.Ingest(ctx, users[i], reviews.Batch{Day: &reviews.DayStatus{LocalDay: yesterday, RemainingDue: 0}}); err != nil {
			return Result{}, err
		}
	}

	if _, err := svc.Help.SaveTip(ctx, deck.ID, users[0], "demo-ahava", "Ahavah sounds like 'a have-a': love is something you have to give."); err != nil {
		return Result{}, err
	}
	if _, err := svc.Help.SaveTip(ctx, deck.ID, users[2], "demo-toda", "Toda = 'toe-dah': tap your toe to say thanks."); err != nil {
		return Result{}, err
	}
	if _, err := svc.Help.AskForHelp(ctx, deck.ID, users[1], []string{"demo-ahava", "demo-emet"}, "These two keep slipping away from me."); err != nil {
		return Result{}, err
	}
	return Result{GroupID: g.ID, InviteCode: g.InviteCode, Created: true}, nil
}

// Remove deletes the demo accounts (and with them the demo group).
func Remove(ctx context.Context, svc *app.Services, db *database.Queries) (int, error) {
	n := 0
	for _, m := range members {
		u, err := db.GetUserByDevKey(ctx, ptr(keyPrefix+m.key))
		if dbx.IsNoRows(err) {
			continue
		}
		if err != nil {
			return n, err
		}
		if err := svc.Accounts.Delete(ctx, u); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func ptr[T any](v T) *T { return &v }

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
