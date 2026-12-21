package database

import (
	"errors"

	"github.com/YvCeung/smallmi/internal/snowflake"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const idAttempts = 4

var errIDConflict = errors.New("雪花 ID 多次冲突")

func InsertMap(db *gorm.DB, table string, values map[string]any) (string, error) {
	return insert(db, table, snowflake.Next, func(id string) any {
		values["id"] = id
		return &values
	})
}

func InsertRow(db *gorm.DB, table string, row any, id *string) error {
	_, err := insert(db, table, snowflake.Next, func(value string) any {
		*id = value
		return row
	})
	return err
}

func insert(db *gorm.DB, table string, next func() (string, error), row func(string) any) (string, error) {
	// 仅忽略主键冲突，避免中止事务或吞掉业务唯一约束错误。
	conflict := clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}
	for range idAttempts {
		id, err := next()
		if err != nil {
			return "", err
		}
		result := db.Table(table).Clauses(conflict).Create(row(id))
		if result.Error != nil {
			return "", result.Error
		}
		if result.RowsAffected == 1 {
			return id, nil
		}
	}
	return "", errIDConflict
}
