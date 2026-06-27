# IM 渠道适配器 (internal/channels)

## 模块职责

把各 IM 平台(Telegram / Discord / Slack / Feishu飞书 / LINE / WeChat微信 / 内部 Web)统一适配成 FastClaw 的 `Channel` 接口。负责收消息(webhook 或轮询)→ 投递到消息总线、发消息(把 agent 回复 Send 回平台)、打字状态、消息分片、Markdown 转换。`Manager` 管理所有已注册 channel 实例,并通过 lease 在多 pod 下防止重复轮询。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/channels/manager.go` | `Manager`:注册/启动/注销 channel、`dispatchOutbound`(:243)路由出站、lease 认领 |
| `internal/channels/base.go` | 公共工具:出站文本分片 `SplitOutboundText`、Markdown 表格扁平化 |
| `internal/channels/telegram.go` | Telegram 适配(轮询 getUpdates、内联键盘、MarkdownV2) |
| `internal/channels/discord.go` | Discord 适配(slash command、消息分片) |
| `internal/channels/slack.go` | Slack 适配(Events API) |
| `internal/channels/feishu.go` / `feishu_ws.go` | 飞书适配(webhook 解密 + 长连接) |
| `internal/channels/line.go` | LINE 适配(HMAC 验签、reply token) |
| `internal/channels/wechat.go` | 微信适配(最大,39KB:CDN 上传、媒体、AES) |
| `internal/channels/web.go` | 内部 Web channel(Dashboard chat 的出站 fan-out) |
| `internal/channels/lease.go` | 分布式租约:`Acquire`/`Renew`/`Release`(多 pod 单实例轮询) |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Manager` | `internal/channels/manager.go:45`(NewManager) | 持有所有 channel 实例 |
| `NewManagerWithLeaser` | `internal/channels/manager.go:52` | 带 lease 的 Manager(多 pod) |
| `Manager.RegisterAndStart` | `internal/channels/manager.go:114` | 注册并启动一个 channel |
| `Manager.RegisterSingletonAndStart` | `internal/channels/manager.go:121` | 单例 channel(需 lease) |
| `Manager.dispatchOutbound` | `internal/channels/manager.go:243` | 把出站消息路由到正确 channel |
| `Manager.routeOutbound` | `internal/channels/manager.go:208` | 选 channel 实例 |
| `Manager.ClaimTelegramToken` | `internal/channels/manager.go:70` | Telegram token 认领(防多实例冲突) |
| `Channel` 接口(Start/Send/SendTyping/Name/...) | 各适配器实现(如 `telegram.go` NewTelegram) | 统一适配接口 |
| `SplitOutboundText` | `internal/channels/base.go`(SplitOutboundText) | 长回复分片 |
| lease `Acquire`/`Renew`/`Release` | `internal/channels/lease.go` | 多 pod 单实例选举 |

## 关键调用链 / 数据流

### 入站(IM → agent)
```
[webhook 类] Feishu/LINE: setup HTTP 端点 → gateway.DispatchXxxWebhook → 适配器 HandleWebhook  (setup/server.go, gateway/reload.go, channels/feishu.go|line.go)
[轮询类] Telegram/WeChat: 适配器 Start() goroutine 拉取 getUpdates                            (channels/telegram.go|wechat.go)
  → 构造 bus.InboundMessage → 投递总线
  → gateway.processInbound 路由(见 backend-gateway.md)                                       (gateway/routing.go:35)
```

### 出站(agent 回复 → IM)
```
agent 回复 → bus.OutboundMessage
  → channels.Manager.dispatchOutbound                (manager.go:243)
  → routeOutbound 选中 channel 实例                   (manager.go:208)
  → channel.Send(分片 SplitOutboundText、Markdown 转换) (base.go + 各适配器)
  → 平台 API
```

### channel 注册(从 DB 起 bot)
```
gateway.registerChannelsFromStore(gateway.go:744)
  → 读 configs 表 channel 行 → gateway/channels.go register*
  → Manager.RegisterAndStart / RegisterSingletonAndStart  (manager.go:114/121)
  → 单例类先 lease.Acquire(多 pod 只一个 pod 轮询)        (lease.go)
```

## 扩展点

### 加一个新 IM 平台
1. 新建 `internal/channels/<platform>.go`,实现 `Channel` 接口(参考 `telegram.go`:`Start`/`Send`/`SendTyping`/`Name`/`AccountID`/`BotUsername` + `New<Platform>`)。
2. 在 `internal/gateway/channels.go` 加 `register<Platform>Channels`(从 DB config 解码凭证 → 构造 → `RegisterAndStart`)。
3. 在 `internal/setup/handlers_agent_channels.go` 加连接端点(凭证校验,如 telegram getMe / discord /users/@me)。
4. 前端 `web/src/app/agents/[id]/channels/page.tsx` 加连接 UI。
5. 若是 webhook 类,在 `internal/setup/server.go` 加 webhook 路由(无 fastclaw 认证,适配器内验签)。

## 坑与注意事项

1. **webhook 类端点无 fastclaw 认证**(feishu/line):靠适配器内验签(LINE 是 HMAC-SHA256,飞书是 verification_token)。
2. **单例 channel 靠 lease 防重**:轮询/长连类(WeChat/Telegram 等)多 pod 下用 `channel_leases` 表选举,只一个 pod 实际轮询(lease.go + manager.go:121)。
3. **会话按 channel+chatID 隔离**:同一 agent 的 Telegram 线程和 Discord 线程是不同 session(sessions 表三元组)。
4. **Markdown 要转换**:各平台 Markdown 方言不同(Telegram MarkdownV2 转义、表格扁平化),`base.go` + 各适配器处理。
5. **出站要分片**:平台有长度上限,`SplitOutboundText` 切分。
6. **WeChat 最复杂**(39KB):涉及 AES、CDN 媒体上传、二维码登录;改动前通读。

## 相关检索命令
```bash
# Channel 接口的实现者
grep -rn "func New[A-Z].*Channel\|func (.*) Send(\|func (.*) Start(" internal/channels/
# 注册逻辑
grep -n "RegisterAndStart\|dispatchOutbound\|routeOutbound" internal/channels/manager.go
# 从 DB 起 channel
grep -n "register.*Channels\|decodeChannelConfig" internal/gateway/channels.go
# 连接端点
grep -n "handleConnectAgent" internal/setup/handlers_agent_channels.go
```
