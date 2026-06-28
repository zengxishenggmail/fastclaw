# 配置与 Scope 模型 (internal/config + internal/scope)

## 模块职责

FastClaw 的配置体系。`internal/config` 负责 bootstrap(`FASTCLAW_*` 环境变量)+ agent 配置合并(把 system/user/agent 三层配置叠加成一个 agent 的最终运行配置)。`internal/scope` 负责把 DB 里的配置行(provider/channel/setting)按 **scope 四象限**读写与回退。这是"非 admin 用户继承 admin 共享资源、再叠加私有覆盖"的底层引擎。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/config/env.go` | `LoadEnv()` 读 `FASTCLAW_*`;`ApplyToConfig`;`ScrubBootSecrets`(boot 后抹凭证 env) |
| `internal/config/config.go` | 配置结构体、`MergedAgentConfig`(三层合并)、`ResolveAgents`、`ApplyDefaults`、scope `Chain`、`WithUserID`/`UserIDFromContext` |
| `internal/config/tools.go` | 工具 category/provider 配置解析 |
| `internal/scope/scope.go` | scope 常量、`ScopeFromOwnership`/`OwnershipFromScope`、`Providers`/`Channels`/`Setting` 读、`SaveProvider`/`SaveChannel`/`SaveSetting` 写 |
| `internal/scope/timezone.go` / `parse_timezone.go` | 时区:`Timezone`、`LoadLocationOrLocal`、中文/口语化时区解析 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `LoadEnv` | `internal/config/env.go:52` | 读所有 `FASTCLAW_*` 环境变量 → EnvConfig |
| `ScrubBootSecrets` | `internal/config/env.go`(ScrubBootSecrets) | boot 后从进程环境删除凭证类 env |
| `MergedAgentConfig` | `internal/config/config.go:717` | **把 system/user/agent 三层配置合并**为一个 agent 的最终配置 |
| `ResolveAgents` | `internal/config/config.go:866` | 解析出所有 ResolvedAgent(含 ID/Model/Sandbox 等) |
| `ApplyDefaults` | `internal/config/config.go:703` | 应用默认值 |
| `FallbackEnabled` | `internal/config/config.go:127` | 是否启用 scope 回退链 |
| `WithUserID` / `UserIDFromContext` | `internal/config/config.go`(ctx helpers) | 把 user_id 塞进/取出 context |
| `ScopeFromOwnership` | `internal/scope/scope.go:60` | `(user_id, agent_id)` → scope 标签 + scopeID |
| `OwnershipFromScope` | `internal/scope/scope.go:43` | scope 标签 + scopeID → `(user_id, agent_id)` |
| `Providers` | `internal/scope/scope.go:76` | 按 scope 读 provider(含回退) |
| `AgentScopeProviders` / `UserScopeProviders` | `internal/scope/scope.go:125` / `:149` | 只读某一层 provider |
| `Channels` | `internal/scope/scope.go:169` | 按 scope 读 channel |
| `Setting` / `SettingInto` | `internal/scope/scope.go:217` / `:263` | 读单个 setting(回退) |
| `SaveProvider` / `SaveChannel` / `SaveSetting` | `internal/scope/scope.go:324` / `:339` / `:300` | 按 `(user_id, agent_id)` 写 |
| `SaveProviderByScope` 等 | `internal/scope/scope.go:287` | 按 scope 标签写(内部转 ownership) |

## Scope 四象限(必须理解)

配置归属用 **`(user_id, agent_id)` 二元组**编码,`ScopeFromOwnership`(scope.go:60):

| `(user_id, agent_id)` | scope | 含义 |
|---|---|---|
| `('', '')` | `system` | 全局/平台级 |
| `(X, '')` | `user` | 用户 X 私有 |
| `('', Y)` | `agent` | agent Y 官方配置(用 Y 的人继承) |
| `(X, Y)` | `user-agent` | 用户 X 对 agent Y 的个人覆盖 |

**回退优先级**:读配置时 agent-scope > user-scope > system-scope(`config.go` 的 Chain + `FallbackEnabled` config.go:127,fallback_test.go 验证 `Agent beats User beats System`)。

## 关键调用链 / 数据流

### Bootstrap 配置加载(启动时)
```
config.LoadEnv()                                  (env.go:52)
  → 读 FASTCLAW_HOME/PORT/BIND/STORAGE_*/SANDBOX_*/OBJECT_STORE_*/LOG_LEVEL
  → EnvConfig
gateway.New(env) 用 EnvConfig 开 store/workspace/sandbox  (gateway/gateway.go:245)
runGateway: config.ScrubBootSecrets() 抹掉凭证 env        (main.go)
```

### Agent 最终配置合并(每次加载 UserSpace)
```
gateway.loadUserSpace(userID)                     (gateway/userspace.go)
  → 读 system-scope configs + user-scope configs + agent-scope configs (scope.go: Providers/Channels/Setting)
  → config.MergedAgentConfig 三层叠加                (config.go:717)
  → ResolveAgents → []ResolvedAgent                 (config.go:866)
  → 构造 agent.Manager
```

### Dashboard 改配置(写 + 回退失效)
```
PUT /api/config 或 /api/providers (setup/handlers_scoped.go)
  → scope.SaveProvider/SaveSetting 按 (user_id, agent_id) upsert (scope.go:324/300)
  → store.SaveConfig → configs 表(scope 列由 computeConfigScope 派生) (store/store.go:542)
  → invalidate UserSpace 缓存(否则改了不生效)
```

## 扩展点

### 加一个新的 setting 项
1. 读:用 `scope.Setting(...)`(scope.go:217)或 `SettingInto` 反序列化到结构体。
2. 写:`scope.SaveSetting(store, userID, agentID, name, data)`(scope.go:300)。
3. 若要进 agent 合并配置,在 `config.go` 的结构体 + `MergedAgentConfig`(:717)加字段与合并逻辑。
4. 前端在 Settings 页加 UI,经 `/api/config` 读写。

### 加一个 bootstrap 环境变量
1. `internal/config/env.go` 的 `LoadEnv`(:52)加读取。
2. 若是凭证类,确认会被 `ScrubBootSecrets` 抹掉。
3. README 的环境变量表同步。

## 坑与注意事项

1. **空串有语义** —— `(user_id, agent_id)` 的空串不是"无",而是 system/通配层,改判断逻辑小心。
2. **scope 列是派生的** —— configs.scope 由 `computeConfigScope`(store.go:542)从 `(user_id, agent_id)` 算出,只读用途,别手写。
3. **改配置必须失效缓存** —— UserSpace 缓存了合并结果,不 invalidate 会"改了不生效"(见 gateway/userspace.go、main.go apiResolver 注释)。
4. **bootstrap 只能走 env** —— 没有配置文件;运行期配置全在 DB configs 表。
5. **provider 凭证单独加密** —— 不在 scope 明文存,见 `internal/provider/credentials.go`。
6. **时区解析支持中文口语**("东八区""每天9点")—— `internal/scope/parse_timezone.go`。

## 相关检索命令
```bash
# 配置三层合并逻辑
grep -n "MergedAgentConfig\|FallbackEnabled\|Chain" internal/config/config.go
# scope 读写
grep -n "func Setting\|func SaveSetting\|func Providers\|ScopeFromOwnership" internal/scope/scope.go
# 某 env 变量在哪读
grep -rn "FASTCLAW_SANDBOX\|os.Getenv" internal/config/env.go
# scope 派生
grep -n "computeConfigScope" internal/store/store.go
```
