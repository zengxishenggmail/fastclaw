# LLM Provider 与工具 Provider (internal/provider + internal/toolproviders)

## 模块职责

`internal/provider` 是 LLM 接入层:统一的 `Provider` 接口 + OpenAI / Anthropic 两套实现(流式与非流式)、provider/model 字符串解析、凭证按用户加密存储。`internal/toolproviders` 是可插拔的"能力 provider"注册表:web 搜索、图像生成、TTS、网页抓取各有多个后端实现(brave/exa/searxng、openai/fal/replicate、elevenlabs/minimax/fish、jina/firecrawl/direct 等),通过 category→provider 的链式选择给 agent 工具用。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/provider/provider.go` | `Provider` 接口、`StreamReader`、`NewProvider`(:270)、`SplitProviderModel`(:261)、`StripProviderPrefix`、HTTP client |
| `internal/provider/openai.go` | OpenAI 实现:`Chat`/`ChatStream`、SSE 解析、消息转换、usage 解析 |
| `internal/provider/anthropic.go` | Anthropic 实现:`Chat`/`ChatStream`、thinking block、tool input 解析、XML 回退 |
| `internal/provider/anthropic_xml_fallback.go` | 从内容里抽取被模型"泄漏"为 XML 文本的 tool call |
| `internal/provider/credentials.go` | provider 凭证按用户密钥加密(`encrypt`/`decrypt`/`deriveKeyForUser`)、`InjectEnv`、CRUD |
| `internal/provider/url.go` | `NormalizeAPIBase`(规范化 apiBase) |
| `internal/toolproviders/registry.go` | `Registry`:`Register`/`Get`/`Execute`(:158)/`Available`、category→provider 链、重试 |
| `internal/toolproviders/websearch/` | brave/exa/searxng/none |
| `internal/toolproviders/imagegen/` | openai/fal/replicate/none |
| `internal/toolproviders/tts/` | openai/elevenlabs/minimax/fish/none |
| `internal/toolproviders/webfetch/` | jina/firecrawl/direct |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `Provider` 接口 | `internal/provider/provider.go`(接口定义) | `Chat` / `ChatStream` 统一抽象 |
| `NewProvider` | `internal/provider/provider.go:270` | 按 provider 名构造(openai/anthropic/兼容) |
| `SplitProviderModel` | `internal/provider/provider.go:261` | 拆 `"openai/gpt-4o"` → (provider, model) |
| `StreamReader` / `Next` / `Err` | `internal/provider/provider.go:222` / `:227` / `:233` | 流式读取器 |
| `NewOpenAI` | `internal/provider/openai.go`(NewOpenAI) | OpenAI provider |
| `NewAnthropic` | `internal/provider/anthropic.go`(NewAnthropic) | Anthropic provider |
| `extractLeakedToolCalls` | `internal/provider/anthropic_xml_fallback.go`(extractLeakedToolCalls) | 抽取泄漏的 XML tool call |
| `NewCredentialManagerForUser` | `internal/provider/credentials.go`(NewCredentialManagerForUser) | 按用户的凭证管理器 |
| `toolproviders.Registry.Execute` | `internal/toolproviders/registry.go:158` | 执行某 category 的 provider 调用(含重试) |
| `toolproviders.Registry.Available` | `internal/toolproviders/registry.go:133` | 某 category 是否有可用 provider |
| `parseRef` | `internal/toolproviders/registry.go:205` | 解析 `category:provider` 引用 |

## 关键调用链 / 数据流

### LLM 调用(agent → provider)
```
agent.streamChatToResponse(loop.go:692)
  → provider.ChatStream(messages, tools)            (provider/openai.go | anthropic.go)
    → buildRequest → HTTP POST → SSE
    → parseSSE 逐块 → StreamReader.Next()            (provider.go:227)
    → usage 解析 → meterTokens(loop.go:659 → usage/) 
  → HasToolCalls? → agent 执行工具 → 再次 ChatStream
```

### provider 选择(每 agent)
```
gateway.userspace.newProviderFromConfig(userspace.go:886)
  → SplitProviderModel(agent 配置的 model)           (provider.go:261)
  → 凭证:credentials.go 按 user 解密 → InjectEnv
  → NewProvider(provider, apiBase, key, ...)         (provider.go:270)
agent 级 provider 覆盖 shadow system(manager.go UpdateProviderResolved)
```

### 工具 provider 链(如 web_search)
```
agent 工具 web_search → toolproviders.Registry.Execute("websearch", args)  (registry.go:158)
  → 按配置选 provider(brave/exa/searxng)
  → 失败按 isRetriable 重试(registry.go:237)
  → 返回结果给工具
```

## 扩展点

### 加一个 LLM provider
1. 多数 OpenAI 兼容的 provider 直接配 apiBase 即可,无需写代码(`NewProvider` provider.go:270 走兼容路径)。
2. 协议不同(如新的非 OpenAI/Anthropic 形状)才需新实现:仿 `openai.go` 实现 `Chat`/`ChatStream`,在 `NewProvider` 加分支。
3. preset(默认 apiBase/model)在 `internal/agentcli/agentcli.go` 的 `providerPreset`。

### 加一个工具 provider(如新搜索后端)
1. 在对应子目录(如 `websearch/`)新建文件,实现 `Name()`/`Category()`/`Execute()`(仿 `brave.go`)。
2. 在该子目录的 `RegisterAll` 里注册。
3. 用户在 Tools 页(`web/src/app/tools/`)选用;配置经 `tools.providers` setting。

## 坑与注意事项

1. **凭证按用户加密**:`credentials.go` 用 `deriveKeyForUser` 派生密钥;别明文存 provider key,别跨用户复用密钥。
2. **prompt cache / RawAssistant**:Anthropic 实现保留 raw assistant 以支持 prompt cache,改消息转换(`toAnthropicMessages`)小心破坏缓存。
3. **XML tool call 泄漏回退**:有些模型把 tool call 当文本输出,`anthropic_xml_fallback.go` 兜底解析;改 tool 解析时注意这条路径。
4. **agent 级 provider 覆盖 system**:per-agent provider 会 shadow 共享 provider(manager.go `UpdateProviderResolved` 注释);改 provider 热重载逻辑注意。
5. **工具 provider 有重试**:`Retry`/`isRetriable`(registry.go:230)对瞬时错误重试;别把永久错误也重试。
6. **model 字符串格式**`provider/model`(如 `openai/gpt-4o-mini`),`SplitProviderModel`(:261)负责拆。

## 相关检索命令
```bash
# Provider 接口与实现
grep -rn "func.*ChatStream\|func.*Chat(" internal/provider/
# provider 构造分支
grep -n "NewProvider\|SplitProviderModel\|NewOpenAI\|NewAnthropic" internal/provider/provider.go
# 凭证加密
grep -n "encrypt\|decrypt\|deriveKeyForUser" internal/provider/credentials.go
# 工具 provider 注册
grep -rn "RegisterAll\|func.*Category()\|func.*Name()" internal/toolproviders/
```
