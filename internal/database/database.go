package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/YvCeung/smallmi/script"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 服务中断后，将超过执行时限的任务和审计记录一并补齐。
func ExpireRuns(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var expired []struct{ ID, WorkspaceID, UserID string }
		if err := tx.Raw(`
			UPDATE agent_runs SET status='failed', finished_at=now(), error='运行中断或超时'
			WHERE status='running' AND created_at < (now() AT TIME ZONE 'Asia/Shanghai') - interval '1 minute'
			RETURNING id, workspace_id, user_id`).Scan(&expired).Error; err != nil {
			return err
		}
		for _, run := range expired {
			_, err := InsertMap(tx, "audit_logs", map[string]any{
				"workspace_id": run.WorkspaceID, "user_id": run.UserID,
				"action": "agent:execute", "target_id": run.ID, "status": "failed",
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func Maintain(ctx context.Context, db *gorm.DB) {
	sessions := time.NewTicker(time.Hour)
	runs := time.NewTicker(time.Minute)
	defer sessions.Stop()
	defer runs.Stop()
	db = db.WithContext(ctx)
	cleanSessions := func() {
		if err := db.Exec("DELETE FROM user_login_sessions WHERE expires_at <= now()").Error; err != nil && ctx.Err() == nil {
			log.Printf("清理过期会话失败 (%T)", err)
		}
	}
	expireRuns := func() {
		if err := ExpireRuns(db); err != nil && ctx.Err() == nil {
			log.Printf("更新超时任务失败 (%T)", err)
		}
	}
	cleanSessions()
	expireRuns()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sessions.C:
			cleanSessions()
		case <-runs.C:
			expireRuns()
		}
	}
}

func Open(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), TranslateError: true})
	if err != nil {
		return nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	pool.SetMaxOpenConns(20)
	pool.SetMaxIdleConns(5)
	pool.SetConnMaxLifetime(30 * time.Minute)
	err = db.Transaction(initialize)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}

func initialize(tx *gorm.DB) error {
	if err := tx.Exec("SELECT pg_advisory_xact_lock(812320180)").Error; err != nil {
		return err
	}
	for _, step := range []struct{ name, sql string }{
		{"schema", script.Schema},
		{"agents", script.Agents},
	} {
		if err := tx.Exec(step.sql).Error; err != nil {
			return fmt.Errorf("script/%s.sql: %w", step.name, err)
		}
	}
	return nil
}
