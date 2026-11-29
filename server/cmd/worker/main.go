// Command worker runs the background loops: push delivery, evening reminders,
// Sunday recaps and session cleanup.
//
//	worker run                   run every loop until SIGTERM
//	worker push-test <user-id>   queue a test push to someone's phones and deliver it
//	worker recap <group-id>      print this week's recap for a group (nothing is sent)
//	worker demo seed|remove      the App Review demo group (prints its invite code)
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/app"
	"github.com/DiegoGarciaCo/amgi/server/internal/config"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/demo"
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
	svc, err := app.FromConfig(pool, cfg, log)
	if err != nil {
		return err
	}
	db := database.New(pool)

	cmd := "run"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "run":
		return runLoops(ctx, log, db, svc)
	case "push-test":
		if len(args) < 2 {
			return fmt.Errorf("usage: worker push-test <user-id>")
		}
		return pushTest(ctx, db, svc, args[1])
	case "recap":
		if len(args) < 2 {
			return fmt.Errorf("usage: worker recap <group-id>")
		}
		return printRecap(ctx, db, svc, args[1])
	case "demo":
		sub := ""
		if len(args) > 1 {
			sub = args[1]
		}
		switch sub {
		case "seed":
			r, err := demo.Seed(ctx, svc, db, time.Now())
			if err != nil {
				return err
			}
			if !r.Created {
				fmt.Println("demo group already exists")
			}
			fmt.Printf("group: %s\ninvite code: %s\n", r.GroupID, r.InviteCode)
			return nil
		case "remove":
			n, err := demo.Remove(ctx, svc, db)
			fmt.Printf("removed %d demo accounts\n", n)
			return err
		}
		return fmt.Errorf("usage: worker demo seed|remove")
	default:
		return fmt.Errorf("unknown command %q (want: run, push-test, recap, demo)", cmd)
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

func runLoops(ctx context.Context, log *slog.Logger, db *database.Queries, svc *app.Services) error {
	acc := svc.Accountability
	log.Info("worker started")
	go loop(ctx, log, "sessions", time.Hour, func(ctx context.Context) error {
		n, err := db.DeleteExpiredSessions(ctx)
		if n > 0 {
			log.Info("expired sessions removed", "count", n)
		}
		return err
	})
	go loop(ctx, log, "push", 10*time.Second, func(ctx context.Context) error {
		n, err := acc.DeliverDue(ctx)
		if n > 0 {
			log.Info("pushes sent", "count", n)
		}
		return err
	})
	go loop(ctx, log, "reminders", 5*time.Minute, func(ctx context.Context) error {
		n, err := acc.RunReminders(ctx)
		if n > 0 {
			log.Info("reminders queued", "count", n)
		}
		return err
	})
	go loop(ctx, log, "recaps", 10*time.Minute, func(ctx context.Context) error {
		n, err := acc.RunRecaps(ctx)
		if n > 0 {
			log.Info("recaps written", "count", n)
		}
		return err
	})
	<-ctx.Done()
	log.Info("worker stopping")
	return nil
}

func pushTest(ctx context.Context, db *database.Queries, svc *app.Services, id string) error {
	uid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	u, err := db.GetUser(ctx, uid)
	if err != nil {
		return err
	}
	devices, err := db.ListUserDevices(ctx, uid)
	if err != nil {
		return err
	}
	fmt.Printf("%s has %d device(s)\n", u.DisplayName, len(devices))
	// Bypass preferences and quiet hours: this is a deliberate test.
	if _, err := db.EnqueueNotification(ctx, database.EnqueueNotificationParams{
		UserID: uid, Kind: "test", Title: "Test push", Body: "If you can read this, push works 🎉",
		Data: json.RawMessage(`{"kind":"test"}`), SendAfter: time.Now(),
	}); err != nil {
		return err
	}
	n, err := svc.Accountability.DeliverDue(ctx)
	fmt.Printf("delivered %d\n", n)
	return err
}

func printRecap(ctx context.Context, db *database.Queries, svc *app.Services, id string) error {
	gid, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	g, err := db.GetGroup(ctx, gid)
	if err != nil {
		return err
	}
	r, err := svc.Accountability.BuildRecap(ctx, g, days.For(time.Now(), g.Timezone, 4))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
