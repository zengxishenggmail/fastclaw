# 插件与 MCP (internal/plugin + internal/mcp)

## 模块职责

两种扩展机制。`internal/plugin` 是 FastClaw 自有插件系统:把外部进程(Python/Node 等)作为 JSON-RPC 子进程拉起,让它注册 tool / provider / channel / hook 能力到 FastClaw。`internal/mcp` 是 Model Context Protocol 客户端:连接外部 MCP server(stdio 或 http),把其暴露的工具桥接成 agent 可调用的工具。两者都是"让 agent 用上 FastClaw 代码之外的能力"。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/plugin/manager.go` | `Manager`:`Discover`(:83)、`StartAll`(:135)、`ExecuteTool`(:278)/`ExecuteProvider`、按 capability 分类(ToolPlugins/ProviderPlugins/ChannelPlugins/HookPlugins) |
| `internal/plugin/process.go` | 子进程管理:`Start`/`Stop`/`Call`/`Notify`、stdin/stdout JSON-RPC、stderr 日志 |
| `internal/plugin/protocol.go` | JSON-RPC 协议:request/response/error 结构 |
| `internal/plugin/tool_adapter.go` | `RegisterPluginTools`(:16):把插件 tool 注册进 agent 工具注册表 |
| `internal/plugin/provider_adapter.go` | 把插件 provider 注册进 toolproviders |
| `internal/plugin/channel_adapter.go` | 把插件 channel 适配成 `Channel` 接口 |
| `internal/plugin/hook_adapter.go` | 把插件 hook 注册进 agent hook 注册表 |
| `internal/mcp/manager.go` | MCP `Manager`:`CallTool`(:94)、`ToolDefs`、工具名加前缀防冲突 |
| `internal/mcp/stdio.go` | stdio MCP 客户端:`Connect`(:37)、`ListTools`、`CallTool`(:142) |
| `internal/mcp/http.go` | http MCP 客户端:`Connect`(:101)、`CallTool`(:125)、header 展开 |
| `internal/mcp/client.go` | MCP client 接口定义 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `plugin.Manager.Discover` | `internal/plugin/manager.go:83` | 发现插件(读 manifest) |
| `plugin.Manager.StartAll` | `internal/plugin/manager.go:135` | 启动所有插件子进程 |
| `plugin.Manager.ExecuteTool` | `internal/plugin/manager.go:278` | 调用某插件的 tool |
| `plugin.Process.Call` | `internal/plugin/process.go`(Call) | 对子进程发 JSON-RPC 请求 |
| `RegisterPluginTools` | `internal/plugin/tool_adapter.go:16` | 插件 tool → agent 工具注册表 |
| `RegisterPluginProviders` | `internal/plugin/provider_adapter.go`(RegisterPluginProviders) | 插件 provider → toolproviders |
| `RegisterPluginHooks` | `internal/plugin/hook_adapter.go`(RegisterPluginHooks) | 插件 hook → hook 注册表 |
| `mcp.Manager.CallTool` | `internal/mcp/manager.go:94` | 调 MCP 工具(加前缀路由到对应 client) |
| `mcp.NewStdioClient` / `NewHTTPClient` | `internal/mcp/stdio.go` / `http.go` | 两种传输的 MCP client |
| `prefixToolName` | `internal/mcp/manager.go`(prefixToolName) | 工具名加前缀防冲突 |

## 关键调用链 / 数据流

### 插件启动与能力注册
```
gateway 启动 → plugin.Manager.Discover(读 plugin manifest)   (manager.go:83)
  → StartAll(拉起子进程,发 initialize JSON-RPC)              (manager.go:135, process.go)
  → 子进程返回它注册的能力(tool/provider/channel/hook)
  → 按 capability 分类:
      tool   → RegisterPluginTools → agent 工具注册表          (tool_adapter.go:16)
      provider → RegisterPluginProviders → toolproviders        (provider_adapter.go)
      channel → channel_adapter 适配成 Channel                  (channel_adapter.go)
      hook   → RegisterPluginHooks → hook 注册表                (hook_adapter.go)
```

### 插件工具被 agent 调用
```
agent 工具循环命中插件 tool → plugin.Manager.ExecuteTool(name, args)  (manager.go:278)
  → Process.Call(JSON-RPC "tool/execute")                       (process.go)
  → 子进程执行 → 返回结果 → 回到 agent 工具循环
```

### MCP 工具桥接
```
配置 MCP server(stdio cmd 或 http url)
  → mcp.Manager 连接 → Connect → ListTools                      (mcp/stdio.go:37/http.go:101)
  → ToolDefs(加前缀)注入 agent 工具定义
agent 调用 → mcp.Manager.CallTool(prefixed_name, args)          (mcp/manager.go:94)
  → 路由到对应 client.CallTool                                   (stdio.go:142 / http.go:125)
```

## 扩展点

### 写一个插件(外部进程)
1. 参考 `plugins/` 下示例(`mem0/plugin.py`、`fastclaw-plugin-demo`、`openclaw-plugin-demo`、`post-turn-echo-demo`)。
2. 实现 JSON-RPC:响应 `initialize` 声明 capability,实现 `tool/execute` 等。
3. 写 manifest(plugin.json),放到插件目录;`fastclaw plugin install` 或配置启用。
4. FastClaw 侧无需改代码 —— `Discover`+`StartAll` 自动加载。
5. Node 插件可用 `tools/openclaw-plugin-bridge` 桥。

### 接一个 MCP server
1. 在配置里加 MCP server(stdio 命令或 http url + headers)。
2. `mcp.Manager` 自动 `Connect`+`ListTools`+ 桥接;工具名带前缀避免与内置冲突。

### 加一种插件 capability
- 在 `manager.go` 的能力分类 + 对应 `*_adapter.go` 加适配器(仿 tool_adapter.go)。

## 坑与注意事项

1. **插件是独立子进程**:崩溃不应拖垮主进程;`process.go` 管生命周期 + stderr 日志;通信是 stdin/stdout JSON-RPC,别往 stdout 打非协议内容。
2. **MCP 工具名加前缀**:`prefixToolName`(manager.go)防止多 server / 内置工具重名冲突。
3. **capability 声明驱动注册**:插件在 initialize 时声明能力,FastClaw 据此注册;声明与实现要一致。
4. **插件 channel/provider 与内置同构**:适配器把它们伪装成内置接口,下游无感知。
5. **超时与重试**:子进程调用要有超时(process.go);MCP http 调用注意网络错误处理。

## 相关检索命令
```bash
# 插件发现与启动
grep -n "Discover\|StartAll\|ExecuteTool\|hasCapability" internal/plugin/manager.go
# 能力适配器
grep -rn "RegisterPlugin" internal/plugin/
# JSON-RPC 协议
grep -n "newRequest\|type.*Request\|type.*Error" internal/plugin/protocol.go
# MCP 连接与调用
grep -rn "func.*Connect\|func.*CallTool\|ListTools" internal/mcp/
# 示例插件
ls plugins/
```
