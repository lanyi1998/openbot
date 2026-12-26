package jwt

import (
	"errors"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
)

type UserClaims struct {
	UserID             uint64 `json:"user_id"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"must_change_password,omitempty"`
	jwtlib.RegisteredClaims
}

func GenerateToken(userID uint64, secret string, exp int64) (string, error) {
	claims := UserClaims{
		UserID: userID,
		Role:   "user",
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(time.Duration(exp) * time.Second)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now()),
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

func ParseUserToken(value, secret string) (uint64, error) {
	claims, err := ParseUserClaims(value, secret)
	if err != nil {
		return 0, err
	}
	return claims.UserID, nil
}

func ParseUserClaims(value, secret string) (*UserClaims, error) {
	claims := &UserClaims{}
	token, err := jwtlib.NewParser(jwtlib.WithValidMethods([]string{jwtlib.SigningMethodHS256.Alg()}), jwtlib.WithExpirationRequired()).ParseWithClaims(value, claims, func(*jwtlib.Token) (any, error) {
		return []byte(secret), nil
	})
	if err != nil || !token.Valid || claims.Role != "user" || claims.UserID == 0 {
		return nil, errors.New("invalid user token")
	}
	return claims, nil
}

// GenerateAdminToken issues a token for the administrator API.
func GenerateAdminToken(secret string, exp int64) (string, error) {
	return GenerateAdminTokenWithMustChange(secret, exp, false)
}

// GenerateAdminTokenWithMustChange issues an admin token that is restricted to changing the initial password.
func GenerateAdminTokenWithMustChange(secret string, exp int64, mustChangePassword bool) (string, error) {
	claims := UserClaims{
		Role:               "admin",
		MustChangePassword: mustChangePassword,
		RegisteredClaims: jwtlib.RegisteredClaims{
			Subject:   "admin",
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(time.Duration(exp) * time.Second)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now()),
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

func ParseAdminToken(value, secret string) error {
	_, err := ParseAdminTokenClaims(value, secret)
	return err
}

func ParseAdminTokenClaims(value, secret string) (*UserClaims, error) {
	claims := &UserClaims{}
	token, err := jwtlib.NewParser(jwtlib.WithValidMethods([]string{jwtlib.SigningMethodHS256.Alg()}), jwtlib.WithExpirationRequired()).ParseWithClaims(value, claims, func(*jwtlib.Token) (any, error) {
		return []byte(secret), nil
	})
	if err != nil || !token.Valid || claims.Role != "admin" {
		return nil, errors.New("invalid admin token")
	}
	return claims, nil
}
