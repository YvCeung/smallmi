-- 旧版表结构和测试数据，仅在隔离事务中使用。
CREATE SCHEMA migration_test;
SET LOCAL search_path TO migration_test;
SET LOCAL TIME ZONE 'UTC';

CREATE TABLE IF NOT EXISTS users (
    id uuid PRIMARY KEY,
    username varchar(48) NOT NULL UNIQUE,
    password_hash text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    is_platform_admin boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS user_login_sessions (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS sessions_expiry ON user_login_sessions(expires_at);
CREATE INDEX IF NOT EXISTS sessions_user ON user_login_sessions(user_id);

-- 保留已轮换的摘要，用于识别重放。
CREATE TABLE IF NOT EXISTS spent_refresh_tokens (
    hash bytea PRIMARY KEY,
    session_id uuid NOT NULL REFERENCES user_login_sessions(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS spent_session ON spent_refresh_tokens(session_id);

CREATE TABLE IF NOT EXISTS workspaces (
    id uuid PRIMARY KEY,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS workspace_members (
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id),
    role text NOT NULL CHECK (role IN ('owner','admin','editor','member','viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, user_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS workspace_owner ON workspace_members(workspace_id) WHERE role = 'owner';
CREATE INDEX IF NOT EXISTS members_user ON workspace_members(user_id);
CREATE TABLE IF NOT EXISTS skills (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    content text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS tools (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    operation text NOT NULL,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS agents (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    instructions text NOT NULL DEFAULT '',
    mode text NOT NULL CHECK (mode IN ('local','model')),
    published boolean NOT NULL DEFAULT false,
    created_by uuid NOT NULL REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS agent_skills (
    workspace_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    skill_id uuid NOT NULL,
    position integer NOT NULL,
    PRIMARY KEY(workspace_id,agent_id,skill_id),
    FOREIGN KEY(workspace_id,agent_id) REFERENCES agents(workspace_id,id) ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,skill_id) REFERENCES skills(workspace_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS agent_tools (
    workspace_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    tool_id uuid NOT NULL,
    position integer NOT NULL,
    PRIMARY KEY(workspace_id,agent_id,tool_id),
    FOREIGN KEY(workspace_id,agent_id) REFERENCES agents(workspace_id,id) ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,tool_id) REFERENCES tools(workspace_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED
);

-- 运行历史保留当时的名称，删除 Agent 不影响追溯。
CREATE TABLE IF NOT EXISTS agent_runs (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id uuid NOT NULL,
    agent_name text NOT NULL,
    user_id uuid NOT NULL REFERENCES users(id),
    status text NOT NULL CHECK (status IN ('running','succeeded','failed')),
    mode text NOT NULL,
    error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS runs_by_workspace ON agent_runs(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS running_by_time ON agent_runs(created_at) WHERE status='running';

-- 只记操作元数据，不保存输入、输出和凭证。
CREATE TABLE IF NOT EXISTS audit_logs (
    id uuid PRIMARY KEY,
    workspace_id uuid NOT NULL,
    user_id uuid NOT NULL REFERENCES users(id),
    action text NOT NULL,
    target_id uuid NOT NULL,
    status text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS audit_by_workspace ON audit_logs(workspace_id, created_at DESC);

INSERT INTO users(id,username,password_hash,created_at)
    VALUES ('00000000-0000-4000-8000-000000000001','old','test','2026-12-21 16:01:02.987+00');
INSERT INTO workspaces(id,name,created_by) VALUES ('00000000-0000-4000-8000-000000000002','sample','00000000-0000-4000-8000-000000000001');
INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ('00000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000001','owner');
INSERT INTO user_login_sessions(id,user_id,refresh_hash,expires_at) VALUES ('00000000-0000-4000-8000-000000000003','00000000-0000-4000-8000-000000000001','a',now());
INSERT INTO spent_refresh_tokens(hash,session_id) VALUES ('b','00000000-0000-4000-8000-000000000003');
INSERT INTO agents(id,workspace_id,name,created_by,mode) VALUES ('00000000-0000-4000-8000-000000000004','00000000-0000-4000-8000-000000000002','agent','00000000-0000-4000-8000-000000000001','local');
INSERT INTO tools(id,workspace_id,name,created_by,operation) VALUES ('00000000-0000-4000-8000-000000000005','00000000-0000-4000-8000-000000000002','tool','00000000-0000-4000-8000-000000000001','trim');
INSERT INTO skills(id,workspace_id,name,created_by,content) VALUES ('00000000-0000-4000-8000-000000000006','00000000-0000-4000-8000-000000000002','skill','00000000-0000-4000-8000-000000000001','text');
INSERT INTO agent_tools VALUES ('00000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000004','00000000-0000-4000-8000-000000000005',0);
INSERT INTO agent_skills VALUES ('00000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000004','00000000-0000-4000-8000-000000000006',0);
INSERT INTO agent_runs(id,workspace_id,agent_id,agent_name,user_id,status,mode)
    VALUES ('00000000-0000-4000-8000-000000000007','00000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000004','agent','00000000-0000-4000-8000-000000000001','succeeded','local');
INSERT INTO audit_logs(id,workspace_id,user_id,action,target_id,status)
    VALUES ('00000000-0000-4000-8000-000000000008','00000000-0000-4000-8000-000000000002','00000000-0000-4000-8000-000000000001','agent:execute','00000000-0000-4000-8000-000000000007','succeeded');
SET CONSTRAINTS ALL IMMEDIATE;
