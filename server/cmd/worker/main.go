// Command worker runs the background loops (push delivery, reminders, weekly
// recaps, cleanup).
//
//	worker run      run every loop until SIGTERM
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/config"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("worker exited", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, args []string) error {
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

	cmd := "run"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "run":
		return runLoops(ctx, log, pool, cfg)
	default:
		return fmt.Errorf("unknown command %q (want: run)", cmd)
	}
}

// loop runs fn every interval until ctx ends. A failing pass is logged, not fatal.
func loop(ctx context.Context, log *slog.Logger, name string, every time.Duration, fn func(context.Context) error) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := fn(ctx); err != nil && ctx.Err() == nil {
			log.Error("loop failed", "loop", name, "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func runLoops(ctx context.Context, log *slog.Logger, pool *pgxpool.Pool, cfg config.Config) error {
	log.Info("worker started")
	db := database.New(pool)
	go loop(ctx, log, "sessions", time.Hour, func(ctx context.Context) error {
		n, err := db.DeleteExpiredSessions(ctx)
		if n > 0 {
			log.Info("expired sessions removed", "count", n)
		}
		return err
	})
	<-ctx.Done()
	log.Info("worker stopping")
	return nil
}
