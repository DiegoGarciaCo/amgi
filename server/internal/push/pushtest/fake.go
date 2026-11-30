// Package pushtest is a fake APNs gateway for tests.
package pushtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/DiegoGarciaCo/amgi/server/internal/push"
)

// Sent is one push the fake accepted.
type Sent struct {
	Token   string
	Title   string
	Body    string
	Payload map[string]any
}

// Fake verifies the provider JWT against its own key and records pushes.
// Device tokens starting with "dead" answer 410 Unregistered.
type Fake struct {
	Server *httptest.Server
	Config push.Config

	key  *ecdsa.PrivateKey
	mu   sync.Mutex
	sent []Sent
}

// New starts the fake and returns a push.Config pointing at it.
func New(t testing.TB) *Fake {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	f := &Fake{key: key}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Server.Close)
	f.Config = push.Config{
		KeyP8: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		KeyID: "KEY123", TeamID: "TEAM123", Topic: "com.example.together",
		ProductionURL: f.Server.URL, SandboxURL: f.Server.URL,
		HTTPClient: f.Server.Client(),
	}
	return f
}

func (f *Fake) verify(jwt string) bool {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	return ecdsa.Verify(&f.key.PublicKey, digest[:], r, s)
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	if !f.verify(strings.TrimPrefix(r.Header.Get("authorization"), "bearer ")) {
		w.WriteHeader(403)
		_, _ = io.WriteString(w, `{"reason":"InvalidProviderToken"}`)
		return
	}
	if r.Header.Get("apns-topic") != f.Config.Topic {
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"reason":"TopicDisallowed"}`)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/3/device/")
	if strings.HasPrefix(token, "dead") {
		w.WriteHeader(410)
		_, _ = io.WriteString(w, `{"reason":"Unregistered"}`)
		return
	}
	var p map[string]any
	_ = json.NewDecoder(r.Body).Decode(&p)
	aps, _ := p["aps"].(map[string]any)
	alert, _ := aps["alert"].(map[string]any)
	title, _ := alert["title"].(string)
	body, _ := alert["body"].(string)
	f.mu.Lock()
	f.sent = append(f.sent, Sent{Token: token, Title: title, Body: body, Payload: p})
	f.mu.Unlock()
	w.WriteHeader(200)
}

// Sent returns everything delivered so far.
func (f *Fake) Sent() []Sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Sent(nil), f.sent...)
}
