-- Go 写完 ID 对照表后，统一转换列并恢复外键。
DO $migration$
DECLARE
    t record;
    fk record;
BEGIN
    CREATE FUNCTION pg_temp.new_id(uuid) RETURNS bigint LANGUAGE SQL STABLE STRICT AS
        'SELECT id FROM smallmi_legacy_ids WHERE old_id=$1';

    CREATE TEMP TABLE old_fks ON COMMIT DROP AS
        SELECT conrelid::regclass AS relation, conname, pg_get_constraintdef(oid) AS definition
        FROM pg_constraint
        WHERE contype='f' AND conrelid IN (SELECT quote_ident(table_name)::regclass FROM id_columns);

    FOR fk IN SELECT * FROM old_fks LOOP
        EXECUTE format('ALTER TABLE %s DROP CONSTRAINT %I', fk.relation, fk.conname);
    END LOOP;

    FOR t IN SELECT * FROM id_columns LOOP
        IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema()
                   AND table_name=t.table_name AND column_name='created_at' AND data_type='timestamp with time zone') THEN
            t.changes := t.changes || $time$,
                ALTER COLUMN created_at DROP DEFAULT,
                ALTER COLUMN created_at TYPE timestamp(0) USING date_trunc('second', created_at AT TIME ZONE 'Asia/Shanghai'),
                ALTER COLUMN created_at SET DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai')$time$;
        END IF;
        EXECUTE format('ALTER TABLE %I %s', t.table_name, t.changes);
    END LOOP;
    FOR fk IN SELECT * FROM old_fks LOOP
        EXECUTE format('ALTER TABLE %s ADD CONSTRAINT %I %s', fk.relation, fk.conname, fk.definition);
    END LOOP;
    DROP FUNCTION pg_temp.new_id(uuid);
END;
$migration$;
