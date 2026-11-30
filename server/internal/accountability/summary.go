package accountability

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
)

// MemberToday is one member's status on their own current study day.
type MemberToday struct {
	UserID       uuid.UUID `json:"user_id"`
	Name         string    `json:"display_name"`
	Emoji        string    `json:"emoji"`
	Studied      bool      `json:"studied"`
	Cleared      bool      `json:"cleared"`
	Reviews      int32     `json:"reviews"`
	RemainingDue *int32    `json:"remaining_due"`
	Streak       int       `json:"streak"`
}

// Goal is the group's weekly goal progress.
type Goal struct {
	Target    *int   `json:"target"` // nil = no goal set
	Done      int    `json:"done"`
	WeekStart string `json:"week_start"`
	WeekEnd   string `json:"week_end"`
}

// Summary is the group home screen: who's done today, the group streak, the goal.
type Summary struct {
	GroupStreak int           `json:"group_streak"` // days in a row everyone studied
	StudiedNow  int           `json:"studied_today"`
	Members     []MemberToday `json:"members"`
	Goal        Goal          `json:"goal"`
}

type memberInfo struct {
	id     uuid.UUID
	joined time.Time // study day they joined, in the group's calendar
}

// groupStreak counts days in a row every member (who had joined by then)
// studied, ending today — or yesterday while today is still in progress.
func groupStreak(members []memberInfo, studied map[uuid.UUID]map[time.Time]bool, today time.Time) int {
	n := 0
	for d, i := today, 0; i < 1000; d, i = days.Add(d, -1), i+1 {
		need := 0
		all := true
		for _, m := range members {
			if m.joined.After(d) {
				continue
			}
			need++
			if !studied[m.id][d] {
				all = false
			}
		}
		if need == 0 {
			break
		}
		if !all {
			if d.Equal(today) {
				continue // today isn't over yet
			}
			break
		}
		n++
	}
	return n
}

// Summary builds the group's accountability snapshot.
func (s *Service) Summary(ctx context.Context, groupID, viewer uuid.UUID) (Summary, error) {
	if _, err := s.Groups.Role(ctx, groupID, viewer); err != nil {
		return Summary{}, err
	}
	g, err := s.DB.GetGroup(ctx, groupID)
	if err != nil {
		return Summary{}, err
	}
	members, err := s.DB.GroupMembersFull(ctx, groupID)
	if err != nil {
		return Summary{}, err
	}
	now := s.Now()
	gToday := days.For(now, g.Timezone, 4)
	rows, err := s.DB.GroupMemberDays(ctx, database.GroupMemberDaysParams{GroupID: groupID, FromDay: days.Add(gToday, -1000), ToDay: days.Add(gToday, 1)})
	if err != nil {
		return Summary{}, err
	}
	studied := map[uuid.UUID]map[time.Time]bool{}
	byUserDay := map[uuid.UUID]map[time.Time]database.UserDay{}
	for _, r := range rows {
		if byUserDay[r.UserID] == nil {
			byUserDay[r.UserID] = map[time.Time]database.UserDay{}
			studied[r.UserID] = map[time.Time]bool{}
		}
		byUserDay[r.UserID][r.LocalDay] = r
		if r.Reviews > 0 {
			studied[r.UserID][r.LocalDay] = true
		}
	}
	var out Summary
	infos := make([]memberInfo, 0, len(members))
	for _, m := range members {
		infos = append(infos, memberInfo{id: m.ID, joined: days.For(m.JoinedAt, g.Timezone, 4)})
		today := days.For(now, m.Timezone, int(m.DayRolloverHour))
		d := byUserDay[m.ID][today]
		var list []time.Time
		for day := range studied[m.ID] {
			list = append(list, day)
		}
		mt := MemberToday{
			UserID: m.ID, Name: m.DisplayName, Emoji: m.Emoji, Studied: d.Reviews > 0, Cleared: reviews.Cleared(d),
			Reviews: d.Reviews, RemainingDue: d.RemainingDue, Streak: days.Streak(list, today),
		}
		if mt.Studied {
			out.StudiedNow++
		}
		out.Members = append(out.Members, mt)
	}
	// Not-yet-studied first: that's who needs a nudge.
	slices.SortStableFunc(out.Members, func(a, b MemberToday) int {
		if a.Studied != b.Studied {
			if !a.Studied {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	out.GroupStreak = groupStreak(infos, studied, gToday)

	from := days.WeekStart(gToday)
	to := days.Add(from, 6)
	done, err := s.DB.GroupReviewsBetween(ctx, database.GroupReviewsBetweenParams{GroupID: groupID, FromDay: from, ToDay: to})
	if err != nil {
		return Summary{}, err
	}
	out.Goal = Goal{Done: int(done), WeekStart: from.Format(days.Layout), WeekEnd: to.Format(days.Layout)}
	if g.WeeklyGoalReviews != nil {
		t := int(*g.WeeklyGoalReviews)
		out.Goal.Target = &t
	}
	return out, nil
}

// SetGoal sets (or with nil, clears) the weekly review goal. Owner only.
func (s *Service) SetGoal(ctx context.Context, groupID, userID uuid.UUID, goal *int) error {
	if err := s.Groups.RequireOwner(ctx, groupID, userID); err != nil {
		return err
	}
	var v *int32
	if goal != nil {
		if *goal < 1 || *goal > 1_000_000 {
			return apperr.BadRequest("weekly goal must be between 1 and 1,000,000 reviews")
		}
		x := int32(*goal)
		v = &x
	}
	_, err := s.DB.SetGroupGoal(ctx, database.SetGroupGoalParams{ID: groupID, Goal: v})
	return err
}

// RunReminders queues the evening "you haven't studied yet" push for everyone
// whose reminder time has passed. Run it every few minutes; dedupe keeps it to
// one per person per day.
func (s *Service) RunReminders(ctx context.Context) (int, error) {
	users, err := s.DB.ReminderCandidates(ctx)
	if err != nil {
		return 0, err
	}
	now := s.Now()
	queued := 0
	for _, u := range users {
		l := now.In(location(u.Timezone))
		if l.Hour()*60+l.Minute() < int(u.ReminderMinute) {
			continue
		}
		today := days.For(now, u.Timezone, int(u.DayRolloverHour))
		// Before rollover (say 1am) "today" is still yesterday: don't nag about a day that's nearly gone.
		if !days.For(now, u.Timezone, 0).Equal(today) {
			continue
		}
		rows, err := s.DB.GetUserDays(ctx, database.GetUserDaysParams{UserID: u.ID, Days: []time.Time{today}})
		if err != nil {
			return queued, err
		}
		if len(rows) > 0 && rows[0].Reviews > 0 {
			continue
		}
		body, err := s.reminderBody(ctx, u, today)
		if err != nil {
			return queued, err
		}
		ok, err := s.Notify(ctx, s.DB, u, Note{
			Kind: KindReminder, Title: "Time for today's reviews", Body: body,
			Data: map[string]any{}, Dedupe: fmt.Sprintf("reminder:%s:%s", u.ID, today.Format(days.Layout)),
		})
		if err != nil {
			return queued, err
		}
		if ok {
			queued++
		}
	}
	return queued, nil
}

// reminderBody names groupmates who already studied and the streak at stake.
func (s *Service) reminderBody(ctx context.Context, u database.User, today time.Time) (string, error) {
	groupIDs, err := s.DB.UserGroupIDs(ctx, u.ID)
	if err != nil {
		return "", err
	}
	now := s.Now()
	seen := map[uuid.UUID]bool{u.ID: true}
	var names []string
	for _, gid := range groupIDs {
		members, err := s.DB.GroupMembersFull(ctx, gid)
		if err != nil {
			return "", err
		}
		rows, err := s.DB.GroupMemberDays(ctx, database.GroupMemberDaysParams{GroupID: gid, FromDay: days.Add(today, -1), ToDay: days.Add(today, 1)})
		if err != nil {
			return "", err
		}
		for _, m := range members {
			if seen[m.ID] {
				continue
			}
			mt := days.For(now, m.Timezone, int(m.DayRolloverHour))
			for _, r := range rows {
				if r.UserID == m.ID && r.LocalDay.Equal(mt) && r.Reviews > 0 {
					seen[m.ID] = true
					names = append(names, m.DisplayName)
				}
			}
		}
	}
	studied, err := s.DB.UserStudiedDays(ctx, database.UserStudiedDaysParams{UserID: u.ID, Since: days.Add(today, -1100)})
	if err != nil {
		return "", err
	}
	streak := days.Streak(studied, today)
	var parts []string
	switch len(names) {
	case 0:
	case 1:
		parts = append(parts, names[0]+" already studied today.")
	case 2:
		parts = append(parts, names[0]+" and "+names[1]+" already studied today.")
	default:
		parts = append(parts, fmt.Sprintf("%s, %s and %d more already studied today.", names[0], names[1], len(names)-2))
	}
	if streak >= 2 {
		parts = append(parts, fmt.Sprintf("Keep your %d-day streak going!", streak))
	} else {
		parts = append(parts, "A few minutes is all it takes.")
	}
	return strings.Join(parts, " "), nil
}
