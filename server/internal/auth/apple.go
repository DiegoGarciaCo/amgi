// Package auth verifies Sign in with Apple identity tokens and mints the API's
// own opaque session tokens.
package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// AppleIssuer is the iss claim of every Apple identity token.
const AppleIssuer = "https://appleid.apple.com"

// DefaultAppleKeysURL serves Apple's current signing keys (JWKS).
const DefaultAppleKeysURL = "https://appleid.apple.com/auth/keys"

// ErrInvalidToken means the identity token failed verification. Its message is safe to show.
var ErrInvalidToken = errors.New("invalid Apple identity token")

// AppleIdentity is what a verified identity token tells us.
type AppleIdentity struct {
	Subject string // stable per app team; the account key
	Email   string // may be a private relay address, or empty after the first sign-in
}

// AppleVerifier checks identity tokens against Apple's published keys.
type AppleVerifier struct {
	Audiences []string // the app's bundle ID(s)
	KeysURL   string
	Client    *http.Client
	Now       func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

// NewAppleVerifier builds a verifier for the given bundle IDs.
func NewAppleVerifier(audiences []string, keysURL string) *AppleVerifier {
	if keysURL == "" {
		keysURL = DefaultAppleKeysURL
	}
	return &AppleVerifier{
		Audiences: audiences,
		KeysURL:   keysURL,
		Client:    &http.Client{Timeout: 10 * time.Second},
		Now:       time.Now,
	}
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
}

type appleClaims struct {
	Iss   string          `json:"iss"`
	Aud   json.RawMessage `json:"aud"` // string or array
	Exp   int64           `json:"exp"`
	Iat   int64           `json:"iat"`
	Sub   string          `json:"sub"`
	Email string          `json:"email"`
}

// Verify checks the signature, issuer, audience and expiry of an identity token.
func (v *AppleVerifier) Verify(ctx context.Context, token string) (AppleIdentity, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return AppleIdentity{}, ErrInvalidToken
	}
	var h jwtHeader
	if err := decodeSegment(parts[0], &h); err != nil || h.Alg != "RS256" || h.Kid == "" {
		return AppleIdentity{}, ErrInvalidToken
	}
	key, err := v.key(ctx, h.Kid)
	if err != nil {
		return AppleIdentity{}, err
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return AppleIdentity{}, ErrInvalidToken
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return AppleIdentity{}, ErrInvalidToken
	}
	var c appleClaims
	if err := decodeSegment(parts[1], &c); err != nil {
		return AppleIdentity{}, ErrInvalidToken
	}
	now := v.Now()
	switch {
	case c.Iss != AppleIssuer:
		return AppleIdentity{}, fmt.Errorf("%w: issuer", ErrInvalidToken)
	case !audienceOK(c.Aud, v.Audiences):
		return AppleIdentity{}, fmt.Errorf("%w: audience", ErrInvalidToken)
	case now.After(time.Unix(c.Exp, 0).Add(time.Minute)):
		return AppleIdentity{}, fmt.Errorf("%w: expired", ErrInvalidToken)
	case c.Sub == "":
		return AppleIdentity{}, ErrInvalidToken
	}
	return AppleIdentity{Subject: c.Sub, Email: c.Email}, nil
}

func audienceOK(raw json.RawMessage, want []string) bool {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return slices.Contains(want, one)
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		for _, a := range many {
			if slices.Contains(want, a) {
				return true
			}
		}
	}
	return false
}

func decodeSegment(seg string, v any) error {
	b, err := base64.RawURLEncoding.DecodeString(seg)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// key returns the public key for kid, refetching the JWKS when the kid is
// unknown (Apple rotates keys) but at most once a minute.
func (v *AppleVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if k, ok := v.keys[kid]; ok && v.Now().Sub(v.fetched) < 24*time.Hour {
		return k, nil
	}
	if v.Now().Sub(v.fetched) > time.Minute || v.keys == nil {
		keys, err := v.fetch(ctx)
		if err != nil {
			if k, ok := v.keys[kid]; ok { // Apple unreachable: keep using what we had
				return k, nil
			}
			return nil, fmt.Errorf("fetch Apple keys: %w", err)
		}
		v.keys, v.fetched = keys, v.Now()
	}
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("%w: unknown key", ErrInvalidToken)
}

type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
}

func (v *AppleVerifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.KeysURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return nil, err
	}
	out := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		out[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(out) == 0 {
		return nil, errors.New("no RSA keys")
	}
	return out, nil
}
