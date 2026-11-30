// Package push sends notifications through Apple Push Notification service
// with token-based auth (.p8 key, ES256 JWT), stdlib only.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	ProductionURL = "https://api.push.apple.com"
	SandboxURL    = "https://api.sandbox.push.apple.com"
)

// ErrUnregistered means the device token is dead: delete it.
var ErrUnregistered = errors.New("device token is no longer valid")

// Config is the APNs key from the Apple Developer portal (Keys → APNs).
type Config struct {
	KeyP8  string // PEM contents, or a path to the .p8 file
	KeyID  string
	TeamID string
	Topic  string // the app's bundle ID

	// Overrides for tests.
	ProductionURL string
	SandboxURL    string
	HTTPClient    *http.Client
}

// Enabled reports whether enough is set to send pushes.
func (c Config) Enabled() bool {
	return c.KeyP8 != "" && c.KeyID != "" && c.TeamID != "" && c.Topic != ""
}

// Client sends pushes. Safe for concurrent use.
type Client struct {
	cfg  Config
	key  *ecdsa.PrivateKey
	http *http.Client

	mu     sync.Mutex
	jwt    string
	jwtAt  time.Time
	nowFun func() time.Time
}

// NewClient parses the key. Call only when cfg.Enabled().
func NewClient(cfg Config) (*Client, error) {
	raw := cfg.KeyP8
	if !strings.Contains(raw, "BEGIN") {
		b, err := os.ReadFile(raw)
		if err != nil {
			return nil, fmt.Errorf("read APNs key: %w", err)
		}
		raw = string(b)
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, errors.New("APNs key: not PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("APNs key: %w", err)
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNs key: not an EC key")
	}
	if cfg.ProductionURL == "" {
		cfg.ProductionURL = ProductionURL
	}
	if cfg.SandboxURL == "" {
		cfg.SandboxURL = SandboxURL
	}
	hc := cfg.HTTPClient
	if hc == nil {
		// net/http negotiates HTTP/2 over TLS, which APNs requires.
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &Client{cfg: cfg, key: ec, http: hc, nowFun: time.Now}, nil
}

// token returns a provider JWT, reused for 40 minutes (Apple allows up to 60).
func (c *Client) token() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.nowFun()
	if c.jwt != "" && now.Sub(c.jwtAt) < 40*time.Minute {
		return c.jwt, nil
	}
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": c.cfg.KeyID})
	claims, _ := json.Marshal(map[string]any{"iss": c.cfg.TeamID, "iat": now.Unix()})
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signing))
	r, s, err := ecdsa.Sign(rand.Reader, c.key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64) // JWS wants raw r||s, each left-padded to 32 bytes
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	c.jwt, c.jwtAt = signing+"."+enc.EncodeToString(sig), now
	return c.jwt, nil
}

// Alert is what shows on the lock screen.
type Alert struct {
	Title    string
	Body     string
	ThreadID string         // groups notifications (e.g. per study group)
	Data     map[string]any // custom keys next to "aps", for deep links
}

// Send delivers one alert to one device. sandbox picks the development gateway
// (builds run from Xcode); TestFlight and App Store builds use production.
func (c *Client) Send(ctx context.Context, deviceToken string, sandbox bool, a Alert) error {
	payload := map[string]any{}
	for k, v := range a.Data {
		payload[k] = v
	}
	aps := map[string]any{"alert": map[string]string{"title": a.Title, "body": a.Body}, "sound": "default"}
	if a.ThreadID != "" {
		aps["thread-id"] = a.ThreadID
	}
	payload["aps"] = aps
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	base := c.cfg.ProductionURL
	if sandbox {
		base = c.cfg.SandboxURL
	}
	jwt, err := c.token()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+deviceToken, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", c.cfg.Topic)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var reason struct {
		Reason string `json:"reason"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = json.Unmarshal(b, &reason)
	switch {
	case resp.StatusCode == http.StatusGone,
		reason.Reason == "BadDeviceToken", reason.Reason == "Unregistered", reason.Reason == "DeviceTokenNotForTopic":
		return fmt.Errorf("%w (%s)", ErrUnregistered, reason.Reason)
	}
	if reason.Reason == "ExpiredProviderToken" {
		c.mu.Lock()
		c.jwt = ""
		c.mu.Unlock()
	}
	return fmt.Errorf("apns %d: %s", resp.StatusCode, reason.Reason)
}
