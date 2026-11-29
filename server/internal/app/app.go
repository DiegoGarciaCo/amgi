// Package app wires every service together once, so cmd/api, cmd/worker and
// the e2e tests all run the same graph (including the review hooks).
package app

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/accountability"
	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth"
	"github.com/DiegoGarciaCo/amgi/server/internal/config"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/handlers"
	"github.com/DiegoGarciaCo/amgi/server/internal/help"
	"github.com/DiegoGarciaCo/amgi/server/internal/legal"
	"github.com/DiegoGarciaCo/amgi/server/internal/moderation"
	"github.com/DiegoGarciaCo/amgi/server/internal/push"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

// Deps are the pieces that differ between production and tests.
type Deps struct {
	Apple        accounts.Verifier
	Push         accountability.Sender // nil: pushes are skipped
	DevOK        bool
	DecksDir     string
	DeckMaxBytes int64
	ExtraTerms   []string // added to the content filter (MODERATION_EXTRA_TERMS)
	RequireTerms bool
	AccessCode   string
	Legal        legal.Info
}

// Services is the whole graph.
type Services struct {
	Accounts       *accounts.Service
	Groups         *groups.Service
	Reviews        *reviews.Service
	Stats          *stats.Service
	Decks          *decks.Service
	Accountability *accountability.Service
	Help           *help.Service
	Legal          legal.Info
	AccessCode     bool // whether sign-up needs a code (the code itself never leaves the server)
}

// New builds and connects every service.
func New(pool *pgxpool.Pool, log *slog.Logger, d Deps) *Services {
	grp := groups.New(pool, log)
	st := stats.New(pool, grp)
	dk := decks.New(pool, grp, d.DecksDir, d.DeckMaxBytes, log)
	var sender accountability.Sender
	if d.Push != nil {
		sender = d.Push
	}
	acc := accountability.New(pool, grp, st, dk, sender, log)
	rev := reviews.New(pool, log)
	rev.Hooks = append(rev.Hooks, decks.CardHook, acc.ReviewHook)
	grp.OnJoin, grp.OnLeave = acc.OnJoin, acc.OnLeave
	dk.OnCreate = acc.OnDeckCreated
	dk.OnPackage = acc.OnDeckUpdated
	acct := &accounts.Service{
		Pool: pool, DB: database.New(pool), Groups: grp, Apple: d.Apple, DevOK: d.DevOK, Log: log,
		RequireTerms: d.RequireTerms, AccessCode: d.AccessCode,
	}
	hp := help.New(pool, grp, dk, acc, moderation.New(d.ExtraTerms), log)
	return &Services{
		Accounts: acct, Groups: grp, Reviews: rev, Stats: st, Decks: dk, Accountability: acc, Help: hp,
		Legal: d.Legal, AccessCode: d.AccessCode != "",
	}
}

// FromConfig builds the production graph from settings.
func FromConfig(pool *pgxpool.Pool, cfg config.Config, log *slog.Logger) (*Services, error) {
	d := Deps{
		Apple:        auth.NewAppleVerifier(cfg.AppleBundleIDs, cfg.AppleKeysURL),
		DevOK:        cfg.AuthDevEnabled,
		DecksDir:     cfg.DecksDir,
		DeckMaxBytes: cfg.DeckMaxBytes,
		ExtraTerms:   cfg.ModerationExtraTerms,
		RequireTerms: cfg.RequireTerms,
		AccessCode:   cfg.AccessCode,
		Legal: legal.Info{
			AppName: cfg.AppName, OrgName: cfg.OrgName, ContactEmail: cfg.ContactEmail, SourceURL: cfg.SourceURL,
		},
	}
	pc := push.Config{KeyP8: cfg.APNsKey, KeyID: cfg.APNsKeyID, TeamID: cfg.APNsTeamID, Topic: cfg.APNsTopic}
	if pc.Enabled() {
		c, err := push.NewClient(pc)
		if err != nil {
			return nil, err
		}
		d.Push = c
	} else {
		log.Warn("APNS_* not set: push notifications are recorded but not sent")
	}
	return New(pool, log, d), nil
}

// Options turns the graph into handler options.
func (s *Services) Options() handlers.Options {
	return handlers.Options{
		Accounts: s.Accounts, Groups: s.Groups, Reviews: s.Reviews, Stats: s.Stats,
		Decks: s.Decks, Accountability: s.Accountability, Help: s.Help,
		Legal: s.Legal, AccessCodeRequired: s.AccessCode,
	}
}
