// Package handlers is the HTTP surface of the Together API. It follows the same
// shape as the realEstateAutomations API: one apiCfg dependency container,
// RegisterRoutes for the whole surface, and one file per resource plus shared
// middleware/responses/errors helpers.
package handlers

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/accountability"
	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/help"
	"github.com/DiegoGarciaCo/amgi/server/internal/legal"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

// maxBody caps every JSON request body.
const maxBody = 1 << 20

// Options carries the services the HTTP layer needs. nil values disable the
// corresponding routes.
type Options struct {
	Accounts *accounts.Service
	Groups   *groups.Service

	// Phase 2: review uploads, personal stats, leaderboards.
	Reviews *reviews.Service
	Stats   *stats.Service

	// Phase 3: shared group decks.
	Decks *decks.Service

	// Phase 4: feed, nudges, cheers, goals, recaps, push devices.
	Accountability *accountability.Service

	// Phase 5: memory tricks, help requests, suggestions, report/block.
	Help *help.Service

	// Phase 6: public legal pages and /v1/meta.
	Legal              legal.Info
	AccessCodeRequired bool
}

// apiCfg is the dependency container every handler and middleware hangs off.
type apiCfg struct {
	Pool     *pgxpool.Pool
	DB       *database.Queries
	Accounts *accounts.Service
	Groups   *groups.Service
	Reviews  *reviews.Service
	Stats    *stats.Service
	Decks    *decks.Service

	Accountability *accountability.Service
	Help           *help.Service

	legal              legal.Info
	accessCodeRequired bool

	log *slog.Logger
}

// New builds the API from the shared pool and its generated queries.
func New(pool *pgxpool.Pool, db *database.Queries, log *slog.Logger, opt Options) *apiCfg {
	if log == nil {
		log = slog.Default()
	}
	return &apiCfg{
		Pool:     pool,
		DB:       db,
		Accounts: opt.Accounts,
		Groups:   opt.Groups,
		Reviews:  opt.Reviews,
		Stats:    opt.Stats,
		Decks:    opt.Decks,

		Accountability: opt.Accountability,
		Help:           opt.Help,

		legal:              opt.Legal,
		accessCodeRequired: opt.AccessCodeRequired,
		log:                log,
	}
}
