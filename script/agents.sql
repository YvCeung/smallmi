CREATE TABLE IF NOT EXISTS skills (
    id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    content text NOT NULL,
    created_by bigint NOT NULL REFERENCES users(id),
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS tools (
    id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    operation text NOT NULL,
    created_by bigint NOT NULL REFERENCES users(id),
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS agents (
    id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    name varchar(64) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    instructions text NOT NULL DEFAULT '',
    mode text NOT NULL CHECK (mode IN ('local','model')),
    published boolean NOT NULL DEFAULT false,
    created_by bigint NOT NULL REFERENCES users(id),
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(workspace_id,id),
    UNIQUE(workspace_id,name)
);

CREATE TABLE IF NOT EXISTS agent_skills (
    workspace_id bigint NOT NULL,
    agent_id bigint NOT NULL,
    skill_id bigint NOT NULL,
    position integer NOT NULL,
    PRIMARY KEY(workspace_id,agent_id,skill_id),
    FOREIGN KEY(workspace_id,agent_id) REFERENCES agents(workspace_id,id) ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,skill_id) REFERENCES skills(workspace_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED
);

CREATE TABLE IF NOT EXISTS agent_tools (
    workspace_id bigint NOT NULL,
    agent_id bigint NOT NULL,
    tool_id bigint NOT NULL,
    position integer NOT NULL,
    PRIMARY KEY(workspace_id,agent_id,tool_id),
    FOREIGN KEY(workspace_id,agent_id) REFERENCES agents(workspace_id,id) ON DELETE CASCADE,
    FOREIGN KEY(workspace_id,tool_id) REFERENCES tools(workspace_id,id) ON DELETE NO ACTION DEFERRABLE INITIALLY DEFERRED
);

-- 运行历史保留当时的名称，删除 Agent 不影响追溯。
CREATE TABLE IF NOT EXISTS agent_runs (
    id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_id bigint NOT NULL,
    agent_name text NOT NULL,
    user_id bigint NOT NULL REFERENCES users(id),
    status text NOT NULL CHECK (status IN ('running','succeeded','failed')),
    mode text NOT NULL,
    error text NOT NULL DEFAULT '',
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai'),
    finished_at timestamptz
);
CREATE INDEX IF NOT EXISTS runs_by_workspace ON agent_runs(workspace_id, created_at DESC);
CREATE INDEX IF NOT EXISTS running_by_time ON agent_runs(created_at) WHERE status='running';

-- 只记操作元数据，不保存输入、输出和凭证。
CREATE TABLE IF NOT EXISTS audit_logs (
    id bigint PRIMARY KEY,
    workspace_id bigint NOT NULL,
    user_id bigint NOT NULL REFERENCES users(id),
    action text NOT NULL,
    target_id bigint NOT NULL,
    status text NOT NULL,
    created_at timestamp(0) NOT NULL DEFAULT date_trunc('second', clock_timestamp() AT TIME ZONE 'Asia/Shanghai')
);
CREATE INDEX IF NOT EXISTS audit_by_workspace ON audit_logs(workspace_id, created_at DESC);
