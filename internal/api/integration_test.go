package api

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YvCeung/smallmi/config"
	"github.com/YvCeung/smallmi/internal/database"
	"github.com/YvCeung/smallmi/internal/snowflake"
)

func TestWorkspaceSelector(t *testing.T) {
	id := "334567890012345678"
	for _, tt := range []struct {
		header, query string
		ok            bool
	}{
		{"", "", false}, {"invalid", "", false}, {id, "", true}, {"", id, true}, {id, id, true}, {id, "334567890012345679", false},
		{"0", "", false}, {"-1", "", false}, {"0123", "", false}, {"9223372036854775808", "", false},
		{"5ca4aabd-6e67-4ec2-b443-118624419b17", "", false},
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
	h, err := New(nil, &config.Config{})
	if err != nil {
		t.Fatal(err)
	}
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

func onlyModelName(resp *http.Response, name string) bool {
	defer resp.Body.Close()
	var data map[string]any
	return json.NewDecoder(resp.Body).Decode(&data) == nil && len(data) == 1 && data["model"] == name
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
	cfg := &config.Config{JWT: config.JWTConfig{Secret: strings.Repeat("t", 32), Issuer: "test", Audience: "api", AccessTTL: time.Minute, RefreshTTL: time.Hour}}
	h, err := New(tx, cfg)
	if err != nil {
		t.Fatal(err)
	}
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
		if key == "id" && !snowflake.Valid(value) {
			t.Fatalf("invalid id %q", value)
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
	name := rand.Text()
	_, body, owner, first := createAccount(rand.Text())
	uid, _, other, _ := createAccount(name)
	if err := tx.SavePoint("duplicate_user").Error; err != nil {
		t.Fatal(err)
	}
	call("auth/register", body, "", "", nil, 409)
	if err := tx.RollbackTo("duplicate_user").Error; err != nil {
		t.Fatal(err)
	}
	call("auth/login", strings.Replace(body, "test password", "bad password", 1), "", "", nil, 401)
	call("workspace/list", "", "", "", nil, 401)
	a := field(call("workspace/create", `{"name":"A"}`, owner, "", nil, 200), "id")
	b := field(call("workspace/create", `{"name":"B"}`, owner, "", nil, 200), "id")
	created := field(call("workspace/detail", "", owner, a, nil, 200), "createdAt")
	var stored string
	if err := tx.Raw("SELECT created_at::text FROM workspaces WHERE id=?", a).Scan(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := time.Parse(time.DateTime, created); err != nil || len(created) != len(time.DateTime) || stored != created {
		t.Fatalf("创建时间格式不一致 %q %q", stored, created)
	}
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
	{
		asset := func(path, body string) string { return field(call(path, body, owner, a, nil, 200), "id") }
		tool := asset("tool/create", `{"name":"大写","operation":"uppercase"}`)
		call("tool/create", `{"name":"大写","operation":"trim"}`, owner, a, nil, 409)
		skill := asset("skill/create", `{"name":"前缀","content":"结果 {{input}}"}`)
		call("skill/detail?id="+skill, "", owner, b, nil, 404)
		call("agent/create", `{"name":"跨空间","toolIds":["`+tool+`"]}`, owner, b, nil, 404)
		create := `{"name":"格式化","skillIds":["` + skill + `"],"toolIds":["` + tool + `"]}`
		call("agent/create", create, other, a, nil, 403)
		agent := asset("agent/create", create)
		runBody := `{"id":"` + agent + `","input":"hello"}`
		action := `{"id":"` + agent + `"}`
		call("agent/execute", runBody, other, a, nil, 409)
		call("agent/publish", action, owner, a, nil, 200)
		call("agent/execute", runBody, owner, b, nil, 404)
		call("agent/execute", `{"id":"`+agent+`","mode":"model","input":"hello"}`, other, a, nil, 409)
		result := call("agent/execute", runBody, other, a, nil, 200)
		if got := field(result, "output"); got != "结果 HELLO" {
			t.Fatalf("wrong output %q", got)
		}
		call("audit/list", "", other, a, nil, 403)
		var events []auditEvent
		if err := json.NewDecoder(call("audit/list", "", owner, a, nil, 200).Body).Decode(&events); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, ev := range events {
			if ev.WorkspaceID != a {
				t.Fatal("cross-space audit")
			}
			if ev.UserID == uid && ev.Status == "succeeded" && ev.Action == "agent:execute" {
				found = true
			}
		}
		if !found {
			t.Fatal("missing run audit")
		}
		var history []run
		if err := json.NewDecoder(call("run/list", "", other, a, nil, 200).Body).Decode(&history); err != nil || len(history) != 1 || history[0].Output != "" {
			t.Fatal("wrong history")
		}
		stale := run{AgentID: agent, AgentName: "超时任务", UserID: uid, WorkspaceID: a, Mode: "local", Status: "running"}
		if err := database.InsertRow(tx, "agent_runs", &stale, &stale.ID); err != nil {
			t.Fatal(err)
		}
		if err := tx.Exec("UPDATE agent_runs SET created_at=created_at-interval '2 minutes' WHERE id=?", stale.ID).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.ExpireRuns(tx); err != nil {
			t.Fatal(err)
		}
		var failures int64
		err := tx.Table("agent_runs r").Joins("JOIN audit_logs l ON l.target_id=r.id AND l.workspace_id=r.workspace_id").
			Where("r.id=? AND r.status='failed' AND l.status='failed'", stale.ID).Count(&failures).Error
		if err != nil || failures != 1 {
			t.Fatal("missing timeout audit", err)
		}
		call("skill/delete", `{"id":"`+skill+`"}`, owner, a, nil, 409)
		call("skill/update", `{"id":"`+skill+`","name":"前缀","content":"新内容"}`, owner, a, nil, 200)
		call("agent/execute", runBody, other, a, nil, 409)
		call("agent/update", `{"id":"`+agent+`","name":"改名","skillIds":["9223372036854775807"]}`, owner, a, nil, 404)
		if field(call("agent/detail?id="+agent, "", owner, a, nil, 200), "name") != "格式化" {
			t.Fatal("failed update was committed")
		}
		call("agent/clone", action, owner, a, nil, 200)
		call("agent/update", `{"id":"`+agent+`","name":"模型","mode":"model"}`, owner, a, nil, 200)
		call("agent/publish", action, owner, a, nil, 409)

		var calls atomic.Int32
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempt := calls.Add(1)
			if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-provider" ||
				r.Header.Get("Cookie") != "" || r.Header.Get("X-Workspace-ID") != "" {
				t.Error("模型请求头或路径异常")
			}
			w.Header().Set("Content-Type", "application/json")
			if attempt > 1 {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"private upstream details"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"模型回复"}}]}`))
		}))
		defer upstream.Close()
		cfg.Models = map[string]config.Model{a: {
			Name: "工作空间模型", Endpoint: upstream.URL + "/v1/chat/completions", APIKey: "test-provider",
		}}
		h, err = New(tx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !onlyModelName(call("agent/options", "", owner, a, nil, 200), "工作空间模型") {
			t.Fatal("模型选项只能包含名称")
		}
		if !onlyModelName(call("agent/options", "", owner, b, nil, 200), "") {
			t.Fatal("未配置的工作空间不应继承模型")
		}
		call("agent/publish", action, owner, a, nil, 200)
		modelInput := `{"id":"` + agent + `","mode":"model","input":"hello"}`
		call("agent/execute", modelInput, owner, b, nil, 404)
		call("agent/execute", runBody, other, a, nil, 409)
		reply := call("agent/execute", modelInput, other, a, nil, 200)
		if field(reply, "output") != "模型回复" || calls.Load() != 1 {
			t.Fatal("网关调用异常")
		}
		failed := call("agent/execute", modelInput, other, a, nil, 200)
		if field(failed, "status") != "failed" || calls.Load() != 2 {
			t.Fatal("模型鉴权失败状态异常")
		}
		var storedError string
		err = tx.Table("agent_runs").Select("error").Where("workspace_id=? AND agent_id=? AND mode='model' AND status='failed'", a, agent).Scan(&storedError).Error
		if err != nil || storedError != "模型请求失败或超时" {
			t.Fatal("运行记录未正确保存脱敏错误", err)
		}
		call("agent/delete", action, owner, a, nil, 200)
	}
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
