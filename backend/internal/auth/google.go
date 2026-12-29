package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
)

// ErrGoogleKeysUnavailable 은 Google 공개키를 받지 못해 토큰이 맞는지 가리지 못했다는 뜻이다.
var ErrGoogleKeysUnavailable = errors.New("google 공개키를 받지 못함")

// Identity 는 검증된 Google ID 토큰에서 읽은 계정 정보다. Subject 만 저장하고 Email 은 허용목록 대조에만 쓴다.
type Identity struct {
	Subject       string
	Email         string
	EmailVerified bool
}

// GoogleVerifier 는 앱이 보낸 Google ID 토큰을 검증해 안정적인 사용자 식별자(sub)와 이메일을 돌려준다.
type GoogleVerifier interface {
	Verify(ctx context.Context, idToken string) (Identity, error)
}

// googleVerifier 는 Google 공개키(JWKS)로 서명·만료·audience 를 검사한다.
type googleVerifier struct {
	clientID  string
	validator *idtoken.Validator
}

func NewGoogleVerifier(clientID string) (GoogleVerifier, error) {
	return newGoogleVerifier(clientID, http.DefaultTransport)
}

func newGoogleVerifier(clientID string, transport http.RoundTripper) (*googleVerifier, error) {
	if clientID == "" {
		return nil, errors.New("GOOGLE_OAUTH_CLIENT_ID 없음")
	}
	validator, err := idtoken.NewValidator(context.Background(),
		option.WithHTTPClient(&http.Client{Transport: googleKeyTransport{transport}}))
	if err != nil {
		return nil, fmt.Errorf("google id token 검증기: %w", err)
	}
	return &googleVerifier{clientID: clientID, validator: validator}, nil
}

// googleKeyTransport 는 공개키 요청이 실패하거나 200 이 아니면 ErrGoogleKeysUnavailable 로 바꾼다. idtoken 은 이 둘과 토큰이
// 틀린 것을 구별할 수 없는 오류로 준다.
type googleKeyTransport struct{ base http.RoundTripper }

func (t googleKeyTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrGoogleKeysUnavailable, err)
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%w: HTTP %d", ErrGoogleKeysUnavailable, response.StatusCode)
	}
	return response, nil
}

func (g *googleVerifier) Verify(ctx context.Context, idToken string) (Identity, error) {
	payload, err := g.validator.Validate(ctx, idToken, g.clientID)
	if err != nil {
		return Identity{}, fmt.Errorf("google id token: %w", err)
	}
	if payload.Subject == "" {
		return Identity{}, errors.New("google id token: sub 없음")
	}
	email, _ := payload.Claims["email"].(string)
	verified, _ := payload.Claims["email_verified"].(bool)
	return Identity{Subject: payload.Subject, Email: email, EmailVerified: verified}, nil
}
