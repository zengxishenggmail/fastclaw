# FastClaw `/v1/chat/completions` 端用户记忆隔离修复方案

> 本文档面向 **AI 编码助手**，用于在 **FastClaw 源码仓库** 中直接修复一个多租户隔离缺陷。
> 所有行号、函数名、文件路径均基于 2026-06-29 对源码的逐行核对，请以仓库实际代码为准做微调。
> 仓库根：`/Users/anson/Documents/software/fastclaw-n-shipany-tanstack/fastclaw`

---

## 1. 一句话问题

通过 `/v1/chat/completions` 接入 FastClaw 的上游应用，**无法按终端用户隔离 `MEMORY.md` / `USER.md`**：

- 要么**不传** `user`（OpenAI 标准字段）/ `X-Fastclaw-End-User` header —— 此时所有终端用户的长期记忆**共享同一份**（全部落到 API key 拥有者 owner 名下）。
- 要么**传** `user` —— 此时 `/v1/chat/completions` 直接返回 **`404 {"error":{"message":"agent not found"}}`**，对话根本跑不起来（即便 `/v1/agents` 明明列得出该 agent）。

也就是说：**当前 `/v1` 路径在"能对话"和"能隔离记忆"之间二选一，无法兼得。** 这是 FastClaw `/v1` 路径自身的缺陷，影响所有走 `/v1` 的上游应用（不止某一个），也包括将来在 FastClaw 直接新建的 app_user。

---

## 2. 关键架构事实：FastClaw 内部有**两条独立的身份线**

理解这两条线是理解整个修复的前提。Agent 运行时同时使用两个**互不相同**的用户身份：

| 身份线 | 取值来源 | 决定什么 | 期望的隔离粒度 |
| --- | --- | --- | --- |
| **A. Agent 解析身份**（UserSpace） | `config.UserIDFromContext(ctx)`，即 `Identity.EffectiveUserID()` | 装载哪个 agent 定义、provider、agent-scope skill | **per-owner**（API key 拥有者） |
| **B. 记忆/画像身份**（Chatter） | `msg.UserID`，经 `Agent.chatterUserID(msg)` 解析 | `MEMORY.md` / `USER.md` / per-user skill / 时区偏好 读写归谁 | **per-end-user**（终端用户） |

**两条线本应解耦**：用 owner 空间取 agent（所有终端用户共用同一个 agent 定义），用 chatter 身份隔离记忆（每个终端用户各自的 `MEMORY.md`）。

### 2.1 IM channel 路径 = 正确范本

IM 渠道（微信/Telegram 等）的多终端用户记忆隔离是**天然正确**的，因为它就是这么解耦的：

- `internal/gateway/routing.go` 的 `resolveChatter(ctx, ownerID, msg)`：把平台侧的终端用户标识解析/lazy-mint 成稳定的 `u_xxx`，写进 `msg.UserID`（身份线 B）。
- 但 **UserSpace 始终用 owner 装载**（身份线 A 不受影响）。
- 结果：同一个 agent，不同 IM 用户各有独立 `MEMORY.md`。

> 证据：`routing.go` 中 `chatterID := g.resolveChatter(...); msg.UserID = chatterID`；
> `EnsureChatter`（`internal/users/account.go`）注释明写 "same owner → shared memory; different owner → separate chatter"。

### 2.2 记忆身份如何回落（决定向后兼容性）

`internal/agent/loop.go:3276` `Agent.chatterUserID`：

```go
func (a *Agent) chatterUserID(msg bus.InboundMessage) string {
    if msg.UserID != "" {
        return msg.UserID      // 有终端用户身份 → 按它隔离
    }
    return a.ownerUserID       // 没有 → 回落到 agent owner（= 现状行为）
}
```

这个回落是修复方案"向后兼容"的关键：**只要 `msg.UserID` 为空，行为就和现在完全一致**（记忆归 owner）。

---

## 3. 缺陷根因：`/v1` 路径把两条身份线**焊死成了一条**

`/v1/chat/completions`（`internal/api/openai.go` 的 `HandleChatCompletions`）犯了两个独立的错误。

### 错误 ①：`SwitchToAppUser` 污染了"Agent 解析身份"（这才是 404 的真因）

有**两个**触发点都会调用 `SwitchToAppUser`：

1. **Body `user` 字段** —— `internal/api/openai.go:189`（handler 内，解析 body 后）：
   ```go
   if req.User != "" && s.authResolver != nil {
       if ident, ok := auth.FromContext(r.Context()); ok {
           if next, swErr := s.authResolver.SwitchToAppUser(r.Context(), ident, req.User); swErr == nil {
               r = r.WithContext(auth.WithIdentity(r.Context(), next))   // ← 把切换后的身份盖回 ctx
           }
       }
   }
   ```

2. **Header `X-Fastclaw-End-User`** —— `internal/auth/auth.go:413`（auth 中间件 `resolve()` 末尾，**在 handler 之前**就执行了）：
   ```go
   if eu := strings.TrimSpace(req.Header.Get(EndUserHeader)); eu != "" {
       if next, swErr := r.SwitchToAppUser(req.Context(), ident, eu); swErr == nil {
           ident = next
       }
   }
   ```

`SwitchToAppUser`（`internal/auth/auth.go:262`）做了什么：

```go
acc, err := r.accounts.EnsureAppUser(ctx, ident.UserID, externalID, "", ident.APIKeyID)
// ...
ident.UserID = acc.ID        // ← 把请求身份的 UserID 改成 app_user 的 id
ident.Role = acc.Role        // ← Role 改成 RoleAppUser
return ident, nil
// 注意：APIKeyType / APIKeyAgents（ACL 字段）并未改动
```

随后 404 这样产生（在 `HandleChatCompletions` 内）：

```
传 user/header → SwitchToAppUser → ident.UserID = app_user.id
   → s.userSpaceFor(r) 用 config.UserIDFromContext = EffectiveUserID = app_user.id 装载空间
   → gateway 内 ListAgents(app_user.id) 查 agents WHERE user_id = app_user.id
   → app_user 名下没有任何 agent（agent 归 owner，且 app_user 不继承 owner 的 agent）
   → UserSpace.Agents 为空 → resolveAgent(space, agentID) 返回 nil（openai.go:407 区域）
   → 直接 404 "agent not found"
```

> ⚠️ **重要更正**：不要相信"`SwitchToAppUser` 丢失了 API key 的 agent ACL（`APIKeyAgents`）导致 `CanAccessAgent` 判无权 → 404"这种说法——**这是错的**。`CanAccessAgent` 其实仍能通过（ACL 字段没被改）。真正的拦截点在它**之前**的 `resolveAgent`（app_user 空间为空）。现象都是 404，但根因不同，改的位置也不同。

> ⚠️ **改 API key 类型（Admin / User / Agent）无法解决**：`SwitchToAppUser` 只要求 `AuthMethod == "apikey"`（`auth.go:266`），不区分 key 类型；任何类型的 key 传 `user` 都会切到空的 app_user 空间。key 类型只影响 `CanAccessAgent` 的 ACL 范围与 `CanCreateAgent`，而这道闸门在 404 之前根本走不到。

### 错误 ②：不传 user 时 `msg.UserID` 被硬编码成 `"api-user"`

`internal/api/openai.go`（约第 290 行，构造 `bus.InboundMessage` 处）：

```go
msg := bus.InboundMessage{
    Channel:   channel,
    ChatID:    sessionKey,
    UserID:    "api-user",        // ← 写死的假身份！所有调用方共用这一个
    Text:      userText,
    PeerKind:  "dm",
    Params:    req.Params,
    PhotoURLs: req.inlineImageURLs(),
}
```

`/v1` 路径**从不调用** `resolveChatter`（IM 路径才调）。所以即便绕开错误 ①，记忆身份（身份线 B）也永远是常量 `"api-user"` → 所有终端用户共享同一份 `MEMORY.md`。

### 小结

| | Agent 解析身份（线 A） | 记忆身份（线 B） |
| --- | --- | --- |
| **正确做法（IM 路径）** | owner（不变） | `resolveChatter` → `msg.UserID` = 终端用户 `u_xxx` |
| **`/v1` 路径现状** | 被 `SwitchToAppUser` 错误改成 app_user → 404 | 硬编码 `"api-user"` → 不隔离 |

修复目标：让 `/v1` 路径像 IM 路径一样——**线 A 保持 owner，线 B 设为终端用户**。

---

## 4. 修复方案（改 FastClaw 源码）

### 4.1 设计原则

> **解析终端用户身份用于"记忆隔离"，但绝不让它污染"agent 解析空间"。**

具体来说：

- **保留** `SwitchToAppUser` / `EnsureAppUser` 的**身份解析能力**（把 `(owner, externalID)` 解析/lazy-mint 成稳定的 app_user `u_xxx`）——这是有价值的。
- **去掉**它对 **request identity 的 stamp**（不要 `r.WithContext(auth.WithIdentity(...))`，也不要在 middleware 里 `ident = next`）——因为这会让 `userSpaceFor` 用错身份。
- 改为：把解析出的 app_user id **写进 `msg.UserID`**（身份线 B），交给 `chatterUserID()` 走既有的 per-chatter 记忆逻辑。
- UserSpace（身份线 A）**始终用 owner** 装载 —— 404 永久消失。

这套改法**完全复用** FastClaw 既有的 per-chatter 记忆基础设施（`MEMORY.md`/`USER.md`/记忆搜索/画像/per-user skill），不新增存储层。

### 4.2 关键可用对象（写代码前确认）

- `Server` 结构体（`internal/api/server.go:38`）持有 `authResolver *auth.Resolver`。
- `auth.Resolver` 上有 `SwitchToAppUser(ctx, ident, externalID) (Identity, error)`，返回的 `Identity.UserID` 即解析出的 **app_user id**；该方法内部已做 lazy-mint + 幂等。
- **owner id** = `SwitchToAppUser` **之前** 的 `ident.UserID`（api_key 拥有者）。
- `bus.InboundMessage`（`internal/bus/bus.go:36`）有字段 `UserID`（line 46）与 `OwnerUserID`（line 47）。
- `internal/api/openai.go` 已 import `agent` / `auth` / `bus`，无需新增 import。

> 设计选择：复用 `s.authResolver.SwitchToAppUser` 来"仅解析 app_user id"，避免给 `Server` 新增 `accounts` 依赖。我们拿它的**返回值**，但**不**把返回的 identity 应用到 request ctx。

### 4.3 改动 ①：`openai.go` —— body `user` 不再 stamp 身份，改为解析出 endUser id

文件 `internal/api/openai.go`，定位现有的 body-`user` 处理块（约 187–193 行）：

```go
	// === 删除这一整块（错误 ① 的 body 触发点）===
	if req.User != "" && s.authResolver != nil {
		if ident, ok := auth.FromContext(r.Context()); ok {
			if next, swErr := s.authResolver.SwitchToAppUser(r.Context(), ident, req.User); swErr == nil {
				r = r.WithContext(auth.WithIdentity(r.Context(), next))
			}
		}
	}
```

替换为（**只解析、不 stamp**，把结果暂存到局部变量）：

```go
	// Resolve the end-user identity (OpenAI `user` body field, or the
	// X-Fastclaw-End-User header captured below) into a stable app_user
	// id used ONLY for per-end-user memory isolation (MEMORY.md / USER.md).
	//
	// CRITICAL: we deliberately do NOT stamp this onto the request identity.
	// Doing so would switch the UserSpace lookup to the app_user, whose
	// account owns no agents → resolveAgent returns nil → 404. The agent
	// must always be resolved out of the OWNER's space; the end-user only
	// scopes memory. This mirrors how IM channels work (routing.go:
	// resolveChatter sets msg.UserID while UserSpace stays owner-keyed).
	var endUserID string                  // app_user u_xxx, or "" to fall back to owner
	ownerUserID := config.UserIDFromContext(r.Context()) // pre-switch = api key owner

	// Prefer the body `user` field; fall back to the X-Fastclaw-End-User
	// header. Body wins (more specific to this call than a static header).
	endUserExternalID := req.User
	if endUserExternalID == "" {
		endUserExternalID = strings.TrimSpace(r.Header.Get(auth.EndUserHeader))
	}
	if endUserExternalID != "" && s.authResolver != nil {
		if ident, ok := auth.FromContext(r.Context()); ok {
			// SwitchToAppUser lazy-mints / looks up the app_user for
			// (owner, externalID) and returns it; we keep ONLY its UserID.
			if switched, swErr := s.authResolver.SwitchToAppUser(r.Context(), ident, endUserExternalID); swErr == nil {
				endUserID = switched.UserID
			}
		}
	}
```

> 注意：`config` 包可能尚未在 `openai.go` import。若编译报未引入，请补 `"github.com/fastclaw-ai/fastclaw/internal/config"` 到 import 块。`ownerUserID` 也可改用 `auth.FromContext(r.Context())` 拿 `ident.UserID`（pre-switch），二者等价——选其一即可，保持一致。

### 4.4 改动 ②：`auth.go` middleware —— header 不再 stamp 身份

文件 `internal/auth/auth.go`，`resolve()` 末尾（约 413–417 行）的 header 触发块：

```go
	// === 删除（错误 ① 的 header 触发点）===
	if eu := strings.TrimSpace(req.Header.Get(EndUserHeader)); eu != "" {
		if next, swErr := r.SwitchToAppUser(req.Context(), ident, eu); swErr == nil {
			ident = next
		}
	}
```

**直接删掉**这一块即可（连同其上方那段解释性注释一并清理）。`X-Fastclaw-End-User` 的解析职责**移交给** `openai.go`（改动 ① 已涵盖 header 回退）。

> 为什么必须删 middleware 这块：它在 handler **之前**执行，会先把 identity 切成 app_user，导致后续 `userSpaceFor` 取空间 → 404。即使改动 ① 修好了 body 路径，只要 header 路径还 stamp，就照样 404。**两个触发点必须一起改。**

> 影响评估：`X-Fastclaw-End-User` 目前仅服务于"按终端用户分区 sessions/记忆"，而该分区现在由 `openai.go` 写 `msg.UserID` 来实现，语义不丢。其它使用 `EndUserHeader` 常量的地方见第 6 节核对清单。

### 4.5 改动 ③：`openai.go` —— `msg.UserID` 用 endUserID，并带上 OwnerUserID

文件 `internal/api/openai.go`，构造 `bus.InboundMessage` 处（约 287–296 行）：

```go
	msg := bus.InboundMessage{
		Channel:     channel,
		ChatID:      sessionKey,
		UserID:      endUserID,     // ← 终端用户 u_xxx；为 "" 时 chatterUserID() 回落 owner（向后兼容）
		OwnerUserID: ownerUserID,   // ← agent 运行时据此知道 owner，多用户路由/计费正确归属
		Text:        userText,
		PeerKind:    "dm",
		Params:      req.Params,
		PhotoURLs:   req.inlineImageURLs(),
	}
```

改动点：把 `UserID: "api-user"` 改为 `UserID: endUserID`，并新增 `OwnerUserID: ownerUserID`。

### 4.6 行为矩阵（改完后）

| 调用方式 | 线 A（agent 空间） | 线 B（`msg.UserID`） | 结果 |
| --- | --- | --- | --- |
| 不传 `user`/header | owner | `""` → `chatterUserID` 回落 owner | ✅ 与现状一致，记忆归 owner（向后兼容） |
| 传 `user="alice"` | owner（**不再切换**） | `u_alice` | ✅ 200，alice 独立 `MEMORY.md` |
| 传 `user="bob"` | owner | `u_bob` | ✅ 200，bob 独立 `MEMORY.md`，与 alice 隔离 |
| 传 header `X-Fastclaw-End-User: alice` | owner | `u_alice` | ✅ 同 body `user`（统一在 openai.go 解析） |

**404 永久消失**（agent 永远从 owner 空间解析）；**记忆按终端用户隔离**（`msg.UserID` 区分）。

---

## 5. 上游（shipany-tanstack）侧配合改动

FastClaw 源码修好并重新部署后，上游恢复传 `user` 即可获得隔离。改动极小：

文件 `src/core/agent-runtime/fastclaw.ts`，`chatStream` 当前为规避 bug 故意丢弃了 `user`（`void user;` 且 body 不含 `user`）。改回传递：

```ts
// 之前：为规避 404 bug，刻意不发 user
// void user;
// body: JSON.stringify({ agent_id: config.agentId, stream: true, messages }),

// 修复后：恢复发送 user（隔离边界 = 传入的 user 值）
body: JSON.stringify({
  agent_id: config.agentId,
  stream: true,
  user,            // ← 恢复
  messages,
}),
```

`user` 传什么值 = 你的隔离边界：

- **内部 cookie 链路**（`src/modules/agent/service.ts` 的 `streamChatTurn`）：传 shipany 的 `userId` → 每个登录用户独立 `MEMORY.md`。
- **对外 API**（`/api/v1/agent/*`）：传 `end_user_id`（已有白名单校验 `^[A-Za-z0-9_.-]{1,64}$`）→ 第三方的每个终端用户独立。

> ⚠️ `user` 的值会被 FastClaw 当作 `EnsureAppUser` 的 `externalID`，并不直接进文件系统路径，但仍建议保持无冒号、无空格的安全字符（与 session key 同样的卫生习惯）。
> ⚠️ `X-Fastclaw-Session-Key` 维持下划线格式不变（与本 bug 无关，但那个 "too many colons" docker 坑仍然有效，勿回退）。

部署顺序建议：**先部署 FastClaw 源码修复**（保证传 user 不再 404），**再**让 shipany 恢复传 user。否则若 shipany 先传、FastClaw 未修，会触发 404。

---

## 6. 改动前必须核对的副作用清单（给 AI 的回归检查项）

动 `SwitchToAppUser` 的调用方式前，确认以下路径不被破坏：

1. **`POST /v1/users`（显式 provision app_user）** —— `internal/api/users.go:59` 也调 `SwitchToAppUser`。
   - 该端点的目的就是 mint app_user 并返回 `user_id`，它**需要**拿到 app_user id，但**不需要**用它去解析 agent。
   - 核对：本方案只改了 `openai.go` 与 `auth.go` middleware，没动 `users.go`。确认 `users.go` 仍能独立工作（它直接用返回值，不依赖 ctx stamp）。✅ 预期不受影响。

2. **`X-Fastclaw-End-User` 常量的其它引用** —— 全仓搜索 `EndUserHeader`：
   - `internal/auth/auth.go`（常量定义 + 被删的 middleware 块）。
   - 确认删除 middleware 块后，没有其它代码**依赖** middleware 已经把 identity 切成 app_user（若有，需一并迁移到读 `msg.UserID`）。

3. **`/v1/usage` 与 `/v1/quota`（计费/配额）** —— 这些按 `user_id` 归集用量。
   - 关键问题：用量计费应归到 **owner** 还是 **end_user**？
   - 现状（传 user 会 switch）下，计费走的是 switch 后的身份。本方案不再 switch identity，计费身份 = owner。
   - **若产品要求按 end_user 计费/限额**，则需在 agent 运行时的计费点（`internal/agent/tools/billing.go` 用 `r.OwnerUserID()`）评估是否改用 chatter 维度。**这是本方案唯一可能需要额外决策的点**，请向用户确认计费维度需求后再定。

4. **`actAs`（super_admin 模拟）** —— `auth.go:resolve()` 里 `actAs` 分支独立于 end-user 块，本方案不动它。✅ 不受影响。

5. **session 持久化的 `chatter_user_id` 列** —— `msg.UserID` 现在是真实 app_user id（而非 `"api-user"`），会写进 session 行的 chatter 列。
   - 这是**期望的改善**（之前所有 `/v1` session 的 chatter 都是假的 `"api-user"`）。
   - 核对：确认没有下游查询硬依赖 `chatter_user_id == "api-user"` 来识别"API 来源"的会话。若有，改用 `channel == "api"` 判断（`msg.Channel` 仍为 `"api"`）。

---

## 7. 验证与测试

### 7.1 单元/集成测试（FastClaw 仓库内）

为 `HandleChatCompletions` 增加测试（参考既有 `internal/api/*_test.go` 风格），覆盖：

1. **传 `user="alice"` 不再 404**：mock 一个 owner 名下有 agent 的 UserSpace，断言响应非 404、能解析到 agent。
2. **agent 始终从 owner 空间解析**：断言传 user 后 `userSpaceFor` 仍用 owner id（不是 app_user id）。
3. **`msg.UserID` 被设为解析出的 app_user id**：断言不再是 `"api-user"`。
4. **不传 user 向后兼容**：`msg.UserID == ""`，`chatterUserID()` 回落 owner。
5. **body 优先于 header**：同时传 `user` 与 `X-Fastclaw-End-User` 时，body 值胜出。
6. **记忆隔离 e2e**（如有 e2e harness）：alice 写入一条 MEMORY，bob 的 turn 读不到；alice 下一 turn 读得到。

### 7.2 手动冒烟（部署后）

```bash
B=https://fastclaw.grub5.com
K=<FASTCLAW_API_KEY>     # 仅放环境变量，勿写进文件
A=agt_df80e786027054df4872

# (1) 传 user 不再 404，且能触发工具
curl -sS "$B/v1/chat/completions" -H "Authorization: Bearer $K" \
  -H 'Content-Type: application/json' \
  -H 'X-Fastclaw-Session-Key: smoke_alice_001' \
  -d "{\"agent_id\":\"$A\",\"user\":\"alice\",\"messages\":[{\"role\":\"user\",\"content\":\"请把'我喜欢蓝色'记进长期记忆\"}]}"
# 期望：200，agent 正常回复（非 "agent not found"）

# (2) 另一个 user 读不到 alice 的记忆
curl -sS "$B/v1/chat/completions" -H "Authorization: Bearer $K" \
  -H 'Content-Type: application/json' \
  -H 'X-Fastclaw-Session-Key: smoke_bob_001' \
  -d "{\"agent_id\":\"$A\",\"user\":\"bob\",\"messages\":[{\"role\":\"user\",\"content\":\"我之前告诉过你我喜欢什么颜色吗？\"}]}"
# 期望：200，agent 表示不知道（bob 的 MEMORY 为空，未泄露 alice 的"蓝色"）

# (3) alice 回来仍记得
curl -sS "$B/v1/chat/completions" -H "Authorization: Bearer $K" \
  -H 'Content-Type: application/json' \
  -H 'X-Fastclaw-Session-Key: smoke_alice_002' \
  -d "{\"agent_id\":\"$A\",\"user\":\"alice\",\"messages\":[{\"role\":\"user\",\"content\":\"我喜欢什么颜色？\"}]}"
# 期望：200，agent 答"蓝色"（alice 的 MEMORY 命中）
```

> 注意：MEMORY 的写入通常由 agent 在 turn 内决定是否持久化，可能需要在工作区确实可写（即 session key 无冒号、docker 沙箱能挂载）的前提下才生效。先确保沙箱正常，再验记忆隔离。

---

## 8. 变更文件清单 & 方案对比

### 8.1 FastClaw 仓库改动清单

| 文件 | 改动 |
| --- | --- |
| `internal/api/openai.go` | ① 删除 body-`user` 的 `SwitchToAppUser` + stamp 块，改为"仅解析出 `endUserID`"（含 header 回退）；② `msg.UserID` 由 `"api-user"` 改为 `endUserID`，新增 `OwnerUserID: ownerUserID`；③ 按需补 `config` import |
| `internal/auth/auth.go` | 删除 `resolve()` 末尾 `X-Fastclaw-End-User` 触发 `SwitchToAppUser` + stamp 的块（职责移交 openai.go） |
| `internal/api/openai_test.go`（或新建） | 增加第 7.1 节的测试用例 |

> `internal/users/account.go`、`internal/agent/*`、`routing.go` **无需改动** —— 复用既有 per-chatter 记忆设施。

### 8.2 上游（shipany）改动清单

| 文件 | 改动 |
| --- | --- |
| `src/core/agent-runtime/fastclaw.ts` | `chatStream` 恢复在 body 发送 `user` 字段 |
| `src/modules/agent/service.ts` | 确认 `streamChatTurn` 把正确的隔离身份（登录用户 id / end_user_id）作为 `user` 传入 |

### 8.3 方案对比

| 维度 | **A. 改 FastClaw 源码（本文档）** | B. shipany 端自管记忆 |
| --- | --- | --- |
| 治本性 | ✅ 根治——所有 `/v1` 上游、IM、FastClaw 新建用户全部自动隔离 | ❌ 仅保 shipany 一个接入点；`/v1` 直连/新用户仍坏 |
| 改动量 | ~15 行 Go（2 文件）+ shipany 加回 user 字段 | shipany 新增 D1 记忆表 + 每轮上下文注入逻辑（更多） |
| 复用 FastClaw 能力 | ✅ MEMORY.md/USER.md/记忆搜索/画像/per-user skill 全部白拿 | ❌ 全部自己重造，且与 agent 的 MEMORY 工具脱节 |
| 风险 | 改上游，需回归测试 `/v1` + 计费维度确认（见 §6.3）+ 重新部署 FastClaw | 不碰上游，但记忆功能弱、长期维护两套 |
| 长期维护 | 跟随 FastClaw 升级 | 永久维护自管记忆 |

**推荐方案 A**：这是 FastClaw `/v1` 路径的设计缺陷（本该像 IM 路径一样解耦两条身份线），从源头修等于补完 FastClaw 的 `/v1` 多租户能力，一次修复惠及所有接入方。

### 8.4 唯一需要产品决策的点

**计费/配额维度**（§6.3）：用量按 **owner** 还是 **end_user** 归集？

- 若按 owner（上游应用整体计费）：本方案直接可用，无需额外改动。
- 若按 end_user（每个终端用户独立配额）：需额外在计费点（`internal/agent/tools/billing.go` 等）把维度从 `OwnerUserID()` 调整为 chatter 维度，并联动 `/v1/usage`、`/v1/quota`。

请在动手前与用户确认这一点。

---

## 9. TL;DR（给赶时间的 AI）

1. **`internal/api/openai.go`**：删掉 body-`user` 那段 `SwitchToAppUser`+`WithIdentity`；改成只取 `switched.UserID` 存进局部变量 `endUserID`（body `user` 优先，回退 header `X-Fastclaw-End-User`）。
2. **`internal/auth/auth.go`** `resolve()` 末尾：删掉 `X-Fastclaw-End-User` 触发 `SwitchToAppUser`+`ident=next` 的块。
3. **`internal/api/openai.go`** 构造 `bus.InboundMessage`：`UserID: "api-user"` → `UserID: endUserID`，新增 `OwnerUserID: ownerUserID`。
4. 核心不变量：**agent 永远从 owner 的 UserSpace 解析（修掉 404）；`msg.UserID` 携带 end-user 身份（实现记忆隔离）；空值回落 owner（向后兼容）。**
5. shipany 侧 `fastclaw.ts` 恢复传 `user`。
6. 先确认计费维度需求（§8.4），再决定是否动 billing。
