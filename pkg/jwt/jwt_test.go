package jwt

import (
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
)

func TestUserTokenExpiresInConfiguredSeconds(t *testing.T) {
	token, err := GenerateToken(42, "test-secret", 60)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := ParseUserToken(token, "test-secret"); err != nil || id != 42 {
		t.Fatalf("valid token rejected: id=%d err=%v", id, err)
	}
	if _, err := ParseUserToken(token, "wrong-secret"); err == nil {
		t.Fatal("token with wrong secret was accepted")
	}
	if time.Now().Add(2*time.Second).Unix() >= tokenExpiry(t, token) {
		t.Fatal("token expired before configured lifetime")
	}
}

func tokenExpiry(t *testing.T, value string) int64 {
	t.Helper()
	claims := &UserClaims{}
	_, err := jwtlib.NewParser().ParseWithClaims(value, claims, func(*jwtlib.Token) (any, error) { return []byte("test-secret"), nil })
	if err != nil {
		t.Fatal(err)
	}
	return claims.ExpiresAt.Unix()
}
