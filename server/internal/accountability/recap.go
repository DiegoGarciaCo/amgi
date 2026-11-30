package accountability

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

// RecapHour is when the Sunday recap goes out, in the group's time zone.
const RecapHour = 18

// RecapMember is one person's week.
type RecapMember struct {
	UserID      uuid.UUID `json:"user_id"`
	Name        string    `json:"display_name"`
	Emoji       string    `json:"emoji"`
	Reviews     int       `json:"reviews"`
	DaysStudied int       `json:"days_studied"`
	DaysCleared int       `json:"days_cleared"`
	Streak      int       `json:"streak"`
	LastWeek    int       `json:"last_week_reviews"`
}

// Highlight names one person for one achievement.
type Highlight struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"display_name"`
	Value  int       `json:"value"`
}

// ToughWord is one of the week's hardest words.
type ToughWord struct {
	Deck       string `json:"deck"`
	Label      string `json:"label"`
	Struggling int    `json:"struggling"`
}

// Recap is the week in review.
type Recap struct {
	WeekStart      string        `json:"week_start"`
	WeekEnd        string        `json:"week_end"`
	TotalReviews   int           `json:"total_reviews"`
	TotalMinutes   int           `json:"total_minutes"`
	Goal           *int          `json:"goal"`
	GoalHit        bool          `json:"goal_hit"`
	Members        []RecapMember `json:"members"`
	MostConsistent *Highlight    `json:"most_consistent"` // days cleared
	TopReviewer    *Highlight    `json:"top_reviewer"`
	MostImproved   *Highlight    `json:"most_improved"` // reviews vs last week
	ToughestWords  []ToughWord   `json:"toughest_words"`
}

// BuildRecap summarizes the week containing day for a group.
func (s *Service) BuildRecap(ctx context.Context, g database.Group, day time.Time) (Recap, error) {
	from := days.WeekStart(day)
	to := days.Add(from, 6)
	r := Recap{WeekStart: from.Format(days.Layout), WeekEnd: to.Format(days.Layout), Members: []RecapMember{}, ToughestWords: []ToughWord{}}
	members, err := s.DB.GroupMembersFull(ctx, g.ID)
	if err != nil {
		return r, err
	}
	rows, err := s.DB.GroupMemberDays(ctx, database.GroupMemberDaysParams{GroupID: g.ID, FromDay: days.Add(from, -400), ToDay: to})
	if err != nil {
		return r, err
	}
	byUser := map[uuid.UUID][]database.UserDay{}
	for _, row := range rows {
		byUser[row.UserID] = append(byUser[row.UserID], row)
	}
	var studyMs int64
	for _, m := range members {
		rm := RecapMember{UserID: m.ID, Name: m.DisplayName, Emoji: m.Emoji}
		var t stats.Totals
		var studied []time.Time
		for _, d := range byUser[m.ID] {
			switch {
			case !d.LocalDay.Before(from):
				t = addDay(t, d)
				studyMs += d.StudyMs
			case !d.LocalDay.Before(days.Add(from, -7)):
				rm.LastWeek += int(d.Reviews)
			}
			if d.Reviews > 0 {
				studied = append(studied, d.LocalDay)
			}
		}
		rm.Reviews, rm.DaysStudied, rm.DaysCleared = t.Reviews, t.DaysStudied, t.DaysCleared
		rm.Streak = days.Streak(studied, to)
		r.TotalReviews += rm.Reviews
		r.Members = append(r.Members, rm)
	}
	r.TotalMinutes = int((studyMs + 30_000) / 60_000)
	if g.WeeklyGoalReviews != nil {
		goal := int(*g.WeeklyGoalReviews)
		r.Goal, r.GoalHit = &goal, r.TotalReviews >= goal
	}
	pick := func(score func(RecapMember) int) *Highlight {
		var best *Highlight
		for _, m := range r.Members {
			v := score(m)
			if v > 0 && (best == nil || v > best.Value) {
				best = &Highlight{UserID: m.UserID, Name: m.Name, Value: v}
			}
		}
		return best
	}
	r.MostConsistent = pick(func(m RecapMember) int { return m.DaysCleared })
	r.TopReviewer = pick(func(m RecapMember) int { return m.Reviews })
	r.MostImproved = pick(func(m RecapMember) int { return m.Reviews - m.LastWeek })
	slices.SortStableFunc(r.Members, func(a, b RecapMember) int { return b.Reviews - a.Reviews })

	if s.Decks != nil {
		decks, err := s.DB.ListGroupDecks(ctx, database.ListGroupDecksParams{GroupID: g.ID, UserID: g.OwnerID})
		if err != nil {
			return r, err
		}
		for _, d := range decks {
			words, err := s.Decks.HardWords(ctx, d.ID, g.OwnerID, 7, 3)
			if err != nil {
				return r, err
			}
			for _, w := range words {
				r.ToughestWords = append(r.ToughestWords, ToughWord{Deck: d.Name, Label: w.Label, Struggling: len(w.Struggling)})
			}
		}
		slices.SortStableFunc(r.ToughestWords, func(a, b ToughWord) int { return b.Struggling - a.Struggling })
		if len(r.ToughestWords) > 3 {
			r.ToughestWords = r.ToughestWords[:3]
		}
	}
	return r, nil
}

// addDay is stats.Totals accumulation for one day (only the fields recaps use).
func addDay(t stats.Totals, d database.UserDay) stats.Totals {
	t.Reviews += int(d.Reviews)
	if d.Reviews > 0 {
		t.DaysStudied++
	}
	if d.RemainingDue != nil && *d.RemainingDue == 0 && d.Reviews > 0 {
		t.DaysCleared++
	}
	return t
}

func recapBody(r Recap) string {
	body := fmt.Sprintf("%d reviews together this week.", r.TotalReviews)
	if r.GoalHit {
		body += " 🎯 Goal reached!"
	}
	if r.MostConsistent != nil {
		body += fmt.Sprintf(" 🏅 %s was most consistent (%d/7 days).", r.MostConsistent.Name, r.MostConsistent.Value)
	}
	return body
}

// RunRecaps writes and announces the weekly recap for every group whose
// Sunday evening has arrived. Run it every few minutes; each week is done once.
func (s *Service) RunRecaps(ctx context.Context) (int, error) {
	all, err := s.DB.ListAllGroups(ctx)
	if err != nil {
		return 0, err
	}
	now := s.Now()
	done := 0
	for _, g := range all {
		l := now.In(location(g.Timezone))
		if l.Weekday() != time.Sunday || l.Hour() < RecapHour {
			continue
		}
		today := days.For(now, g.Timezone, 4)
		ws := days.WeekStart(today)
		exists, err := s.DB.RecapExists(ctx, database.RecapExistsParams{GroupID: g.ID, WeekStart: ws})
		if err != nil {
			return done, err
		}
		if exists {
			continue
		}
		r, err := s.BuildRecap(ctx, g, today)
		if err != nil {
			return done, err
		}
		if r.TotalReviews == 0 {
			continue // a silent week gets no recap
		}
		raw, err := json.Marshal(r)
		if err != nil {
			return done, err
		}
		err = dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
			q := s.DB.WithTx(tx)
			n, err := q.InsertRecap(ctx, database.InsertRecapParams{GroupID: g.ID, WeekStart: ws, Data: raw})
			if err != nil || n == 0 {
				return err
			}
			if _, err := activity(ctx, q, g.ID, nil, nil, "recap", map[string]any{"week_start": r.WeekStart, "total_reviews": r.TotalReviews},
				"recap:"+g.ID.String()+":"+r.WeekStart); err != nil {
				return err
			}
			return s.notifyGroup(ctx, q, g, uuid.Nil, Note{
				Kind: KindRecap, Title: g.Name + ": your week", Body: recapBody(r),
				Data: map[string]any{"group_id": g.ID.String(), "recap_week": r.WeekStart},
			}, "recap:"+g.ID.String()+":"+r.WeekStart)
		})
		if err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// LatestRecap returns the newest recap for a member's group.
func (s *Service) LatestRecap(ctx context.Context, groupID, viewer uuid.UUID) (json.RawMessage, error) {
	if _, err := s.Groups.Role(ctx, groupID, viewer); err != nil {
		return nil, err
	}
	r, err := s.DB.LatestRecap(ctx, groupID)
	if dbx.IsNoRows(err) {
		return nil, apperr.NotFound("no recap yet: the first one arrives Sunday evening")
	}
	if err != nil {
		return nil, err
	}
	return r.Data, nil
}
