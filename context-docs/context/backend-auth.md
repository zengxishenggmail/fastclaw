# 认证与用户身份模块 (internal/auth + internal/users)

## 模块职责

将 HTTP 请求解析为统一的 `Identity` 结构体,支持 cookie session 和 Bearer apikey 两条认证链路。管理用户账号(Account)生命周期与三种类型的 API Key 发行/验证/ACL,并实现 app_user 多租户惰性 mint 机制,使下游 SaaS 应用无需预注册即可隔离终端用户数据。

## 关键文件

| 相对路径 | 职责 |
|---------|------|
| `internal/auth/auth.go` | 认证中间件、Identity 结构体、session/bearer 解析、actAs 代理、app_user 切换、权限守卫 |
| `internal/users/apikey.go` | APIKey CRUD、token 哈希存储、LookupByToken 热路径、三种 type 权限模型 |
| `internal/users/account.go` | 用户账号 CRUD、bcrypt 密码认证、EnsureAppUser 惰性 mint、角色/状态常量 |

## 核心类型与符号

| 符号名 | 文件:行号 | 作用 |
|--------|-----------|------|
| `Identity` | `internal/auth/auth.go:34` | 请求级身份,字段: UserID, Role, AuthMethod, APIKeyID, APIKeyType, APIKeyAgents, ActAsUserID |
| `EffectiveUserID()` | `internal/auth/auth.go:60` | 返回实际数据归属用户(actAs 时返回被代理人) |
| `CanAccessAgent(agentID)` | `internal/auth/auth.go:86` | 判断当前身份能否操作某 agent |
| `CanAdminPlatform()` | `internal/auth/auth.go:111` | 仅 super_admin session 或 type=admin apikey 返回 true |
| `CanCreateAgent()` | `internal/auth/auth.go:121` | type=agent key 返回 false,其余 true |
| `ReadOnly()` | `internal/auth/auth.go:74` | actAs 模式下为 true,禁止写操作 |
| `Resolver` | `internal/auth/auth.go:152` | 持有 store/apikeys/accounts,提供 Middleware/ResolveSession/ResolveBearer/SwitchToAppUser |
| `Resolved` | `internal/users/apikey.go:55` | LookupByToken 返回值:APIKey + Account + Agents 列表 |
| `APIKeyTypeAdmin/User/Agent` | `internal/users/apikey.go:24-28` | 三种 key 类型常量 |
| `Account` | `internal/users/account.go:50` | 用户公开表示;PasswordHash 不离开 package |
| `RoleSuperAdmin/RoleUser/RoleAppUser` | `internal/users/account.go:32-34` | 三种角色常量 |
| `EnsureAppUser()` | `internal/users/account.go:345` | 惰性 mint app_user,幂等于 (scopeNS, externalID) |

## 关键调用链 / 数据流

### 认证链路(每个 API 请求)

```
HTTP Request
  → Resolver.Middleware (auth.go:355)
    → resolve (auth.go:380)
      → extract(req) (auth.go:308)
          优先读 cookie "fastclaw_session" → sid
          再读 Authorization: Bearer → bearer
          ?token= 仅 queryTokenAllowed 白名单 GET 放行 (auth.go:337)
      → sid != "" ? ResolveSession (auth.go:207)
          → store.GetWebSession → 检查过期 → accounts.Get → 验证 status
      → bearer != "" ? ResolveBearer (auth.go:237)
          → apikeys.LookupByToken (apikey.go:197)
            → store.LookupAPIKeyByHash(SHA256(token))
            → store.GetUser(rec.UserID) → 检查 status
            → 按 type 填充 Agents:
                admin → 空(短路)
                user  → store.ListAgents(ownerID) 取全量
                agent → store.ListAPIKeyAgents(keyID) 取显式 ACL
      → ?actAs=<uid>: 仅 session super_admin 生效 (auth.go:395-398)
      → X-Fastclaw-End-User header → SwitchToAppUser (auth.go:262)
          → accounts.EnsureAppUser(ident.UserID, externalID)
    → WithIdentity(ctx, ident) (auth.go:132) → next handler
```

### API Key 创建

```
handler → APIKeys.Create (apikey.go:84)
  → newToken() → "fc_" + 64hex (apikey.go:286)
  → hashToken(token) → SHA256 hex (apikey.go:271)
  → store.CreateAPIKey(rec with KeyHash+KeyPrefix)
  → type=agent ? store.SetAPIKeyAgents(id, agentIDs)
  → 返回 plaintext token(仅此一次)
```

### App User 多租户隔离

```
API 请求 (Bearer + X-Fastclaw-End-User: "ext-user-123")
  → ResolveBearer → Identity{UserID: ownerID, ...}
  → SwitchToAppUser(ctx, ident, "ext-user-123") (auth.go:262)
    → EnsureAppUser(ownerID, "ext-user-123") (account.go:345)
      → store.GetUserByExternal(ownerID, "ext-user-123") → 命中则返回
      → 未命中 → CreateUser(role=app_user, username="ext:ownerID:ext-user-123")
    → ident.UserID = appUser.ID, ident.Role = app_user
  → 后续 session/memory/files 按 appUser.ID 隔离
```

## 三种 API Key 权限对比

| 维度 | type=admin | type=user | type=agent |
|------|-----------|-----------|-----------|
| 发行者要求 | 仅 super_admin | 任何用户 | 任何用户 |
| Agent 访问范围 | 所有(短路,不查 ACL) | owner 名下全部 agent(每次请求实时查) | 显式 apikey_agents 列表 |
| 创建 Agent | ✅ | ✅ | ❌ (`CanCreateAgent` 返回 false) |
| 平台管理 /api/admin/* | ✅ (`CanAdminPlatform`) | ❌ | ❌ |
| ACL 存储 | 无(忽略 apikey_agents) | 无(动态派生) | apikey_agents 表 |
| app_user 切换 | ✅ | ✅ | ✅ |

## 扩展点

### 新增认证方式(如 OAuth)

1. `internal/auth/auth.go` — `extract()` 增加新凭据提取逻辑
2. `Resolver` 添加对应的 `ResolveXxx()` 方法
3. `resolve()` 中按优先级插入新分支
4. `Identity.AuthMethod` 增加新常量值

### 新增 API Key 类型

1. `internal/users/apikey.go:24` — 添加常量,更新 `IsAPIKeyType()`
2. `LookupByToken()` switch 中添加新 case 的 Agents 解析逻辑
3. `internal/auth/auth.go` — `CanAccessAgent()`/`CanAdminPlatform()`/`CanCreateAgent()` 更新策略
4. Handler 层权限校验(如 `handlers_admin.go` 的发行限制)

### 新增权限守卫中间件

1. 在 `internal/auth/auth.go` 底部仿照 `RequirePlatformAdmin` (auth.go:452) 编写
2. 从 `FromContext(ctx)` 取 Identity,检查条件,失败调 `writeForbidden()`
3. 在路由注册处包裹目标 handler

## 坑与注意事项

1. **token 只存哈希** — `fc_` 明文仅在 Create/Rotate 时返回一次,丢失不可恢复;`KeyPrefix`(前 10 字符)仅用于 UI 辨识 (`apikey.go:279`)
2. **app_user 的 scopeNS 是 owner 账号 ID 而非 apikey ID** — 这样 key 轮换不会孤立已 mint 的 end-user (`auth.go:275` 注释 + `account.go:345` 参数名 `scopeNS`)
3. **type=user 的 agent 列表每次请求实时查** — 新建 agent 下次请求自动可见,但也意味着 `LookupByToken` 多一次 `ListAgents` 查询 (`apikey.go:220-226`)
4. **actAs 仅限 session super_admin** — apikey 调用方永远不能 actAs,防止 apikey ACL 被绕过 (`auth.go:395`)
5. **RequireSuperAdmin 比 RequirePlatformAdmin 更严** — super_admin 用 type=user key 调用会被 RequireSuperAdmin 拒绝 (`auth.go:443-445`),RequirePlatformAdmin 则放行 type=admin key
6. **EnsureAppUser 的并发竞态** — 两次并发 mint 同一对,第二次 CreateUser 失败后 re-read 返回已有行 (`account.go:383-387`)
7. **queryTokenAllowed 白名单** — `?token=` 仅允许 GET 的文件下载和 SSE subscribe 路径 (`auth.go:337`);其他路径必须用 Authorization header
8. **删除最后一个 super_admin 被拒** — `Accounts.Delete()` 主动计数阻止 (`account.go:399-408`)

## 相关检索命令

```bash
# 查看所有使用 Identity 的 handler
grep -rn "auth.FromContext\|auth.Identity" internal/ --include="*.go"

# 查看哪些路由注册了 RequireSuperAdmin / RequirePlatformAdmin
grep -rn "RequireSuperAdmin\|RequirePlatformAdmin\|RequireWritable" internal/ --include="*.go"

# 追踪 SwitchToAppUser 的所有调用点
grep -rn "SwitchToAppUser" internal/ --include="*.go"

# 查看 store 层 apikey 相关方法
grep -n "APIKey\|WebSession" internal/store/store.go

# 查看 EnsureAppUser 调用链
grep -rn "EnsureAppUser" internal/ --include="*.go"

# 查看 CanAccessAgent 的使用点(了解 agent 鉴权在哪些 handler 执行)
grep -rn "CanAccessAgent" internal/ --include="*.go"
```
