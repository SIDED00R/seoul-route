// Package auth 는 Google ID 토큰 검증과 서버 JWT 발급·검증을 맡는다.
package auth

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// tokenTTL 30일: 개인용 앱이라 재로그인 부담을 줄인다. 탈퇴 시 users.deleted_at 으로 무효화한다(미들웨어가 조회).
const tokenTTL = 30 * 24 * time.Hour

// renewWithin 은 새 토큰을 내주기 시작하는 남은 기간이다. 이 기간 안에 앱을 한 번이라도 쓰면 로그인이 이어진다.
const renewWithin = 7 * 24 * time.Hour

const issuer = "seoul-route"

type JWT struct {
	secret []byte
	now    func() time.Time
}

func NewJWT(secret string) *JWT {
	return &JWT{secret: []byte(secret), now: time.Now}
}

// Issue 는 user id 를 subject 로 하는 HS256 토큰을 만든다.
func (j *JWT) Issue(userID string) (string, error) {
	now := j.now()
	claims := jwt.RegisteredClaims{
		Issuer:    issuer,
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(j.secret)
}

// Renew 는 expiresAt 까지 남은 기간이 renewWithin 이하이면 userID 의 새 토큰을 만들고, 더 남았으면 빈 문자열을 돌려준다.
func (j *JWT) Renew(userID string, expiresAt time.Time) (string, error) {
	if expiresAt.Sub(j.now()) > renewWithin {
		return "", nil
	}
	return j.Issue(userID)
}

// Verify 는 서명·만료·발급자를 검사하고 user id 와 만료 시각을 돌려준다.
func (j *JWT) Verify(token string) (string, time.Time, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims, func(parsed *jwt.Token) (any, error) {
		if parsed.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("서명 방식 %v 거부", parsed.Header["alg"])
		}
		return j.secret, nil
	}, jwt.WithIssuer(issuer), jwt.WithTimeFunc(j.now), jwt.WithExpirationRequired())
	if err != nil {
		return "", time.Time{}, err
	}
	if claims.Subject == "" {
		return "", time.Time{}, errors.New("subject 없음")
	}
	return claims.Subject, claims.ExpiresAt.Time, nil
}
