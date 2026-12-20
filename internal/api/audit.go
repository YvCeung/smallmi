package api

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type auditEvent struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	UserID      string    `json:"userId"`
	Username    string    `json:"username" gorm:"->"`
	Action      string    `json:"action"`
	TargetID    string    `json:"targetId"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (e auditEvent) save(db *gorm.DB, status string) error {
	e.ID = uuid.NewString()
	e.Status = status
	return db.Table("audit_logs").Create(&e).Error
}

func audits(db *gorm.DB, r *http.Request) (any, error) {
	events := []auditEvent{}
	err := db.Table("audit_logs l").Select("l.*,u.username").Joins("JOIN users u ON u.id=l.user_id").
		Where("l.workspace_id=?", current(r).WorkspaceID).Order("l.created_at DESC").Limit(200).Scan(&events).Error
	return events, err
}
