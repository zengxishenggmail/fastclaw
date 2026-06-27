# FastClaw 模块导航文档(分篇)

> 这是给 AI 开发 agent 用的「模块导航地图」分篇集。**先读仓库根目录的 [`PROJECT_CONTEXT.md`](../../PROJECT_CONTEXT.md) 建立全局心智模型**,再按需打开下面对应模块的分篇。
>
> **定位**:这些文档是导航地图,不是源码副本,也不替代读代码。每条架构论断都标注了 `文件:行号`(基于撰写时的代码,行号可能随提交漂移 —— 当作"跳到这个文件的这一带",落地前用文件内搜索符号名核对)。
>
> **怎么用**:① 读总览 → ② 查总览 §7「改 X 该看哪里」定位模块 → ③ 打开本目录对应分篇看细节 → ④ 用分篇末尾的 grep 命令在真实代码里确认 → ⑤ 动手改。

## 分篇索引

### 后端核心(优先读)
| 分篇 | 覆盖 | 何时读 |
|---|---|---|
| [backend-agent-runtime.md](backend-agent-runtime.md) | `internal/agent` + `tools` | 改对话主循环、工具、上下文、记忆、技能加载 |
| [backend-http-api.md](backend-http-api.md) | `internal/setup` + `internal/api` | 加/改 HTTP 端点(/api/* 与 /v1/*)、路由表 |
| [backend-auth.md](backend-auth.md) | `internal/auth` + `internal/users` | 改认证、权限、apikey、app_user 多租户 |
| [backend-gateway.md](backend-gateway.md) | `internal/gateway` + `internal/bus` | 改中枢组装、UserSpace 缓存、IM 路由、热重载 |
| [backend-store.md](backend-store.md) | `internal/store` | 改 DB 表/字段、迁移、CRUD、FTS |
| [backend-config-scope.md](backend-config-scope.md) | `internal/config` + `internal/scope` | 改配置加载、scope 四象限、继承、时区 |

### 后端其他
| 分篇 | 覆盖 |
|---|---|
| [backend-session.md](backend-session.md) | `internal/session`:会话、压缩、steer |
| [backend-provider.md](backend-provider.md) | `internal/provider` + `internal/toolproviders`:LLM 接入、工具 provider |
| [backend-channels.md](backend-channels.md) | `internal/channels`:7 种 IM 适配器 |
| [backend-sandbox-runtime.md](backend-sandbox-runtime.md) | `internal/sandbox` + `internal/runtime`:沙箱、**ShipAny coding-agent 预览** |
| [backend-skills.md](backend-skills.md) | 技能加载/安装/同步 |
| [backend-cron-daemon.md](backend-cron-daemon.md) | `internal/cron` + `taskqueue` + `daemon` |
| [backend-plugin-mcp.md](backend-plugin-mcp.md) | `internal/plugin` + `internal/mcp` |
| [backend-misc.md](backend-misc.md) | usage/policy/privacy/workspace/webhook/buildinfo/bus |

### 前端与 CLI
| 分篇 | 覆盖 |
|---|---|
| [frontend.md](frontend.md) | `web/src`:Next.js 路由、api.ts、认证门控、各页面 |
| [cli.md](cli.md) | `cmd/fastclaw` + `internal/agentcli`:13 个子命令 |

## 相关文档
- [`../../PROJECT_CONTEXT.md`](../../PROJECT_CONTEXT.md) — **总览**(必读起点)
- [`../../API_KEY_GUIDE.md`](../../API_KEY_GUIDE.md) — API Key 验证与调用指南
- [`../coding-agent-runtime.md`](../coding-agent-runtime.md) — 项目自带的运行时设计文档
- [`../../README.md`](../../README.md) — 项目 README

## 维护提示
- 文档与代码会漂移。改了某模块的关键结构后,顺手更新对应分篇的符号表 / 行号。
- 新增模块时:在本 README 加一行,并在 `PROJECT_CONTEXT.md` 的 §3 目录地图 + §10 分篇索引登记。
- 行号核对:每篇末尾都有 grep 命令,可快速验证符号是否还在标注位置。
