package config

import (
	"strings"
	"testing"
)

func TestLoadBusArrivalKey(t *testing.T) {
	const want = "ab+cd/ef=="
	for _, test := range []struct {
		name string
		key  string
	}{
		{"encoded_key_decoded", "ab%2Bcd%2Fef%3D%3D"},
		{"decoded_key_kept", want},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://localhost/test")
			t.Setenv("JWT_SECRET", strings.Repeat("t", 32))
			t.Setenv("DATA_GO_KR_KEY", test.key)
			settings, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if settings.BusArrivalKey != want {
				t.Errorf("BusArrivalKey = %q, want %q", settings.BusArrivalKey, want)
			}
		})
	}
}
