package api

import (
	"net/http"

	"github.com/YvCeung/smallmi/internal/database"
	"gorm.io/gorm"
)

type auditEvent struct {
	ID          string       `json:"id"`
	WorkspaceID string       `json:"workspaceId"`
	UserID      string       `json:"userId"`
	Username    string       `json:"username" gorm:"->"`
	Action      string       `json:"action"`
	TargetID    string       `json:"targetId"`
	Status      string       `json:"status"`
	CreatedAt   creationTime `json:"createdAt" gorm:"autoCreateTime:false;default:(-)"`
}

func (e auditEvent) save(db *gorm.DB, status string) error {
	e.Status = status
	return database.InsertRow(db, "audit_logs", &e, &e.ID)
}

func audits(db *gorm.DB, r *http.Request) (any, error) {
	events := []auditEvent{}
	err := db.Table("audit_logs l").Select("l.*,u.username").Joins("JOIN users u ON u.id=l.user_id").
		Where("l.workspace_id=?", current(r).WorkspaceID).Order("l.created_at DESC,l.id DESC").Limit(200).Scan(&events).Error
	return events, err
}
