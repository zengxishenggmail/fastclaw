# 沙箱与项目运行时 (internal/sandbox + internal/runtime)

> **本 fork 的核心定制区**。目录名 `fastclaw-n-shipany-tanstack` 指向这里:`internal/runtime` 让 agent 在沙箱里跑起一个 ShipAny+TanStack 前端项目并提供实时预览 URL。改"代码生成 + 预览"相关功能,主战场就是本篇两个包 + `cmd/fastclaw/main.go` 的模板注册 + `docs/coding-agent-runtime.md`。

## 模块职责

`internal/sandbox` 是**工具/代码执行的隔离层**:把 `exec`/`read_file`/`write_file` 等工具放进 Docker / E2B / boxlite 沙箱执行,并负责工作区文件的 hydrate(进沙箱前注入)与 sync(执行后镜像回持久存储)。`internal/runtime` 是在沙箱之上的**项目运行时(coding-agent 预览层)**:为一个 project 起一个长生命周期的 dev server(如 ShipAny 的 `pnpm dev`)+ 预览 URL,支持 up/sleep/wake/stop。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/sandbox/executor.go` | `Executor` / `ExecutorPool` 接口定义(Exec/ReadFile/WriteFile/ListDir/Backend) |
| `internal/sandbox/docker.go` / `docker_executor.go` | Docker 沙箱 + 池 |
| `internal/sandbox/e2b_executor.go` | E2B 云沙箱(36KB:上传/下载、端口暴露、连接流) |
| `internal/sandbox/boxlite_executor.go` | boxlite 沙箱(29KB) |
| `internal/sandbox/lifecycle.go` | 生命周期池:懒创建、空闲驱逐、快照同步 |
| `internal/sandbox/pool.go` | `Pool`:按 (agent, project, session) 取执行器 |
| `internal/sandbox/workspace_hydrate.go` / `workspace_sync.go` | 工作区注入 / 回写 |
| `internal/runtime/runtime.go` | `Manager`:模板注册、`Up`(:325)/`Sleep`/`Wake`/`Stop`/`Exec`/`Logs`/`ChangedFiles`、预览 URL、dev server 探测 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Executor` 接口 | `internal/sandbox/executor.go` | 沙箱执行抽象(Exec/ReadFile/WriteFile/ListDir) |
| `ExecutorPool` 接口 | `internal/sandbox/executor.go` | Get/Release/CloseAll 池 |
| `NewDockerExecutorPool` | `internal/sandbox/docker_executor.go`(NewDockerExecutorPool) | Docker 池 |
| `NewE2BExecutorPool` | `internal/sandbox/e2b_executor.go`(NewE2BExecutorPool) | E2B 池 |
| `NewLifecyclePool` | `internal/sandbox/lifecycle.go`(NewLifecyclePool) | 带生命周期管理的池 |
| `WorkspaceSync.Hydrate` / `Flush` | `internal/sandbox/workspace_sync.go` | 注入 / 回写工作区 |
| `runtime.Manager` | `internal/runtime/runtime.go:165`(NewManager) | 项目运行时管理器 |
| `Manager.RegisterTemplate` | `internal/runtime/runtime.go:193` | 注册模板(shipany-tanstack / vite-react) |
| `Manager.Up` | `internal/runtime/runtime.go:325` | **起 dev server + 预览**(scaffold→install→dev→等就绪) |
| `Manager.Sleep` / `Wake` / `Stop` | `internal/runtime/runtime.go:509` / `:530` / `:537` | 休眠/唤醒/停止 |
| `Manager.ChangedFiles` | `internal/runtime/runtime.go:610` | 相对模板基线改动的文件(git diff) |
| `Manager.previewURL` | `internal/runtime/runtime.go:900` | 预览 URL 生成 |
| `TemplateSpec`(DevPort/ScaffoldCmd/DevCmd/TemplateMount) | `cmd/fastclaw/main.go`(模板注册处) | 模板规格 |

## 模板注册(ShipAny 场景关键)

在 `cmd/fastclaw/main.go` 的 `runGateway` 里(仅当能取到 HomeDir 时):
- `rtMgr.RegisterTemplate("shipany-tanstack", {DevPort:3000, ScaffoldCmd, DevCmd, TemplateMount})`
  - ScaffoldCmd(可被 `FASTCLAW_SHIPANY_SCAFFOLD` 覆盖):从 `/template` 拷贝(排除 node_modules)→ 装 pnpm → `pnpm install` → `pnpm rebuild` → git baseline。
  - DevCmd(可被 `FASTCLAW_SHIPANY_DEV` 覆盖):自愈 pnpm → `pnpm dev --host 0.0.0.0 --port 3000`。
  - TemplateMount = `FASTCLAW_SHIPANY_TEMPLATE_DIR`(本地模板目录绑定到 `/template`)。
- `rtMgr.RegisterTemplate("vite-react", {DevPort:5173, ...})`:演示多模板(同一沙箱镜像、仅 ScaffoldCmd 不同)。

相关 env:`FASTCLAW_PREVIEW_BASE`(预览 URL base)、`FASTCLAW_SHIPANY_SCAFFOLD/DEV`、`FASTCLAW_SHIPANY_TEMPLATE_DIR`、`FASTCLAW_VITE_REACT_SCAFFOLD/DEV`。

## 关键调用链 / 数据流

### 工具进沙箱执行
```
agent 工具 exec/write_file(tools/exec.go, file.go)
  → sandbox.Pool.Get(agent, project, session)        (sandbox/pool.go)
  → Hydrate(把 workspace 文件注入沙箱)                 (sandbox/workspace_hydrate.go)
  → Executor.Exec / WriteFile                         (docker_executor.go | e2b_executor.go)
  → 执行后 Flush/sync 把沙箱改动镜像回持久 workspace     (sandbox/workspace_sync.go)
```

### 项目预览启动(ShipAny)
```
POST /api/agents/{id}/projects/{pid}/runtime/up        (setup/handlers_runtime.go)
  → runtime.Manager.Up(project)                        (runtime/runtime.go:325)
    → needsScaffold? 跑 ScaffoldCmd(拷模板+pnpm install) (runtime.go:889, main.go 模板)
    → startDevServer 跑 DevCmd(pnpm dev)                (runtime.go:875)
    → waitForDevServer 等端口就绪 + detectVitePort      (runtime.go:812/851)
    → previewURL 生成预览地址                            (runtime.go:900)
  → project_runtimes 表记录 status/preview_url/host_port (store)
浏览器打开 preview iframe → 预览跑起来的 app
```

## 扩展点

### 加一个新项目模板(如 Next.js starter)
1. 在 `cmd/fastclaw/main.go` 仿 `RegisterTemplate("shipany-tanstack", ...)` 加一个 `TemplateSpec`(定 DevPort / ScaffoldCmd / DevCmd)。
2. 同栈模板可复用同一沙箱镜像,只改 ScaffoldCmd(见 vite-react 注释)。
3. 端口、HMR、预览代理:Vite HMR 跟随页面 origin,docker(host 端口映射)和 e2b(`<port>-<id>.e2b.app` 代理)都能用。

### 加一个沙箱后端
1. 实现 `internal/sandbox/executor.go` 的 `Executor` + `ExecutorPool` 接口(仿 `docker_executor.go`)。
2. 在 gateway 的 `buildSystemSandboxPool`(userspace.go:96)加分支按 `FASTCLAW_SANDBOX_BACKEND` 选择。

## 坑与注意事项

1. **sandbox vs runtime 是两层**:sandbox 是"一次工具执行"的隔离;runtime 是"长期跑着的 dev server"。别混。
2. **hydrate/sync 是文件一致性关键**:执行后不 Flush,沙箱里的改动不会回到持久 workspace(README 的 "post-exec sync")。
3. **runtime 仅在能取到 HomeDir 时启用**(main.go),且 docker 后端走专用容器、其他后端走共享 pool;不满足时 `/runtime` 端点返回 503。
4. **scaffold 命令很脆**:ShipAny 的 ScaffoldCmd 有一长串 pnpm 自愈逻辑(verify-deps-before-run=false、install||true、rebuild),改动前读懂 main.go 里的注释,否则 dev server 起不来。
5. **ChangedFiles 依赖 git baseline**:scaffold 末尾 `git commit -m baseline`,预览面板的"只看改动文件"靠它 diff;改 scaffold 别删 git init。
6. **空闲驱逐**:lifecycle/runtime 都有空闲驱逐;长任务注意 keep-alive。

## 相关检索命令
```bash
# 模板注册(ShipAny)
grep -n "RegisterTemplate\|ScaffoldCmd\|DevCmd\|FASTCLAW_SHIPANY" cmd/fastclaw/main.go
# runtime 生命周期
grep -n "func (m \*Manager)" internal/runtime/runtime.go
# 沙箱接口与实现
grep -rn "func.*Exec(\|func.*WriteFile(\|Backend()" internal/sandbox/
# hydrate / sync
grep -rn "Hydrate\|Flush\|SyncFile" internal/sandbox/
# 运行时 HTTP 端点
grep -n "handleRuntime\|handleScopePreview" internal/setup/handlers_runtime.go
```

> 深入阅读:`docs/coding-agent-runtime.md`(项目自带的运行时设计文档)。
