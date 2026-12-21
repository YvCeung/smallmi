package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"

	"github.com/YvCeung/smallmi/config"
	"github.com/YvCeung/smallmi/internal/auth"
	"github.com/YvCeung/smallmi/internal/rbac"
	"github.com/YvCeung/smallmi/internal/runtime/llm"
	"github.com/YvCeung/smallmi/internal/snowflake"
	"gorm.io/gorm"
)

type workspaceModel struct {
	name    string
	gateway *llm.Gateway
}

type server struct {
	db            *gorm.DB
	jwt           config.JWTConfig
	models        map[string]workspaceModel
	hashes        chan struct{}
	dummyPassword string
}

type endpoint func(http.ResponseWriter, *http.Request) (any, error)

func New(db *gorm.DB, cfg *config.Config) (http.Handler, error) {
	models := make(map[string]workspaceModel, len(cfg.Models))
	for workspaceID, m := range cfg.Models {
		gateway, err := llm.NewGateway(config.Config{
			LLMAPIKey:  m.APIKey,
			LLMBaseURL: strings.TrimSuffix(m.Endpoint, "/chat/completions"),
			LLMModel:   m.Name,
			LLMTimeout: cfg.LLMTimeout,
		})
		if err != nil {
			return nil, fmt.Errorf("工作空间 %s 初始化模型网关失败: %w", workspaceID, err)
		}
		models[workspaceID] = workspaceModel{name: m.Name, gateway: gateway}
	}
	s := &server{db: db, jwt: cfg.JWT, models: models, hashes: make(chan struct{}, 4), dummyPassword: auth.HashPassword(newToken())}
	mux := http.NewServeMux()
	register := func(route string, fn endpoint) { mux.HandleFunc(route, fn.serve) }
	register("POST /api/v1/auth/register", s.register)
	register("POST /api/v1/auth/login", s.login)
	register("POST /api/v1/auth/refresh", s.refresh)
	register("POST /api/v1/auth/logout", s.logout)
	register("GET /api/v1/user/info", s.authenticate(func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return current(r).User, nil
	}))
	register("GET /api/v1/workspace/list", s.authenticate(s.list))
	register("POST /api/v1/workspace/create", s.authenticate(s.create))
	scoped := func(route, action string, fn workspaceHandler) {
		register(route, s.authenticate(s.scope(action, fn)))
	}
	scoped("GET /api/v1/workspace/detail", "workspace:read", detail)
	scoped("POST /api/v1/workspace/update", "workspace:update", update)
	scoped("POST /api/v1/workspace/delete", "workspace:delete", deleteWorkspace)
	scoped("POST /api/v1/workspace/transfer", "workspace:transfer", transfer)
	scoped("GET /api/v1/workspace/member/list", "member:list", members)
	scoped("POST /api/v1/workspace/member/invite", "member:invite", invite)
	scoped("POST /api/v1/workspace/member/update-role", "member:update-role", changeRole)
	scoped("POST /api/v1/workspace/member/remove", "member:remove", remove)
	scoped("GET /api/v1/audit/list", "audit:list", audits)
	s.registerCatalog(scoped)
	return http.NewCrossOriginProtection().Handler(mux), nil
}

type failure struct {
	status  int
	message string
}

func (f failure) Error() string { return f.message }

var (
	unauthorized = failure{401, "请重新登录"}
	forbidden    = failure{403, "没有操作权限"}
	missing      = failure{404, "资源不存在"}
	invalid      = failure{400, "请检查请求参数"}
)

func (fn endpoint) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if r.Method == http.MethodPost {
		// 仅接受同源 JSON 写请求。
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			writeError(w, failure{415, "请使用 JSON 请求"})
			return
		}
	}
	value, err := fn(w, r)
	if err != nil {
		var f failure
		switch {
		case errors.As(err, &f):
		case errors.Is(err, gorm.ErrRecordNotFound):
			f = missing
		case errors.Is(err, gorm.ErrDuplicatedKey):
			f = failure{409, "记录已存在"}
		default:
			log.Printf("request failed %s (%T)", r.URL.Path, err)
			f = failure{500, "服务暂时不可用"}
		}
		writeError(w, f)
		return
	}
	if value == nil {
		value = struct{}{}
	}
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, f failure) {
	w.WriteHeader(f.status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": f.message})
}

func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}

type user struct {
	ID              string `json:"id"`
	Username        string `json:"username"`
	IsPlatformAdmin bool   `json:"isPlatformAdmin"`
}

type principal struct {
	User           user
	LoginSessionID string
	WorkspaceID    string
	Role           rbac.Role
	event          *auditEvent
}
type principalKey struct{}

func current(r *http.Request) principal { return r.Context().Value(principalKey{}).(principal) }
func withPrincipal(r *http.Request, p principal) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), principalKey{}, p))
}

func (s *server) authenticate(next endpoint) endpoint {
	return func(w http.ResponseWriter, r *http.Request) (any, error) {
		scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			return nil, unauthorized
		}
		c, err := auth.Parse(s.jwt, token)
		if err != nil {
			return nil, unauthorized
		}
		var u struct {
			ID, Username            string
			IsPlatformAdmin, Active bool
		}
		err = s.db.WithContext(r.Context()).Table("users u").
			Select("u.id, u.username, u.is_platform_admin, u.active").
			Joins("JOIN user_login_sessions s ON s.user_id=u.id").
			Where("u.id=? AND s.id=? AND s.revoked_at IS NULL AND s.expires_at>now()", c.Subject, c.LoginSessionID).Take(&u).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, unauthorized
		}
		if err != nil {
			return nil, err
		}
		if !u.Active {
			return nil, forbidden
		}
		return next(w, withPrincipal(r, principal{User: user{u.ID, u.Username, u.IsPlatformAdmin}, LoginSessionID: c.LoginSessionID}))
	}
}

func workspaceID(r *http.Request) (string, error) {
	h, q := r.Header.Values("X-Workspace-ID"), r.URL.Query()["workspace_id"]
	if len(h) > 1 || len(q) > 1 || len(h) == 1 && len(q) == 1 && h[0] != q[0] {
		return "", invalid
	}
	id := r.Header.Get("X-Workspace-ID")
	if id == "" && len(q) > 0 {
		id = q[0]
	}
	if !snowflake.Valid(id) {
		return "", failure{400, "缺少或无效的工作空间 ID"}
	}
	return id, nil
}
