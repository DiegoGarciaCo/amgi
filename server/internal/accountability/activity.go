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
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
)

// StreakMilestones are the streak lengths worth telling the group about.
var StreakMilestones = []int{3, 7, 14, 30, 50, 100, 150, 200, 365, 500, 1000}

// CheerEmojis are the reactions a cheer can carry.
var CheerEmojis = []string{"🔥", "👏", "💪", "🎉", "⭐", "❤️"}

// maxCheersPerDay per sender → recipient.
const maxCheersPerDay = 5

func jsonOf(v map[string]any) json.RawMessage {
	if v == nil {
		return json.RawMessage(`{}`)
	}
	b, _ := json.Marshal(v)
	return b
}

// activity records a feed item; a duplicate dedupe key is quietly ignored.
func activity(ctx context.Context, q *database.Queries, groupID uuid.UUID, actor, target *uuid.UUID, kind string, data map[string]any, dedupe string) (bool, error) {
	var key *string
	if dedupe != "" {
		key = &dedupe
	}
	_, err := q.InsertActivity(ctx, database.InsertActivityParams{
		GroupID: groupID, ActorID: actor, TargetID: target, Kind: kind, Data: jsonOf(data), DedupeKey: key,
	})
	if dbx.IsNoRows(err) {
		return false, nil
	}
	return err == nil, err
}

// OnJoin and OnLeave plug into groups.Service.
func (s *Service) OnJoin(ctx context.Context, q *database.Queries, groupID, userID uuid.UUID) error {
	_, err := activity(ctx, q, groupID, &userID, nil, "joined", nil, "")
	return err
}

func (s *Service) OnLeave(ctx context.Context, q *database.Queries, groupID, userID uuid.UUID) error {
	if _, err := q.GetGroup(ctx, groupID); dbx.IsNoRows(err) {
		return nil // the group itself went away
	}
	_, err := activity(ctx, q, groupID, &userID, nil, "left", nil, "")
	return err
}

// OnDeckCreated plugs into decks.Service.
func (s *Service) OnDeckCreated(ctx context.Context, d database.GroupDeck, by uuid.UUID) {
	if _, err := activity(ctx, s.DB, d.GroupID, &by, nil, "deck_added", map[string]any{"deck_id": d.ID, "name": d.Name}, ""); err != nil {
		s.Log.Warn("deck activity", "err", err)
	}
}

// OnDeckUpdated plugs into decks.Service: a new package version → feed + push
// to everyone else in the group who has the deck (or anyone, if nobody installed yet).
func (s *Service) OnDeckUpdated(ctx context.Context, d database.GroupDeck, by uuid.UUID) {
	if d.Version <= 1 {
		return // the first upload is "deck added", already in the feed
	}
	err := func() error {
		key := fmt.Sprintf("deck_updated:%s:%d", d.ID, d.Version)
		added, err := activity(ctx, s.DB, d.GroupID, &by, nil, "deck_updated",
			map[string]any{"deck_id": d.ID, "name": d.Name, "version": d.Version}, key)
		if err != nil || !added {
			return err
		}
		g, err := s.DB.GetGroup(ctx, d.GroupID)
		if err != nil {
			return err
		}
		return s.notifyGroup(ctx, s.DB, g, by, Note{
			Kind:  KindGroup,
			Title: "📦 " + d.Name + " was updated",
			Body:  "Open Groups to get the fixes. Your progress is kept.",
			Data:  map[string]any{"group_id": g.ID.String(), "deck_id": d.ID.String()},
		}, key)
	}()
	if err != nil {
		s.Log.Warn("deck updated activity", "deck", d.ID, "err", err)
	}
}

// ReviewHook (a reviews.Hook) turns uploads into feed items and group pushes:
// clearing today's cards, streak milestones, and the weekly goal being reached.
func (s *Service) ReviewHook(ctx context.Context, q *database.Queries, user database.User, changes []reviews.Change, _ []reviews.CardKey) error {
	now := s.Now()
	today := days.For(now, user.Timezone, int(user.DayRolloverHour))
	var newlyCleared, newlyStudied bool
	delta := 0
	for _, c := range changes {
		delta += int(c.After.Reviews - c.Before.Reviews)
		if !c.After.LocalDay.Equal(today) {
			continue
		}
		newlyCleared = newlyCleared || (!reviews.Cleared(c.Before) && reviews.Cleared(c.After))
		newlyStudied = newlyStudied || (c.Before.Reviews == 0 && c.After.Reviews > 0)
	}
	if !newlyCleared && !newlyStudied && delta <= 0 {
		return nil
	}
	groupIDs, err := q.UserGroupIDs(ctx, user.ID)
	if err != nil || len(groupIDs) == 0 {
		return err
	}
	streak := 0
	if newlyStudied {
		studied, err := q.UserStudiedDays(ctx, database.UserStudiedDaysParams{UserID: user.ID, Since: days.Add(today, -1100)})
		if err != nil {
			return err
		}
		if n := days.Streak(studied, today); slices.Contains(StreakMilestones, n) {
			streak = n
		}
	}
	dayKey := today.Format(days.Layout)
	for _, gid := range groupIDs {
		g, err := q.GetGroup(ctx, gid)
		if err != nil {
			return err
		}
		if newlyCleared {
			if _, err := activity(ctx, q, gid, &user.ID, nil, "cleared", map[string]any{"day": dayKey},
				fmt.Sprintf("cleared:%s:%s:%s", user.ID, dayKey, gid)); err != nil {
				return err
			}
		}
		if streak > 0 {
			added, err := activity(ctx, q, gid, &user.ID, nil, "streak", map[string]any{"days": streak},
				fmt.Sprintf("streak:%s:%d:%s:%s", user.ID, streak, dayKey, gid))
			if err != nil {
				return err
			}
			if added {
				if err := s.notifyGroup(ctx, q, g, user.ID, Note{
					Kind:  KindGroup,
					Title: fmt.Sprintf("🔥 %s hit a %d-day streak", user.DisplayName, streak),
					Body:  fmt.Sprintf("Send a cheer in %s.", g.Name),
					Data:  map[string]any{"group_id": g.ID.String(), "user_id": user.ID.String()},
				}, fmt.Sprintf("streak:%s:%d:%s", user.ID, streak, dayKey)); err != nil {
					return err
				}
			}
		}
		if delta > 0 && g.WeeklyGoalReviews != nil {
			if err := s.checkGoal(ctx, q, g, changes, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkGoal records (once a week) the moment the group's weekly goal is crossed.
func (s *Service) checkGoal(ctx context.Context, q *database.Queries, g database.Group, changes []reviews.Change, now time.Time) error {
	goal := int(*g.WeeklyGoalReviews)
	gToday := days.For(now, g.Timezone, 4)
	from := days.WeekStart(gToday)
	to := days.Add(from, 6)
	done, err := q.GroupReviewsBetween(ctx, database.GroupReviewsBetweenParams{GroupID: g.ID, FromDay: from, ToDay: to})
	if err != nil {
		return err
	}
	inWindow := 0
	for _, c := range changes {
		if !c.After.LocalDay.Before(from) && !c.After.LocalDay.After(to) {
			inWindow += int(c.After.Reviews - c.Before.Reviews)
		}
	}
	before := int(done) - inWindow
	if !(before < goal && int(done) >= goal) {
		return nil
	}
	week := from.Format(days.Layout)
	added, err := activity(ctx, q, g.ID, nil, nil, "goal_reached", map[string]any{"goal": goal, "week_start": week},
		fmt.Sprintf("goal:%s:%s", g.ID, week))
	if err != nil || !added {
		return err
	}
	return s.notifyGroup(ctx, q, g, uuid.Nil, Note{
		Kind:  KindGroup,
		Title: fmt.Sprintf("🎯 %s hit this week's goal", g.Name),
		Body:  fmt.Sprintf("%d reviews together. Nice work, everyone.", goal),
		Data:  map[string]any{"group_id": g.ID.String()},
	}, fmt.Sprintf("goal:%s:%s", g.ID, week))
}

// notifyGroup pushes n to every member except skip. dedupe is suffixed per member.
func (s *Service) notifyGroup(ctx context.Context, q *database.Queries, g database.Group, skip uuid.UUID, n Note, dedupe string) error {
	members, err := q.GroupMembersFull(ctx, g.ID)
	if err != nil {
		return err
	}
	for _, m := range members {
		if m.ID == skip {
			continue
		}
		n.Dedupe = dedupe + ":" + m.ID.String()
		if _, err := s.Notify(ctx, q, userOf(m), n); err != nil {
			return err
		}
	}
	return nil
}

func userOf(m database.GroupMembersFullRow) database.User {
	return database.User{
		ID: m.ID, DisplayName: m.DisplayName, Emoji: m.Emoji, Timezone: m.Timezone,
		DayRolloverHour: m.DayRolloverHour, RemindersEnabled: m.RemindersEnabled, ReminderMinute: m.ReminderMinute,
		QuietStartMinute: m.QuietStartMinute, QuietEndMinute: m.QuietEndMinute, NotifyNudges: m.NotifyNudges,
		NotifyCheers: m.NotifyCheers, NotifyGroup: m.NotifyGroup, NotifyRecap: m.NotifyRecap,
		ShareStruggles: m.ShareStruggles, NotifyTips: m.NotifyTips,
	}
}

// pair checks both people are in the group and returns the target.
func (s *Service) pair(ctx context.Context, groupID uuid.UUID, from database.User, to uuid.UUID) (database.Group, database.User, error) {
	if from.ID == to {
		return database.Group{}, database.User{}, apperr.BadRequest("that's you")
	}
	if _, err := s.Groups.Role(ctx, groupID, from.ID); err != nil {
		return database.Group{}, database.User{}, err
	}
	if _, err := s.Groups.Role(ctx, groupID, to); err != nil {
		return database.Group{}, database.User{}, apperr.NotFound("that person isn't in this group")
	}
	// Blocked either way: say nothing about who blocked whom.
	for _, pr := range [][2]uuid.UUID{{to, from.ID}, {from.ID, to}} {
		blocked, err := s.DB.IsBlocked(ctx, database.IsBlockedParams{BlockerID: pr[0], BlockedID: pr[1]})
		if err != nil {
			return database.Group{}, database.User{}, err
		}
		if blocked {
			return database.Group{}, database.User{}, apperr.Forbidden("you can't send that to this person")
		}
	}
	g, err := s.DB.GetGroup(ctx, groupID)
	if err != nil {
		return g, database.User{}, err
	}
	target, err := s.DB.GetUser(ctx, to)
	return g, target, err
}

// Nudge pokes a groupmate who hasn't studied yet today. Once per pair per day.
func (s *Service) Nudge(ctx context.Context, groupID uuid.UUID, from database.User, to uuid.UUID) error {
	g, target, err := s.pair(ctx, groupID, from, to)
	if err != nil {
		return err
	}
	today := days.For(s.Now(), target.Timezone, int(target.DayRolloverHour))
	rows, err := s.DB.GetUserDays(ctx, database.GetUserDaysParams{UserID: target.ID, Days: []time.Time{today}})
	if err != nil {
		return err
	}
	if len(rows) > 0 && rows[0].Reviews > 0 {
		return apperr.Conflict("%s already studied today 🎉 send a cheer instead", target.DisplayName)
	}
	key := fmt.Sprintf("nudge:%s:%s:%s", from.ID, target.ID, today.Format(days.Layout))
	return dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		added, err := activity(ctx, q, g.ID, &from.ID, &target.ID, "nudge", nil, key)
		if err != nil {
			return err
		}
		if !added {
			return apperr.TooMany("you already nudged %s today", target.DisplayName)
		}
		_, err = s.Notify(ctx, q, target, Note{
			Kind:   KindNudge,
			Title:  fmt.Sprintf("👀 %s nudged you", from.DisplayName),
			Body:   fmt.Sprintf("%s hasn't seen your reviews today. A few minutes is all it takes.", g.Name),
			Data:   map[string]any{"group_id": g.ID.String(), "from": from.ID.String()},
			Dedupe: key,
		})
		return err
	})
}

// Cheer sends a groupmate an emoji reaction.
func (s *Service) Cheer(ctx context.Context, groupID uuid.UUID, from database.User, to uuid.UUID, emoji string) error {
	if !slices.Contains(CheerEmojis, emoji) {
		return apperr.BadRequest("emoji must be one of %v", CheerEmojis)
	}
	g, target, err := s.pair(ctx, groupID, from, to)
	if err != nil {
		return err
	}
	return dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		n, err := q.CountPairActivity(ctx, database.CountPairActivityParams{
			ActorID: &from.ID, TargetID: &target.ID, Kind: "cheer", Since: s.Now().Add(-24 * time.Hour),
		})
		if err != nil {
			return err
		}
		if n >= maxCheersPerDay {
			return apperr.TooMany("that's plenty of cheers for %s today", target.DisplayName)
		}
		if _, err := activity(ctx, q, g.ID, &from.ID, &target.ID, "cheer", map[string]any{"emoji": emoji}, ""); err != nil {
			return err
		}
		_, err = s.Notify(ctx, q, target, Note{
			Kind:  KindCheer,
			Title: fmt.Sprintf("%s %s cheered you on", emoji, from.DisplayName),
			Body:  "in " + g.Name,
			Data:  map[string]any{"group_id": g.ID.String(), "from": from.ID.String()},
		})
		return err
	})
}

// FeedItem is one line of the group feed.
type FeedItem struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Data      json.RawMessage `json:"data"`
	CreatedAt time.Time       `json:"created_at"`
	Actor     *Who            `json:"actor"`
	Target    *Who            `json:"target"`
}

// Who is a person in the feed.
type Who struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"display_name"`
	Emoji string    `json:"emoji"`
}

func who(id *uuid.UUID, name, emoji *string) *Who {
	if id == nil || name == nil {
		return nil
	}
	w := &Who{ID: *id, Name: *name}
	if emoji != nil {
		w.Emoji = *emoji
	}
	return w
}

// Feed pages through a group's activity, newest first (before = last id seen, 0 = start).
func (s *Service) Feed(ctx context.Context, groupID, viewer uuid.UUID, before int64, limit int) ([]FeedItem, error) {
	if _, err := s.Groups.Role(ctx, groupID, viewer); err != nil {
		return nil, err
	}
	if before <= 0 {
		before = 1 << 62
	}
	limit = min(max(limit, 1), 100)
	rows, err := s.DB.GroupFeed(ctx, database.GroupFeedParams{GroupID: groupID, BeforeID: before, MaxRows: int32(limit), ViewerID: viewer})
	if err != nil {
		return nil, err
	}
	out := make([]FeedItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, FeedItem{
			ID: r.ID, Kind: r.Kind, Data: r.Data, CreatedAt: r.CreatedAt,
			Actor: who(r.ActorID, r.ActorName, r.ActorEmoji), Target: who(r.TargetID, r.TargetName, r.TargetEmoji),
		})
	}
	return out, nil
}
