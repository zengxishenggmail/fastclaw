与 memory 直接相关的核心机制(重点)
  
  1. agent_files 表的模板/覆盖分层(这是数字分身记忆隔离的关键):
    - 主键 (agent_id, user_id, filename),content 存文件内容。
    - user_id='' = 共享模板(SOUL/IDENTITY 这类,所有 chatter 可见)。
    - user_id=u_xxx = 该用户的个人副本(USER.md / MEMORY.md 各自隔离)。
    - 读取逻辑:user_id IN (chatter, '') ORDER BY user_id DESC LIMIT 1 —— 用户专属行优先,缺失回退模板。
    - 含义:SOUL/IDENTITY 可共享,而 MEMORY.md 是按 chatter 用户隔离的。
  
  2. MEMORY.md 的读写路径(internal/agent/memory.go):
    - 读:LoadMemory / LoadUserFile,按 chatter user_id 分层。
    - 写:对话结束 → runPostTurn → ReviewAndUpdateMemory / AutoPersistMemory → SaveMemoryWithScan(写前必过 PII 扫描 privacy.Scan)。
    - 系统提示拼装时,context.go 的 BuildSystemPrompt 会把 MEMORY.md 加载进上下文。
  
  3. 会话历史 ≠ 记忆,且有"工作集 vs 全量"之分:
    - sessions 表 = LLM 工作集(压缩后,会被截断)。
    - session_messages 表 = 追加式全量归档(压缩不动它,审计/恢复用)。
    - 压缩(compaction.go)把超长历史压成摘要,通过 ReplaceMessages 替换工作集。
    - messages_content(FTS5)= memory_search 工具的全文检索后端。
  
  4. 多租户隔离(app_user 机制):
    - 一把 type=user 的 apikey + 每请求带 X-Fastclaw-End-User,惰性 mint 内部 app_user。
    - 此后 session/memory/agent_files 全部按内部 user 隔离。
    - app_user 绑定在 apikey 的 owner 账号上,所以 rotate key 不丢记忆映射。
  
  5. MEMORY.md 作为"长期记忆"的天然约束:它是单个文件,靠 LLM 在 runPostTurn 时自我复盘更新,不是结构化数据库;长内容、检索、跨会话精确调取都受限——这很可能正是你要和我讨论的痛点所在。