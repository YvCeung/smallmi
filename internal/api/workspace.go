package api

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/YvCeung/smallmi/internal/rbac"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type workspace struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	Role        rbac.Role `json:"role" gorm:"->"`
}

type workspaceHandler func(*gorm.DB, *http.Request) (any, error)

func accessible(db *gorm.DB, u user) *gorm.DB {
	query := db.Table("workspaces w").Joins("LEFT JOIN workspace_members m ON m.workspace_id=w.id AND m.user_id=?", u.ID).
		Select("w.*, coalesce(m.role,'') AS role")
	if !u.IsPlatformAdmin {
		query = query.Where("m.user_id IS NOT NULL")
	}
	return query
}

func (s *server) scope(action string, fn workspaceHandler) endpoint {
	return func(_ http.ResponseWriter, r *http.Request) (any, error) {
		id, err := workspaceID(r)
		if err != nil {
			return nil, err
		}
		p := current(r)
		var result any
		execute := func(db *gorm.DB) error {
			// 空间写操作串行校验角色，避免转让和降权时使用旧权限。
			if r.Method == http.MethodPost {
				lock := db.Table("workspaces").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Scan(&struct{ ID string }{})
				if lock.Error != nil {
					return lock.Error
				}
				if lock.RowsAffected == 0 {
					return forbidden
				}
			}
			var space workspace
			q := accessible(db, p.User).Where("w.id=?", id).Scan(&space)
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected == 0 || (!p.User.IsPlatformAdmin && !space.Role.Allows(action)) {
				return forbidden
			}
			p.WorkspaceID, p.Role = id, space.Role
			var err error
			result, err = fn(db, withPrincipal(r, p))
			return err
		}
		db := s.db.WithContext(r.Context())
		if r.Method == http.MethodPost {
			err = db.Transaction(execute)
		} else {
			err = execute(db)
		}
		return result, err
	}
}

func (s *server) list(_ http.ResponseWriter, r *http.Request) (any, error) {
	spaces := []workspace{}
	err := accessible(s.db.WithContext(r.Context()), current(r).User).Order("w.created_at DESC,w.id").Scan(&spaces).Error
	return spaces, err
}

func detail(db *gorm.DB, r *http.Request) (any, error) {
	p := current(r)
	var space workspace
	err := accessible(db, p.User).Where("w.id=?", p.WorkspaceID).Take(&space).Error
	return space, err
}

type workspaceInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func readWorkspace(r *http.Request) (workspaceInput, error) {
	var in workspaceInput
	if err := decode(r, &in); err != nil {
		return in, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 64 || utf8.RuneCountInString(in.Description) > 500 {
		return in, invalid
	}
	return in, nil
}

func (s *server) create(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, err := readWorkspace(r)
	if err != nil {
		return nil, err
	}
	ws := workspace{ID: uuid.NewString(), Name: in.Name, Description: in.Description, CreatedBy: current(r).User.ID, Role: rbac.Owner}
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("workspaces").Create(&ws).Error; err != nil {
			return err
		}
		return tx.Exec("INSERT INTO workspace_members(workspace_id,user_id,role) VALUES(?,?,'owner')", ws.ID, ws.CreatedBy).Error
	})
	return ws, err
}

func update(db *gorm.DB, r *http.Request) (any, error) {
	in, err := readWorkspace(r)
	if err != nil {
		return nil, err
	}
	return nil, db.Exec("UPDATE workspaces SET name=?,description=? WHERE id=?", in.Name, in.Description, current(r).WorkspaceID).Error
}

func deleteWorkspace(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if decode(r, &in) != nil || in.ID != current(r).WorkspaceID {
		return nil, invalid
	}
	return nil, db.Exec("DELETE FROM workspaces WHERE id=?", current(r).WorkspaceID).Error
}
