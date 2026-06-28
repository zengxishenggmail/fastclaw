# 调度、任务队列与守护进程 (internal/cron + internal/taskqueue + internal/daemon)

## 模块职责

三个支撑性运行时模块。`internal/cron` 是定时任务调度器:轮询 DB `cron_jobs`,到期则构造消息投总线触发 agent(支持 cron 表达式 / interval / once)。`internal/taskqueue` 是每会话串行任务队列:保证同一会话的消息按序处理、不并发打架。`internal/daemon` 是后台进程管理:PID 文件、launchd/systemd 服务安装、SIGHUP 热重载、daemon start/stop/status。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/cron/scheduler.go` | `Scheduler`:`NewSchedulerFromStore`(:139)、`processDueJobs`(:218)、cron/interval/once 匹配、`NotifyJobCreated`、时区感知 |
| `internal/taskqueue/queue.go` | `Queue`:`Submit`(:94)、每会话串行、空闲队列清理、最近任务记录 |
| `internal/daemon/daemon.go` | `WritePIDFile`(:263)、`RunLoop`(:118)、`Start`/`Stop`/`GetStatus`/`SignalReload`、PID 存活判断 |
| `internal/daemon/service.go` | `Install`(:14)/`Uninstall`:launchd(macOS)/systemd(Linux) 服务注册 |
| `internal/daemon/proc_unix.go` / `proc_windows.go` | 进程信号(SIGHUP/SIGTERM)平台实现 |
| `internal/gateway/cron_adapter.go` | 把 store 适配成 scheduler 需要的接口 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `NewSchedulerFromStore` | `internal/cron/scheduler.go:139` | 从 store 构造调度器 |
| `Scheduler.processDueJobs` | `internal/cron/scheduler.go:218` | 取到期任务并触发 |
| `Scheduler.Start` | `internal/cron/scheduler.go`(Start) | 启轮询循环 |
| `Scheduler.NotifyJobCreated` | `internal/cron/scheduler.go`(NotifyJobCreated) | agent 新建 cron 后立即唤醒调度 |
| `nextCronOccurrence` / `NextOccurrenceIn` | `internal/cron/scheduler.go` | 算下次触发时间(时区感知) |
| `Queue.Submit` | `internal/taskqueue/queue.go:94` | 提交任务到会话队列(串行) |
| `Queue.processChatQueue` | `internal/taskqueue/queue.go`(processChatQueue) | 单会话顺序消费 |
| `daemon.WritePIDFile` | `internal/daemon/daemon.go:263` | 写 PID 文件 |
| `daemon.RunLoop` | `internal/daemon/daemon.go:118` | daemon 主循环 |
| `daemon.SignalReload` | `internal/daemon/daemon.go`(SignalReload) | 发 SIGHUP 触发热重载 |
| `daemon.Install` | `internal/daemon/service.go:14` | 注册系统服务 |

## 关键调用链 / 数据流

### 定时任务触发
```
Scheduler.Start → 轮询循环(pollStore)                  (cron/scheduler.go)
  → processDueJobs(取 next_run<=now 且 enabled 的行)     (scheduler.go:218)
    → LockCronJob(多 pod 抢锁,locked_by/locked_at)      (store)
    → 按 type 算是否触发(runCronExpr/runInterval/runExact)
    → 构造 InboundMessage(用 cron_jobs 行的 channel/chat_id)→ 投总线
    → UpdateCronJobRun 更新 last_run/next_run
    → 连续失败 IncrementCronJobFailure,超阈值自删
agent 运行时 create_cron_job 工具新建任务后 → NotifyJobCreated 立即唤醒  (tools/cron.go, scheduler.go)
```

### 每会话串行队列
```
入站消息 → taskqueue.Queue.Submit(sessionKey, task)     (queue.go:94)
  → 每个 sessionKey 一个 goroutine + channel,顺序 processChatQueue 消费
  → 同会话消息不并发(防止工具/会话状态竞态)
  → 空闲队列定时清理 cleanupIdleQueues
```

### 守护进程与热重载
```
fastclaw daemon start → 后台进程 → WritePIDFile(daemon.go:263) → RunLoop(:118)
fastclaw daemon install → service.Install(launchd/systemd)     (service.go:14)
CLI 写操作(agents config set 等)→ SignalReload 发 SIGHUP
  → gateway notifyReloadSignal(reload_unix.go)→ ReloadAgents 热重载
```

## 扩展点

### 加一种定时任务类型
1. `cron_jobs` 表的 `type` 字段(cron/interval/once);在 `scheduler.go` 的 `processDueJobs`(:218)/`getNextRun` 加新 type 分支。
2. agent 侧工具 `create_cron_job`(`internal/agent/tools/cron.go`)暴露给 LLM。

### 改任务队列并发策略
- `taskqueue/queue.go` 的 `Submit`(:94)/`processChatQueue`;默认按会话串行,改并发度要小心会话状态竞态。

### 改服务安装
- `internal/daemon/service.go`:`installLaunchd`(macOS)/`installSystemd`(Linux);Windows 只打印手动说明。

## 坑与注意事项

1. **多 pod 用行锁防重**:`cron_jobs` 的 `locked_by`/`locked_at` + `LockCronJob` 保证一个任务只被一个 pod 触发。
2. **死任务自删**:目标 channel 不可达时 `failure_count` 累加,超阈值自删,避免僵尸任务刷日志(database.go cron_jobs 注释)。
3. **时区感知**:cron 表达式按任务的 `timezone` 列计算(scheduler_tz_test.go);改时间逻辑注意时区。
4. **会话串行是正确性保证**:taskqueue 防止同会话并发改 session 状态;别为了"快"去掉串行。
5. **SIGHUP 仅 Unix**:Windows 无 SIGHUP,CLI 写操作后提示手动 `daemon restart`(reload_windows.go)。
6. **NotifyJobCreated 避免延迟**:agent 新建 cron 后主动唤醒调度器,否则要等下次轮询。

## 相关检索命令
```bash
# 调度核心
grep -n "processDueJobs\|nextCronOccurrence\|LockCronJob\|NotifyJobCreated" internal/cron/scheduler.go
# 任务队列
grep -n "func.*Submit\|processChatQueue\|cleanupIdleQueues" internal/taskqueue/queue.go
# daemon 管理
grep -n "WritePIDFile\|RunLoop\|SignalReload\|GetStatus" internal/daemon/daemon.go
# 服务安装
grep -n "installLaunchd\|installSystemd" internal/daemon/service.go
# create_cron_job 工具
grep -n "makeCreateCronJob\|RegisterCronTools" internal/agent/tools/cron.go
```
