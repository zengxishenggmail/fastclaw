# Changelog — fastclaw-build-upgrade

本技能的版本记录。遵循 [语义化版本](https://semver.org/lang/zh-CN/) 思路:
- **主版本**:SOP 阶段结构或确认门语义发生不兼容变化。
- **次版本**:新增阶段、新增踩坑条目、新增触发词等向后兼容的扩充。
- **修订版本**:措辞修正、命令微调、错别字。

## [1.0.0] — 2026-06-14

首版。基于一次真实的 v0.29.0 → v0.45.0-2-g9f2fa0a 升级实践提炼而成。

### 新增
- **SKILL.md**:触发描述(中英混合)、三道强制确认门、7 阶段 SOP 速查表、4 条踩坑速查、完成总结指引。
- **references/methodology.md**:7 阶段完整 SOP(含命令与判读标准)+ 4 条踩坑详解 + 失败处理速查表。
- **三道强制确认门**:
  1. 构建哪个 commit(无安全默认,必须问用户:干净 tag vs 当前 HEAD)。
  2. 安装位置 + 是否覆盖(默认:直接覆盖 `~/.local/bin/fastclaw`)。
  3. 是否备份 DB + daemon 处理(默认:备份 `~/.fastclaw/fastclaw.db`)。

### 提炼来源(本次实践要点)
- 当前运行 v0.29.0(commit `edece9b`,干净 tag),目标仓库最新 tag v0.45.0。
- dev 分支 HEAD 比 v0.45.0 多 2 个提交,用户选择用 HEAD 构建 → `v0.45.0-2-g9f2fa0a`。
- 工具链:Go 1.25.6 / Node v24.11.0 / pnpm 10.20.0 / darwin-arm64,均满足 `go.mod`(go 1.25.0)。
- 构建前用 `diff -rq` 确认 bundled_skills 与源一致,构建后工作区未 dirty。
- 二进制 23.3MB → 43.2MB,覆盖安装到 `~/.local/bin/fastclaw`。
- 启动日志全 INFO、迁移无报错;**代理导致 `curl localhost` 返回 503 假警报**,绕过代理后为 200。
- `sandbox backend=docker` 但 docker 未运行 —— 确认为非致命。

### 已知决策
- **跳过正式 eval**:本技能会真实构建并覆盖二进制、触发 DB 迁移,用 subagent 反复跑代价大且有副作用。作为运维 runbook 型技能,验证逻辑直接固化进 SOP,不做 skill-creator 的 benchmark 流程。

### 待办 / 未来可能扩展
- 覆盖 Linux(systemd daemon)与 Windows(无 SIGHUP,需 `daemon restart`)的差异说明。
- 补充 Postgres 后端(`FASTCLAW_STORAGE_DSN`)升级时的迁移注意事项。
- 若后续出现新的构建坑,追加到 methodology 的"踩坑详解"并在此记一笔。
