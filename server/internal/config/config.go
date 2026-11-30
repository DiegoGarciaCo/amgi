// Package config loads settings from environment variables (see .env.example).
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

type Config struct {
	DatabaseURL string

	// HTTP API
	APIAddr       string
	PublicBaseURL string // https://API_DOMAIN, used in invite links

	// Sign in (Phase 1)
	AppleBundleIDs []string // identity-token audiences; the app's bundle ID
	AppleKeysURL   string
	AuthDevEnabled bool // POST /v1/auth/dev: simulator and local testing only

	// Shared decks (Phase 3)
	DecksDir     string
	DeckMaxBytes int64

	// Push (Phase 4): APNs token auth. All four set = pushes on.
	APNsKey    string // .p8 contents or a path to it
	APNsKeyID  string
	APNsTeamID string
	APNsTopic  string // defaults to the first APPLE_BUNDLE_IDS entry

	// Phase 5: extra words for the memory-trick content filter.
	ModerationExtraTerms []string

	// Phase 6 (App Store): who runs this server and how to reach them, shown on
	// /privacy, /terms, /support and in the app; optional sign-up access code.
	AppName      string
	OrgName      string
	ContactEmail string
	SourceURL    string
	AccessCode   string
	RequireTerms bool
}

// LoadDotEnv loads .env from the working directory when present. Variables
// already set in the environment take precedence (godotenv does not overwrite).
// Every command calls this so `go run ./cmd/...` works without exporting first.
func LoadDotEnv() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}
	return nil
}

func Load() (Config, error) {
	if err := LoadDotEnv(); err != nil {
		return Config{}, err
	}
	c := Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		APIAddr:       getenv("API_ADDR", ":8080"),
		PublicBaseURL: strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/"),

		AppleBundleIDs: splitList(getenv("APPLE_BUNDLE_IDS", "com.diegogarciaco.together.app")),
		AppleKeysURL:   os.Getenv("APPLE_KEYS_URL"),
		AuthDevEnabled: getBool("AUTH_DEV_ENABLED", false),
		DecksDir:       getenv("DECKS_DIR", "./data/decks"),
	}
	mb, err := getInt("DECK_MAX_MB", 512)
	if err != nil {
		return c, err
	}
	c.DeckMaxBytes = int64(mb) << 20
	c.APNsKey = os.Getenv("APNS_KEY")
	c.APNsKeyID = os.Getenv("APNS_KEY_ID")
	c.APNsTeamID = os.Getenv("APNS_TEAM_ID")
	c.APNsTopic = os.Getenv("APNS_TOPIC")
	c.ModerationExtraTerms = splitList(os.Getenv("MODERATION_EXTRA_TERMS"))
	c.AppName = getenv("APP_NAME", "Study Together")
	c.OrgName = os.Getenv("ORG_NAME")
	c.ContactEmail = os.Getenv("CONTACT_EMAIL")
	c.SourceURL = getenv("SOURCE_URL", "https://github.com/DiegoGarciaCo/amgi")
	c.AccessCode = strings.TrimSpace(os.Getenv("ORG_ACCESS_CODE"))
	c.RequireTerms = getBool("REQUIRE_TERMS", true)
	if c.APNsTopic == "" && len(c.AppleBundleIDs) > 0 {
		c.APNsTopic = c.AppleBundleIDs[0]
	}
	if c.DatabaseURL == "" {
		return c, errors.New("DATABASE_URL is required")
	}
	return c, nil
}

func getenv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func getInt(k string, def int) (int, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return n, nil
}

func getDuration(k string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return d, nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func getBool(k string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(k))) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

var _ = getDuration
