# 会话管理 (internal/session)

## 模块职责

管理 agent 的会话:消息历史的读写、会话 key 的解析/铸造、turn 生命周期(BeginTurn/EndTurn)、steer(turn 进行中插入消息)、压缩后的消息替换、撤销快照、web/IM 会话列表。是 agent 主循环与 store 之间的会话状态层。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/session/manager.go` | `Manager`:会话 CRUD、turn 生命周期、steer、快照撤销、web 会话列表(32KB) |
| `internal/session/store_adapter.go` | 把 `store.Store` 适配成会话需要的接口;provider 消息 ↔ stored 消息互转;`extractObjective` |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `NewManager` | `internal/session/manager.go:153` | 文件后端的会话管理器 |
| `NewManagerWithStoreForUser` | `internal/session/manager.go:164` | **store 后端 + 绑定 user**(多租户用) |
| `Manager.SetChatter` | `internal/session/manager.go:95` | 设置当前聊天者(chatter user_id) |
| `Manager.ResolveSessionKey` | `internal/session/manager.go:318` | 解析会话 key |
| `Manager.OpenNewSession` | `internal/session/manager.go:338` | 开新会话 |
| `Manager.Append` | `internal/session/manager.go:439` | 追加消息到会话 |
| `Manager.GetMessages` | `internal/session/manager.go:481` | 取 LLM 工作集消息 |
| `Manager.ArchivedMessages` | `internal/session/manager.go:464` | 取全量归档消息 |
| `Manager.BeginTurn` / `EndTurn` | `internal/session/manager.go:493` / `:503` | turn 生命周期(steer 窗口) |
| `Manager.PushSteerIfActive` / `DrainSteer` | `internal/session/manager.go:522` / `:534` | steer:turn 进行中插入/取出消息 |
| `Manager.ReplaceMessages` | `internal/session/manager.go:561` | 压缩后替换工作集 |
| `Manager.MarkConsolidated` / `UnconsolidatedCount` | `internal/session/manager.go:553` / `:546` | 压缩标记 |
| `Manager.Snapshot` / `Undo` / `HasSnapshot` | `internal/session/manager.go:910` / `:918` / `:933` | `/undo` 撤销快照 |
| `Manager.ListWebSessions` | `internal/session/manager.go:676` | web 会话列表(Dashboard 侧栏) |
| `Manager.LookupSessionTriple` | `internal/session/manager.go:286` | 查 (channel, account_id, chat_id) 三元组 |
| `generateSessionKey` | `internal/session/manager.go:191` | 铸造新会话 key |
| `NewStoreAdapter` | `internal/session/store_adapter.go`(NewStoreAdapter) | store → 会话接口适配 |

## 关键调用链 / 数据流

### 一轮对话里的会话状态
```
agent.HandleMessage(loop.go) → session.Manager:
  ResolveSessionKey / OpenNewSession            (manager.go:318/338)
  BeginTurn(开 steer 窗口)                       (manager.go:493)
  Append(user 消息)                              (manager.go:439)
  ...LLM + 工具循环中可能 PushSteerIfActive...    (manager.go:522)
  Append(assistant 回复)                         (manager.go:439)
  EndTurn                                        (manager.go:503)
  → store_adapter 把消息写进 session_messages 表  (store_adapter.go: AppendMessage)
```

### 工作集 vs 全量历史
```
GetMessages(manager.go:481)   → LLM 看到的工作集(压缩后,可能被 ReplaceMessages 截断)
ArchivedMessages(manager.go:464) → 全量历史(session_messages 表,压缩不动)
压缩:agent/compaction.go 算摘要 → ReplaceMessages(manager.go:561) 替换工作集
                              → MarkConsolidated 标记已合并(manager.go:553)
```

### 多租户隔离
```
NewManagerWithStoreForUser(store, userID)  (manager.go:164)
  → 所有读写带 user_id;SetChatter 设 chatter_user_id
  → sessions / session_messages 表按 (user_id, agent_id, session_key) 主键隔离
```

## 扩展点

### 加会话级新功能(如标签)
1. 若需持久化,先在 `internal/store/database.go` 给 sessions 表加列 + 迁移。
2. 在 `manager.go` 加方法读写,经 `store_adapter.go` 落库。
3. 上层 handler(`setup/handlers.go` 的 chat sessions)暴露 API。

### 改压缩策略
- 压缩算法在 `internal/agent/compaction.go`;落地通过 `ReplaceMessages`(manager.go:561)。两者配合改。

## 坑与注意事项

1. **工作集 ≠ 全量**:`GetMessages`(:481)是给 LLM 的压缩后工作集,`ArchivedMessages`(:464)才是完整历史。审计/搜索用后者。
2. **steer 有 turn 窗口**:`PushSteerIfActive`(:522)只在 BeginTurn/EndTurn 之间有效;窗口外要走普通 Append。
3. **session_messages 压缩不动**:压缩只改 sessions 表的工作集,归档表保留原文(database.go session_messages 注释)。
4. **三元组定位 IM 会话**:同一 (channel, account_id, chat_id) 可有多个 session_key;活跃的是 updated_at 最新的(LookupSessionTriple :286)。
5. **chatter vs user**:多租户下 chatter_user_id 是实际参与者,user_id 是 UserSpace owner;别混用。

## 相关检索命令
```bash
grep -n "^func " internal/session/manager.go
grep -n "AppendMessage\|ListMessages\|providerMessageFrom" internal/session/store_adapter.go
# 压缩如何替换工作集
grep -rn "ReplaceMessages\|MarkConsolidated" internal/
# turn / steer
grep -n "BeginTurn\|EndTurn\|PushSteerIfActive\|DrainSteer" internal/session/manager.go
```
