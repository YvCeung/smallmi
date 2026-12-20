package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/YvCeung/smallmi/internal/database"
	"github.com/google/uuid"
)

func TestWorkspaceSelector(t *testing.T) {
	id := uuid.NewString()
	for _, tt := range []struct {
		header, query string
		ok            bool
	}{
		{"", "", false}, {"invalid", "", false}, {id, "", true}, {"", id, true}, {id, id, true}, {id, uuid.NewString(), false},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		if tt.header != "" {
			r.Header.Set("X-Workspace-ID", tt.header)
		}
		if tt.query != "" {
			r.URL.RawQuery = "workspace_id=" + tt.query
		}
		got, err := workspaceID(r)
		if (err == nil) != tt.ok || tt.ok && got != id {
			t.Errorf("selector %+v: %q %v", tt, got, err)
		}
	}
}

func TestCrossOriginWrites(t *testing.T) {
	h := New(nil, config.JWTConfig{})
	for _, path := range []string{"login", "refresh", "logout"} {
		req := httptest.NewRequest("POST", "https://example.org/api/v1/auth/"+path, strings.NewReader("{}"))
		req.Header.Set("Origin", "https://other.example.org")
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		h.ServeHTTP(resp, req)
		if resp.Code != http.StatusForbidden {
			t.Errorf("%s returned %d", path, resp.Code)
		}
	}
}

func TestPostgresFlow(t *testing.T) {
	dsn := os.Getenv("SMALLMI_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("需指定独立 PostgreSQL 测试库")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	tx := db.Begin()
	defer tx.Rollback()
	h := New(tx, config.JWTConfig{Secret: strings.Repeat("t", 32), Issuer: "test", Audience: "api", AccessTTL: time.Minute, RefreshTTL: time.Hour})
	call := func(path, body, token, space string, cookie *http.Cookie, want int) *http.Response {
		t.Helper()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, "https://example.org/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if space != "" {
			req.Header.Set("X-Workspace-ID", space)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != want {
			t.Fatalf("%s got %d, want %d", path, rr.Code, want)
		}
		return rr.Result()
	}
	field := func(resp *http.Response, key string) string {
		t.Helper()
		var data map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		value, ok := data[key].(string)
		if !ok || value == "" {
			t.Fatalf("missing %s", key)
		}
		return value
	}
	createAccount := func(name string) (string, string, string, *http.Cookie) {
		t.Helper()
		body := `{"username":"` + name + `","password":"test password"}`
		id := field(call("auth/register", body, "", "", nil, 200), "id")
		resp := call("auth/login", body, "", "", nil, 200)
		c := resp.Cookies()[0]
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
			t.Fatal("unsafe cookie")
		}
		return id, body, field(resp, "accessToken"), c
	}
	name := uuid.NewString()
	_, body, owner, first := createAccount(uuid.NewString())
	uid, _, other, _ := createAccount(name)
	call("auth/login", strings.Replace(body, "test password", "bad password", 1), "", "", nil, 401)
	call("workspace/list", "", "", "", nil, 401)
	a := field(call("workspace/create", `{"name":"A"}`, owner, "", nil, 200), "id")
	b := field(call("workspace/create", `{"name":"B"}`, owner, "", nil, 200), "id")
	call("workspace/detail", "", owner, "", nil, 400)
	call("workspace/detail", "", other, a, nil, 403)
	call("workspace/member/invite", `{"username":"`+name+`","role":"admin"}`, owner, a, nil, 200)
	call("workspace/update", `{"name":"A2"}`, other, a, nil, 200)
	call("workspace/member/update-role", `{"userId":"`+uid+`","role":"owner"}`, other, a, nil, 403)
	call("workspace/update", `{"name":"B","workspaceId":"`+b+`"}`, owner, a, nil, 400)
	call("workspace/delete", `{"id":"`+a+`"}`, other, a, nil, 403)
	call("workspace/delete", `{"id":"`+b+`"}`, owner, a, nil, 400)
	target := `{"userId":"` + uid + `"}`
	call("workspace/member/remove", target, owner, b, nil, 404)
	call("workspace/member/update-role", `{"userId":"`+uid+`","role":"viewer"}`, owner, a, nil, 200)
	call("workspace/update", `{"name":"A3"}`, other, a, nil, 403)
	call("workspace/member/list", "", other, a, nil, 200)
	call("workspace/member/remove", target, owner, a, nil, 200)
	call("workspace/member/list", "", other, a, nil, 403)
	call("workspace/member/invite", `{"username":"`+name+`","role":"member"}`, owner, a, nil, 200)
	call("workspace/transfer", target, owner, a, nil, 200)
	call("workspace/delete", `{"id":"`+a+`"}`, owner, a, nil, 403)
	call("workspace/delete", `{"id":"`+a+`"}`, other, a, nil, 200)
	second := call("auth/login", body, "", "", nil, 200)
	secondToken := field(second, "accessToken")
	rotated := call("auth/refresh", "{}", "", "", first, 200)
	fresh := field(rotated, "accessToken")
	call("user/info", "", fresh, "", nil, 200)
	call("auth/refresh", "{}", "", "", first, 401)
	call("auth/refresh", "{}", "", "", rotated.Cookies()[0], 401)
	call("user/info", "", fresh, "", nil, 401)
	call("user/info", "", secondToken, "", nil, 200)
	call("auth/logout", "{}", "", "", second.Cookies()[0], 200)
	call("user/info", "", secondToken, "", nil, 401)
	if err := tx.Exec("UPDATE users SET is_platform_admin=true WHERE id=?", uid).Error; err != nil {
		t.Fatal(err)
	}
	call("workspace/detail", "", other, b, nil, 200)
	if err := tx.Exec("UPDATE users SET active=false WHERE id=?", uid).Error; err != nil {
		t.Fatal(err)
	}
	call("workspace/detail", "", other, b, nil, 403)
}
