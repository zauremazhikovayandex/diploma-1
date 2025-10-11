package auth

import (
	"diploma-1/pkg/config"
	"errors"
	"github.com/golang-jwt/jwt/v4"
	"net/http"
	"strings"
	"time"
)

func GenerateJWTToken(login string) (string, error) {
	conf := config.AppConfig
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(conf.JWTTokenExp)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
		Login: login,
	})
	return token.SignedString([]byte(conf.JWTSecretKey))
}

func parseTokenFromCookie(r *http.Request) (string, error) {
	conf := config.AppConfig
	c, err := r.Cookie(conf.JWTCookieName)
	if err != nil || c == nil || c.Value == "" {
		return "", errors.New("no cookie")
	}
	return c.Value, nil
}

func parseTokenFromAuthHeader(r *http.Request) (string, error) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", errors.New("no auth header")
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
		return "", errors.New("bad auth header")
	}
	return parts[1], nil
}

func parseLoginFromToken(raw string) (string, error) {
	conf := config.AppConfig
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok || t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(conf.JWTSecretKey), nil
	})
	if err != nil || !token.Valid {
		return "", errors.New("invalid token")
	}
	return claims.Login, nil
}
