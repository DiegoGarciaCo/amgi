// Package e2e runs the API against a real Postgres.
// Set TEST_DATABASE_URL (a throwaway database!) to run: make test-integration
package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/DiegoGarciaCo/amgi/server/internal/accounts"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth"
	"github.com/DiegoGarciaCo/amgi/server/internal/auth/appletest"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/handlers"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
	"github.com/DiegoGarciaCo/amgi/server/internal/stats"
	schema "github.com/DiegoGarciaCo/amgi/server/sql"
)

var pool *pgxpool.Pool

func TestMain(m *testing.M) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		fmt.Println("TEST_DATABASE_URL not set; skipping e2e tests")
		os.Exit(0)
	}
	if err := migrateFresh(url); err != nil {
		fmt.Println("migrate:", err)
		os.Exit(1)
	}
	var err error
	if pool, err = dbx.Connect(context.Background(), url); err != nil {
		fmt.Println("connect:", err)
		os.Exit(1)
	}
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

// migrateFresh rolls everything back and re-applies it, so every down migration is exercised too.
func migrateFresh(url string) error {
	conn, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer conn.Close()
	goose.SetBaseFS(schema.Migrations)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if err := goose.DownTo(conn, schema.MigrationsDir, 0); err != nil {
		return err
	}
	return goose.Up(conn, schema.MigrationsDir)
}

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// apiServer is the API under test plus a tiny JSON client.
type apiServer struct {
	*httptest.Server
	t *testing.T
}

// world is every service the API is built from, like cmd/api wires them.
type world struct {
	opt   handlers.Options
	apple *appletest.Fake
}

func newWorld(t *testing.T) *world {
	t.Helper()
	fake := appletest.New(t)
	keys := httptest.NewServer(fake)
	t.Cleanup(keys.Close)
	log := quietLog()
	grp := groups.New(pool, log)
	acct := &accounts.Service{
		Pool: pool, DB: database.New(pool), Groups: grp, Log: log,
		Apple: auth.NewAppleVerifier([]string{testBundleID}, keys.URL),
		DevOK: true,
	}
	rev := reviews.New(pool, log)
	rev.Hooks = append(rev.Hooks, decks.CardHook)
	st := stats.New(pool, grp)
	dk := decks.New(pool, grp, t.TempDir(), 1<<20, log)
	return &world{opt: handlers.Options{Accounts: acct, Groups: grp, Reviews: rev, Stats: st, Decks: dk}, apple: fake}
}

const testBundleID = "com.example.together"

// reset empties every table between tests.
func reset(t *testing.T) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `TRUNCATE users, groups CASCADE`); err != nil {
		t.Fatal(err)
	}
}

// signIn creates (or reuses) a dev-key account and returns its token and id.
func (s *apiServer) signIn(key, name string) (string, string) {
	s.t.Helper()
	var out struct {
		Token string `json:"token"`
		User  struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	s.must(200, "POST", "/v1/auth/dev", "", map[string]any{
		"dev_key": key, "display_name": name, "timezone": "America/Chicago",
	}, &out)
	return out.Token, out.User.ID
}

func newAPI(t *testing.T, opt handlers.Options) *apiServer {
	t.Helper()
	api := handlers.New(pool, database.New(pool), quietLog(), opt)
	mux := http.NewServeMux()
	api.RegisterRoutes(mux)
	srv := httptest.NewServer(handlers.Chain(mux, api.RecoveryMiddleware, api.LoggerMiddleware))
	t.Cleanup(srv.Close)
	return &apiServer{Server: srv, t: t}
}

// call sends a JSON request and decodes the JSON reply into out (when non-nil).
func (s *apiServer) call(method, path, token string, body, out any) int {
	s.t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, s.URL+path, rd)
	if err != nil {
		s.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			s.t.Fatalf("%s %s: decode %q: %v", method, path, raw, err)
		}
	}
	return resp.StatusCode
}

// must fails the test unless the call returned want.
func (s *apiServer) must(want int, method, path, token string, body, out any) {
	s.t.Helper()
	var raw json.RawMessage
	got := s.call(method, path, token, body, &raw)
	if got != want {
		s.t.Fatalf("%s %s = %d, want %d: %s", method, path, got, want, raw)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			s.t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
}

func TestHealthz(t *testing.T) {
	api := newAPI(t, handlers.Options{})
	var out struct {
		OK bool `json:"ok"`
	}
	api.must(200, "GET", "/healthz", "", nil, &out)
	if !out.OK {
		t.Fatal("healthz not ok")
	}
}
