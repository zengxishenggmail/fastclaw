# HTTP API 层 (internal/setup + internal/api)

## 模块职责

对外 HTTP 的两套端点,**共用单进程单端口(默认 18953)单 mux**。`internal/setup` 是 Dashboard 后端:所有 `/api/*` 处理器 + 内嵌 Next.js 前端静态服务。`internal/api` 是 OpenAI 兼容层:`/v1/chat/completions`、`/v1/agents`、`/v1/users` + WebSocket `/ws`。两者在 `setup.Server.Run()` 里注册到同一个 mux(`s.apiServer.RegisterRoutes(mux)`)。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/setup/server.go` | **路由总表**:`Run()` 注册全部 `/api/*`;`Server` 结构体 + 一堆 `SetXxx` 依赖注入;`authMiddleware`/`requireSuperAdmin`/`optionalAuth` 包装器;`spaHandler` 前端兜底 |
| `internal/setup/handlers.go` | 通用处理器:chat(`handleChat`/`handleChatStream`/`handleChatSubscribe`)、config、status、session 增删改 |
| `internal/setup/handlers_agents.go` | agent CRUD、agent 文件、agent 系统文件、project、agent-scope 配置(56KB,最大 handler) |
| `internal/setup/handlers_admin.go` | 用户/apikey CRUD、login/logout/me、onboard、registration、admin chats(40KB) |
| `internal/setup/handlers_scoped.go` | scoped provider/channel CRUD(system/user/agent scope) |
| `internal/setup/handlers_agent_channels.go` | 每 agent 的 IM channel 连接(telegram/discord/slack/wechat/line/feishu) |
| `internal/setup/handlers_runtime.go` | coding-agent 项目运行时(up/sleep/wake/stop/preview/logs) |
| `internal/setup/handlers_cron.go` / `_skills.go` / `_tools.go` / `_plugins.go` / `_usage.go` / `_projects.go` / `_register.go` / `_channels.go` | 各自领域处理器 |
| `internal/setup/skill_install.go` | 技能安装(ClawHub/GitHub/上传) |
| `internal/api/server.go` | `api.Server` + `RegisterRoutes`(/v1/* + /ws)、`authMiddleware`、`HandleListAgents`、`buildAgentList` |
| `internal/api/openai.go` | `HandleChatCompletions`(OpenAI 兼容、流式/非流式、附件、agent 选择、app_user 切换) |
| `internal/api/users.go` | `HandleProvisionAppUser`(POST /v1/users) |
| `internal/api/websocket.go` | `HandleWebSocket`(/ws) |
| `internal/api/ratelimit.go` | 按 user 维度的 RPM 限流中间件 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `setup.Server` | `internal/setup/server.go:~70` | HTTP 门面,持有 resolver/store/auth/apiServer 等 |
| `setup.Server.Run` | `internal/setup/server.go`(Run，含全部路由注册) | 启 HTTP server、注册路由、挂前端 |
| `setup.NewServer` | `internal/setup/server.go`(NewServer) | 构造(port,bind 默认 loopback) |
| `authMiddleware`(包装器变量 `auth`) | `internal/setup/server.go` | 必须登录 |
| `requireSuperAdmin`(变量 `admin`) | `internal/setup/server.go` | 平台管理员(super_admin session 或 type=admin apikey) |
| `optionalAuth`(变量 `opt`) | `internal/setup/server.go` | 可选认证(onboarding/status) |
| `spaHandler` | `internal/setup/server.go` | 前端 SPA 兜底(含 Next.js 动态路由占位符 `_` 替换) |
| `api.Server.RegisterRoutes` | `internal/api/server.go:~64` | 注册 /v1/* + /ws |
| `api.Server.HandleChatCompletions` | `internal/api/openai.go`(HandleChatCompletions) | OpenAI 对话端点 |
| `api.Server.HandleProvisionAppUser` | `internal/api/users.go`(HandleProvisionAppUser) | 终端用户预登记 |

## /api/* 路由表(节选高频,全部见 server.go 的 Run())

| 方法 路径 | handler | auth |
|---|---|---|
| `GET /healthz` `/livez` `/readyz` | 健康检查 | 无 |
| `GET /api/status` | handleStatus | opt |
| `POST /api/login` | handleLogin | 无 |
| `POST /api/logout` | handleLogout | auth |
| `GET/PUT /api/me` | handleMe/handleUpdateMe | auth |
| `POST /api/onboard` | handleOnboard | 无 |
| `GET/POST /api/config` | handleGetConfig/handleUpdateConfig | auth |
| `POST /api/chat` | handleChat | auth |
| `POST /api/chat/stream` | handleChatStream | auth |
| `POST /api/chat/steer` | handleChatSteer | auth |
| `GET /api/chat/history` `/sessions` `/todo` | 历史/会话/todo | auth |
| `GET /api/chat/subscribe` | handleChatSubscribe(SSE) | auth(允许 ?token=) |
| `GET/POST /api/agents` | handleListAgents/handleCreateAgent | auth |
| `GET/PUT/DELETE /api/agents/{id}` | get/update/delete agent | auth |
| `GET /api/agents/{id}/files` `files.zip` `files/{path...}` | 工作区文件 | auth(GET 允许 ?token=) |
| `GET/PUT/DELETE /api/agents/{id}/system-files/{name}` | SOUL.md 等系统文件 | auth |
| `GET/POST/PATCH/DELETE /api/agents/{id}/projects[/{pid}]` | project CRUD | auth |
| `.../projects/{pid}/runtime[/up|sleep|wake]` `preview` `logs` | coding-agent 运行时 | auth |
| `GET/POST .../channels[/telegram\|discord\|slack\|wechat\|line\|feishu]` | agent IM 连接 | auth |
| `POST /api/feishu/webhook/{appId}` `POST /api/line/webhook/{accountId}` | IM 回调 | **无**(适配器内验签) |
| `GET/POST/DELETE /api/skills[/...]` | 技能 | auth(删除 admin) |
| `GET/PUT /api/plugins[/{id}]` `GET/PUT /api/tools` | 插件/工具 | admin |
| `GET/POST/PUT/DELETE /api/providers[/{id}]` `/test` | scoped provider | auth |
| `GET/POST/PUT/DELETE /api/scoped-channels[/{id}]` | scoped channel | auth |
| `GET/POST/PUT/DELETE /api/cron[/{id}]` | cron | auth |
| `GET/DELETE/PUT /api/agents/{id}/cron[/{jobId}]` | 每 agent cron | auth |
| `GET/POST/DELETE /api/apikeys[/{id}]` `/rotate` `/agents` | apikey 管理 | auth |
| `GET/POST/PUT/DELETE /api/users[/{id}]` `/password` | 用户管理 | admin |
| `POST /api/users/{id}/apikeys` `GET/POST /api/users/{id}/agents` | admin 代建 | auth(handler 内 admin-or-self) |
| `GET /api/usage` `GET /api/agents/{id}/usage` | 用量 | admin / owner |
| `GET /api/tasks` | handleListTasks | admin |

> 完整且权威的列表永远以 `internal/setup/server.go` 的 `Run()` 为准。

## /v1/* 路由表(api/server.go RegisterRoutes)

| 方法 路径 | handler | 说明 |
|---|---|---|
| `POST /v1/chat/completions` | HandleChatCompletions | OpenAI 兼容对话(可 `stream:true`);受 gatewayCfg endpoint 开关 + RPM 限流 |
| `GET /v1/agents` | HandleListAgents | 列当前 key 可访问 agent |
| `POST /v1/users` | HandleProvisionAppUser | 终端用户预登记 |
| `OPTIONS /v1/` | handleCORS | CORS 预检 |
| `/ws` | HandleWebSocket | WebSocket 网关 |

## 关键调用链 / 数据流

### /api/* 请求
```
HTTP → mux 匹配 → auth/admin/opt 包装器(server.go)
  → s.authMiddleware = s.authResolver.Middleware(auth/auth.go)
  → handler(handlers_*.go)
  → 多数 handler: userResolver.UserSpaceFor(EffectiveUserID) 取该用户 agent 管理器
  → 调 agent / store / scope
```

### /v1 对话(详见 backend-auth.md + API_KEY_GUIDE.md)
```
POST /v1/chat/completions → api.authMiddleware → auth.Middleware
  → (body.user / X-Fastclaw-End-User) SwitchToAppUser
  → userSpaceFor → resolveAgent(x-fastclaw-agent-id 或 body.agent_id 或 default)
  → CanAccessAgent 检查(超范围 404)
  → agent.HandleMessage / HandleMessageStream
```

## 扩展点

### 加一个 /api 端点
1. 在 `internal/setup/server.go` 的 `Run()` 里加一行 `mux.HandleFunc("METHOD /api/xxx", auth(s.handleXxx))`(选对包装器:auth/admin/opt)。
2. 在合适的 `handlers_*.go` 写 `func (s *Server) handleXxx(w, r)`;用 `auth.FromContext(r.Context())` 取身份,`s.userResolver.UserSpaceFor(...)` 取用户空间。
3. 前端调用封装加到 `web/src/lib/api.ts`(见 frontend.md)。
4. 改动了缓存数据(agent/config)记得调 `invalidate*`。

### 加一个 /v1 端点
1. 在 `internal/api/server.go` 的 `RegisterRoutes` 注册,套 `s.authMiddleware(rateLimitMiddleware(...))`。
2. handler 写在 `internal/api/`;用 `auth.FromContext` + `userSpaceFor`。

## 坑与注意事项

1. **路由权威在 server.go 的 Run()** —— 别凭记忆,改前先 grep 确认。
2. **三种 auth 包装器别选错**:`auth`(登录即可)/`admin`(平台管理员)/`opt`(可不登录)。`requireSuperAdmin` 名字含 admin 但实际接受 type=admin apikey(见注释)。
3. **IM webhook 端点无 fastclaw 认证**(feishu/line),靠适配器内验签;别误加 auth 包装。
4. **`?token=` 仅白名单 GET**(文件下载、chat/subscribe),其余必须 Authorization header(auth.go queryTokenAllowed)。
5. **前端是 go:embed 进二进制的**(`internal/setup/web/`),改前端要 `make build` 重新嵌入;`spaHandler` 有 Next.js 动态路由占位符 `_` 的特殊兜底逻辑。
6. **/v1 端点可被 gatewayCfg 开关关闭**(ChatCompletions/Agents 的 Enabled),默认开。
7. **同端口同 mux**:`/api` 与 `/v1` 不冲突因路径前缀不同;前端 `/` 兜底在最后注册。

## 相关检索命令
```bash
# 看全部 /api 路由及其 handler + auth 包装
grep -n "mux.HandleFunc" internal/setup/server.go

# 找某端点的 handler 实现
grep -rn "func (s \*Server) handleChatStream" internal/setup/

# 看 /v1 路由
grep -n "mux.HandleFunc" internal/api/server.go

# OpenAI 端点里 agent 怎么选
grep -n "x-fastclaw-agent-id\|resolveAgent\|CanAccessAgent" internal/api/openai.go
```
