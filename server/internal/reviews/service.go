// Package reviews ingests answer events uploaded by the phones and keeps the
// per-person daily totals (user_days) that leaderboards and streaks read.
package reviews

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
)

// MaxBatch caps one upload; the app sends its outbox in chunks.
const MaxBatch = 500

// Event is one answer as the app sends it.
type Event struct {
	ID           uuid.UUID `json:"id"`
	ReviewedAt   time.Time `json:"reviewed_at"`
	LocalDay     string    `json:"local_day"`
	NoteGUID     string    `json:"note_guid"`
	CardOrd      int16     `json:"card_ord"`
	DeckID       int64     `json:"deck_id"`
	Rating       int16     `json:"rating"` // 1 again, 2 hard, 3 good, 4 easy
	Kind         string    `json:"kind"`   // new | learning | review | relearning
	DurationMs   int32     `json:"duration_ms"`
	IntervalDays int32     `json:"interval_days"`
}

// DayStatus is the phone's report of what is still due today.
type DayStatus struct {
	LocalDay     string `json:"local_day"`
	RemainingDue int32  `json:"remaining_due"`
}

// Batch is one upload.
type Batch struct {
	Events []Event     `json:"events"`
	Undone []uuid.UUID `json:"undone"`
	Day    *DayStatus  `json:"day"`
}

// Result says what the upload changed.
type Result struct {
	Accepted   int `json:"accepted"`
	Duplicates int `json:"duplicates"`
	Undone     int `json:"undone"`
}

// Change is one day before and after an upload, for hooks.
type Change struct {
	Before, After database.UserDay
}

// CardKey identifies one card of one note.
type CardKey struct {
	NoteGUID string
	Ord      int16
}

// Hook runs inside the upload transaction once the day totals are rebuilt.
type Hook func(ctx context.Context, q *database.Queries, user database.User, changes []Change, cards []CardKey) error

type Service struct {
	Pool  *pgxpool.Pool
	DB    *database.Queries
	Log   *slog.Logger
	Now   func() time.Time
	Hooks []Hook
}

func New(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Log: log, Now: time.Now}
}

// dbEvent is the JSON shape InsertReviewEvents expands with jsonb_to_recordset.
type dbEvent struct {
	ClientID     uuid.UUID `json:"client_id"`
	ReviewedAt   time.Time `json:"reviewed_at"`
	LocalDay     string    `json:"local_day"`
	NoteGUID     string    `json:"note_guid"`
	CardOrd      int16     `json:"card_ord"`
	DeckID       int64     `json:"deck_id"`
	Rating       int16     `json:"rating"`
	Kind         string    `json:"kind"`
	DurationMs   int32     `json:"duration_ms"`
	IntervalDays int32     `json:"interval_days"`
}

var kinds = []string{"new", "learning", "review", "relearning"}

func (s *Service) validate(e *Event, now time.Time) error {
	if e.ID == uuid.Nil {
		return apperr.BadRequest("every event needs an id")
	}
	day, err := days.Parse(e.LocalDay)
	if err != nil {
		return apperr.BadRequest("event %s: local_day must be YYYY-MM-DD", e.ID)
	}
	if e.ReviewedAt.IsZero() || e.ReviewedAt.After(now.Add(10*time.Minute)) {
		return apperr.BadRequest("event %s: reviewed_at is missing or in the future", e.ID)
	}
	// The study day must be within a day and a half of the instant (any time zone + rollover).
	utcDay := time.Date(e.ReviewedAt.UTC().Year(), e.ReviewedAt.UTC().Month(), e.ReviewedAt.UTC().Day(), 0, 0, 0, 0, time.UTC)
	if diff := day.Sub(utcDay); diff < -48*time.Hour || diff > 48*time.Hour {
		return apperr.BadRequest("event %s: local_day doesn't match reviewed_at", e.ID)
	}
	e.NoteGUID = strings.TrimSpace(e.NoteGUID)
	if e.NoteGUID == "" || len(e.NoteGUID) > 64 {
		return apperr.BadRequest("event %s: note_guid is required", e.ID)
	}
	if e.Rating < 1 || e.Rating > 4 {
		return apperr.BadRequest("event %s: rating must be 1-4", e.ID)
	}
	if !slices.Contains(kinds, e.Kind) {
		return apperr.BadRequest("event %s: kind must be new, learning, review or relearning", e.ID)
	}
	if e.CardOrd < 0 || e.IntervalDays < 0 {
		return apperr.BadRequest("event %s: negative card_ord or interval", e.ID)
	}
	// A card left open for an hour is a coffee break, not study time.
	e.DurationMs = min(max(e.DurationMs, 0), 60_000*5)
	return nil
}

// Ingest stores a batch: new events, undos and today's remaining-due count.
// Re-sending a batch is safe.
func (s *Service) Ingest(ctx context.Context, user database.User, b Batch) (Result, error) {
	if len(b.Events)+len(b.Undone) > MaxBatch {
		return Result{}, apperr.BadRequest("at most %d events per upload", MaxBatch)
	}
	now := s.Now()
	rows := make([]dbEvent, 0, len(b.Events))
	for i := range b.Events {
		e := &b.Events[i]
		if err := s.validate(e, now); err != nil {
			return Result{}, err
		}
		rows = append(rows, dbEvent{
			ClientID: e.ID, ReviewedAt: e.ReviewedAt, LocalDay: e.LocalDay, NoteGUID: e.NoteGUID,
			CardOrd: e.CardOrd, DeckID: e.DeckID, Rating: e.Rating, Kind: e.Kind,
			DurationMs: e.DurationMs, IntervalDays: e.IntervalDays,
		})
	}
	var status time.Time
	if b.Day != nil {
		var err error
		if status, err = days.Parse(b.Day.LocalDay); err != nil {
			return Result{}, apperr.BadRequest("day.local_day must be YYYY-MM-DD")
		}
		if b.Day.RemainingDue < 0 {
			return Result{}, apperr.BadRequest("day.remaining_due can't be negative")
		}
	}

	var res Result
	err := dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		touched := map[time.Time]bool{}
		cards := map[CardKey]bool{}
		if len(rows) > 0 {
			payload, err := json.Marshal(rows)
			if err != nil {
				return err
			}
			ins, err := q.InsertReviewEvents(ctx, database.InsertReviewEventsParams{UserID: user.ID, Events: payload})
			if err != nil {
				return err
			}
			res.Accepted, res.Duplicates = len(ins), len(rows)-len(ins)
			for _, r := range ins {
				touched[r.LocalDay] = true
				cards[CardKey{r.NoteGuid, r.CardOrd}] = true
			}
		}
		if len(b.Undone) > 0 {
			del, err := q.DeleteReviewEvents(ctx, database.DeleteReviewEventsParams{UserID: user.ID, ClientIds: b.Undone})
			if err != nil {
				return err
			}
			res.Undone = len(del)
			for _, r := range del {
				touched[r.LocalDay] = true
				cards[CardKey{r.NoteGuid, r.CardOrd}] = true
			}
		}
		if b.Day != nil {
			touched[status] = true
		}
		if len(touched) == 0 {
			return nil
		}
		dayList := make([]time.Time, 0, len(touched))
		for d := range touched {
			dayList = append(dayList, d)
		}
		before, err := q.GetUserDays(ctx, database.GetUserDaysParams{UserID: user.ID, Days: dayList})
		if err != nil {
			return err
		}
		if err := q.RefreshUserDays(ctx, database.RefreshUserDaysParams{UserID: user.ID, Days: dayList}); err != nil {
			return err
		}
		if b.Day != nil {
			rd := b.Day.RemainingDue
			if err := q.SetRemainingDue(ctx, database.SetRemainingDueParams{UserID: user.ID, LocalDay: status, RemainingDue: &rd}); err != nil {
				return err
			}
		}
		after, err := q.GetUserDays(ctx, database.GetUserDaysParams{UserID: user.ID, Days: dayList})
		if err != nil {
			return err
		}
		changes := pairDays(user.ID, before, after)
		keys := make([]CardKey, 0, len(cards))
		for k := range cards {
			keys = append(keys, k)
		}
		for _, h := range s.Hooks {
			if err := h(ctx, q, user, changes, keys); err != nil {
				return err
			}
		}
		return nil
	})
	return res, err
}

func pairDays(user uuid.UUID, before, after []database.UserDay) []Change {
	prev := map[time.Time]database.UserDay{}
	for _, d := range before {
		prev[d.LocalDay] = d
	}
	out := make([]Change, 0, len(after))
	for _, d := range after {
		b, ok := prev[d.LocalDay]
		if !ok {
			b = database.UserDay{UserID: user, LocalDay: d.LocalDay}
		}
		out = append(out, Change{Before: b, After: d})
	}
	return out
}

// Cleared reports whether a day counts as "cleared": the phone said nothing
// is left due, and the person actually studied that day. (A day with nothing
// due and no reviews doesn't count, so the metric can't be farmed by idling.)
func Cleared(d database.UserDay) bool {
	return d.RemainingDue != nil && *d.RemainingDue == 0 && d.Reviews > 0
}
