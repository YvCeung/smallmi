package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
)

func TestCredentials(t *testing.T) {
	h := HashPassword("some passphrase")
	if !VerifyPassword(h, "some passphrase") || VerifyPassword(h, "bad") || VerifyPassword("", "bad") || h == HashPassword("some passphrase") {
		t.Fatal("password verification failed")
	}
	cfg := config.JWTConfig{Secret: strings.Repeat("k", 32), Issuer: "smallmi", Audience: "api", AccessTTL: time.Minute}
	uid, sid := "334567890012345678", "334567890012345679"
	raw, err := Sign(cfg, uid, sid, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(cfg, raw)
	if err != nil || c.Subject != uid || c.LoginSessionID != sid {
		t.Fatal("invalid claims", err)
	}
	for _, ids := range [][2]string{{"0", sid}, {uid, "-1"}, {uid, "invalid"}, {"9223372036854775808", sid}} {
		raw, err := Sign(cfg, ids[0], ids[1], time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(cfg, raw); err == nil {
			t.Error("接受了无效的用户或登录会话 ID")
		}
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
