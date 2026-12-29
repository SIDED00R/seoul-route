package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func respondWith(status int, body string) fakeTransport {
	return func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	}
}

func TestGoogleVerifierVerify(t *testing.T) {
	encode := base64.RawURLEncoding.EncodeToString
	// 형식·대상·만료는 맞고 서명만 틀린 토큰이라 공개키를 받아야 틀렸는지 안다. exp 는 2100년이다.
	token := encode([]byte(`{"alg":"RS256","kid":"key-1"}`)) + "." +
		encode([]byte(`{"aud":"client","exp":4102444800,"sub":"1"}`)) + "." + encode([]byte("signature"))
	tests := []struct {
		name            string
		transport       fakeTransport
		wantUnavailable bool
	}{
		{"connection_failure_returns_keys_unavailable", func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		}, true},
		{"non_200_returns_keys_unavailable", respondWith(http.StatusServiceUnavailable, ""), true},
		{"wrong_signature_returns_other_error",
			respondWith(http.StatusOK, `{"keys":[{"kid":"key-1","n":"AQAB","e":"AQAB"}]}`), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verifier, err := newGoogleVerifier("client", test.transport)
			if err != nil {
				t.Fatal(err)
			}
			_, err = verifier.Verify(context.Background(), token)
			if err == nil || errors.Is(err, ErrGoogleKeysUnavailable) != test.wantUnavailable {
				t.Errorf("err = %v, want ErrGoogleKeysUnavailable 여부 %t", err, test.wantUnavailable)
			}
		})
	}
}
