# Changelog — fastclaw-build-upgrade

本技能的版本记录。遵循 [语义化版本](https://semver.org/lang/zh-CN/) 思路:
- **主版本**:SOP 阶段结构或确认门语义发生不兼容变化。
- **次版本**:新增阶段、新增踩坑条目、新增触发词等向后兼容的扩充。
- **修订版本**:措辞修正、命令微调、错别字。

## [1.1.0] — 2026-06-19

从纯本地升级扩展为「一次构建,多处分发」。基于一次真实的 merge upstream/dev(14 commits,含 configs 表重构)→ 本机升级 → 准备投送 VPS 的实践。

### 新增
- **目标选择门**(SKILL.md):构建产出分三个去向 —— A 升级本机 / B 投送远程 VPS / C 分发全平台。可组合,共享阶段 0–3(构建),从阶段 4 起按目标分叉。
- **references/cross-compile.md**:全平台交叉编译矩阵(darwin/linux/windows × arm64/amd64,共 6 目标),产物落 `bin/dist/<os>_<arch>/`。核心认知:前端 + bundled-skills 架构无关只跑一次,平台间只重复 `go build`;`file` 校验各产物架构(含实测基线期望表);与 `make release-local` 的区别。
- **references/remote-deploy.md**:Linux VPS 投送 runbook。systemd `--user`(`fastclaw-gateway.service`,`Restart=always`,linger)、7 步流程([本地]/[VPS] 分离)、远程健康验证(`systemctl status` / `journalctl` / `ss` / `curl 127.0.0.1`)、systemd vs launchd 差异表。**scp 与 DB 备份由用户亲自执行,技能只给命令不替跑。**
- **触发词扩展**:部署到 VPS / 服务器 / 云端、交叉编译各平台、编译给别人用 / 打包分发。
- **踩坑 #5(methodology)**:scope_id 迁移 crash-loop。`idx_configs_scope` 索引被放进 `migrationSQL()` 初始建表批次,对老 DB 是 no-op(表已存在但 `scope_id` 列已被更早迁移删除),而补列的 `migrateConfigsMergeScopeID()` 排在索引之后 → `no such column: scope_id`,本机反复重启 / VPS crash-loop。修法:索引移到补列函数末尾。

### 提炼来源(本次实践要点)
- merge upstream/dev(configs 重构:`scope_id` 合并 + channels 独立表)后,本机 `daemon restart` 触发 crash-loop,日志 `no such column: scope_id`。
- 定位为 upstream 迁移顺序 bug,修复并 commit(`383dc00`),本机升级成功(`v0.45.0-22` → `v0.45.0-23-g383dc00`)。
- 交叉编译 6 目标实测通过:linux/amd64 = ELF x86-64 statically linked(无 glibc 依赖,可投送任意 x86-64 Linux);各架构 `file` 校验全部正确;`bin/` 被 gitignore,不污染工作区。
- VPS 实况:Ubuntu 22.04.1 x86_64,`systemctl --user start fastclaw-gateway.service`,`loginctl enable-linger root` 已开,sqlite,Termius SSH。

### 已知决策
- **分发产物布局**:全平台二进制放 `bin/dist/<os>_<arch>/`(裸二进制不打包),与 `make release-local` 的 `dist/`+tar.gz/zip 区分 —— 用户场景是直接拷文件,免解压。
- **远程操作边界**:scp 传输和 DB 备份由用户手动,技能不远程执行高影响动作。

### 从 1.0.0 待办中完成
- ✅ 覆盖 Linux(systemd daemon)与 Windows 的差异说明 → remote-deploy.md 的 systemd vs launchd 差异表 + cross-compile.md 的 Windows `.exe` 处理。

### 待办 / 未来可能扩展
- Postgres 后端(`FASTCLAW_STORAGE_DSN`)升级时的迁移注意事项(目前 remote-deploy 仅覆盖 sqlite)。
- ARM Linux 服务器(`linux_arm64`)的实测投送验证(矩阵已能产出,未在真机验证)。
- 多 VPS 批量投送的封装(目前 runbook 面向单机)。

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
