# FastClaw 项目导航地图(AI 开发 Agent Context)

> **这份文档是什么**:给 AI 开发 agent 用的「项目导航地图」。它不替代读代码 —— 代码才是唯一事实源,且会随时间变化。它的作用是让你**几秒内知道"该去读哪几个文件、调用链大致怎么走、改某处会牵动哪里"**,然后精准地只读那几处,而不是从零扫描整个仓库。
>
> **怎么用**:
> 1. 先读本文件第 §1–§6,建立全局心智模型。
> 2. 要改某功能时,查 §7「改 X 该看哪里」表,定位到模块。
> 3. 打开 `docs/context/` 下对应模块分篇,看该模块的详细职责、关键符号、调用链、扩展点。
> 4. 用 §8 的检索命令(grep / 符号查找)在真实代码里确认当前状态,再动手。
>
> **可信度约定**:本文所有架构论断都标注了来源 `文件:行号`(基于撰写时的代码)。行号可能随提交漂移 —— 把它当"先跳到这个文件的这一带",落地前用文件内搜索符号名核对。
>
> **特别提示(本 fork 的定制重点)**:本仓库目录名为 `fastclaw-n-shipany-tanstack`。在 `cmd/fastclaw/main.go` 的 `runGateway()` 里,coding-agent 运行时注册了两个模板:`shipany-tanstack`(DevPort 3000)和 `vite-react`(DevPort 5173)。这说明本 fork 的核心场景是「让 agent 在沙箱里跑起一个 ShipAny + TanStack 的前端项目并实时预览」。涉及该能力时重点看 `internal/runtime/` 与 `docs/coding-agent-runtime.md`。

---

## 1. 项目定位

FastClaw 是一个用 Go 写的**轻量级 AI Agent 运行时 / Agent 工厂**。它创建、管理、运行 AI agent,每个 agent 有自己的人格(SOUL.md)、记忆、技能和工具。平台负责 LLM 通信、工具执行、沙箱隔离、会话管理。

核心特征(源自 `README.md`):
- **单二进制**:Go 编译出一个 `fastclaw`,内嵌 Next.js 前端(`internal/setup/web/` 是构建产物,通过 `go:embed` 打包)。
- **多 LLM**:OpenAI / Anthropic / Ollama / OpenRouter / Groq / DeepSeek / Mistral 及任意 OpenAI 兼容 API。
- **多 agent / 多租户**:一个部署里多个 agent,多个用户,支持终端用户(app_user)数据隔离。
- **沙箱**:E2B 云沙箱 / Docker 沙箱执行工具与代码。
- **Cloud-ready**:SQLite(默认)或 Postgres;S3 兼容对象存储用于多 pod 部署。

**数据库是除磁盘技能文件夹外一切的事实源**(`README.md`)。Bootstrap 配置走 `FASTCLAW_*` 环境变量;其余运行期配置(provider、channel、设置、默认值)全部在 DB 的 `configs` 表里,通过 Dashboard 或 `fastclaw agents config` 编辑。**没有 `fastclaw.json` 配置文件**。

---

## 2. 技术栈

| 层 | 技术 | 位置 |
|---|---|---|
| 后端语言 | Go 1.25+ | `cmd/`、`internal/` |
| CLI 框架 | cobra | `cmd/fastclaw/*.go` |
| HTTP | Go 标准库 `net/http`(Go 1.22+ 路由 `mux.HandleFunc("GET /api/...")`) | `internal/setup/server.go` |
| 存储 | SQLite(默认)/ Postgres,`database/sql` 手写 SQL + 迁移 | `internal/store/` |
| 全文检索 | SQLite FTS5 | `internal/store/fts.go` |
| 前端 | Next.js 16(App Router)+ React + TypeScript | `web/src/` |
| UI 组件 | shadcn/ui(Radix)+ Tailwind | `web/src/components/ui/` |
| 前端包管理 | pnpm | `web/package.json` |
| 沙箱 | E2B SDK / Docker / boxlite | `internal/sandbox/` |
| 插件 | JSON-RPC 子进程 | `internal/plugin/` |
| MCP | Model Context Protocol(stdio + http) | `internal/mcp/` |

构建:`make build`(先构建 web bundle 再编 Go 二进制 → `bin/fastclaw`)。版本号通过 `-ldflags` 注入(见 `Makefile`、`internal/buildinfo/`)。

---

## 3. 目录地图

### 顶层
```
cmd/fastclaw/        CLI 入口 + 各子命令(main.go 是程序起点)
internal/            所有后端逻辑(28 个包,见下)
web/src/             Next.js 前端源码
skills/              内置 + 可安装的共享技能(磁盘)
plugins/             示例插件(JSON-RPC 子进程)
tools/               openclaw-plugin-bridge(Node 插件桥)
deploy/              docker / k8s / helm / multi-pod 部署清单
docs/                项目文档(coding-agent-runtime.md + 本文档的分篇)
scripts/             构建/发布脚本
Makefile             构建入口
```

### `internal/` 各包职责速查(28 包)
| 包 | 一句话职责 | 分篇 |
|---|---|---|
| `gateway/` | **中枢**:组装一切,持有 UserSpace 注册表,消费消息总线,路由 IM 消息 | [backend-gateway.md](docs/context/backend-gateway.md) |
| `agent/` | **Agent 运行时核心**:对话主循环、上下文构建、记忆、技能加载、工具注册、子 agent | [backend-agent-runtime.md](docs/context/backend-agent-runtime.md) |
| `agent/tools/` | 内置工具实现(exec/read/write/web_fetch/memory_search/cron/...) | [backend-agent-runtime.md](docs/context/backend-agent-runtime.md) |
| `setup/` | **HTTP 服务器**:所有 `/api/*` 处理器 + 内嵌前端静态服务 | [backend-http-api.md](docs/context/backend-http-api.md) |
| `api/` | OpenAI 兼容层 `/v1/*` + WebSocket | [backend-http-api.md](docs/context/backend-http-api.md) |
| `auth/` | 认证中间件:cookie session + Bearer apikey → Identity | [backend-auth.md](docs/context/backend-auth.md) |
| `users/` | 用户账号 + apikey 注册表 | [backend-auth.md](docs/context/backend-auth.md) |
| `store/` | **数据层**:DB schema、迁移、所有 CRUD | [backend-store.md](docs/context/backend-store.md) |
| `config/` | 配置加载(env + DB)、agent 配置合并、scope 链 | [backend-config-scope.md](docs/context/backend-config-scope.md) |
| `scope/` | 配置 scope 模型(system/user/agent/user-agent)、provider/channel/setting 读写、时区 | [backend-config-scope.md](docs/context/backend-config-scope.md) |
| `session/` | 会话管理:消息追加、压缩、steer、web/IM 会话 | [backend-session.md](docs/context/backend-session.md) |
| `provider/` | LLM provider:OpenAI/Anthropic 实现、流式、凭证加密 | [backend-provider.md](docs/context/backend-provider.md) |
| `toolproviders/` | 可插拔工具 provider:websearch/imagegen/tts/webfetch | [backend-provider.md](docs/context/backend-provider.md) |
| `channels/` | IM 适配器:Telegram/Discord/Slack/Feishu/LINE/WeChat/Web | [backend-channels.md](docs/context/backend-channels.md) |
| `sandbox/` | 沙箱执行池:Docker/E2B/boxlite、工作区 hydrate/sync | [backend-sandbox-runtime.md](docs/context/backend-sandbox-runtime.md) |
| `runtime/` | **coding-agent 项目运行时**:dev server + 预览 URL(ShipAny 模板) | [backend-sandbox-runtime.md](docs/context/backend-sandbox-runtime.md) |
| `skills/` | 技能安装(ClawHub/GitHub/skills.sh)、对象存储同步 | [backend-skills.md](docs/context/backend-skills.md) |
| `cron/` | 定时任务调度器 | [backend-cron-daemon.md](docs/context/backend-cron-daemon.md) |
| `taskqueue/` | 每会话串行任务队列 | [backend-cron-daemon.md](docs/context/backend-cron-daemon.md) |
| `daemon/` | 后台进程管理:PID、launchd/systemd、SIGHUP 热重载 | [backend-cron-daemon.md](docs/context/backend-cron-daemon.md) |
| `plugin/` | 插件系统:JSON-RPC 子进程、tool/provider/channel/hook 适配 | [backend-plugin-mcp.md](docs/context/backend-plugin-mcp.md) |
| `mcp/` | MCP 客户端:stdio + http | [backend-plugin-mcp.md](docs/context/backend-plugin-mcp.md) |
| `bus/` | 内部消息总线(inbound/outbound) | [backend-gateway.md](docs/context/backend-gateway.md) |
| `usage/` | token 用量计量(SQL + 内存) | [backend-misc.md](docs/context/backend-misc.md) |
| `policy/` | 工具/网络/文件系统策略引擎 | [backend-misc.md](docs/context/backend-misc.md) |
| `privacy/` | PII 扫描与脱敏 | [backend-misc.md](docs/context/backend-misc.md) |
| `workspace/` | 工作区 blob 存储抽象(localfs/s3) | [backend-misc.md](docs/context/backend-misc.md) |
| `webhook/` | 通用 webhook 接收器 | [backend-misc.md](docs/context/backend-misc.md) |
| `agentcli/` | `fastclaw agents` 命令的底层实现(直接开 store) | [cli.md](docs/context/cli.md) |
| `buildinfo/` | 版本/构建信息、部署模式判断 | [backend-misc.md](docs/context/backend-misc.md) |

> 注:`internal/` 实际有约 28 个业务包。每个分篇会列出该模块的关键文件、符号、调用链。

---

## 4. 架构分层

FastClaw 是**单进程、单 HTTP 端口(默认 18953)**的分层架构。从外到内:

```
┌─────────────────────────────────────────────────────────────┐
│ 客户端: 浏览器(Next.js UI) / IM 平台 / 第三方 App / CLI         │
└─────────────────────────────────────────────────────────────┘
            │ HTTP(18953)              │ IM webhook/轮询      │ 进程内
            ▼                          ▼                      ▼
┌─────────────────────┐   ┌──────────────────────┐
│ HTTP 层              │   │ Channels 层           │
│ setup/  /api/*       │   │ channels/ 各 IM 适配  │
│ api/    /v1/* /ws    │   │                      │
└─────────────────────┘   └──────────────────────┘
            │ auth.Middleware            │ bus.InboundMessage
            ▼                            ▼
┌─────────────────────────────────────────────────────────────┐
│ Gateway 中枢 (gateway/)                                       │
│  · UserSpace 注册表(按 user_id 缓存,30 分钟空闲驱逐)          │
│  · 消息总线消费(bus/)                                         │
│  · IM 消息路由(routing.go)                                    │
└─────────────────────────────────────────────────────────────┘
            │ UserSpaceFor(userID) → *agent.Manager
            ▼
┌─────────────────────────────────────────────────────────────┐
│ Agent 运行时 (agent/)                                         │
│  · HandleMessage / HandleMessageStream 主循环(loop.go)        │
│  · ContextBuilder 拼系统提示(context.go)                      │
│  · ToolRegistry 工具执行(tools/)                              │
│  · Memory / Session / Skills                                  │
└─────────────────────────────────────────────────────────────┘
       │ provider/        │ sandbox/         │ store/
       ▼                  ▼                  ▼
   LLM API           工具/代码执行        SQLite/Postgres
```

**关键设计**:DB 是事实源;Gateway 按 `user_id` 把"一个用户能看到的 agent + 配置"组装成一个 **UserSpace** 并缓存;每次请求经 auth 解析出 `user_id`,再 `UserSpaceFor(user_id)` 拿到该用户的 agent 管理器。多租户隔离就建立在这一层。

---

## 5. 启动链(程序怎么跑起来的)

入口 `cmd/fastclaw/main.go`:

1. **`main()`**(main.go:88)注册根命令 + 13 个子命令:
   `gateway` / `skill` / `version` / `upgrade` / `plugin` / `provider` / `sandbox` / `policy` / `daemon` / `admin` / `apikey` / `agents` / `session`。
   无子命令直接运行 = `runGateway(18953)`。

2. **`runGateway(port)`**(main.go:124)按序:
   - `config.LoadEnv()` —— 读 `FASTCLAW_*` 环境变量(`internal/config/env.go`)。
   - `agent.InstallBundledSkills()` —— 把内置技能铺到磁盘(`internal/agent/bundled_skills.go`)。
   - `daemon.WritePIDFile()` —— 写 PID(`internal/daemon/daemon.go`)。
   - **`gateway.New(env)`**(gateway.go:245)—— 组装中枢:开 store、workspace、usage、sandbox pool、provider、channels、taskqueue、bus 等。
   - `config.ScrubBootSecrets()` —— 从进程环境抹掉凭证类 env(防 LLM 通过 `/proc/<pid>/environ` 读 DSN/密钥)。
   - **`auth.NewResolver(gw.Store())`**(auth.go)—— 认证解析器。
   - **`setup.NewServer(port)`** + 一系列 `Set*` 装配:`SetTaskQueue` / `SetGatewayConfig` / `SetUserResolver`(传 `apiResolver` 适配 gateway)/ `SetStore` / `SetWorkspaceStore` / `SetUsageMeter` / `SetAuth` / `SetWebChannel` / `SetChatEvents`。
   - **`api.NewServer(...)`** + `webSrv.SetAPIServer(apiSrv)` —— OpenAI 兼容层挂进同一 server。
   - **`coderuntime.NewManager(...)`** 注册两个模板 `shipany-tanstack`(3000)/ `vite-react`(5173),再 `SetRuntimeManager` + `gw.SetProjectRuntime`(仅当能取到 HomeDir)。
   - `go webSrv.Run(ctx)` —— 启动 HTTP(`internal/setup/server.go`,阻塞在 `srv.Serve`)。
   - `gw.Run()` —— 启动总线消费 + channel 适配器(`internal/gateway/gateway.go:554`),阻塞主 goroutine。

> 装配关系记忆点:`setup.Server` 是 HTTP 门面,`gateway.Gateway` 是业务中枢,两者通过 `apiResolver`(main.go:24)解耦 —— setup 层只依赖 `api.UserResolver` 接口,不直接依赖 gateway。

---

## 6. 请求主干数据流

### 6.1 Web 对话(浏览器 → SSE 流式)
```
浏览器 POST /api/chat/stream  (web/src/lib/api.ts: sendChatStream)
  → auth.Middleware 解析 cookie/bearer → Identity → ctx 带 user_id   (auth/auth.go: Middleware/resolve)
  → setup.handleChatStream                                          (setup/handlers.go)
  → userResolver.UserSpaceFor(user_id) → *agent.Manager             (gateway/gateway.go:517 → userspace.go)
  → 选 agent → agent.HandleWebChatStream(...)                        (agent/loop.go)
  → ContextBuilder 拼系统提示(SOUL/IDENTITY/MEMORY/skills/tools)     (agent/context.go)
  → provider.ChatStream → LLM                                       (provider/openai.go | anthropic.go)
  → 工具调用循环(ToolRegistry.Execute,可能进 sandbox)               (agent/tools/registry.go, sandbox/)
  → SSE chunk 经 EventHub 推回浏览器                                 (agent/event_hub.go)
```

### 6.2 OpenAI 兼容 API(第三方 App → `/v1`)
```
POST /v1/chat/completions  (Authorization: Bearer fc_...)
  → api.authMiddleware → auth.Middleware                            (api/server.go, auth/auth.go)
  → (可选) X-Fastclaw-End-User / body.user → SwitchToAppUser 惰性 mint app_user  (auth/auth.go:262)
  → userSpaceFor(r) → resolveAgent(x-fastclaw-agent-id)             (api/openai.go)
  → apikey ACL 检查 CanAccessAgent(超出范围返回 404)                 (auth/auth.go)
  → agent.HandleMessage / HandleMessageStream                       (agent/loop.go)
  → 返回 OpenAI 形状 JSON / SSE
```
详见 `API_KEY_GUIDE.md`(已存在于根目录,讲 apikey 验证与调用)。

### 6.3 IM 消息(Telegram 等 → agent)
```
IM 平台 webhook/轮询 → channels 适配器收到消息                      (channels/telegram.go 等)
  → bus.InboundMessage 投递到消息总线                               (bus/bus.go)
  → gateway 消费 → routing.go: HandleMessage                        (gateway/routing.go)
  → resolveChatter / resolveChannelOwner 定位 user + agent           (gateway/routing.go)
  → UserSpaceFor → agent.HandleMessage                              (agent/loop.go)
  → 回复经 channel 适配器 Send 回 IM 平台                            (channels/manager.go: dispatchOutbound)
```

### 6.4 定时任务(cron 自触发对话)
```
cron.Scheduler 轮询 DB cron_jobs 到期任务                           (cron/scheduler.go)
  → 构造 InboundMessage 投总线 → 同 6.3 路由                         (gateway/routing.go)
  → 回复经 cron_jobs 行记录的 channel/chat_id 路由回去
```

---

## 7. 核心概念(改代码前必须理解的 6 个模型)

### 7.1 数据模型(DB schema)
全部 schema 在 `internal/store/database.go` 的 `migrationSQL`(约 1187 行起);FTS 表在 `internal/store/fts.go`。主要表:

| 表 | 主键 | 作用 |
|---|---|---|
| `users` | `id` | 用户账号。`role`=super_admin/user/app_user;`apikey_id`+`external_id` 标识 app_user;`agent_quota` 限额 |
| `web_sessions` | `sid` | 浏览器登录 session(cookie 后端) |
| `apikeys` | `id` | API key。`type`=admin/user/agent;只存 `key_hash`(SHA256) |
| `apikey_agents` | `(apikey_id, agent_id)` | agent 类型 key 的显式 ACL |
| `agents` | `id` | agent 记录。`config` 列存 JSON 配置;`is_public` 控制公开 chat |
| `sessions` | `(user_id, agent_id, session_key)` | 会话。LLM 工作集(压缩后);`channel/account_id/chat_id` 三元组定位 IM 会话;`chatter_user_id` 实际参与者 |
| `session_messages` | `(user_id, agent_id, session_key, seq)` | 追加式全量历史(压缩不动它,审计/恢复用) |
| `session_events` | `(..., seq)` | 实时事件流(content chunk/tool_call/done),断线重连用 |
| `agent_files` | `(agent_id, user_id, filename)` | agent 系统文件(SOUL.md 等)。见 §7.3 |
| `configs` | `id` + UNIQUE`(kind,user_id,agent_id,name)` | 所有运行期配置(provider/channel/setting)。见 §7.2 |
| `cron_jobs` | `id` | 定时任务 |
| `projects` | `(user_id, agent_id, project_id)` | 工作区文件夹,分组会话 |
| `project_runtimes` | `(user_id, agent_id, project_id)` | coding-agent 实时运行实例(dev server+预览),1:1 于 project |
| `agent_goals` | `id` + UNIQUE`(agent_id, session_key)` | `/goal` 持久目标 |
| `token_usage_daily` | 六元组 | 用量计量 |
| `channel_leases` | — | 轮询/长连 channel 的分布式租约(多 pod 防重) |
| `messages_content` | FTS5 | 消息全文检索(`memory_search` 工具用) |

### 7.2 配置 scope 模型(四象限)—— 整个项目最重要的概念之一
`configs` / `agent_files` / `sessions` 都用 **`(user_id, agent_id)` 二元组**编码归属,**不再用单独的 scope 字段**。映射逻辑见 `internal/store/store.go:542` `computeConfigScope` 和 `internal/scope/scope.go:60` `ScopeFromOwnership`:

| `(user_id, agent_id)` | scope 标签 | 含义 |
|---|---|---|
| `('', '')` | `system` | 全局 / 平台级(super_admin 管) |
| `(X, '')` | `user` | 用户 X 的私有配置 |
| `('', Y)` | `agent` | agent Y 的"官方"配置(用 Y 的人都继承) |
| `(X, Y)` | `user-agent` | 用户 X 对 agent Y 的个人覆盖(多租户关键:两个用户共用一个公开 agent 时各自绑自己的 channel) |

**继承/回退**:读取时按 agent > user > system 优先级回退(见 `internal/scope/` 的 fallback 逻辑、`internal/config/config.go` 的 `Chain`/`MergedAgentConfig`)。这就是 README 里说的"非 admin 用户看到 admin 共享资源为 `Inherited`,可叠加自己的私有覆盖"。

### 7.3 agent_files 的模板/覆盖模型
同样用 `user_id` 区分(`database.go` agent_files 表注释):
- `user_id=''` —— 共享**模板**(agent owner 在 Customize 页编辑,所有 chatter 可见)。
- `user_id=u_xxx` —— 该用户的**个人副本**(USER.md / MEMORY.md,或个性化覆盖)。
- 读路径:`user_id IN (chatter, '') ORDER BY user_id DESC LIMIT 1` —— 用户专属行优先,缺失回退模板。

这是"公开 agent 多人聊"能做到 SOUL/IDENTITY 共享、而 memory/USER.md 各自隔离的底层机制。

### 7.4 多租户 / app_user
- 第三方 App 用一把 **`type=user`** 的 apikey,每请求带 `X-Fastclaw-End-User: <你的用户id>`(或 OpenAI body 的 `user` 字段)。
- `auth.SwitchToAppUser`(auth.go:262)惰性 mint 一个内部 user,键为 `(apikey owner 账号, external_id)` —— 绑 owner 而非 key,所以 rotate key 不丢映射。
- 此后该终端用户的 session/memory/agent_files 全部按内部 user 隔离。
- 详见根目录 `API_KEY_GUIDE.md`。

### 7.5 UserSpace(用户空间)
- `gateway.UserSpaceFor(userID)`(gateway.go:517 → `internal/gateway/userspace.go`)返回某用户的 `*agent.Manager` + `*config.Config`。
- 按 user_id 缓存,30 分钟空闲驱逐(userspace.go 的 evictor)。
- 配置/agent 变更后必须 `InvalidateUser` / `InvalidateAgent` / `ReloadAgents` 让缓存失效(main.go 的 apiResolver 注释详述了不失效会导致"改了 model 不生效"的坑)。

### 7.6 Identity(请求身份)
- `auth.Identity`(auth.go:35)是每个请求解析出的调用者:`UserID`/`Role`/`AuthMethod`(session|apikey)/`APIKeyType`/`APIKeyAgents`/`ActAsUserID`。
- `EffectiveUserID()`:actAs 模式下是被impersonate的用户,否则是自己。
- `CanAccessAgent` / `CanAdminPlatform` / `CanCreateAgent` 是三个核心授权判断。

---

## 8. 「改 X 该看哪里」速查表

| 你要做的改动 | 主要看这些文件 | 别忘了 |
|---|---|---|
| 加 / 改一个 LLM provider | `internal/provider/`(openai.go/anthropic.go/provider.go)、`internal/config/config.go`(provider 解析) | provider preset 在 `internal/agentcli/agentcli.go` |
| 加一个内置工具(tool) | `internal/agent/tools/`(仿 exec.go/file.go,在 registry.go `registerBuiltins` 注册) | 工具 schema、是否需 sandbox、policy 检查 |
| 加 / 改一个 IM channel | `internal/channels/`(仿 telegram.go)、`internal/gateway/channels.go`(注册)、`internal/setup/handlers_agent_channels.go`(连接 API) | 凭证校验、`channel_leases` 多 pod |
| 改对话主循环 / 工具调用循环 | `internal/agent/loop.go`(`HandleMessage`/`HandleMessageStream`) | 压缩 compaction.go、steer、事件 events.go |
| 改系统提示 / 上下文拼装 | `internal/agent/context.go`(`BuildSystemPrompt`/`BuildRuntimeContext`) | SOUL/IDENTITY/MEMORY 加载、skills summary |
| 加 / 改一个 HTTP API 端点 | `internal/setup/server.go`(路由注册)+ `internal/setup/handlers_*.go`(处理器) | auth 包装(auth/admin/optional)、前端 `web/src/lib/api.ts` |
| 改 OpenAI 兼容行为 | `internal/api/openai.go`、`internal/api/server.go` | apikey ACL、SwitchToAppUser |
| 改认证 / 权限 | `internal/auth/auth.go`、`internal/users/apikey.go`、`internal/users/account.go` | Identity 的三个 Can* 方法 |
| 改 DB 表 / 加字段 | `internal/store/database.go`(schema + 写 migrateXxx 迁移函数)、`internal/store/store.go` | 同时改 record struct、扫描函数 scanXxx |
| 改配置 scope / 继承 | `internal/scope/scope.go`、`internal/config/config.go`、`internal/store/store.go`(computeConfigScope) | 四象限语义、缓存失效 |
| 改沙箱 / 代码执行 | `internal/sandbox/`(docker/e2b/boxlite executor)、`internal/agent/tools/exec.go` | hydrate/sync、policy |
| 改 coding-agent 预览 (ShipAny) | `internal/runtime/runtime.go`、`cmd/fastclaw/main.go`(模板注册)、`internal/setup/handlers_runtime.go`、`docs/coding-agent-runtime.md` | 模板 ScaffoldCmd/DevCmd、端口映射 |
| 改技能系统 | `internal/agent/skills.go`(加载)、`internal/skills/`(安装)、`internal/agent/bundled_skills.go`(内置) | 渐进式披露、对象存储同步 |
| 改定时任务 | `internal/cron/scheduler.go`、`internal/agent/tools/cron.go`(create_cron_job 工具) | cron_jobs 表、channel 路由 |
| 改前端某页面 | `web/src/app/<route>/page.tsx`、`web/src/lib/api.ts`(API 封装) | auth-guard、agent-access-gate |
| 改插件 / MCP | `internal/plugin/`、`internal/mcp/` | JSON-RPC 协议、capability |
| 改用量统计 | `internal/usage/usage.go`、`internal/agent/goal_hook.go`(计量 hook) | token_usage_daily 表 |

---

## 9. 给 AI Agent 的检索命令清单

> 本仓库工具实测:**AST 结构搜索擅长"找定义/签名",但"找调用点(谁调用了 X)"不可靠 —— 用 `grep` 文本搜索代替**。下面是推荐姿势。

```bash
# 找某符号的定义(函数/方法/类型)
grep -rn "func.*HandleMessage" internal/agent/

# 找某函数/方法的所有调用点(反向引用,grep 最可靠)
grep -rn "SwitchToAppUser" internal/

# 找一个 HTTP 端点的处理器
grep -rn "POST /api/chat" internal/setup/server.go     # 路由 → handler 名
grep -rn "func (s \*Server) handleChatStream" internal/setup/

# 找某 DB 表的所有读写
grep -rn "agent_files" internal/store/

# 找某配置项怎么读
grep -rn "sandbox.enabled\|Sandbox.Enabled" internal/

# 找前端某 API 怎么调
grep -rn "sendChatStream\|/api/chat" web/src/

# 列一个文件的所有函数(用 code 工具的 get_document_symbols 更快)
grep -rn "^func " internal/gateway/gateway.go
```

配套的 `code` 工具(若可用):
- `search_symbols` / `lookup_symbols` —— 按名字找定义、取签名(可靠)。
- `get_document_symbols` —— 列一个文件的符号大纲(快速摸清大文件,如 loop.go 137KB)。
- `pattern_search`(定义级)—— 找符合结构的**定义**可靠;找**调用**不可靠,改用 grep。

---

## 10. 分篇文档索引(`docs/context/`)

| 分篇 | 覆盖模块 |
|---|---|
| [backend-agent-runtime.md](docs/context/backend-agent-runtime.md) | `agent/` + `agent/tools/`:对话主循环、上下文、记忆、技能加载、工具、子 agent、压缩、goal |
| [backend-http-api.md](docs/context/backend-http-api.md) | `setup/`(所有 /api/*)+ `api/`(/v1/*、ws):路由表、处理器分组 |
| [backend-auth.md](docs/context/backend-auth.md) | `auth/` + `users/`:认证链、Identity、apikey 三类型、app_user |
| [backend-gateway.md](docs/context/backend-gateway.md) | `gateway/` + `bus/`:中枢组装、UserSpace、IM 路由、热重载 |
| [backend-store.md](docs/context/backend-store.md) | `store/`:完整 schema、迁移机制、CRUD、FTS |
| [backend-config-scope.md](docs/context/backend-config-scope.md) | `config/` + `scope/`:env、agent 配置合并、scope 四象限、继承、时区 |
| [backend-session.md](docs/context/backend-session.md) | `session/`:会话管理、压缩、steer、store 适配 |
| [backend-provider.md](docs/context/backend-provider.md) | `provider/` + `toolproviders/`:LLM 实现、流式、凭证加密、可插拔工具 provider |
| [backend-channels.md](docs/context/backend-channels.md) | `channels/`:7 种 IM 适配器、manager、lease |
| [backend-sandbox-runtime.md](docs/context/backend-sandbox-runtime.md) | `sandbox/` + `runtime/`:执行池、hydrate/sync、coding-agent 预览(ShipAny) |
| [backend-skills.md](docs/context/backend-skills.md) | `skills/` + `agent` 内技能:安装源、对象存储同步、渐进式披露 |
| [backend-cron-daemon.md](docs/context/backend-cron-daemon.md) | `cron/` + `taskqueue/` + `daemon/`:调度、串行队列、进程管理 |
| [backend-plugin-mcp.md](docs/context/backend-plugin-mcp.md) | `plugin/` + `mcp/`:JSON-RPC 插件、MCP 客户端 |
| [backend-misc.md](docs/context/backend-misc.md) | `usage/` `policy/` `privacy/` `workspace/` `webhook/` `buildinfo/` |
| [frontend.md](docs/context/frontend.md) | `web/src/`:Next.js 结构、路由、api.ts、auth-guard、各页面 |
| [cli.md](docs/context/cli.md) | `cmd/fastclaw/` + `agentcli/`:13 个子命令 |

---

## 11. 命名 / 约定速记

- **ID 前缀**:user=`u_`、apikey=`k_`、agent=`agt_`、apikey token=`fc_`。
- **agent 路由 key 是 agent ID(`agt_xxx`),不是显示名**(`agent/loop.go`:`a.name=rc.ID`;`x-fastclaw-agent-id` 传 ID)。
- **配置归属永远是 `(user_id, agent_id)` 二元组**;空串有语义(见 §7.2)。
- **HTTP 路由**用 Go 1.22 语法:`mux.HandleFunc("POST /api/xxx", auth(handler))`;auth 包装分 `auth`(必须登录)/ `admin`(平台管理员)/ `opt`(可选,onboarding 用)。
- **热重载**:CLI 写操作后给 gateway 发 `SIGHUP`(`internal/gateway/reload_unix.go`);Windows 无 SIGHUP,提示手动 restart。
- **凭证安全**:boot 后 `ScrubBootSecrets` 抹环境变量;provider 凭证在 DB 里按用户密钥加密(`internal/provider/credentials.go`)。
- **测试**:`*_test.go` 与源码同目录;`make build` 前可 `go test ./...`。

---

*本总览基于撰写时源码生成,论断标注 `文件:行号`。落地前请用 §9 命令在当前代码中核对。分篇文档在 `docs/context/`。*
