# 数据持久层 — internal/store

## 模块职责

`internal/store` 是 FastClaw 的唯一数据持久层,定义了 `Store` 接口及其 SQL 实现 `DBStore`。它负责全部表的 DDL 迁移、CRUD 操作、FTS 全文索引,同时抹平 SQLite 与 PostgreSQL 的方言差异,对外暴露统一接口。所有上层包(gateway、agent、channels、scheduler)只通过 `Store` 接口读写数据,不直接操作 `*sql.DB`。

## 关键文件

| 相对路径 | 职责 |
|---------|------|
| `internal/store/store.go` | `Store` 接口定义 + 全部 Record 类型 + `computeConfigScope` + `StorageConfig` |
| `internal/store/database.go` | `DBStore` 实现:迁移、CRUD、scan 辅助函数(3380+ 行) |
| `internal/store/factory.go` | `New()` 工厂:根据 `StorageConfig` 创建 SQLite/Postgres 实例并自动迁移 |
| `internal/store/fts.go` | `FTSStore`:独立 SQLite FTS5 全文检索(消息搜索) |
| `internal/store/chatterctx.go` | `WithChatterUserID` / `ChatterUserIDFromContext` ctx 辅助 |

## 核心类型与符号

| 符号名 | 文件:行号 | 作用 |
|--------|-----------|------|
| `Store` (interface) | store.go:28 | 全部持久化操作的统一契约 |
| `DBStore` (struct) | database.go:24 | `Store` 的唯一生产实现(内含 `*sql.DB` + `dialect`) |
| `NewDBStore` | database.go:27 | 打开数据库连接、配置连接池 |
| `New` (factory) | factory.go:14 | 根据 StorageConfig 选择后端、拼 DSN、执行 Migrate |
| `Migrate` | database.go:75 | 执行全部迁移(DDL + 幂等 ALTER) |
| `migrationSQL` | database.go:1176 | 返回所有 CREATE TABLE / INDEX 语句 |
| `computeConfigScope` | store.go:542 | 从 (userID, agentID) 推导 scope 标签 |
| `ph` | database.go:1552 | 方言占位符(`$N` vs `?`) |
| `scanUser` | database.go:1573 | 典型 scan 辅助模板 |
| `isUniqueViolation` | database.go:3364 | 跨方言唯一冲突检测 |
| `FTSStore` | fts.go:12 | 独立 SQLite FTS5 索引 |
| `WithChatterUserID` | chatterctx.go:18 | 通过 ctx 传递 chatter 身份 |

## 完整表清单

| 表名 | 主键 | 关键列 | 作用 |
|------|------|--------|------|
| `users` | `id` | username, email, role, apikey_id, external_id, agent_quota | 人类用户 + app_user |
| `web_sessions` | `sid` | user_id, expires_at | Cookie 登录态 |
| `apikeys` | `id` | user_id, key_hash, type(admin/user/agent) | API 密钥 |
| `apikey_agents` | `(apikey_id, agent_id)` | — | API Key↔Agent M:N 权限 |
| `agents` | `id` | user_id, name, config(JSON), is_public | Agent 注册表 |
| `sessions` | `(user_id, agent_id, session_key)` | channel, account_id, chat_id, project_id, messages(JSON), chatter_user_id | 会话(LLM 工作集) |
| `session_messages` | `(user_id, agent_id, session_key, seq)` | role, content, origin, chatter_user_id | 追加式完整消息归档 |
| `session_events` | `(user_id, agent_id, session_key, seq)` | type, data(JSON), chatter_user_id | 流式事件(断线续传) |
| `agent_files` | `(agent_id, user_id, filename)` | content | SOUL.md 等;user_id=''=模板,u_xxx=个人覆盖 |
| `configs` | `id`; UNIQUE `(kind, user_id, agent_id, name)` | kind, scope, enabled, credential_key, data(JSON) | Provider / Channel / Setting 统一配置 |
| `cron_jobs` | `id` | user_id, agent_id, schedule, enabled, next_run, failure_count | 定时任务 |
| `projects` | `(user_id, agent_id, project_id)` | name | 工作区文件夹分组 |
| `project_runtimes` | `(user_id, agent_id, project_id)` | status, preview_url, container_id | 项目实时运行容器 |
| `agent_goals` | `id`; UNIQUE `(agent_id, session_key)` | objective, status, token_budget | /goal 持久目标 |
| `token_usage_daily` | `(day, user_id, agent_id, session_key, provider, model)` | input_tokens, output_tokens, request_count | Token 用量统计 |
| `channel_leases` | `(channel, account_id)` | holder_id, expires_at | 频道轮询单例锁 |
| `messages_content` (FTS) | `id` (auto) | content, agent_id, chat_id | FTS5 内容表(fts.go:41) |
| `messages_fts` (virtual) | — | — | FTS5 虚拟表 |

## 关键调用链 / 数据流

### 启动迁移

```
main() → config.Load()
  → store.New(cfg, homeDir)          (factory.go:14)
    → NewDBStore(dialect, dsn)       (database.go:27)
    → db.Migrate(ctx)                (database.go:75)
      → migrateRenameChatEventsToSessionEvents  (database.go:367)
      → 遍历 migrationSQL() 执行 CREATE IF NOT EXISTS (database.go:1176)
      → 按序调用 migrateXxx 系列幂等 ALTER  (database.go:87-152)
```

### 配置写入 (scope 推导)

```
handler.SaveConfig(req)
  → store.SaveConfig(ctx, &ConfigRecord{...})  (database.go:2633)
    → computeConfigScope(c.UserID, c.AgentID)  (store.go:542)
    → UPSERT ON CONFLICT (kind, user_id, agent_id, name)
```

### agent_files 分层读取

```
agent.loadFile("SOUL.md", userID)
  → store.GetAgentFile(ctx, agentID, userID, "SOUL.md")  (database.go:2446)
    → SQL: WHERE user_id IN (chatterID, ownerID)
           ORDER BY CASE WHEN user_id=chatter THEN 0 ELSE 1 END
           LIMIT 1
    → 用户行优先,回退到模板行
```

### 消息追加 (seq 自增)

```
agent.HandleMessage(...)
  → store.AppendSessionMessage(ctx, uid, aid, skey, msg)  (database.go:2195)
    → INSERT ... SELECT COALESCE(MAX(seq),-1)+1 FROM session_messages WHERE ...
    → chatter_user_id 从 ctx 读取 (chatterctx.go:30)
```

## 扩展点

### 新增一张表

1. 在 `migrationSQL()` (database.go:1176) 末尾追加 `CREATE TABLE IF NOT EXISTS ...` 语句
2. 若需要 ALTER 旧表(已有安装基),新增 `migrateXxx` 方法并在 `Migrate()` 尾部调用
3. 在 `store.go` 的 `Store` 接口中追加方法签名
4. 在 `database.go` 中实现方法(用 `d.ph(N)` 处理占位符差异)
5. 编写 `_test.go` 验证幂等

### 新增 Config kind

1. 在 store.go 添加 `KindXxx = "xxx"` 常量
2. 前端/CLI 调用 `SaveConfig` 时传 `Kind: KindXxx`——不需要改 schema

### 添加已有表的列

1. 写一个 `migrateXxxAddYyy` 方法,用 `tableHasColumn` 做幂等检查 (database.go:1140)
2. 在 `Migrate()` 尾部追加调用
3. 同时更新 `migrationSQL()` 中的 CREATE TABLE(新安装直接带列)
4. 更新对应的 `scanXxx`、`xxxColumns` 常量、`Save/Create` SQL

## 坑与注意事项

1. **SQLite 单写者** — `SetMaxOpenConns(1)`;WAL + busy_timeout(5000) 缓解 SQLITE_BUSY (factory.go:38-42)
2. **占位符差异** — 所有 SQL 必须用 `d.ph(N)`,Postgres 用 `$N`,SQLite 用 `?` (database.go:1552)
3. **迁移顺序敏感** — `migrateRenameChatEventsToSessionEvents` 必须在 `migrationSQL()` 之前执行,否则 CREATE IF NOT EXISTS 会抢先建空表 (database.go:75-79)
4. **configs scope 唯一写者** — `computeConfigScope` 只由 `SaveConfig` 调用;绕过它直接 INSERT 会导致 scope 列失真 (store.go:542 注释)
5. **agent_files 分层** — `GetAgentFile` 做 owner-fallback,`GetAgentFileExact` 精确查;写入永远指定 user_id (database.go:2446 vs 2478)
6. **session_messages.seq** — 原子自增通过 `SELECT COALESCE(MAX(seq),-1)+1` 实现,无需事务外序号 (database.go:2215)
7. **isUniqueViolation** — 需同时匹配 Postgres("duplicate key value") 和 SQLite("UNIQUE constraint failed") 错误字符串 (database.go:3364)
8. **FTS 是独立 DB** — `FTSStore` 打开独立 SQLite 文件,不走主 `DBStore` (fts.go:27)
9. **chatter_user_id** — 通过 `context.Value` 透传,空值 readers 回退到 user_id (chatterctx.go)

## 相关检索命令

```bash
# 查找所有迁移函数
grep -n "^func (d \*DBStore) migrate" internal/store/database.go

# 查找某张表的所有 CRUD
grep -n "sessions" internal/store/database.go | head -40

# 查看 Store 接口新增方法
grep -n "ctx context.Context" internal/store/store.go

# 查看 configs scope 相关逻辑
grep -rn "computeConfigScope\|SaveConfig" internal/store/

# 查看 FTS 表结构
grep -n "CREATE" internal/store/fts.go

# 查找某个 scan 函数
grep -n "^func scan" internal/store/database.go
```
