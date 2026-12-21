package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/YvCeung/smallmi/internal/snowflake"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/argon2"
)

const passwordPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"

func HashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
	return passwordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key)
}

func VerifyPassword(encoded, password string) bool {
	raw, ok := strings.CutPrefix(encoded, passwordPrefix)
	s, h, found := strings.Cut(raw, "$")
	salt, err1 := base64.RawStdEncoding.DecodeString(s)
	want, err2 := base64.RawStdEncoding.DecodeString(h)
	if !ok || !found || err1 != nil || err2 != nil || len(salt) != 16 || len(want) != 32 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
	return subtle.ConstantTimeCompare(want, got) == 1
}

type Claims struct {
	jwt.RegisteredClaims
	LoginSessionID string `json:"sid"`
}

func Sign(cfg config.JWTConfig, userID, sessionID string, now time.Time) (string, error) {
	claims := Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: userID, Issuer: cfg.Issuer, Audience: jwt.ClaimStrings{cfg.Audience},
			IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(cfg.AccessTTL)),
		},
		LoginSessionID: sessionID,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.Secret))
}

func Parse(cfg config.JWTConfig, raw string) (Claims, error) {
	var c Claims
	_, err := jwt.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) { return []byte(cfg.Secret), nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(cfg.Issuer), jwt.WithAudience(cfg.Audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil {
		return Claims{}, err
	}
	if c.IssuedAt == nil || !snowflake.Valid(c.Subject) || !snowflake.Valid(c.LoginSessionID) {
		return Claims{}, errors.New("invalid login claims")
	}
	return c, nil
}
