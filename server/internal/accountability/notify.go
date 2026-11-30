// Package accountability keeps groups honest and encouraging: the activity
// feed, nudges and cheers, the group streak and weekly goal, evening
// reminders, Sunday recaps, and the push outbox that delivers all of it.
package accountability

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/push"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

// Sender delivers one push (push.Client in production).
type Sender interface {
	Send(ctx context.Context, deviceToken string, sandbox bool, a push.Alert) error
}

type Service struct {
	Pool   *pgxpool.Pool
	DB     *database.Queries
	Groups *groups.Service
	Stats  *stats.Service
	Decks  *decks.Service
	Push   Sender // nil: notifications are marked skipped
	Log    *slog.Logger
	Now    func() time.Time
}

func New(pool *pgxpool.Pool, grp *groups.Service, st *stats.Service, dk *decks.Service, sender Sender, log *slog.Logger) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Groups: grp, Stats: st, Decks: dk, Push: sender, Log: log, Now: time.Now}
}

// Kind of notification; decides which preference gates it and what happens in quiet hours.
type Kind string

const (
	KindReminder Kind = "reminder" // dropped in quiet hours (stale by morning)
	KindNudge    Kind = "nudge"    // held until quiet hours end
	KindCheer    Kind = "cheer"    // held
	KindGroup    Kind = "group"    // friends' milestones, goal reached: dropped in quiet hours
	KindRecap    Kind = "recap"    // held
	// Phase 5: a memory trick on a word you're stuck on, or a help request you could answer.
	KindTip Kind = "tip" // held
	// Moderation alerts to group owners: never gated, held in quiet hours.
	KindModeration Kind = "moderation"
)

func allowed(u database.User, k Kind) bool {
	switch k {
	case KindReminder:
		return u.RemindersEnabled
	case KindNudge:
		return u.NotifyNudges
	case KindCheer:
		return u.NotifyCheers
	case KindGroup:
		return u.NotifyGroup
	case KindRecap:
		return u.NotifyRecap
	case KindTip:
		return u.NotifyTips
	}
	return true
}

func holdInQuiet(k Kind) bool {
	return k == KindNudge || k == KindCheer || k == KindRecap || k == KindTip || k == KindModeration
}

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.UTC
}

// quietUntil returns when the person's quiet hours end if now is inside them.
func quietUntil(u database.User, now time.Time) (time.Time, bool) {
	start, end := int(u.QuietStartMinute), int(u.QuietEndMinute)
	if start == end {
		return time.Time{}, false // no quiet hours
	}
	l := now.In(location(u.Timezone))
	m := l.Hour()*60 + l.Minute()
	in := (start < end && m >= start && m < end) || (start > end && (m >= start || m < end))
	if !in {
		return time.Time{}, false
	}
	endToday := time.Date(l.Year(), l.Month(), l.Day(), end/60, end%60, 0, 0, l.Location())
	if !endToday.After(l) {
		endToday = endToday.AddDate(0, 0, 1)
	}
	return endToday, true
}

// Note is one notification to queue.
type Note struct {
	Kind   Kind
	Title  string
	Body   string
	Data   map[string]any
	Dedupe string // empty = no dedupe
}

// Notify queues a push for u, honoring their preferences and quiet hours.
// q may be inside a transaction. Returns whether anything was queued.
func (s *Service) Notify(ctx context.Context, q *database.Queries, u database.User, n Note) (bool, error) {
	if !allowed(u, n.Kind) {
		return false, nil
	}
	now := s.Now()
	sendAfter := now
	if until, quiet := quietUntil(u, now); quiet {
		if !holdInQuiet(n.Kind) {
			return false, nil
		}
		sendAfter = until
	}
	data := n.Data
	if data == nil {
		data = map[string]any{}
	}
	data["kind"] = string(n.Kind)
	raw, err := json.Marshal(data)
	if err != nil {
		return false, err
	}
	var key *string
	if n.Dedupe != "" {
		key = &n.Dedupe
	}
	_, err = q.EnqueueNotification(ctx, database.EnqueueNotificationParams{
		UserID: u.ID, Kind: string(n.Kind), Title: n.Title, Body: n.Body, Data: raw, DedupeKey: key, SendAfter: sendAfter,
	})
	if dbx.IsNoRows(err) {
		return false, nil // already queued once under this key
	}
	return err == nil, err
}

// maxAttempts before a push is given up on.
const maxAttempts = 5

// DeliverDue sends pushes whose time has come. Safe to run from several workers.
func (s *Service) DeliverDue(ctx context.Context) (int, error) {
	sent := 0
	err := dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		due, err := q.ClaimDueNotifications(ctx, 100)
		if err != nil {
			return err
		}
		for _, n := range due {
			status, errMsg := s.deliver(ctx, q, n)
			if status == "retry" {
				if n.Attempts+1 >= maxAttempts {
					status = "failed"
				} else {
					backoff := time.Duration(1<<n.Attempts) * time.Minute
					if err := q.RetryNotification(ctx, database.RetryNotificationParams{ID: n.ID, LastError: &errMsg, SendAfter: s.Now().Add(backoff)}); err != nil {
						return err
					}
					continue
				}
			}
			var e *string
			if errMsg != "" {
				e = &errMsg
			}
			if err := q.FinishNotification(ctx, database.FinishNotificationParams{ID: n.ID, Status: status, LastError: e}); err != nil {
				return err
			}
			if status == "sent" {
				sent++
			}
		}
		return nil
	})
	return sent, err
}

func (s *Service) deliver(ctx context.Context, q *database.Queries, n database.Notification) (status, errMsg string) {
	if s.Push == nil {
		return "skipped", "push not configured"
	}
	devices, err := q.ListUserDevices(ctx, n.UserID)
	if err != nil {
		return "retry", err.Error()
	}
	if len(devices) == 0 {
		return "skipped", "no devices"
	}
	var data map[string]any
	_ = json.Unmarshal(n.Data, &data)
	thread, _ := data["group_id"].(string)
	alert := push.Alert{Title: n.Title, Body: n.Body, ThreadID: thread, Data: data}
	ok, retryable, lastErr := false, false, ""
	for _, d := range devices {
		err := s.Push.Send(ctx, d.Token, d.Environment == "sandbox", alert)
		switch {
		case err == nil:
			ok = true
		case errors.Is(err, push.ErrUnregistered):
			if derr := q.DeleteDeviceToken(ctx, d.Token); derr != nil {
				s.Log.Warn("delete dead device", "err", derr)
			}
			lastErr = err.Error()
		default:
			retryable, lastErr = true, err.Error()
		}
	}
	switch {
	case ok:
		return "sent", ""
	case retryable:
		return "retry", lastErr
	default:
		return "skipped", lastErr // every token was dead
	}
}

// RegisterDevice stores an APNs token for the user.
func (s *Service) RegisterDevice(ctx context.Context, userID uuid.UUID, token, env string) error {
	if env == "" {
		env = "production"
	}
	if env != "sandbox" && env != "production" {
		return badRequest("environment must be sandbox or production")
	}
	if len(token) < 32 || len(token) > 200 {
		return badRequest("that doesn't look like an APNs device token")
	}
	return s.DB.UpsertDevice(ctx, database.UpsertDeviceParams{UserID: userID, Token: token, Environment: env})
}

// UnregisterDevice forgets a token (sign-out on that phone).
func (s *Service) UnregisterDevice(ctx context.Context, userID uuid.UUID, token string) error {
	return s.DB.DeleteUserDevice(ctx, database.DeleteUserDeviceParams{UserID: userID, Token: token})
}
