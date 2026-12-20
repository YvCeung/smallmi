package database

import (
	"context"
	_ "embed"
	"log"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

//go:embed schema.sql
var schema string

func CleanSessions(ctx context.Context, db *gorm.DB) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		if err := db.WithContext(ctx).Exec("DELETE FROM user_login_sessions WHERE expires_at <= now()").Error; err != nil && ctx.Err() == nil {
			log.Printf("清理过期会话失败 (%T)", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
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
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(812320180)").Error; err != nil {
			return err
		}
		return tx.Exec(schema).Error
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return db, nil
}
