# 支撑模块杂项 (usage / policy / privacy / workspace / webhook / buildinfo / bus)

## 模块职责

一组横切支撑模块,各自小而专。usage=token 用量计量;policy=工具/网络/文件系统策略引擎;privacy=PII 扫描脱敏;workspace=工作区 blob 存储抽象(本地/S3);webhook=通用 webhook 接收器;buildinfo=版本与部署模式;bus=进程内消息总线(详见 backend-gateway.md)。

## 各模块速览

### internal/usage — token 用量计量
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `SQLMeter.RecordTokens` | `internal/usage/usage.go:326` | 写一条用量(UPSERT 到 token_usage_daily) |
| `MemMeter.RecordTokens` | `internal/usage/usage.go:139` | 内存计量(测试/无 DB) |
| `Totals` / `TopAgents` / `TopUsers` | `internal/usage/usage.go` | 聚合查询(Usage 仪表盘) |
| `NewSQLMeter` | `internal/usage/usage.go`(NewSQLMeter) | SQL 后端计量器 |

调用链:`agent.meterTokens`(loop.go:659)→ `Meter.RecordTokens` → `token_usage_daily` 表;每次成功 LLM 调用落一行(database.go token_usage_daily 注释)。goal 计量经 `internal/agent/goal_hook.go`。

### internal/policy — 策略引擎
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Engine.CheckTool` | `internal/policy/engine.go:120` | 工具是否允许 |
| `Engine.CheckNetwork` / `CheckFilesystem` | `internal/policy/engine.go` | 网络/文件系统访问检查 |
| `LoadPreset` / `LoadFromFile` | `internal/policy/engine.go` | 加载策略 |
| `DefaultPolicy` / `StandardPolicy` / `RestrictedPolicy` | `internal/policy/defaults.go` | 预设策略 |

用途:沙箱/工具执行前的准入控制(glob/host/工具名匹配)。CLI `fastclaw policy` 查看。

### internal/privacy — PII 扫描脱敏
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Scan` | `internal/privacy/scanner.go:63` | 扫描文本中的 PII |
| `Scrub` / `ScrubMessages` | `internal/privacy/scrub.go` | 脱敏 |
| `ContainsPII` | `internal/privacy/scrub.go` | 是否含 PII |

用途:记忆写入前扫描(`agent/memory.go` 的 `SaveMemoryWithScan`),避免把敏感信息写进 MEMORY.md。

### internal/workspace — 工作区 blob 存储
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `NewMetered` | `internal/workspace/metering.go:25` | 带计量的 store 包装 |
| `NewLocalFS` | `internal/workspace/localfs.go`(NewLocalFS) | 本地文件系统后端 |
| `NewS3` | `internal/workspace/s3.go`(NewS3) | S3 兼容后端 |
| `Store` 接口(Put/Get/List/Delete/Stat/Move/SignedURL) | `internal/workspace/workspace.go` | blob 存储抽象 |
| `New`(工厂) | `internal/workspace/factory.go`(New) | 按配置选后端 |

用途:agent 工作区文件、生成产物的持久化;多 pod 用 S3(`FASTCLAW_OBJECT_STORE_*`)。

### internal/webhook — 通用 webhook 接收器
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Server.ListenAndServe` | `internal/webhook/server.go:162` | 启 webhook server |
| `Server.SetHandler` / `Handler` | `internal/webhook/server.go` | 注册处理器 |

注意:此处的 `LookupByToken`(server.go:21 接口)与 auth 包不同,是 webhook 自己的轻量校验。

### internal/buildinfo — 版本与部署模式
| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `IsHostedDeploy` | `internal/buildinfo/buildinfo.go:44` | 是否托管部署(影响某些功能门控) |
| `IsHostExecAllowed` | `internal/buildinfo/buildinfo.go` | 是否允许 host 执行(非沙箱) |

版本/commit/日期由 Makefile `-ldflags` 注入。

### internal/bus — 消息总线
见 [backend-gateway.md](backend-gateway.md)。`InboundMessage`/`OutboundMessage` + `MessageBus`(bus/bus.go)。

## 扩展点

- **加用量维度**:`token_usage_daily` 六元组 PK,改 `RecordTokens`(usage.go:326)+ schema。
- **加策略规则**:`policy/engine.go` 的 Check* + `defaults.go` 预设。
- **加 PII 模式**:`privacy/scanner.go` 的 `Scan`(:63)正则/规则。
- **加存储后端**:实现 `workspace.Store` 接口(仿 s3.go),`factory.go` 加分支。

## 坑与注意事项

1. **用量空 user_id = "system"**:admin/cron 触发的 agent 用量 user_id 为空,UI 显示 system(database.go 注释)。
2. **记忆写入必经 PII 扫描**:别绕过 `SaveMemoryWithScan`。
3. **workspace 计量包装**:`NewMetered`(metering.go:25)包一层计量;多 pod 用 S3 否则文件不共享。
4. **host 执行受 buildinfo 门控**:托管部署默认禁 host 执行,强制沙箱(`IsHostExecAllowed`)。

## 相关检索命令
```bash
grep -n "RecordTokens\|Totals\|TopAgents" internal/usage/usage.go
grep -n "CheckTool\|CheckNetwork\|CheckFilesystem" internal/policy/engine.go
grep -n "func Scan\|func Scrub\|ContainsPII" internal/privacy/*.go
grep -rn "func New\|Store interface\|SignedURL" internal/workspace/
grep -n "IsHostedDeploy\|IsHostExecAllowed" internal/buildinfo/buildinfo.go
```
