CREATE TABLE IF NOT EXISTS users (
    id bigint PRIMARY KEY,
    username varchar(48) NOT NULL UNIQUE,
    password_hash text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    is_platform_admin boolean NOT NULL DEFAULT false,
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai')
);

CREATE TABLE IF NOT EXISTS user_login_sessions (
    id bigint PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai')
);

CREATE INDEX IF NOT EXISTS sessions_expiry ON user_login_sessions(expires_at);
CREATE INDEX IF NOT EXISTS sessions_user ON user_login_sessions(user_id);

-- 保留已轮换的摘要，用于识别重放。
CREATE TABLE IF NOT EXISTS spent_refresh_tokens (
    hash bytea PRIMARY KEY,
    session_id bigint NOT NULL REFERENCES user_login_sessions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS spent_session ON spent_refresh_tokens(session_id);

CREATE TABLE IF NOT EXISTS workspaces (
    id bigint PRIMARY KEY,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    created_by bigint NOT NULL REFERENCES users(id),
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai')
);

CREATE TABLE IF NOT EXISTS workspace_members (
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id),
    role text NOT NULL CHECK (role IN ('owner','admin','editor','member','viewer')),
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai'),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS workspace_owner ON workspace_members(workspace_id) WHERE role = 'owner';
CREATE INDEX IF NOT EXISTS members_user ON workspace_members(user_id);
