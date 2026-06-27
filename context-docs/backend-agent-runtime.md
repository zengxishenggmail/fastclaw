# Agent 运行时核心 (internal/agent + internal/agent/tools)

## 模块职责

FastClaw 的心脏。`internal/agent` 实现单个 agent 的对话主循环:接收消息 → 拼装系统提示与上下文 → 调 LLM(流式/非流式)→ 执行工具调用循环 → 持久化会话 → 返回回复。`internal/agent/tools` 是内置工具集(exec/read_file/write_file/web_fetch/memory_search/cron 等)的实现与注册表。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/agent/loop.go` | **主循环**(137KB,最大文件)。Agent 结构体、`NewAgentWithSkillsCfg` 构造、`HandleMessage`/`HandleMessageStream`/`HandleWebChat*` 入口、工具调用循环、Plan 模式、steer、计量、goal 接线 |
| `internal/agent/manager.go` | `Manager`:按 agent ID 持有多个 Agent 的 map,`AgentByID`/`DefaultAgent`/`AddAgent`/`UpdateProvider` 热重载 |
| `internal/agent/context.go` | `ContextBuilder`:拼装系统提示(SOUL/IDENTITY/MEMORY/skills/tools/时区/sender) |
| `internal/agent/memory.go` | 记忆读写:MEMORY.md 加载/保存、历史追加、自动持久化、PII 扫描 |
| `internal/agent/skills.go` | 技能加载:发现、frontmatter 解析、渐进式披露 summary 构建 |
| `internal/agent/compaction.go` | 消息压缩:超长历史压缩为摘要,`EstimateTokens` |
| `internal/agent/subagent.go` | 子 agent:`RunSubagent` 派生临时 agent 执行子任务 |
| `internal/agent/hooks.go` | hook 注册表:`BeforeModelCall`/`AfterModelCall`/`AfterToolCall` 等 |
| `internal/agent/slash.go` / `slash_goal.go` | `/` 斜杠命令(/model /compact /undo /goal 等) |
| `internal/agent/event_hub.go` / `events.go` | 实时事件分发(SSE chunk 推送) |
| `internal/agent/sdkbridge.go` | 把内置工具桥接为 LLM SDK 的 tool 定义 |
| `internal/agent/tools/registry.go` | **工具注册表** `Registry`:`registerBuiltins` 注册所有内置工具、`Execute` 执行、按模式过滤 |
| `internal/agent/tools/exec.go` | `exec` 工具(host 执行 / sandbox 执行) |
| `internal/agent/tools/file.go` | read_file/write_file/edit/list_dir(含 sandbox 镜像) |
| `internal/agent/tools/memory_search.go` | `memory_search` 工具(走 FTS) |
| `internal/agent/tools/cron.go` | `create_cron_job`/`list_cron_jobs`/`delete_cron_job` |
| `internal/agent/tools/web_fetch.go` | `web_fetch`(含 SSRF 防护 isBlockedAddr) |
| `internal/agent/tools/subagent.go` / `delegate.go` | 子 agent / 委派工具 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Agent` 结构体 | `internal/agent/loop.go:~318`(`name: rc.ID` 在 :324) | 单个 agent 运行时实例 |
| `NewAgentWithSkillsCfg` | `internal/agent/loop.go:265` | 主构造函数(provider/registry/sessions/memory/ctxBuilder 装配) |
| `Agent.Name()` | `internal/agent/loop.go:438` | 返回 `a.name`(=agent ID,**不是显示名**) |
| `Agent.HandleMessage` | `internal/agent/loop.go:1736` | **非流式主循环**(IM / OpenAI 非流式入口) |
| `Agent.HandleMessageStream` | `internal/agent/loop.go:2524` | **流式主循环**(返回 StreamReader) |
| `Agent.HandleWebChatStream` | `internal/agent/loop.go:485` | Web SSE 入口(转交 stream 主循环) |
| `Agent.runPostTurn` | `internal/agent/loop.go:2427` | 一轮结束后处理(记忆更新、goal、媒体) |
| `Agent.buildUserMessage` | `internal/agent/loop.go:866` | 构造发给 LLM 的 user 消息(含图片/goal context) |
| `Agent.WireGoals` | `internal/agent/loop.go:782` | 接线 goal 工具 + 计量 hook |
| `handlePlanMode` | `internal/agent/loop.go:1622` | Plan 模式(只读规划,不执行写工具) |
| `Manager.AgentByID` | `internal/agent/manager.go:301` | 按 ID 取 agent(map key 是 agent ID) |
| `Manager.DefaultAgent` | `internal/agent/manager.go:306` | 单 agent 时的默认 agent |
| `Manager.AddAgent` | `internal/agent/manager.go:~256` | 热重载动态加 agent |
| `ContextBuilder.BuildSystemPrompt` | `internal/agent/context.go:275` | 拼系统提示入口 |
| `ContextBuilder.BuildRuntimeContext` | `internal/agent/context.go`(BuildRuntimeContext) | 运行时上下文(时区/工作区/sender) |
| `Registry.registerBuiltins` | `internal/agent/tools/registry.go:851` | 注册所有内置工具 |
| `Registry.Execute` | `internal/agent/tools/registry.go`(Execute) | 执行一次工具调用 |
| `Registry.DefinitionsForMode` | `internal/agent/tools/registry.go` | 按模式(chat/plan)返回可用工具定义 |

## 关键调用链 / 数据流

### 一轮对话(非流式 `HandleMessage`,loop.go:1736)
```
HandleMessage(ctx, msg)                                  (loop.go:1736)
  → bindSession 绑定/恢复会话                              (loop.go:172)
  → ctxBuilder.BuildSystemPrompt(拼 SOUL/IDENTITY/MEMORY/skills/tools) (context.go:275)
  → buildUserMessage(当前 user 消息 + 附件 + goal context) (loop.go:866)
  → 循环:
      provider.Chat / streamChatToResponse → LLM          (loop.go:692, provider/*)
      LLM 返回 tool_calls ? → Registry.Execute 逐个执行     (tools/registry.go)
          exec/file 工具可能进 sandbox                      (tools/exec.go, sandbox/)
      工具结果追加回消息历史,继续循环
      无 tool_calls → 得到最终文本回复,跳出
  → runPostTurn(记忆复盘、goal 计量、媒体抽取)             (loop.go:2427)
  → session 持久化(session_messages 追加)                 (session/)
  → 返回 reply 字符串
```

### 工具调用循环里的迭代上限
- 有迭代上限保护(`iterationCapMetadata` loop.go:2919、`capReachedNudge` :2905);到达上限会插入 nudge 并走 `streamFinalDeliveryAfterCap`(:2796)收尾,避免无限工具循环。

### 上下文拼装(context.go)
```
BuildSystemPrompt                                         (context.go:275)
  → loadFile(SOUL.md / IDENTITY.md / AGENTS.md / TOOLS.md) (context.go: loadFile/loadFileForUser)
  → MEMORY.md(memory.go LoadMemory)
  → skills summary(skills.go BuildSkillsSummary,渐进式披露)
  → thinking prompt / chatbot 持久化提醒 / channel hints
```

### 记忆(memory.go)
```
对话结束 → runPostTurn → ReviewAndUpdateMemory / AutoPersistMemory  (memory.go)
  → SaveMemoryWithScan(写前 PII 扫描 privacy.Scan)        (memory.go, privacy/)
读取 → LoadMemory / LoadUserFile(按 chatter user_id 分层)
```

## 扩展点

### 加一个内置工具
1. 在 `internal/agent/tools/` 新建文件,仿 `file.go`/`web_fetch.go` 写 `makeXxxTool()` 返回工具定义 + 执行闭包。
2. 在 `registry.go` 的 `registerBuiltins`(:851)里调用你的 `RegisterXxx`。
3. 决定是否需要 sandbox(看 `exec.go`/`file.go` 的 sandboxed 变体)、是否受 policy 限制(`route.go` 的危险路径判断)。
4. 工具 schema 通过 `sdkbridge.go` 暴露给 LLM —— 确认 InputSchema 正确。
5. 若工具按模式可见性不同(plan 模式禁写),更新 `DefinitionsForMode` / `builtinAllowForMode`(loop.go:3035)。

### 改对话主循环行为
- 主入口在 `loop.go:1736`(非流式)与 `:2524`(流式)。两条路径逻辑相似但分开维护 —— **改一处记得改另一处**。

### 加 hook(模型调用前后)
- `internal/agent/hooks.go` 定义 hook 类型;`WireGoals`(loop.go:782)是接线示例(注册计量 hook)。

## 坑与注意事项

1. **loop.go 是 137KB 巨型文件** —— 用符号大纲(get_document_symbols)定位,别全读。
2. **流式与非流式两条主循环** `HandleMessage`(:1736)和 `HandleMessageStream`(:2524)是分开实现的,改行为要同步两处。
3. **agent map 的 key 是 agent ID(`agt_xxx`)不是显示名**(manager.go:301 + loop.go:324 `name:rc.ID`)。
4. **配置变更需热重载** Manager 持有的 Agent 是缓存实例;改 provider/model 后要 `UpdateProvider`/`UpdateProviderResolved`(manager.go)或上层 `InvalidateUser`。
5. **记忆写入有 PII 扫描** 经 `privacy.Scan`,改记忆逻辑注意别绕过(memory.go)。
6. **Plan 模式禁止写工具** `handlePlanMode`(:1622)只暴露只读工具;新增写工具默认应被 plan 模式过滤。
7. **工具调用有迭代上限** 防无限循环;长任务靠 goal/continuation 机制跨轮推进(`WireGoals` :782、`internal/agent/goal/`)。
8. **chatter vs owner** 多租户下 `chatterUserID`(loop.go:3141)与 owner 不同;记忆/会话按 chatter 分区。

## 相关检索命令
```bash
# loop.go 太大,先看符号大纲(用 code 工具 get_document_symbols),或:
grep -n "^func " internal/agent/loop.go

# 找某工具的注册
grep -rn "RegisterExec\|RegisterMemorySearch\|registerBuiltins" internal/agent/tools/

# 找某工具的实现
grep -rn "makeExecTool\|makeWriteFile\|webFetchTool" internal/agent/tools/

# 上下文里加载了哪些系统文件
grep -n "loadFile\|SOUL.md\|IDENTITY.md\|MEMORY.md" internal/agent/context.go

# 工具调用循环
grep -n "tool_calls\|Execute\|iterationCap" internal/agent/loop.go
```
