package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YvCeung/smallmi/internal/auth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var usernamePattern = regexp.MustCompile(`^[\p{L}\p{N}_.-]{2,48}$`)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *server) credentials(r *http.Request, register bool) (string, error) {
	var input credentials
	if err := decode(r, &input); err != nil {
		return "", err
	}
	name := strings.ToLower(strings.TrimSpace(input.Username))
	if !usernamePattern.MatchString(name) || utf8.RuneCountInString(input.Password) < 8 || len(input.Password) > 256 {
		return "", failure{400, "用户名需 2 至 48 个字符，密码至少 8 个字符且不超过 256 字节"}
	}
	// 限制并发密码计算的内存占用。
	select {
	case s.hashes <- struct{}{}:
		defer func() { <-s.hashes }()
	default:
		return "", failure{429, "登录请求过多，请稍后重试"}
	}
	db := s.db.WithContext(r.Context())
	if register {
		id := uuid.NewString()
		err := db.Exec("INSERT INTO users (id,username,password_hash) VALUES (?,?,?)", id, name, auth.HashPassword(input.Password)).Error
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return "", failure{409, "用户名已被注册"}
		}
		return id, err
	}
	var row struct {
		ID, PasswordHash string
		Active           bool
	}
	err := db.Table("users").Select("id,password_hash,active").Where("username=?", name).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row.PasswordHash = s.dummyPassword
	} else if err != nil {
		return "", err
	}
	if !auth.VerifyPassword(row.PasswordHash, input.Password) || !row.Active {
		return "", failure{401, "用户名或密码错误"}
	}
	return row.ID, nil
}

func (s *server) register(_ http.ResponseWriter, r *http.Request) (any, error) {
	id, err := s.credentials(r, true)
	return map[string]string{"id": id}, err
}

func (s *server) login(w http.ResponseWriter, r *http.Request) (any, error) {
	id, err := s.credentials(r, false)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	sessionID := uuid.NewString()
	refresh := newToken()
	expires := now.Add(s.jwt.RefreshTTL)
	db := s.db.WithContext(r.Context())
	err = db.Exec("INSERT INTO user_login_sessions(id,user_id,refresh_hash,expires_at) VALUES(?,?,?,?)", sessionID, id, digest(refresh), expires).Error
	if err != nil {
		return nil, err
	}
	return s.issue(w, r, id, sessionID, refresh, expires)
}

func newToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

const cookieName = "smallmi_refresh"

func setCookie(w http.ResponseWriter, r *http.Request, raw string, expires time.Time) {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	local := host == "localhost" || net.ParseIP(host).IsLoopback()
	c := &http.Cookie{Name: cookieName, Value: raw, Path: "/api/v1/auth/", HttpOnly: true,
		Secure: r.TLS != nil || !local, SameSite: http.SameSiteStrictMode, Expires: expires}
	if raw == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *server) issue(w http.ResponseWriter, r *http.Request, userID, sessionID, refresh string, expires time.Time) (any, error) {
	token, err := auth.Sign(s.jwt, userID, sessionID, time.Now())
	if err != nil {
		return nil, err
	}
	setCookie(w, r, refresh, expires)
	return map[string]string{"accessToken": token}, nil
}

func (s *server) refresh(w http.ResponseWriter, r *http.Request) (any, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || cookie.Value == "" {
		return nil, unauthorized
	}
	hash := digest(cookie.Value)
	next := newToken()
	var session struct {
		ID, UserID string
		ExpiresAt  time.Time
	}
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		row := tx.Raw(`SELECT s.id,s.user_id,s.expires_at FROM user_login_sessions s
            JOIN users u ON s.user_id=u.id
            WHERE s.refresh_hash=? AND s.revoked_at IS NULL AND s.expires_at>now() AND u.active
            FOR UPDATE OF s`, hash).Scan(&session)
		if row.Error != nil {
			return row.Error
		}
		if row.RowsAffected == 0 {
			// 重用旧令牌时撤销整次登录，提交后再返回 401。
			return tx.Exec(`UPDATE user_login_sessions SET revoked_at=now()
                WHERE revoked_at IS NULL AND id=(SELECT session_id FROM spent_refresh_tokens WHERE hash=?)`, hash).Error
		}
		if err := tx.Table("spent_refresh_tokens").Create(map[string]any{
			"hash": hash, "session_id": session.ID,
		}).Error; err != nil {
			return err
		}
		return tx.Exec("UPDATE user_login_sessions SET refresh_hash=? WHERE id=?", digest(next), session.ID).Error
	})
	if err != nil {
		return nil, err
	}
	if session.ID == "" {
		return nil, unauthorized
	}
	return s.issue(w, r, session.UserID, session.ID, next, session.ExpiresAt)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) (any, error) {
	db := s.db.WithContext(r.Context())
	if r.Header.Get("Authorization") != "" {
		return s.authenticate(func(w http.ResponseWriter, r *http.Request) (any, error) {
			err := db.Exec("UPDATE user_login_sessions SET revoked_at=now() WHERE id=?", current(r).LoginSessionID).Error
			if err == nil {
				setCookie(w, r, "", time.Time{})
			}
			return nil, err
		})(w, r)
	}
	if cookie, err := r.Cookie(cookieName); err == nil {
		if err := db.Exec("UPDATE user_login_sessions SET revoked_at=now() WHERE refresh_hash=?", digest(cookie.Value)).Error; err != nil {
			return nil, err
		}
	}
	setCookie(w, r, "", time.Time{})
	return nil, nil
}
