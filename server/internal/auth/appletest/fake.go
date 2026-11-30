// Package appletest is a fake Sign in with Apple key server plus a token minter,
// for tests of the API's Apple sign-in.
package appletest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"testing"
	"time"
)

// Fake serves a JWKS with one RSA key ("k1") and signs tokens with it.
type Fake struct {
	Key *rsa.PrivateKey
}

// New generates the signing key.
func New(t testing.TB) *Fake {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &Fake{Key: k}
}

// ServeHTTP answers like https://appleid.apple.com/auth/keys.
func (f *Fake) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	pub := f.Key.PublicKey
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}}})
}

// Claims are the fields a test sets; zero values get sensible defaults.
type Claims struct {
	Sub   string
	Aud   string
	Iss   string
	Email string
	Exp   time.Time
}

// Token returns an identity token signed by the fake's key.
func (f *Fake) Token(t testing.TB, c Claims) string { return Sign(t, f.Key, "k1", c) }

// Sign signs claims with any key, so tests can forge tokens too.
func Sign(t testing.TB, key *rsa.PrivateKey, kid string, c Claims) string {
	t.Helper()
	if c.Iss == "" {
		c.Iss = "https://appleid.apple.com"
	}
	if c.Exp.IsZero() {
		c.Exp = time.Now().Add(10 * time.Minute)
	}
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": kid})
	body, _ := json.Marshal(map[string]any{
		"iss": c.Iss, "aud": c.Aud, "sub": c.Sub, "email": c.Email,
		"exp": c.Exp.Unix(), "iat": time.Now().Unix(),
	})
	signing := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(body)
	digest := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signing + "." + base64.RawURLEncoding.EncodeToString(sig)
}
