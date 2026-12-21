package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/YvCeung/smallmi/internal/rbac"
	"github.com/YvCeung/smallmi/internal/snowflake"
	"gorm.io/gorm"
)

type member struct {
	UserID    string       `json:"userId"`
	Username  string       `json:"username"`
	Role      rbac.Role    `json:"role"`
	CreatedAt creationTime `json:"createdAt" gorm:"autoCreateTime:false;default:(-)"`
}

func members(db *gorm.DB, r *http.Request) (any, error) {
	rows := []member{}
	err := db.Table("workspace_members m").Joins("JOIN users u ON u.id=m.user_id").
		Select("m.user_id,u.username,m.role,m.created_at").Where("m.workspace_id=?", current(r).WorkspaceID).
		Order("m.created_at,m.user_id").Scan(&rows).Error
	return rows, err
}

func (p principal) canManage(role rbac.Role) bool {
	if p.User.IsPlatformAdmin {
		return rbac.Owner.CanManage(role)
	}
	return p.Role.CanManage(role)
}

func invite(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		Username string    `json:"username"`
		Role     rbac.Role `json:"role"`
	}
	if decode(r, &in) != nil || !in.Role.Valid() {
		return nil, invalid
	}
	p := current(r)
	if !p.canManage(in.Role) {
		return nil, forbidden
	}
	var added member
	result := db.Raw(`INSERT INTO workspace_members(workspace_id,user_id,role)
        SELECT ?,id,? FROM users WHERE username=? AND active RETURNING user_id`, p.WorkspaceID, in.Role, strings.ToLower(strings.TrimSpace(in.Username))).Scan(&added)
	if errors.Is(result.Error, gorm.ErrDuplicatedKey) {
		return nil, failure{409, "该用户已在当前空间"}
	}
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, failure{404, "未找到可加入的用户"}
	}
	p.event.TargetID = added.UserID
	return nil, nil
}

func memberRole(db *gorm.DB, p principal, userID string) (rbac.Role, error) {
	if !snowflake.Valid(userID) {
		return "", invalid
	}
	var row member
	p.event.TargetID = userID
	err := db.Table("workspace_members").Select("role").Where("workspace_id=? AND user_id=?", p.WorkspaceID, userID).Take(&row).Error
	return row.Role, err
}

func changeRole(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		UserID string    `json:"userId"`
		Role   rbac.Role `json:"role"`
	}
	if decode(r, &in) != nil || !in.Role.Valid() {
		return nil, invalid
	}
	p := current(r)
	old, err := memberRole(db, p, in.UserID)
	if err != nil {
		return nil, err
	}
	if !p.canManage(old) || !p.canManage(in.Role) {
		return nil, forbidden
	}
	return nil, db.Exec("UPDATE workspace_members SET role=? WHERE workspace_id=? AND user_id=?", in.Role, p.WorkspaceID, in.UserID).Error
}

func remove(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		UserID string `json:"userId"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p := current(r)
	old, err := memberRole(db, p, in.UserID)
	if err != nil {
		return nil, err
	}
	if !p.canManage(old) {
		return nil, forbidden
	}
	return nil, db.Exec("DELETE FROM workspace_members WHERE workspace_id=? AND user_id=?", p.WorkspaceID, in.UserID).Error
}

func transfer(db *gorm.DB, r *http.Request) (any, error) {
	var in struct {
		UserID string `json:"userId"`
	}
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	p := current(r)
	role, err := memberRole(db, p, in.UserID)
	if err != nil {
		return nil, err
	}
	if role == rbac.Owner {
		return nil, invalid
	}
	if err := db.Exec("UPDATE workspace_members SET role='admin' WHERE workspace_id=? AND role='owner'", p.WorkspaceID).Error; err != nil {
		return nil, err
	}
	result := db.Exec(`UPDATE workspace_members m SET role='owner' FROM users u
        WHERE m.workspace_id=? AND m.user_id=? AND u.id=m.user_id AND u.active`, p.WorkspaceID, in.UserID)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, invalid
	}
	return nil, nil
}
