# smallmi · 研发小蜜

<img src="assets/brand/logo.png" alt="研发小蜜 Logo：带代码符号的小蜜蜂" width="280">

Smallmi 是一个多工作空间的 Agent 执行平台。登录后可以创建空间、管理成员、组合工具和 Skill、发布并运行 Agent。Go 服务内嵌 Web 控制台，无需单独安装 Node.js。

## 运行

需要 Go 1.26 或更高版本和 PostgreSQL。仓库提供了用于本地开发的 PostgreSQL 17 Compose 配置。

首次运行时从模板创建本地配置。已有 `.env` 时保留原文件，按模板补齐缺失的配置。

```bash
cp -n .env.example .env
chmod 600 .env
```

模板默认连接 `127.0.0.1:5432` 上的 `dev_db`，用户名为 `postgres`。使用已有容器时，在 `.env` 中填写实际的 `DB_PASSWORD`，密码中的 `@` 直接保留。已有 `JWT_SECRET` 可继续使用，首次配置时用 `openssl rand -hex 32` 生成。直接运行 `go run ./cmd/server` 即可，避免另起容器占用同一端口。

如果尚无 PostgreSQL 实例，可以用 Compose 新建独立的本地数据库。先为 `DB_PASSWORD` 单独生成随机值，再运行以下命令。服务启动时在一个事务中执行 [script](script/) 目录内嵌的初始化脚本，按需迁移并创建表和索引。

```bash
docker compose up -d --wait postgres
go run ./cmd/server
```

打开 [本地控制台](http://localhost:8080/)，端口以 `HTTP_ADDR` 为准。注册后自动登录，点击「新建」创建工作空间，再从「空间成员」添加已注册的用户。首次注册不会自动成为平台管理员。

健康检查地址为 `/healthz`。服务收到 `SIGINT` 或 `SIGTERM` 时最多等待 5 秒。修改 `web/` 静态文件后需要重新运行 Go 服务。

## 数据库脚本与升级

建表及迁移脚本统一放在 [script/](script/)。首次升级 UUID 版本时，服务先[收集旧 ID](script/prepare_uuid.sql)，用 Go 生成对应的雪花 ID，再[迁移引用和外键](script/migrate_uuid.sql)。之后依次初始化[账号与空间](script/schema.sql)、[Agent 与审计](script/agents.sql)。只有显式注册的脚本会自动执行。修改 SQL 后重新构建 Go 服务。

- 单列业务 ID 和引用字段使用 `bigint`。[Go 雪花生成器](internal/snowflake/id.go) 在进程启动时随机选择 10 位节点号，使用 41 位毫秒时间和 12 位序号生成 ID。多进程可能选到相同节点号。遇到主键冲突时，[写入逻辑](internal/database/insert.go) 会重新生成 ID，最多重试 3 次。用户名或资源名称重复会直接报错。
- 新增记录需要显式传入 ID。成员和绑定表保留复合主键，已轮换的刷新令牌仍以摘要为主键。
- 前端、JSON、JWT 和 `X-Workspace-ID` 使用十进制字符串，例如 `"334567890012345678"`。JavaScript 中请保持字符串类型。
- `created_at` 使用 `timestamp(0)` 保存上海时间，接口中的 `createdAt` 和页面显示为 `2026-12-22 09:05:03`。登录过期和撤销时间仍为 `timestamptz`。
- 从 UUID 版本升级前，先备份数据库并停掉旧实例。新版首次启动会锁定旧表、转换 ID 和创建时间、恢复外键，失败时事务回滚。旧版访问令牌会失效，浏览器可用有效的刷新 Cookie 换取新令牌。升级后请检查所选空间。
- 如果 `WORKSPACE_MODELS` 已配置旧 UUID，先在本地保留配置副本，临时设为 `{}`。迁移后可通过下方查询对照新旧空间 ID，更新配置及外部引用并重启。新建库无需此步骤。

```sql
SELECT w.name, m.old_id, w.id
FROM workspaces w JOIN smallmi_legacy_ids m ON m.id = w.id;
```

## 认证和工作空间

- 路由按操作命名，见 [router.go](internal/api/router.go) 和 [catalog.go](internal/api/catalog.go)。GET 使用 Query，POST 使用 JSON。登录、注册接收 `username` 和 `password`，刷新和退出发送空对象 `{}`。
- 浏览器在内存中保存 15 分钟的访问令牌，并通过 `Authorization: Bearer <token>` 发送。刷新令牌使用 HttpOnly、SameSite=Strict Cookie，登录会话最长 7 天。仅本机回环地址允许 HTTP Cookie，部署时使用同源 HTTPS。
- 每次登录生成独立会话。PostgreSQL 保存刷新令牌摘要，刷新时轮换，重复使用旧令牌会撤销对应会话。每小时清理过期会话及其旧摘要。退出当前设备不影响其他设备。
- 工作空间列表和创建接口只需要登录。空间内请求使用 `X-Workspace-ID`，兼容 `workspace_id` 查询参数。缺失或冲突返回 400，非成员或权限不足返回 403，查询其他空间的成员记录返回 404。
- 创建者成为 owner，可转让或删除空间。admin 可编辑空间、管理 editor、member 和 viewer。平台管理员由数据库中的 `users.is_platform_admin` 标识，能管理全部空间。切换空间后，即使用户同时属于两个空间，也不能读取或绑定另一个空间的资源。
- 本地开发可以使用示例中的 `DB_SSLMODE=disable`。连接远程数据库时应配置 TLS。开放到公网前请确认自助注册策略并为认证接口配置限流。

新增配置项时同步维护 `config.Config` 和 `.env.example`，不要把真实密钥写入模板或提交到 Git。

## 运行第一个 Agent

1. 在「Tools」新建工具，操作选择「按行去重」。
2. 在「Skills」新建模板，填写 `变更清单 {{input}}`。模板最多使用一次 `{{input}}`，省略时输入会追加到下一行。Skill 支持导入和导出 JSON 文件。
3. 在「Agents」新建 Agent，保留「本地处理」，选择刚才的工具和 Skill。保存草稿后点击「发布」。
4. 点击「运行」，输入两行相同的文字。结果会保留一行并加上「变更清单」前缀。可在「运行记录」查看状态。

所有成员都可查看空间内的资源。member 及以上角色可运行已发布的 Agent。editor、admin 和 owner 可编辑资源、导入导出 Skill、复制及发布 Agent。修改 Agent 或它引用的资源后，需要重新发布。删除工具和 Skill 前要先解除绑定。

每次执行使用独立的运行 ID，按绑定顺序先执行工具，再套用 Skill，最后渲染本地输出模板或调用模型。运行授权仅在当前空间和 Agent 内有效，最长 30 秒。运行记录和审计日志只保留元数据，输入和输出不会写入这两张表。普通成员只能查看自己的运行记录，owner、admin 和平台管理员可以查看空间全部运行记录和审计日志。两个列表各返回最近 200 条。

## 可选模型

默认 `WORKSPACE_MODELS={}`，本地处理不调用模型。如需调用兼容 Chat Completions 的接口，在本机 `.env` 为对应工作空间填写一条配置并重启。将示例数字字符串换成工作空间列表中的 ID，填写完整接口地址、模型名和服务端密钥。仅回环地址支持 HTTP。

```dotenv
WORKSPACE_MODELS='{"334567890012345678":{"endpoint":"https://model.example.com/v1/chat/completions","name":"your-model","apiKey":""}}'
```

模型模式会将 Agent 指令和处理后的输入发送给配置的服务。控制台只读取模型名称。调用 `POST /api/v1/agent/execute` 时传入 `id`、`input` 和 `mode`。本地模式为 `local`，模型模式须明确传入 `model`。如果执行方式已变更，接口返回 409，请先重新获取详情。

## 测试

```bash
go test ./...
go vet ./...
```

为独立测试库设置 `SMALLMI_TEST_DATABASE_URL` 环境变量后，运行 `go test -count=1 ./internal/database ./internal/api` 验证旧版迁移、雪花 ID 和 PostgreSQL 集成流程。测试会初始化表结构，账号和空间操作在测试结束时回滚。未设置该变量时跳过集成测试。

## Logo

蜜蜂表达“小蜜”助手的形象，`</>` 表达软件研发。
透明背景 PNG 位于 [assets/brand/logo.png](assets/brand/logo.png)，设计说明和生成提示词见 [Logo 说明](assets/brand/README.md)。
