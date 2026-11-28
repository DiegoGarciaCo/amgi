package decks

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
)

// PaceWindowDays is how far back the pace check looks for new cards.
const PaceWindowDays = 14

// maxProjectionDays: beyond this, "at this pace" has no useful date.
const maxProjectionDays = 5 * 365

// Pace answers "at this rate, when will I have seen the whole deck?"
type Pace struct {
	NewPerDay       float64  `json:"new_per_day"`      // new cards a day over the last 14 days
	Remaining       int32    `json:"remaining"`        // cards not seen yet
	ProjectedFinish *string  `json:"projected_finish"` // YYYY-MM-DD; nil = no recent pace (or 5+ years out)
	DaysToFinish    *int     `json:"days_to_finish"`   // nil like ProjectedFinish
	RequiredPerDay  *float64 `json:"required_per_day"` // to hit the group's target date
	OnTrack         *bool    `json:"on_track"`         // nil when there's no target date
	Finished        bool     `json:"finished"`
}

// ComputePace is the pure pace math (unit-tested).
func ComputePace(remaining, newInWindow int32, windowDays int, today time.Time, target *time.Time) Pace {
	p := Pace{Remaining: max(remaining, 0)}
	if windowDays > 0 {
		p.NewPerDay = math.Round(float64(newInWindow)/float64(windowDays)*10) / 10
	}
	if p.Remaining == 0 {
		p.Finished = true
		done := true
		p.OnTrack = nil
		if target != nil {
			p.OnTrack = &done
		}
		return p
	}
	rate := float64(newInWindow) / float64(max(windowDays, 1))
	if rate > 0 {
		n := int(math.Ceil(float64(p.Remaining) / rate))
		if n <= maxProjectionDays {
			f := days.Add(today, n).Format(days.Layout)
			p.ProjectedFinish, p.DaysToFinish = &f, &n
		}
	}
	if target != nil {
		left := int(target.Sub(today).Hours()/24) + 1 // the target day itself counts
		var req float64
		if left <= 0 {
			req = float64(p.Remaining) // past the date: everything is due "today"
		} else {
			req = math.Ceil(float64(p.Remaining)/float64(left)*10) / 10
		}
		on := p.DaysToFinish != nil && (left > 0 && *p.DaysToFinish <= left)
		p.RequiredPerDay, p.OnTrack = &req, &on
	}
	return p
}

// SetTarget sets (or with nil, clears) the group's "finish by" date for a deck.
func (s *Service) SetTarget(ctx context.Context, deckID, userID uuid.UUID, target *string) (database.GroupDeck, error) {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return d, err
	}
	if err := canEdit(d, role, userID); err != nil {
		return d, err
	}
	var t *time.Time
	if target != nil && *target != "" {
		day, err := days.Parse(*target)
		if err != nil {
			return d, apperr.BadRequest("target_date must be YYYY-MM-DD")
		}
		if day.Before(days.For(s.Now(), "UTC", 0).AddDate(0, 0, -1)) {
			return d, apperr.BadRequest("target_date is in the past")
		}
		t = &day
	}
	return s.DB.SetDeckTarget(ctx, database.SetDeckTargetParams{ID: deckID, TargetDate: t})
}

// MarkInstalled records which package version the user imported.
func (s *Service) MarkInstalled(ctx context.Context, deckID, userID uuid.UUID, version int32) error {
	d, _, err := s.access(ctx, deckID, userID)
	if err != nil {
		return err
	}
	if version < 1 || version > d.Version {
		return apperr.BadRequest("version must be between 1 and %d", d.Version)
	}
	return s.DB.UpsertInstall(ctx, database.UpsertInstallParams{GroupDeckID: deckID, UserID: userID, Version: version})
}
