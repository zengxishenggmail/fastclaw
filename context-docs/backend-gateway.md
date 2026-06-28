# Gateway 中枢 (internal/gateway + internal/bus)

## 模块职责

FastClaw 的组装中枢与运行时核心。`gateway.New` 把 store/workspace/usage/sandbox/provider/channels/taskqueue/bus 全部组装起来;`gateway.Run` 启动消息总线消费与 channel 适配器。它持有 **UserSpace 注册表**(按 user_id 缓存"一个用户能看到的 agent + 配置"),并把进来的 IM 消息路由到正确的 (user, agent)。`internal/bus` 是进程内消息总线(inbound/outbound)。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/gateway/gateway.go` | `Gateway` 结构体、`New`(组装,:245)、`Run`(:554)、`UserSpaceFor`(:517)、`EnsureAgent`、工具链注册、媒体处理 |
| `internal/gateway/userspace.go` | **UserSpace 注册表 + 加载**:`loadUserSpace`(:622)、`assembleConfig`(:209)、`EnsureAgent`(:357,注入外部 agent)、缓存 get/getOrLoad/invalidate/evictIdle(:976-1043)、sandbox 池构建 |
| `internal/gateway/routing.go` | **IM 消息路由**:`processInbound`(:35)、`resolveChannelOwner`(:91)、`resolveChatter`(:148)、`routeDM`(:202)/`routeGroup`(:224)、`matchAgent`(:290)、steer |
| `internal/gateway/channels.go` | 从 DB 注册各 IM channel 实例(telegram/discord/.../wechat) |
| `internal/gateway/reload.go` / `reload_unix.go` / `reload_windows.go` | 热重载:`ReloadAgents`/`InvalidateUser`/`InvalidateAgent`、SIGHUP 信号 |
| `internal/gateway/cron_adapter.go` | 把 store 适配成 cron 调度器需要的接口 |
| `internal/gateway/dedup.go` | IM 消息去重(防重复投递) |
| `internal/bus/bus.go` | `MessageBus`、`InboundMessage`/`OutboundMessage`、`New` |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Gateway.New` | `internal/gateway/gateway.go:245` | 组装一切依赖,返回 Gateway |
| `Gateway.Run` | `internal/gateway/gateway.go:554` | 启总线消费 + channel 适配器(阻塞) |
| `Gateway.UserSpaceFor` | `internal/gateway/gateway.go:517` | 按 user_id 取 UserSpace(缓存) |
| `Gateway.EnsureAgent` | `internal/gateway/gateway.go:539` | 把外部 agent 注入某用户的 UserSpace(公开 agent / super_admin chat) |
| `loadUserSpace` | `internal/gateway/userspace.go:622` | 加载一个用户空间(读配置、建 agent.Manager、装 sandbox) |
| `assembleConfig` | `internal/gateway/userspace.go:209` | 把 system/user/agent 配置组装成该用户的 Config |
| `userSpaceRegistry.getOrLoad` | `internal/gateway/userspace.go:989` | 缓存命中或加载 |
| `userSpaceRegistry.evictIdle` | `internal/gateway/userspace.go:1026` | 空闲驱逐(30 分钟) |
| `processInbound` | `internal/gateway/routing.go:35` | IM 入站消息处理主入口 |
| `resolveChannelOwner` | `internal/gateway/routing.go:91` | 定位 channel 绑定的 owner 用户 |
| `resolveChatter` | `internal/gateway/routing.go:148` | 定位实际聊天者(IM sender → app_user) |
| `matchAgent` | `internal/gateway/routing.go:290` | 选中要回复的 agent |
| `MessageBus` | `internal/bus/bus.go`(New) | 进程内消息总线 |

## 关键调用链 / 数据流

### 启动组装
```
runGateway → gateway.New(env)                      (gateway.go:245)
  → 开 store(store.New) / workspace / usage / sandbox pool / provider / taskqueue / bus
  → newUserSpaceRegistry(缓存空壳, startEvictor)    (userspace.go:963, :1045)
gateway.Run()                                       (gateway.go:554)
  → registerChannelsFromStore(从 DB 起 IM 适配器)   (gateway.go:744, channels.go)
  → 消费 bus inbound → routing.processInbound
```

### UserSpace 懒加载(每个用户首次请求)
```
UserSpaceFor(userID)                                (gateway.go:517)
  → registry.getOrLoad(userID)                      (userspace.go:989)
      命中 → 返回缓存
      未命中 → loadUserSpace(userID)                (userspace.go:622)
        → 读 configs(system+user+agent 三层) + agents 表
        → assembleConfig                            (userspace.go:209)
        → agent.NewManager + 逐 agent 构建
        → attachSandboxToAgents                     (userspace.go:175)
  → 30 分钟空闲后 evictIdle 驱逐                      (userspace.go:1026)
```

### IM 消息路由
```
channel 适配器收到消息 → bus.InboundMessage           (channels/*.go)
  → gateway 消费 → processInbound                    (routing.go:35)
  → dedup 去重                                       (dedup.go)
  → resolveChannelOwner(这个 bot 属于哪个 user)       (routing.go:91)
  → resolveChatter(IM sender → chatter user_id)      (routing.go:148)
  → routeDM / routeGroup → matchAgent                (routing.go:202/224/290)
  → UserSpaceFor(owner) → agent.HandleMessage        (gateway.go:517, agent/loop.go)
  → 回复 → OutboundMessage → channel.Send             (channels/manager.go)
```

## 扩展点

### 改 UserSpace 加载/缓存行为
- 加载逻辑全在 `userspace.go:loadUserSpace`(:622);缓存策略在 `userSpaceRegistry`(:963 起)。改空闲驱逐时长看 `startEvictor`(:1045)。

### 改 IM 路由规则(选哪个 agent 回复)
- `routing.go` 的 `matchAgent`(:290)/`agentByMention`(:405)/`groupBehaviorFor`(:452)。群聊 vs 私聊在 `routeGroup`/`routeDM`。

### 加一个需要被中枢组装的新依赖
- 在 `gateway.New`(:245)里初始化并存进 Gateway 结构体,加对应 getter(仿 `Store()`/`Workspace()`/`Usage()`),在 main.go 装配进 setup.Server。

## 坑与注意事项

1. **UserSpace 是缓存** —— 配置/agent 变更后必须 `InvalidateUser`/`InvalidateAgent`/`ReloadAgents`(reload.go),否则旧配置一直生效到 30 分钟驱逐(main.go apiResolver 注释详细描述了这个坑)。
2. **setup ↔ gateway 通过 apiResolver 接口解耦** —— gateway 不直接被 setup 依赖;新加的 gateway 能力若要给 HTTP 用,得在 `cmd/fastclaw/main.go` 的 apiResolver 上加方法。
3. **EnsureAgent 注入外部 agent**(userspace.go:357)用于"公开 agent 被非 owner 聊"和"super_admin 跨租户 chat" —— agent 身份来自 owner 行,但 session/memory 按调用者 user_id 隔离;改这里小心多租户语义。
4. **channel 注册依赖 DB + lease** —— 多 pod 下用 `channel_leases` 防重复轮询(channels.go + store)。
5. **bus 满时丢弃** —— 总线有容量,goal/cron publish 失败要容错(见 agent/goal/continue.go)。

## 相关检索命令
```bash
# 中枢组装了什么
grep -n "func (g \*Gateway)\|gw\.\|New(" internal/gateway/gateway.go
# UserSpace 加载
grep -n "loadUserSpace\|getOrLoad\|invalidate\|evictIdle" internal/gateway/userspace.go
# IM 路由
grep -n "processInbound\|matchAgent\|resolveChatter\|routeDM\|routeGroup" internal/gateway/routing.go
# 热重载
grep -rn "InvalidateUser\|InvalidateAgent\|ReloadAgents\|SIGHUP" internal/gateway/
```
