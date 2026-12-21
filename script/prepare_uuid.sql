-- 仅升级旧版 Smallmi，整个脚本与建表操作共用事务。
DO $migration$
DECLARE
    tables text[] := ARRAY[
        'users','user_login_sessions','spent_refresh_tokens','workspaces','workspace_members',
        'agents','tools','skills','agent_skills','agent_tools','agent_runs','audit_logs'
    ];
    t record;
BEGIN
    IF to_regclass('user_login_sessions') IS NULL OR to_regclass('workspace_members') IS NULL THEN
        RAISE EXCEPTION '未找到完整的 Smallmi 登录和空间表';
    END IF;

    CREATE TEMP TABLE id_columns ON COMMIT DROP AS
        SELECT table_name, string_agg(quote_ident(column_name), ',') AS ids,
            string_agg(format('ALTER COLUMN %I TYPE bigint USING pg_temp.new_id(%I)', column_name, column_name), ', ') AS changes
        FROM information_schema.columns
        WHERE table_schema=current_schema() AND table_name=ANY(tables) AND data_type='uuid'
            AND column_name IN ('id','user_id','session_id','workspace_id','created_by','agent_id','tool_id','skill_id','target_id')
        GROUP BY table_name;

    -- 保留历史 ID 对照，包括已删除资源的审计引用。
    CREATE TABLE smallmi_legacy_ids (
        id bigint PRIMARY KEY,
        old_id uuid NOT NULL UNIQUE
    );
    CREATE TEMP TABLE old_ids (old_id uuid PRIMARY KEY) ON COMMIT DROP;
    FOR t IN SELECT * FROM id_columns ORDER BY table_name LOOP
        EXECUTE format('LOCK TABLE %I IN ACCESS EXCLUSIVE MODE', t.table_name);
        EXECUTE format('INSERT INTO old_ids(old_id)
            SELECT DISTINCT unnest(ARRAY[%s]) FROM %I ON CONFLICT (old_id) DO NOTHING', t.ids, t.table_name);
    END LOOP;
END;
$migration$;
