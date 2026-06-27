# CLI (cmd/fastclaw + internal/agentcli)

## 模块职责

`cmd/fastclaw` 是命令行入口,基于 cobra 注册根命令 + 13 个子命令。除 `gateway`(启动服务)外,其余子命令多数**直接打开 store**(不需要 gateway 在跑)对 DB 进行读写,写后给运行中的 gateway 发 SIGHUP 热重载。`internal/agentcli` 是 `fastclaw agents` 子命令的底层实现(直接走与 Dashboard 相同的 store 代码路径)。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `cmd/fastclaw/main.go` | `main()` 注册根命令 + 13 子命令;`runGateway` 启动链(见 PROJECT_CONTEXT §5) |
| `cmd/fastclaw/cmd_agents.go` | `agents` 子命令(init/ls/config/files/rm)+ `ensureGatewayRunning`/`notifyGatewayReload` |
| `cmd/fastclaw/cmd_apikey.go` | `apikey` 子命令(create/list/delete/rotate) |
| `cmd/fastclaw/cmd_admin.go` | `admin` 子命令(create-user/reset-password/grant-role/list-users)+ `openStoreFromEnv`(:29) |
| `cmd/fastclaw/cmd_provider.go` | `provider`(list/create/delete) |
| `cmd/fastclaw/cmd_skill.go` | `skill`(list/search/install/update/remove/info) |
| `cmd/fastclaw/cmd_plugin.go` | `plugin`(list/install/remove,支持 npm/github/hub/local) |
| `cmd/fastclaw/cmd_sandbox.go` | `sandbox`(list/create/connect/destroy) |
| `cmd/fastclaw/cmd_policy.go` | `policy`(list/show) |
| `cmd/fastclaw/cmd_daemon.go` | `daemon`(start/stop/restart/status/logs/install/uninstall/run) |
| `cmd/fastclaw/cmd_session.go` | `session`(export) |
| `cmd/fastclaw/cmd_version.go` | `version` + `upgrade`(自更新二进制) |
| `internal/agentcli/agentcli.go` | agents 命令底层:`Init`(:72)/`Resolve`(:300)/`SetConfig`(:395)/`PutFile`(:462)/`List`/`Remove` |

## 13 个子命令一览(main.go 注册)

| 命令 | 作用 | 需要 gateway? |
|---|---|---|
| `gateway` | 启动服务(默认无子命令时也跑这个) | 它就是 |
| `agents` | 创建/管理 agent(init/ls/config/files/rm) | 否(直接开 store);init 会拉起 gateway |
| `apikey` | API key 增删查轮换 | 否(直接开 store) |
| `admin` | 用户管理(建用户/重置密码/授权) | 否 |
| `provider` | provider 配置 | 否 |
| `skill` | 技能安装管理 | 否 |
| `plugin` | 插件安装管理 | 否 |
| `sandbox` | 沙箱管理 | 视后端 |
| `policy` | 策略查看 | 否 |
| `daemon` | 后台进程/系统服务管理 | 管理它 |
| `session` | 会话导出 | 否(开 store) |
| `version` | 版本信息 | 否 |
| `upgrade` | 自更新二进制 | 否 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `main` | `cmd/fastclaw/main.go:88` | 注册根命令 + 13 子命令 |
| `runGateway` | `cmd/fastclaw/main.go:124` | 启动链 |
| `openStoreFromEnv` | `cmd/fastclaw/cmd_admin.go:29` | 按 `FASTCLAW_*` 开 store(多数子命令共用) |
| `agentcli.Init` | `internal/agentcli/agentcli.go:72` | 创建/更新 agent(provider/model/sandbox/files 一把梭) |
| `agentcli.Resolve` | `internal/agentcli/agentcli.go:300` | 按显示名或 `agt_` id 解析 agent(歧义报错) |
| `agentcli.SetConfig` | `internal/agentcli/agentcli.go:395` | 设置 agent 配置项(含 provider.xxx 路由) |
| `agentcli.PutFile` | `internal/agentcli/agentcli.go:462` | 写 agent 系统文件(SOUL.md 等,allowlist) |
| `ensureGatewayRunning` | `cmd/fastclaw/cmd_agents.go`(ensureGatewayRunning) | agents init 时确保 gateway 在跑 |
| `notifyGatewayReload` | `cmd/fastclaw/cmd_agents.go`(notifyGatewayReload) | 写操作后发 SIGHUP |

## 关键调用链 / 数据流

### CLI 写操作(以 agents config set 为例)
```
fastclaw agents config alpha set temperature 0.7
  → cmd_agents.go: 解析 → openStoreFromEnv 开 store        (cmd_admin.go:29)
  → agentcli.Resolve("alpha") 定位 agent                   (agentcli.go:300)
  → agentcli.SetConfig(agent-scope 写 configs 表)           (agentcli.go:395)
  → notifyGatewayReload 发 SIGHUP                          (cmd_agents.go)
  → 运行中的 gateway 收到 → ReloadAgents 热重载             (gateway/reload_unix.go)
```

### agents init(零到可聊)
```
fastclaw agents init alpha --provider openai --model openai/gpt-4o-mini --api-key-env OPENAI_API_KEY
  → agentcli.Init(agentcli.go:72)
    → 空库则建 admin 用户(随机密码打印一次)
    → 写 agents 行 + agent-scope provider/model 配置
    → ensureGatewayRunning(没跑就后台拉起)
  → 立即可在 http://localhost:18953 访问
```

## 扩展点

### 加一个 CLI 子命令
1. 在 `cmd/fastclaw/` 新建 `cmd_xxx.go`,写 `xxxCmd() *cobra.Command`(仿 `cmd_apikey.go`)。
2. 在 `main.go` 的 `main()`(:88)里 `rootCmd.AddCommand(xxxCmd())`。
3. 需要 DB 就用 `openStoreFromEnv`(cmd_admin.go:29);写后视情况 `notifyGatewayReload`。

### 加一个 agents 子能力
- `internal/agentcli/agentcli.go` 加方法,`cmd_agents.go` 加 cobra 子命令暴露。

## 坑与注意事项

1. **CLI 与 Dashboard 共用一个 store**:`FASTCLAW_HOME`/`FASTCLAW_STORAGE_DSN` 指向同一库,CLI 建的 agent 在 UI 可见,反之亦然。
2. **多数子命令不需要 gateway 在跑**:直接开 store 操作;但 `agents init` 会拉起 gateway。
3. **写后靠 SIGHUP 热重载**:CLI 改了配置,运行中的 gateway 靠 SIGHUP 感知(`notifyGatewayReload`);Windows 无 SIGHUP,提示手动 `daemon restart`。
4. **agent 解析有歧义检测**:`Resolve`(:300)同名/同 id 冲突会报错不猜(agentcli_test.go 验证)。
5. **CLI 建不了 type=agent 的 apikey**:`cmd_apikey.go` 调 `Create` 时 agentIDs 传 nil(见 API_KEY_GUIDE.md);agent 类型用 UI/API。
6. **系统文件名 allowlist**:`PutFile`(:462)只接受 SOUL.md/IDENTITY.md 等白名单文件名。

## 相关检索命令
```bash
# 子命令注册
grep -n "AddCommand" cmd/fastclaw/main.go
# 某子命令实现
grep -n "func apikeyCreateCmd\|func agentsConfigCmd" cmd/fastclaw/cmd_*.go
# agents 底层
grep -n "func Init\|func Resolve\|func SetConfig\|func PutFile" internal/agentcli/agentcli.go
# 热重载触发
grep -rn "notifyGatewayReload\|SignalReload" cmd/fastclaw/
```
