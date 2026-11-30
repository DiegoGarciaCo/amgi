// Package stats turns user_days into the numbers the app shows: personal
// stats, streaks and group leaderboards.
package stats

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
)

// streakLookback bounds the history read for streaks (a streak longer than this shows as this).
const streakLookback = 800

// minRetentionAnswers: below this many review-queue answers, retention is noise.
const minRetentionAnswers = 10

type Service struct {
	Pool   *pgxpool.Pool
	DB     *database.Queries
	Groups *groups.Service
	Now    func() time.Time
}

func New(pool *pgxpool.Pool, grp *groups.Service) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Groups: grp, Now: time.Now}
}

// Today is one person's status for their current study day.
type Today struct {
	Day          string `json:"day"`
	Studied      bool   `json:"studied"`
	Cleared      bool   `json:"cleared"`
	Reviews      int32  `json:"reviews"`
	RemainingDue *int32 `json:"remaining_due"` // nil until the phone reports it
}

// Totals is a sum over a window of days.
type Totals struct {
	Reviews      int      `json:"reviews"`
	NewCards     int      `json:"new_cards"`
	StudyMinutes int      `json:"study_minutes"`
	DaysStudied  int      `json:"days_studied"`
	DaysCleared  int      `json:"days_cleared"`
	Retention    *float64 `json:"retention"` // 0-1 on review cards; nil when too few answers

	reviewAnswers, reviewAgain int
	studyMs                    int64
}

func (t *Totals) add(d database.UserDay) {
	t.Reviews += int(d.Reviews)
	t.NewCards += int(d.NewCards)
	t.studyMs += d.StudyMs
	t.reviewAnswers += int(d.ReviewAnswers)
	t.reviewAgain += int(d.ReviewAgain)
	if d.Reviews > 0 {
		t.DaysStudied++
	}
	if reviews.Cleared(d) {
		t.DaysCleared++
	}
}

func (t *Totals) finish() {
	t.StudyMinutes = int((t.studyMs + 30_000) / 60_000)
	if t.reviewAnswers >= minRetentionAnswers {
		r := 1 - float64(t.reviewAgain)/float64(t.reviewAnswers)
		r = float64(int(r*1000+0.5)) / 1000
		t.Retention = &r
	}
}

func todayFrom(d *database.UserDay, day time.Time) Today {
	t := Today{Day: day.Format(days.Layout)}
	if d != nil {
		t.Studied = d.Reviews > 0
		t.Cleared = reviews.Cleared(*d)
		t.Reviews = d.Reviews
		t.RemainingDue = d.RemainingDue
	}
	return t
}

// DayPoint is one day of the personal history chart.
type DayPoint struct {
	Day          string `json:"day"`
	Reviews      int32  `json:"reviews"`
	StudyMinutes int    `json:"study_minutes"`
	Cleared      bool   `json:"cleared"`
}

// Mine is the signed-in person's own stats.
type Mine struct {
	Today         Today      `json:"today"`
	CurrentStreak int        `json:"current_streak"`
	LongestStreak int        `json:"longest_streak"`
	Last          Totals     `json:"last"` // over History
	History       []DayPoint `json:"history"`
}

// Me returns personal stats over the last n days.
func (s *Service) Me(ctx context.Context, u database.User, n int) (Mine, error) {
	n = min(max(n, 1), 366)
	today := days.For(s.Now(), u.Timezone, int(u.DayRolloverHour))
	from := days.Add(today, -(n - 1))
	rows, err := s.DB.UserDaysBetween(ctx, database.UserDaysBetweenParams{UserID: u.ID, FromDay: from, ToDay: today})
	if err != nil {
		return Mine{}, err
	}
	studied, err := s.DB.UserStudiedDays(ctx, database.UserStudiedDaysParams{UserID: u.ID, Since: days.Add(today, -streakLookback)})
	if err != nil {
		return Mine{}, err
	}
	m := Mine{CurrentStreak: days.Streak(studied, today), LongestStreak: days.Longest(studied)}
	byDay := map[time.Time]database.UserDay{}
	for _, r := range rows {
		byDay[r.LocalDay] = r
		m.Last.add(r)
	}
	m.Last.finish()
	for d := from; !d.After(today); d = days.Add(d, 1) {
		r := byDay[d]
		m.History = append(m.History, DayPoint{
			Day: d.Format(days.Layout), Reviews: r.Reviews,
			StudyMinutes: int((r.StudyMs + 30_000) / 60_000), Cleared: reviews.Cleared(r),
		})
	}
	if r, ok := byDay[today]; ok {
		m.Today = todayFrom(&r, today)
	} else {
		m.Today = todayFrom(nil, today)
	}
	return m, nil
}

// Period is a leaderboard window.
type Period string

const (
	Week  Period = "week"
	Month Period = "month"
	All   Period = "all"
)

// Metric orders a leaderboard.
type Metric string

const (
	// Consistency (the default) ranks by days cleared: steady beats cramming.
	Consistency Metric = "consistency"
	Reviews     Metric = "reviews"
	Time        Metric = "time"
	StreakM     Metric = "streak"
	Retention   Metric = "retention"
)

// Bounds returns the window's first and last day in the group's calendar.
func Bounds(p Period, today time.Time) (time.Time, time.Time, error) {
	switch p {
	case Week, "":
		return days.WeekStart(today), today, nil
	case Month:
		return days.MonthStart(today), today, nil
	case All:
		return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), today, nil
	}
	return time.Time{}, time.Time{}, apperr.BadRequest("period must be week, month or all")
}

// Entry is one row of a leaderboard.
type Entry struct {
	Rank   int       `json:"rank"`
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"display_name"`
	Emoji  string    `json:"emoji"`
	Totals
	Streak int   `json:"streak"`
	Today  Today `json:"today"`
}

// Board is a group leaderboard.
type Board struct {
	Period  Period  `json:"period"`
	Metric  Metric  `json:"metric"`
	From    string  `json:"from"`
	To      string  `json:"to"`
	Entries []Entry `json:"entries"`
	Group   Totals  `json:"group"` // everyone combined
}

// Leaderboard ranks a group's members over a period. Each member's "today" is
// their own study day; the window follows the group's calendar.
func (s *Service) Leaderboard(ctx context.Context, groupID, viewer uuid.UUID, p Period, m Metric) (Board, error) {
	if m == "" {
		m = Consistency
	}
	if !slices.Contains([]Metric{Consistency, Reviews, Time, StreakM, Retention}, m) {
		return Board{}, apperr.BadRequest("metric must be consistency, reviews, time, streak or retention")
	}
	if p == "" {
		p = Week
	}
	if _, err := s.Groups.Role(ctx, groupID, viewer); err != nil {
		return Board{}, err
	}
	g, err := s.DB.GetGroup(ctx, groupID)
	if err != nil {
		return Board{}, err
	}
	now := s.Now()
	groupToday := days.For(now, g.Timezone, 4)
	from, to, err := Bounds(p, groupToday)
	if err != nil {
		return Board{}, err
	}
	members, err := s.Groups.Members(ctx, groupID)
	if err != nil {
		return Board{}, err
	}
	// One read covers the window, everyone's "today" (which can be a day off the
	// group's) and the streak history.
	histFrom := days.Add(groupToday, -streakLookback)
	if from.Before(histFrom) {
		histFrom = from
	}
	rows, err := s.DB.GroupMemberDays(ctx, database.GroupMemberDaysParams{GroupID: groupID, FromDay: histFrom, ToDay: days.Add(to, 1)})
	if err != nil {
		return Board{}, err
	}
	byUser := map[uuid.UUID][]database.UserDay{}
	for _, r := range rows {
		byUser[r.UserID] = append(byUser[r.UserID], r)
	}

	b := Board{Period: p, Metric: m, From: from.Format(days.Layout), To: to.Format(days.Layout)}
	for _, mem := range members {
		e := Entry{UserID: mem.ID, Name: mem.Name, Emoji: mem.Emoji}
		today := days.For(now, mem.Timezone, int(mem.Rollover))
		var studied []time.Time
		var todayRow *database.UserDay
		// A member a time zone ahead may already be on tomorrow: their today counts.
		upper := to
		if today.After(upper) {
			upper = today
		}
		for i, r := range byUser[mem.ID] {
			if !r.LocalDay.Before(from) && !r.LocalDay.After(upper) {
				e.add(r)
				b.Group.add(r)
			}
			if r.Reviews > 0 {
				studied = append(studied, r.LocalDay)
			}
			if r.LocalDay.Equal(today) {
				todayRow = &byUser[mem.ID][i]
			}
		}
		e.finish()
		e.Streak = days.Streak(studied, today)
		e.Today = todayFrom(todayRow, today)
		b.Entries = append(b.Entries, e)
	}
	b.Group.finish()
	rank(b.Entries, m)
	return b, nil
}

func retentionOf(e Entry) float64 {
	if e.Retention == nil {
		return -1
	}
	return *e.Retention
}

// rank sorts entries by the metric (ties broken by the others, then name) and numbers them.
func rank(es []Entry, m Metric) {
	key := func(e Entry) []float64 {
		switch m {
		case Reviews:
			return []float64{float64(e.Reviews), float64(e.DaysCleared)}
		case Time:
			return []float64{float64(e.StudyMinutes), float64(e.Reviews)}
		case StreakM:
			return []float64{float64(e.Streak), float64(e.DaysCleared)}
		case Retention:
			return []float64{retentionOf(e), float64(e.Reviews)}
		default:
			return []float64{float64(e.DaysCleared), float64(e.DaysStudied), float64(e.Reviews)}
		}
	}
	slices.SortStableFunc(es, func(a, b Entry) int {
		ka, kb := key(a), key(b)
		for i := range ka {
			if c := cmp.Compare(kb[i], ka[i]); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.Name, b.Name)
	})
	for i := range es {
		es[i].Rank = i + 1
		if i > 0 && slices.Equal(key(es[i]), key(es[i-1])) {
			es[i].Rank = es[i-1].Rank // shared place
		}
	}
}
