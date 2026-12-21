package database

import (
	"crypto/rand"
	"errors"
	"os"
	"testing"

	"github.com/YvCeung/smallmi/internal/snowflake"
	"gorm.io/gorm"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("SMALLMI_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("需指定独立 PostgreSQL 测试库")
	}
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	return db
}

func TestMigrateUUID(t *testing.T) {
	tx := testDB(t).Begin()
	defer tx.Rollback()
	legacy, err := os.ReadFile("../../script/testdata/legacy.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(string(legacy)).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := initialize(tx); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	err = tx.Raw(`SELECT count(*) FROM users u
		JOIN workspace_members m ON m.user_id=u.id
		JOIN workspaces w ON w.id=m.workspace_id AND w.created_by=u.id
		JOIN smallmi_legacy_ids l ON l.id=w.id
		JOIN user_login_sessions s ON s.user_id=u.id
		JOIN spent_refresh_tokens rt ON rt.session_id=s.id
		JOIN agent_runs r ON r.workspace_id=w.id AND r.user_id=u.id
		JOIN agents ag ON ag.workspace_id=w.id AND ag.id=r.agent_id
		JOIN agent_skills sk ON sk.workspace_id=w.id AND sk.agent_id=ag.id
		JOIN skills skill ON skill.id=sk.skill_id AND skill.workspace_id=w.id
		JOIN agent_tools at ON at.workspace_id=w.id AND at.agent_id=ag.id
		JOIN tools tool ON tool.id=at.tool_id AND tool.workspace_id=w.id
		JOIN audit_logs a ON a.target_id=r.id AND a.workspace_id=w.id
		WHERE u.created_at::text='2026-12-22 00:01:02' AND m.role='owner'
		AND l.old_id='00000000-0000-4000-8000-000000000002'
		AND pg_typeof(u.id)='bigint'::regtype`).Scan(&count).Error
	if err != nil || count != 1 {
		t.Fatal("迁移后的引用或时间错误", err, count)
	}
	id, err := InsertMap(tx, "users", map[string]any{"username": "new", "password_hash": "test"})
	if err != nil || !snowflake.Valid(id) {
		t.Fatal("新建账号未分配 ID", err)
	}
	if err := tx.Exec("DELETE FROM user_login_sessions").Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Raw("SELECT count(*) FROM spent_refresh_tokens").Scan(&count).Error; err != nil || count != 0 {
		t.Fatal("迁移后级联删除失效", err)
	}
}

func TestNewSchemaUsesExplicitIDs(t *testing.T) {
	tx := testDB(t).Begin()
	defer tx.Rollback()
	if err := tx.Exec("CREATE SCHEMA fresh_test; SET LOCAL search_path TO fresh_test").Error; err != nil {
		t.Fatal(err)
	}
	if err := initialize(tx); err != nil {
		t.Fatal(err)
	}
	var count int
	err := tx.Raw(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema=current_schema() AND column_name='id'
		AND data_type='bigint' AND column_default IS NULL`).Scan(&count).Error
	if err != nil || count != 8 {
		t.Fatal("业务主键必须显式写入", err, count)
	}
}

func TestInsertRetry(t *testing.T) {
	tx := testDB(t).Begin()
	defer tx.Rollback()
	name := rand.Text()
	existing, err := InsertMap(tx, "users", map[string]any{"username": name, "password_hash": "test"})
	if err != nil {
		t.Fatal(err)
	}

	calls := 0
	firstDuplicate := func() (string, error) {
		calls++
		if calls == 1 {
			return existing, nil
		}
		return snowflake.Next()
	}
	row := func(id string) any {
		return map[string]any{"id": id, "username": "new_" + name, "password_hash": "test"}
	}
	id, err := insert(tx, "users", firstDuplicate, row)
	if err != nil || id == existing || calls != 2 {
		t.Fatal("主键冲突未重试", err, calls)
	}

	calls = 0
	alwaysDuplicate := func() (string, error) {
		calls++
		return existing, nil
	}
	_, err = insert(tx, "users", alwaysDuplicate, func(id string) any {
		return map[string]any{"id": id, "username": "other_" + name, "password_hash": "test"}
	})
	if !errors.Is(err, errIDConflict) || calls != idAttempts {
		t.Fatal("主键冲突未按上限停止", err, calls)
	}

	var count int64
	if err := tx.Table("users").Where("id IN ?", []string{id, existing}).Count(&count).Error; err != nil || count != 2 {
		t.Fatal("冲突后事务异常", err, count)
	}
	calls = 0
	_, err = insert(tx, "users", func() (string, error) {
		calls++
		return snowflake.Next()
	}, row)
	if !errors.Is(err, gorm.ErrDuplicatedKey) || calls != 1 {
		t.Fatal("用户名重复不应重试", err, calls)
	}
}
