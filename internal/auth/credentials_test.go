package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/google/uuid"
)

func TestCredentials(t *testing.T) {
	h := HashPassword("some passphrase")
	if !VerifyPassword(h, "some passphrase") || VerifyPassword(h, "bad") || VerifyPassword("", "bad") || h == HashPassword("some passphrase") {
		t.Fatal("password verification failed")
	}
	cfg := config.JWTConfig{Secret: strings.Repeat("k", 32), Issuer: "smallmi", Audience: "api", AccessTTL: time.Minute}
	uid, sid := uuid.NewString(), uuid.NewString()
	raw, err := Sign(cfg, uid, sid, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(cfg, raw)
	if err != nil || c.Subject != uid || c.LoginSessionID != sid {
		t.Fatal("invalid claims", err)
	}
	for _, field := range []string{"Issuer", "Audience", "Secret", "Expired"} {
		changed, now := cfg, time.Now()
		switch field {
		case "Issuer":
			changed.Issuer = "external"
		case "Audience":
			changed.Audience = "another"
		case "Secret":
			changed.Secret = strings.Repeat("x", 32)
		case "Expired":
			now = now.Add(-2 * time.Minute)
		}
		raw, err := Sign(changed, uid, sid, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(cfg, raw); err == nil {
			t.Errorf("accepted %s", field)
		}
	}
}
