# FastClaw API Key 验证与调用指南

> 本文档说明如何验证你创建的 API Key,如何用 curl 在命令行快速验证 key 可用、可对话,以及如何把它集成进你的应用后端(ShipAny + TanStack 代理层),并支持「每个终端用户数据隔离」。
>
> 适用部署形态:FastClaw 跑在云端 VPS,`FASTCLAW_BIND=all`(监听 `0.0.0.0`),默认端口 `18953`。
>
> 文档中所有结论均已对照源码核对(`internal/auth`、`internal/users`、`internal/api`、`internal/setup`、`internal/agent`)。

---

## 0. 一分钟速查(TL;DR)

```bash
# 约定:把下面两个变量换成你的真实值
export FC_BASE="http://<你的VPS_IP或域名>:18953"
export FC_KEY="fc_xxxxxxxx....（创建时只显示一次的明文 token）"

# 1) 验证 key 有效 + 列出该 key 能访问的 agent（拿到 agent 的 id）
curl -sS "$FC_BASE/v1/agents" \
  -H "Authorization: Bearer $FC_KEY" | jq

# 2) 跟某个 agent 对话（非流式，最直观）
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_KEY" \
  -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: <上一步拿到的 agent id, 形如 agt_xxx>" \
  -d '{"messages":[{"role":"user","content":"你好,用一句话介绍你自己"}]}' | jq
```

- 返回 `200` + agent 列表 / 对话回复 → **key 有效,链路通**。
- 返回 `401 unauthorized` → token 错了 / 没带 `Bearer` / 用户被禁用。
- 返回 `404 agent not found` → agent id 不对,或这个 key 没权限访问该 agent(见 §3 类型权限)。

---

## 1. 核心概念(先理解,再调用)

### 1.1 Key 长什么样
- 明文格式:`fc_` + 64 位十六进制字符(源码 `internal/users/apikey.go` 的 `newToken()`)。
- 服务端**只存 SHA256 哈希**,明文 token **仅在创建 / rotate 时返回一次**,丢了只能 rotate 重置。
- 列表接口里看到的是脱敏值,形如 `fc_xxxxxxxx****`(只保留前 10 位用于辨认)。

### 1.2 怎么认证
- 统一通过 HTTP 请求头:`Authorization: Bearer <明文token>`(源码 `internal/auth/auth.go` 的 `extract()`)。
- `?token=` 查询参数**只在极少数 GET 路径**放行(工作区文件下载、`/api/chat/subscribe` 这种 EventSource 场景)。`/v1/*` 和其余 `/api/*` 一律必须用 Header —— 因为 URL 里的 token 会泄漏到 Referer、浏览器历史、反代日志里。
- **后端集成请一律用 Header**,不要拼 `?token=`。

### 1.3 端口与端点布局
FastClaw 是单进程单端口(默认 `18953`)。对外 API 分两类,都在同一端口:

| 前缀 | 用途 | 认证 |
|---|---|---|
| `/v1/*` | OpenAI 兼容层,给你的 App 后端调用 | Bearer apikey |
| `/api/*` | Dashboard / 管理后台 API(建 key、列 key、管 agent 等) | Bearer apikey 或 登录 Cookie |

源码确认:`internal/setup/server.go` 的 `Run()` 里,`/api/*` 全部注册在主 mux 上,然后 `s.apiServer.RegisterRoutes(mux)` 把 `/v1/*` 注册到**同一个 mux**。所以 base URL 只有一个。

对外最常用的三个 `/v1` 端点(`internal/api/server.go`):
- `POST /v1/chat/completions` —— 跟 agent 对话(支持流式 SSE)
- `GET  /v1/agents` —— 列出当前 key 能访问的 agent
- `POST /v1/users` —— 为终端用户预先登记一个 fastclaw user_id(多租户用,见 §5)

---

## 2. 环境准备(VPS 侧确认)

你已设置 `FASTCLAW_BIND=all`,这是从公网访问的前提。开调用前再确认三点:

1. **端口可达**:VPS 安全组 / 防火墙放行 `18953`(或你映射的端口)。
   ```bash
   # 在你本地机器上探活(健康检查端点,无需认证)
   curl -sS "http://<VPS_IP>:18953/healthz"   # 期望输出: ok
   ```
2. **强烈建议加 TLS**:`FASTCLAW_BIND=all` 直接把 HTTP 暴露在公网,token 是明文 Bearer。生产请在前面挂一层 Nginx/Caddy 反代做 HTTPS(见 §8 安全建议)。
3. **拿到明文 token**:如果你在 Dashboard 建 key 时没复制下来,明文已经不可见了 —— 用 §6 的 rotate 重新生成。

---

## 3. 三种 Key 类型对比(决定能调什么)

源码 `internal/users/apikey.go` + `internal/auth/auth.go` 确认的权限模型:

| 类型 | 能访问的 agent | 能否建 agent | 能否调 `/api/admin/*` | 多租户 `X-Fastclaw-End-User` | 典型场景 |
|---|---|---|---|---|---|
| `admin` | **全部**(跨所有用户) | 能 | **能** | 能 | 平台级自动化、CI/CD、你自己的运维脚本 |
| `user` | key 所属用户名下的**所有** agent(新建的自动纳入) | 能 | 否 | **能** | SaaS 代理层、多租户 App 后端(**你的主力场景**) |
| `agent` | **仅限**显式绑定的 agent 列表 | **不能** | 否 | 能(但通常不需要) | 单一用途 bot、把某个 agent 开放给第三方 |

关键差异(都已核对源码):
- **`user` 类型**:`LookupByToken` 会在每次请求时把「该 owner 名下所有 agent」解析为可访问列表 —— 所以你**新建 agent 不用改 key 的 ACL**,下次请求自动可见。
- **`agent` 类型**:走显式 ACL(`apikey_agents` 表)。`CanCreateAgent()` 对它返回 false。`/v1/chat/completions` 里如果传了不在 ACL 内的 `x-fastclaw-agent-id`,会返回 **404**(故意不返回 403,避免泄漏「存在但你无权」的 agent)。
- **`admin` 类型**:`CanAccessAgent()` 对它直接短路返回 true,绕过 per-agent 网关;并且只有 `super_admin` 用户才能签发。

> 你说三种都会用到。建议分工:`admin` 留给运维脚本;`user` 用于你的 App 后端代理(配合终端用户隔离);`agent` 用于「只暴露某一个 bot 给外部」的窄场景。

---

## 4. 命令行快速验证(你当前要做的)

### 4.1 第一步:验证 key + 拿到 agent id

```bash
export FC_BASE="http://<VPS_IP或域名>:18953"
export FC_KEY="fc_你的明文token"

curl -sS "$FC_BASE/v1/agents" -H "Authorization: Bearer $FC_KEY" | jq
```

返回示例:
```json
{
  "agents": [
    { "id": "agt_3f9c...", "name": "agt_3f9c...", "model": "openai/gpt-4o-mini" }
  ]
}
```

> ⚠️ 重点(已核对源码 `internal/agent/loop.go` + `manager.go`):
> 这里的 `id` 就是后续对话要用的 `x-fastclaw-agent-id`。FastClaw 内部用 **agent ID(`agt_xxx`)** 做路由 key,`name` 字段返回的也是这个 ID,**不是你在 UI 里看到的显示名**。所以一律用这里返回的 `id`。

### 4.2 第二步:跟 agent 对话(非流式)

```bash
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_KEY" \
  -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -d '{
    "messages": [
      { "role": "user", "content": "你好,用一句话介绍你自己" }
    ]
  }' | jq
```

返回是标准 OpenAI 形状:
```json
{
  "id": "chatcmpl-...",
  "object": "chat.completion",
  "choices": [
    { "index": 0, "message": { "role": "assistant", "content": "我是……" }, "finish_reason": "stop" }
  ]
}
```

要点:
- agent 也可以写在 body 里:`"agent_id": "agt_xxx"`(body 优先于 header)。
- 不传 agent id 时,会落到 default agent / 第一个 agent(`resolveAgent()`)。但**显式传更可控**,建议总是带上。
- 会话连续性:加 `-H "x-fastclaw-session-key: my-session-001"`。同一个 session-key 的多次请求共享上下文;不传则每次新建临时会话。

### 4.3 第三步:流式(SSE)验证

```bash
curl -N -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_KEY" \
  -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -d '{
    "stream": true,
    "messages": [{ "role": "user", "content": "数到5,每个数字一行" }]
  }'
```

会看到一连串 `data: {...}` 的 SSE chunk,最后以 `data: [DONE]` 结束(`internal/api/openai.go` 的 `streamResponseFromAgent`)。`curl -N` 关闭缓冲才能看到逐字输出。

---

## 5. 多租户:每个终端用户数据隔离(你的核心需求)

你的 App 有很多自己的终端用户,每个人跟 agent 的**会话历史、记忆(MEMORY.md)、工作区文件**都要互相分开。FastClaw 的做法是 **`user` 类型 key + `X-Fastclaw-End-User` 头**,无需提前在 FastClaw 里给每个终端用户建账号。

### 5.1 原理(已核对 `internal/auth/auth.go` 的 `SwitchToAppUser`)

- 你用一把 **`type=user`** 的 key 认证。
- 每个请求额外带一个头:`X-Fastclaw-End-User: <你 App 里的用户ID>`(比如你数据库里的 `user_id`)。
- FastClaw 会**惰性创建(lazy mint)**一个稳定的内部 user,键为 `(api_key 的 owner 账号, external_id)`。同一个 external_id 永远映射到同一个内部 user。
- 此后这个终端用户的 sessions / memory / agent_files 全部按内部 user 分区,彼此隔离。
- 关键设计:app_user 绑定在 **api_key 的 owner 账号**上,不是 api_key 本身 —— 所以你将来 **rotate / 更换这把 key,不会丢失终端用户映射**。

### 5.2 两种传递方式(等价,选一种)

**方式 A:HTTP 头(推荐,纯 header 契约)**
```bash
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_USER_KEY" \
  -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -H "X-Fastclaw-End-User: app-user-12345" \
  -d '{"messages":[{"role":"user","content":"记住我最喜欢的颜色是蓝色"}]}' | jq
```

**方式 B:OpenAI 标准 `user` 字段(写在 body 里)**
```bash
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_USER_KEY" \
  -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -d '{
    "user": "app-user-12345",
    "messages":[{"role":"user","content":"我最喜欢的颜色是什么?"}]
  }' | jq
```
> 当 header 和 body `user` 同时存在时,**body 里的 `user` 胜出**(源码 `HandleChatCompletions` 在中间件之后再 switch 一次)。

### 5.3 验证隔离是否生效

用**两个不同的 `X-Fastclaw-End-User` 值** + **同一个 session-key** 各发一轮,确认记忆不串:

```bash
# 用户 A 告诉 agent 一个事实
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_USER_KEY" -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -H "X-Fastclaw-End-User: userA" \
  -H "x-fastclaw-session-key: demo" \
  -d '{"messages":[{"role":"user","content":"我的名字是Alice,记住"}]}' | jq -r '.choices[0].message.content'

# 用户 B 用同一个 session-key 问同样的问题,应该答不出 Alice
curl -sS "$FC_BASE/v1/chat/completions" \
  -H "Authorization: Bearer $FC_USER_KEY" -H "Content-Type: application/json" \
  -H "x-fastclaw-agent-id: agt_3f9c..." \
  -H "X-Fastclaw-End-User: userB" \
  -H "x-fastclaw-session-key: demo" \
  -d '{"messages":[{"role":"user","content":"我的名字是什么?"}]}' | jq -r '.choices[0].message.content'
```
userB 拿不到 userA 的名字 → 隔离生效。

### 5.4 可选:预先登记终端用户

如果你想在终端用户首次对话前,先在自己库里存好 fastclaw 的 `user_id`,用 `POST /v1/users`(`internal/api/users.go`):

```bash
curl -sS "$FC_BASE/v1/users" \
  -H "Authorization: Bearer $FC_USER_KEY" \
  -H "Content-Type: application/json" \
  -d '{"external_id":"app-user-12345","display_name":"Alice"}' | jq
# → { "user_id": "u_...", "external_id": "app-user-12345" }
```
幂等:同一个 `external_id` 重复调,返回同一个 `user_id`。不预登记也行 —— 对话时带 `X-Fastclaw-End-User` 会自动 mint。

---

## 6. 创建与管理 Key(CLI / API / UI)

### 6.1 方式一:Dashboard UI(最简单)
登录 `http://<VPS_IP>:18953` → **API Keys** 页面 → 新建,选类型(admin/user/agent)。**agent 类型可以在这里多选要绑定的 agent**。明文 token 只显示一次,务必立即复制。

### 6.2 方式二:CLI(在 VPS 上直接操作 DB)
源码 `cmd/fastclaw/cmd_apikey.go`:

```bash
# 创建 user 类型(默认就是 user)
fastclaw apikey create --name "my-app-backend" --type user

# 创建 admin 类型(owner 默认取第一个 super_admin)
fastclaw apikey create --name "ops-script" --type admin

# 列出某用户的所有 key(看 id / 前缀 / 类型)
fastclaw apikey list

# 删除
fastclaw apikey delete --id <apikey-id>

# 轮换(旧 token 立即失效,打印新明文)
fastclaw apikey rotate --id <apikey-id>
```

> ⚠️ **CLI 建不了 `type=agent` 的 key**(已核对源码:`cmd_apikey.go` 调 `Create()` 时 `agentIDs` 传的是 `nil`,而 `agent` 类型要求非空 agent 列表,会直接报错 `type=agent requires at least one agent`)。**agent 类型请用 UI 或下面的 API 创建。**
>
> CLI 直接打开存储(sqlite/postgres),**不需要 gateway 在跑**;但它读的是 `FASTCLAW_*` 环境变量指向的同一个库。

### 6.3 方式三:管理 API(用已有 admin/session 凭证建新 key)
端点 `POST /api/apikeys`(源码 `internal/setup/handlers_admin.go` 的 `handleCreateAPIKey`)。请求体字段:`name` / `type` / `agentIds`。

```bash
# 用一把 admin key(或登录 cookie)创建一把新的 user key
curl -sS "$FC_BASE/api/apikeys" \
  -H "Authorization: Bearer $FC_ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"tenant-proxy","type":"user"}' | jq

# 创建 agent 类型(必须带非空 agentIds,值是 agent 的 id)
curl -sS "$FC_BASE/api/apikeys" \
  -H "Authorization: Bearer $FC_ADMIN_KEY" \
  -H "Content-Type: application/json" \
  -d '{"name":"single-bot","type":"agent","agentIds":["agt_3f9c..."]}' | jq
```
返回:`{ "apikey": {...}, "token": "fc_..." }` —— `token` 就是明文,只此一次。

其他管理端点:
- `GET    /api/apikeys` —— 列出当前调用者的 key(脱敏)
- `DELETE /api/apikeys/{id}` —— 删除
- `POST   /api/apikeys/{id}/rotate` —— 轮换,返回新 `token`
- `PUT    /api/apikeys/{id}/agents` —— 改 agent 绑定列表(**仅对 `type=agent` 有效**,body `{"agentIds":[...]}`)

策略约束(源码确认):
- 只有 `super_admin` 能签发 `type=admin`。
- 非 admin 用户建 `type=agent` 时,`agentIds` 里每个 agent 都必须是自己名下的,否则 403。
- `app_user`(通过终端用户隔离 mint 出来的)**不能签发任何 key**。

---

## 7. 后端集成方案(ShipAny + TanStack 代理层)

你的目标架构:**终端用户 → 你的 App 后端 → FastClaw**。key 只存在你的后端(VPS 环境变量 / 密钥管理),**绝不下发到浏览器**。后端用一把 `type=user` key,对每个请求带上当前登录用户的 `X-Fastclaw-End-User`,实现隔离。

### 7.1 推荐数据流

```
浏览器(TanStack 前端)
   │  fetch('/api/agent/chat', {body})   ← 只带你自己的会话 cookie/JWT
   ▼
你的 App 后端(Server Route / Server Function)
   │  1. 校验登录,拿到 currentUser.id
   │  2. 注入 Authorization: Bearer <FASTCLAW_USER_KEY>(来自环境变量)
   │  3. 注入 X-Fastclaw-End-User: currentUser.id
   ▼
FastClaw  POST /v1/chat/completions
```

> 安全红线:`FASTCLAW_USER_KEY` 只能放在后端环境变量。前端永远不直接碰 FastClaw 的 key,否则任何人打开 DevTools 就能盗用并冒充任意终端用户。

### 7.2 后端代理示例(TypeScript,非流式)

适用于 TanStack Start 的 server function / 任何 Node 后端路由:

```ts
// server-only 模块。FASTCLAW_* 仅在服务端可见。
const FC_BASE = process.env.FASTCLAW_BASE_URL!;      // http://<VPS_IP>:18953
const FC_USER_KEY = process.env.FASTCLAW_USER_KEY!;  // fc_... (type=user)

export async function chatWithAgent(opts: {
  endUserId: string;     // 你的登录用户 id
  agentId: string;       // agt_xxx
  message: string;
  sessionKey?: string;   // 同一会话传同一个值以保持上下文
}) {
  const res = await fetch(`${FC_BASE}/v1/chat/completions`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${FC_USER_KEY}`,
      "Content-Type": "application/json",
      "x-fastclaw-agent-id": opts.agentId,
      "X-Fastclaw-End-User": opts.endUserId,
      ...(opts.sessionKey ? { "x-fastclaw-session-key": opts.sessionKey } : {}),
    },
    body: JSON.stringify({
      messages: [{ role: "user", content: opts.message }],
    }),
  });

  if (!res.ok) {
    // 401=key问题, 404=agent不存在或无权, 429=限流
    throw new Error(`fastclaw ${res.status}: ${await res.text()}`);
  }
  const data = await res.json();
  return data.choices[0].message.content as string;
}
```

### 7.3 后端代理示例(流式 SSE 透传给前端)

```ts
export async function streamChat(opts: {
  endUserId: string; agentId: string; message: string; sessionKey: string;
}): Promise<ReadableStream> {
  const upstream = await fetch(`${FC_BASE}/v1/chat/completions`, {
    method: "POST",
    headers: {
      Authorization: `Bearer ${FC_USER_KEY}`,
      "Content-Type": "application/json",
      "x-fastclaw-agent-id": opts.agentId,
      "X-Fastclaw-End-User": opts.endUserId,
      "x-fastclaw-session-key": opts.sessionKey,
    },
    body: JSON.stringify({ stream: true, messages: [{ role: "user", content: opts.message }] }),
  });
  if (!upstream.ok || !upstream.body) {
    throw new Error(`fastclaw ${upstream.status}: ${await upstream.text()}`);
  }
  // 直接把上游 SSE body 透传给浏览器(你的路由响应设置 Content-Type: text/event-stream)
  return upstream.body;
}
```
前端用 `EventSource` 或 `fetch` + `ReadableStream` 解析 `data: {...}` chunk,遇到 `data: [DONE]` 结束。

### 7.4 因为是 OpenAI 兼容,也可以直接用官方 SDK

```ts
import OpenAI from "openai";

const client = new OpenAI({
  baseURL: `${process.env.FASTCLAW_BASE_URL}/v1`,
  apiKey: process.env.FASTCLAW_USER_KEY,
});

const completion = await client.chat.completions.create(
  {
    model: "ignored-by-fastclaw", // 模型由 agent 配置决定,这里占位即可
    messages: [{ role: "user", content: "你好" }],
    user: endUserId,              // ← 终端用户隔离(等价于 X-Fastclaw-End-User)
  },
  {
    headers: { "x-fastclaw-agent-id": agentId }, // 指定 agent
  },
);
```
> 注意:`model` 字段 FastClaw 不强依赖(实际模型取 agent 的配置);真正决定路由的是 `x-fastclaw-agent-id`。

### 7.5 三种 key 在你架构里的落位建议
- **`user` key**:你的 App 后端代理层主力,配合 `X-Fastclaw-End-User` 做隔离。一把即可覆盖该 owner 名下所有 agent。
- **`admin` key**:只放在运维 / 后台管理脚本里(建 agent、建 key、看用量)。不要用于面向终端用户的热路径。
- **`agent` key**:当你要把「某一个 agent」单独开放给一个外部合作方时用,签发时绑定那一个 agent id。

---

## 8. 故障排查(按返回码)

| 现象 | 可能原因 | 排查 |
|---|---|---|
| `curl: Connection refused` / 超时 | 端口未放行 / 服务没起 / `FASTCLAW_BIND` 不是 all | 先 `curl http://<IP>:18953/healthz` 应返回 `ok`;检查 VPS 安全组与防火墙 |
| `401 {"error":"unauthorized"}` | token 错、没加 `Bearer ` 前缀、key 被删、owner 用户被禁用 | 重发并确认 `Authorization: Bearer fc_...`;必要时 rotate 重置 |
| `404 agent not found` | agent id 写错;或该 key(user/agent 类型)无权访问这个 agent | 用 `GET /v1/agents` 列出可访问 agent,**复制返回的 `id`** 再调 |
| `400 invalid request body` | JSON 格式错 / 缺 `messages` | 检查 body;`messages` 必填且非空 |
| `400 no user message found` | `messages` 里没有 `role:"user"` 的条目 | 至少放一条 user 消息 |
| `429`(限流) | 触发 RPM 限流 | 降低频率;限流按 user 维度计(`rateLimitMiddleware`) |
| `403 only super_admin may issue admin keys` | 用非 admin 凭证建 admin key | 用 super_admin 的 session 或 admin key 来建 |
| 多租户记忆串了 | 没传 `X-Fastclaw-End-User`,或用了 admin key 而非 user key | 改用 `type=user` key 并每请求带终端用户 id |

调试技巧:加 `-i`(`curl -i ...`)看完整响应头和状态码;服务端日志在 `~/.fastclaw/daemon.log`(daemon 模式)。

---

## 9. 安全建议

1. **务必上 HTTPS**。`FASTCLAW_BIND=all` 把明文 HTTP 暴露在公网,Bearer token 会在链路上裸奔。在 18953 前挂 Nginx/Caddy 终止 TLS,或只让你的 App 后端经内网/安全组访问、不对公众开放 18953。
2. **Key 分级最小权限**:终端用户热路径只用 `user` key;`admin` key 仅限运维,且不进前端、不进客户端可达的配置。
3. **Key 只存后端**:环境变量 / 密钥管理服务。前端、移动端、公开仓库一律不放。`.env` 加入 `.gitignore`。
4. **定期轮换**:用 `rotate` 周期性换 token;怀疑泄漏立即 rotate(旧 token 即时失效)。
5. **隔离用 owner 维度更稳**:终端用户映射绑定在 key 的 owner 账号上,所以你 rotate/更换同 owner 的 key 不会丢失终端用户数据 —— 但**换成另一个 owner 的 key**会换一套 user 命名空间,注意别混用。
6. **限流兜底**:在你的后端代理层对单个终端用户再加一层限流,避免单用户打爆 agent。

---

## 附录 A:常用头一览

| Header | 作用 | 必填 |
|---|---|---|
| `Authorization: Bearer fc_...` | 认证 | 是 |
| `Content-Type: application/json` | POST body 类型 | POST 时是 |
| `x-fastclaw-agent-id: agt_xxx` | 指定对话的 agent(传 **ID**,不是显示名) | 建议总是带 |
| `X-Fastclaw-End-User: <你的用户id>` | 终端用户隔离(仅对 `type=user` key 有意义) | 多租户时是 |
| `x-fastclaw-session-key: <key>` | 会话连续性 | 否(不传则每次新会话) |
| `x-fastclaw-channel: <name>` | 覆盖回复 channel(高级) | 否 |

## 附录 B:对外端点速查

| 方法 + 路径 | 说明 | 认证类型要求 |
|---|---|---|
| `GET /healthz` | 健康检查 | 无 |
| `GET /v1/agents` | 列出可访问 agent | 任意有效 key |
| `POST /v1/chat/completions` | 对话(支持 `stream`) | 任意有效 key(受 agent ACL 约束) |
| `POST /v1/users` | 预登记终端用户 | 仅 apikey |
| `GET /api/apikeys` | 列出自己的 key | 任意有效 key / session |
| `POST /api/apikeys` | 创建 key | apikey / session(admin 类型需 super_admin) |
| `DELETE /api/apikeys/{id}` | 删除 key | 本人或 super_admin |
| `POST /api/apikeys/{id}/rotate` | 轮换 key | 本人或 super_admin |
| `PUT /api/apikeys/{id}/agents` | 改 agent 绑定(仅 agent 类型) | 本人或 super_admin |

---

*本文档基于当前源码核对生成。若后续 FastClaw 版本变更了认证或端点行为,以源码 `internal/auth`、`internal/api`、`internal/setup`、`internal/users` 为准。*
