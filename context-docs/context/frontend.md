# 前端 (web/src — Next.js App Router)

## 模块职责

Dashboard 前端,Next.js 16 App Router + React + TypeScript + shadcn/ui + Tailwind。构建产物经 `go:embed` 打进 Go 二进制(`internal/setup/web/`),由 `setup.spaHandler` 静态服务。所有数据交互通过 `web/src/lib/api.ts` 调后端 `/api/*`;认证用 localStorage token(Bearer)或 cookie session。

## 关键目录结构

```
web/src/
  app/                     App Router 路由(每个目录一个页面)
    layout.tsx             根布局
    page.tsx               首页(登录后落地/重定向)
    onboard/               首次安装向导
    signup/                注册
    agents/                agent 列表
      [id]/                单 agent 管理(动态路由)
        chat/[session]/    与 agent 对话
        customize/         编辑 SOUL/IDENTITY/系统文件
        models/ skills/ channels/ scheduler/ sessions/ chats/
        context/ plugins/ usage/ project/[pid]/
    models/ providers/ skills/ tools/ plugins/   平台级资源管理
    channels/ channels-config/ cron/             渠道/定时
    apikeys/                                      API key 管理
    admin/{users,chats,usage}/                    super_admin 后台
    settings/{general,account,runtime,about}/     设置
    overview/ chat/                               总览 / 独立 chat
  components/              复用组件
    ui/                    shadcn/ui 基础组件(button/dialog/...)
    auth-guard.tsx         登录守卫
    agent-access-gate.tsx  agent 访问门控
    chat-screen.tsx        聊天主界面(3922 行,最大组件)
    app-sidebar.tsx        侧边栏
    ...
  lib/
    api.ts                 所有后端 API 封装(62KB,核心)
    auth.ts                login/logout/isLoggedIn
    utils.ts               cn() 等工具
  hooks/                   use-agent-id / use-agent-name / use-mobile
```

## 核心文件与符号

| 符号/文件 | 位置 | 作用 |
|---|---|---|
| `apiFetch` | `web/src/lib/api.ts`(apiFetch) | **统一请求封装**:加 Bearer 头、错误处理 |
| `getAuthToken` / `setAuthToken` | `web/src/lib/api.ts` | localStorage token 读写 |
| `login` / `logout` / `isLoggedIn` | `web/src/lib/auth.ts` | 登录态 |
| `sendChat` / `sendChatStream` / `steerChat` | `web/src/lib/api.ts` | 对话(普通/SSE 流式/插话) |
| `getAgents` / `getAgent` / `createAgent` / `updateAgent` | `web/src/lib/api.ts` | agent CRUD |
| `listApikeys` / `createApikey` / `rotateApikey` / `setApikeyAgents` | `web/src/lib/api.ts` | apikey 管理 |
| `getConfig` / `saveConfig` / `listProviders` / `createProvider` | `web/src/lib/api.ts` | 配置/provider |
| `installSkill` / `getSkills` / `connectAgentTelegram` 等 | `web/src/lib/api.ts` | 技能/渠道 |
| `AuthGuard` | `web/src/components/auth-guard.tsx` | 包住需登录页面,未登录跳登录 |
| `AgentAccessGate` | `web/src/components/agent-access-gate.tsx` | agent 页面访问门控 |
| `ChatScreen` | `web/src/components/chat-screen.tsx` | 聊天主界面(消息渲染、工具调用展示、工作区面板、预览) |
| `AppSidebar` | `web/src/components/app-sidebar.tsx` | 主导航侧边栏 |

## 关键调用链 / 数据流

### 页面 → 后端
```
React 页面(app/**/page.tsx)
  → web/src/lib/api.ts 的封装函数(如 getAgents)
  → apiFetch(path, opts):自动加 Authorization: Bearer <localStorage token>
  → fetch /api/xxx → setup handler
  → 返回 JSON → 页面渲染
```

### 对话(流式)
```
ChatScreen(components/chat-screen.tsx)
  → api.ts: sendChatStream → POST /api/chat/stream(SSE)
  → 逐 chunk 解析 → 增量渲染消息
  → 工具调用分组展示(ToolCallGroup)
  → 另有 /api/chat/subscribe(EventSource)接 cron/async 回复
```

### 认证门控
```
app 路由 → AuthGuard(auth-guard.tsx)检查 isLoggedIn
  → 未登录 → 跳登录;管理路径(isAdminPath)额外校验角色
agent 页面 → AgentAccessGate(agent-access-gate.tsx)校验对该 agent 的访问权
```

## 扩展点

### 加一个页面
1. 在 `web/src/app/<route>/page.tsx` 新建(App Router 约定)。
2. 需登录用 `AuthGuard` 包;agent 页用 `AgentAccessGate`。
3. 数据交互在 `web/src/lib/api.ts` 加封装函数(用 `apiFetch`)。
4. 导航入口在 `components/app-sidebar.tsx` / `nav-main.tsx`。

### 加一个后端 API 的前端封装
- 在 `web/src/lib/api.ts` 仿现有函数加一个,走 `apiFetch`;后端端点见 [backend-http-api.md](backend-http-api.md)。

### 加 UI 组件
- 基础组件在 `components/ui/`(shadcn);业务组件在 `components/`。

## 坑与注意事项

1. **前端是 embed 进二进制的**:改前端必须 `make build` 重新构建 + 嵌入(`internal/setup/web/` 是产物),否则线上看不到改动。
2. **token 在 localStorage**:`api.ts` 的 `getAuthToken`;XSS 风险注意,别把 token 暴露给第三方脚本。
3. **App Router 动态路由 + 静态导出**:`agents/[id]/chat/[session]` 等;`setup/server.go` 的 `spaHandler` 有针对 Next.js 占位符 `_` 的特殊兜底(改路由结构时注意服务端兜底逻辑)。
4. **api.ts 是单一巨型封装(62KB)**:所有 API 都在这,改 API 形状要同步这里。
5. **chat-screen.tsx 巨大(3922 行)**:聊天/工作区/预览都揉在一起;改前用编辑器搜索定位子组件。
6. **流式有两条**:`/api/chat/stream`(主动发)和 `/api/chat/subscribe`(被动收 cron/async),别混。

## 相关检索命令
```bash
# API 封装函数清单
grep -n "export async function\|export function" web/src/lib/api.ts
# 某 API 怎么调
grep -n "sendChatStream\|createApikey\|connectAgentTelegram" web/src/lib/api.ts
# 页面清单
find web/src/app -name "page.tsx"
# 认证门控
grep -rn "AuthGuard\|AgentAccessGate\|isLoggedIn" web/src/
```
