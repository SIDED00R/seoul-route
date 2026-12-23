package auth

import (
	"strings"
	"testing"
)

func TestJWT(t *testing.T) {
	secret := strings.Repeat("s", 32)

	t.Run("token_signed_with_other_secret_rejected", func(t *testing.T) {
		token, err := NewJWT(strings.Repeat("x", 32)).Issue("user-1")
		if err != nil {
			t.Fatal(err)
		}
		if got, _, err := NewJWT(secret).Verify(token); err == nil {
			t.Fatalf("Verify = %q, nil; want error", got)
		}
	})
}
