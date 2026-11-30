package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/auth/appletest"
)

func TestAppleVerify(t *testing.T) {
	fake := appletest.New(t)
	srv := httptest.NewServer(fake)
	defer srv.Close()
	v := NewAppleVerifier([]string{"com.example.app"}, srv.URL)

	ok := fake.Token(t, appletest.Claims{Sub: "001.abc", Aud: "com.example.app", Email: "a@privaterelay.appleid.com"})
	id, err := v.Verify(context.Background(), ok)
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "001.abc" || id.Email == "" {
		t.Fatalf("identity = %+v", id)
	}

	cases := map[string]string{
		"wrong audience": fake.Token(t, appletest.Claims{Sub: "x", Aud: "com.other"}),
		"wrong issuer":   fake.Token(t, appletest.Claims{Sub: "x", Aud: "com.example.app", Iss: "https://evil"}),
		"expired":        fake.Token(t, appletest.Claims{Sub: "x", Aud: "com.example.app", Exp: time.Now().Add(-time.Hour)}),
		"garbage":        "a.b.c",
		"tampered":       ok[:len(ok)-4] + "AAAA",
	}
	for name, tok := range cases {
		if _, err := v.Verify(context.Background(), tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}

	// A token signed by a key Apple never published.
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := appletest.Sign(t, other, "k1", appletest.Claims{Sub: "x", Aud: "com.example.app"})
	if _, err := v.Verify(context.Background(), forged); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("forged: err = %v", err)
	}
}

func TestInviteCode(t *testing.T) {
	c := NewInviteCode()
	if len(c) != 8 {
		t.Fatalf("code %q", c)
	}
	if NormalizeInviteCode("ab cd-ef gh") != "ABCDEFGH" {
		t.Fatal("normalize")
	}
}
