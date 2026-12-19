package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestJWT(t *testing.T) {
	secret := strings.Repeat("s", 32)

	t.Run("issued_token_verifies_to_user_id", func(t *testing.T) {
		issuer := NewJWT(secret)
		token, err := issuer.Issue("user-1")
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := issuer.Verify(token); err != nil || got != "user-1" {
			t.Fatalf("Verify = %q, %v; want %q, nil", got, err, "user-1")
		}
	})

	t.Run("token_signed_with_other_secret_rejected", func(t *testing.T) {
		token, err := NewJWT(strings.Repeat("x", 32)).Issue("user-1")
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := NewJWT(secret).Verify(token); err == nil {
			t.Fatalf("Verify = %q, nil; want error", got)
		}
	})

	t.Run("token_expired_a_minute_ago_rejected", func(t *testing.T) {
		claims := jwt.RegisteredClaims{Issuer: "seoul-route", Subject: "user-1",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Minute))}
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := NewJWT(secret).Verify(token); err == nil {
			t.Fatalf("Verify = %q, nil; want error", got)
		}
	})
}
