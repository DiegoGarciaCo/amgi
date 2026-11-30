// Command api serves the Together API: accounts, groups, review stats,
// shared decks and accountability.
//
// A .env file in the working directory is loaded automatically when present;
// variables already set in the environment take precedence.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth"
	"github.com/DiegoGarciaCo/amgi/server/internal/config"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/handlers"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("api exited", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := dbx.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.AuthDevEnabled {
		log.Warn("AUTH_DEV_ENABLED is on: anyone can sign in with a dev key; never expose this server publicly")
	}
	grp := groups.New(pool, log)
	acct := &accounts.Service{
		Pool: pool, DB: database.New(pool), Groups: grp, Log: log,
		Apple: auth.NewAppleVerifier(cfg.AppleBundleIDs, cfg.AppleKeysURL),
		DevOK: cfg.AuthDevEnabled,
	}
	rev := reviews.New(pool, log)
	rev.Hooks = append(rev.Hooks, decks.CardHook)
	api := handlers.New(pool, database.New(pool), log, handlers.Options{
		Accounts: acct,
		Groups:   grp,
		Reviews:  rev,
		Stats:    stats.New(pool, grp),
		Decks:    decks.New(pool, grp, cfg.DecksDir, cfg.DeckMaxBytes, log),
	})
	mux := http.NewServeMux()
	api.RegisterRoutes(mux)
	handler := handlers.Chain(mux, api.RecoveryMiddleware, api.LoggerMiddleware)

	srv := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		// Deck packages can be large; per-route deadlines are extended where needed.
		ReadTimeout:  2 * time.Minute,
		WriteTimeout: 2 * time.Minute,
		IdleTimeout:  2 * time.Minute,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.APIAddr)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}
