---
name: fastclaw-build-upgrade
description: 从源码构建 FastClaw(Go + Next.js web)并升级二进制——可升级本地、交叉编译全平台(macOS/Linux/Windows)、投送到远程 Linux VPS(systemd --user),然后验证 gateway 是否正确启动。当用户提到"编译 fastclaw / 升级 fastclaw / rebuild fastclaw / 更新 fastclaw 到最新 / 重新构建 fastclaw / build fastclaw from source / upgrade fastclaw / 交叉编译 fastclaw / 把 fastclaw 部署到 VPS / 升级云端(服务器/VPS)的 fastclaw / 编译给其他人用 / 打包各平台 fastclaw"时,务必使用本技能 —— 即使用户没有明确说"用这个技能"。本技能封装了 FastClaw 专属的构建链路(make build)、版本号注入规则(git describe + ldflags)、全平台交叉编译矩阵、覆盖安装到 ~/.local/bin、远程 VPS 投送 runbook、以及一套启动后健康验证流程,并内置确认门以避免误覆盖或丢数据。
---

# FastClaw 源码构建与升级 / 分发

把 FastClaw 从源码构建成单一二进制,然后按目标分发:升级本地、投送到远程 Linux VPS、或交叉编译全平台供他人使用。这是一套**运维 runbook 型技能**,不是输出文件型技能 —— 它的价值在于固化了 FastClaw 特有的"一次构建,多处分发"知识和几个容易踩的坑。

核心构建知识(版本号注入、dirty 陷阱、工具链体检)是三个目标共享的;分发环节各有专属底稿:

- 完整方法论(7 阶段 SOP + 踩坑详解)在 `references/methodology.md`。
- 交叉编译全平台(目标 B/C)在 `references/cross-compile.md`。
- 投送远程 VPS(目标 B)在 `references/remote-deploy.md`。

**SKILL.md 是速查 + 决策门,执行细节去读对应 reference。** 版本演进记录在同级的 `changelog.md`。

## 什么时候触发

用户说出下列任意意图时触发(中英文均可):

- "编译 fastclaw" / "build fastclaw from source"
- "升级 fastclaw" / "upgrade fastclaw"
- "rebuild fastclaw" / "重新构建 fastclaw"
- "更新 fastclaw 到最新"
- "把 fastclaw 升到 vX.Y.Z" / "构建最新版 fastclaw"
- "把 fastclaw 部署/升级到 VPS / 服务器 / 云端" / "deploy fastclaw to my server"
- "交叉编译 fastclaw" / "编译各平台 / Linux / Windows 版本"
- "编译一份给别人用" / "打包分发 fastclaw"

只要意图是"从这个仓库的源码产出新二进制",无论替换本地、投送远程、还是分发给他人,都用本技能。

## 第一步:目标选择门(决定走哪条路)

构建只有一种,但**产出去向**有三个,流程和确认项不同。动手前先问清用户要哪个(可组合):

| 目标 | 含义 | 额外读 |
|---|---|---|
| **A. 升级本机** | 构建后覆盖本地 `~/.local/bin/fastclaw`,重启本地 daemon | 仅 methodology |
| **B. 投送远程 VPS** | 交叉编译目标平台 → 用户手动 scp 到 VPS → systemd 重启 | cross-compile + remote-deploy |
| **C. 分发全平台** | 交叉编译 mac/linux/windows 全部,产物留在 `bin/dist/` 供拷贝 | cross-compile |

A 和 B/C 共享**阶段 0–3**(版本对齐、工具链、防 dirty、构建);从阶段 4 起按目标分叉。用户常常是组合,例如"升级我本机 + 也更新一下 VPS"(A+B),或"出个全平台包,VPS 那份我自己传"(C 含 B 的产物)。**先确认目标,再决定走哪条确认门和哪个 reference。**

## 为什么需要确认门

构建-升级这件事有两个**不可逆或高影响**的动作:覆盖正在用的二进制、以及首次启动时自动迁移数据库 schema。FastClaw 的 `FASTCLAW_STORAGE_AUTO_MIGRATE` 默认开启,跨多个版本升级时启动即迁移。所以在动手前必须让用户对相关事项拍板。**先问,得到答复再执行。**

### 确认门(执行前必须问全)

逐条向用户确认,并附上默认值。如果用户说"用默认 / 按推荐来",就采用下面的默认值。**目标 C(纯分发,不碰任何运行中的部署)不涉及覆盖与迁移,确认门 2、3 可跳过,只需确认门 0 + 1(分发范围 + 构建哪个 commit)。**

0. **分发去向是哪个?A / B / C?**(所有目标都要,且**必须最先问**)
   - 对应「第一步:目标选择门」的 A(升级本机)/ B(投送 VPS)/ C(分发全平台),可组合。
   - **当用户表述模糊、或只用简短回复(如 "1"/"2"/"好"/"继续"/"重新构建一下")时,绝不替用户假设分发范围——必须先追问清楚再继续。** 不要把简短回复擅自锁进某个单一目标(尤其别默认成"只升级本机"而漏掉全平台分发)。典型模糊表述:"编译 fastclaw""升级一下""重新构建""出个新版本"——这些都没指明去向,先问。
   - 追问话术示例:"这次产出去向是哪个?(A)只升级你本机 (B)投送 VPS (C)交叉编译全平台分发给别人。可组合。" 拿到明确答复(A/B/C 或自然语言等价)再往下走。
   - **默认:** 无安全默认值,必须询问。只有当用户的原话已明确点名平台/去向(如"全平台""部署到 VPS""只升级我本机")时,才可跳过追问直接采用。

1. **构建哪个 commit?**(所有目标都要)
   - 先跑只读检查:`git describe --tags --always --dirty`、`git tag --sort=-v:refname | head`、对比当前安装版本的 commit 是否等于某个 tag。
   - 给用户两个选项:
     - (a) checkout 干净的 release tag(如 `v0.45.0`)→ 得到纯净版本号
     - (b) 用当前分支 HEAD → 得到形如 `v0.45.0-2-g9f2fa0a` 的版本号(比 release 新,含未发布提交)
   - **默认:** 询问用户,不替他选。这一步没有安全默认值,因为"最新"有歧义。

2. **安装位置 + 是否覆盖?**(目标 A 本机升级)
   - `make install` 默认覆盖 `~/.local/bin/fastclaw`(即当前在用的二进制)。
   - **默认:直接覆盖**,不保留旧二进制。如用户想稳妥,可先 `cp` 备份成 `fastclaw-<旧版本>.bak`。
   - **目标 B(远程)** 的二进制替换由用户手动 scp + `mv` 完成,本技能不替用户执行,见 `remote-deploy.md`。

3. **是否备份数据库 + 如何处理 daemon?**(目标 A/B,凡是会启动新二进制触发迁移的)
   - 跨版本升级首次启动会自动迁移 `~/.fastclaw/fastclaw.db`。
   - **默认:备份数据库**(`cp ~/.fastclaw/fastclaw.db ~/.fastclaw/fastclaw.db.<旧版本>.bak`),这是更安全的默认。用户可显式选择不备份。
   - daemon:确认用户是用前台 `fastclaw` 还是后台 `daemon`。换二进制后,后台模式需要 `fastclaw daemon restart` 才生效;前台模式重新运行即可。

> 注意:这四道门负责"问清楚 + 给默认值",不替用户做高影响决策。门 0(分发范围)尤其重要——简短或模糊的回复永远先追问,不得假设;用户可以在答复门 0 后再一次性说"其余按默认"快速通过 1–3。

## 执行流程(速查)

确认门通过后,先跑**共享阶段 0–3**(三个目标都一样),再按目标分叉。每个阶段的命令、判读标准、失败处理在 `references/methodology.md` 里有详解 —— **遇到任何不确定都去读它**。

### 共享:阶段 0–3(构建)

| 阶段 | 目标 | 关键命令 |
|---|---|---|
| 0. 版本对齐 | 弄清"运行中版本"vs"仓库目标",确认要构建的 commit | `fastclaw version`、`git describe`、`git tag --sort=-v:refname` |
| 1. 工具链体检 | 确认 Go / Node / pnpm / 架构满足要求 | `go version`(对 `go.mod`)、`node -v`、`pnpm -v`、`uname -m` |
| 2. 预构建检查 | 防止构建产物污染 git 导致版本号变 `-dirty` | 读 `.gitignore`、`diff -rq skills/<n> internal/agent/bundled_skills/<n>` |
| 3. 构建 | 编译 web 前端 + Go 二进制,ldflags 注入版本 | `make build`(本机) 或交叉编译矩阵(全平台) |

> 阶段 3 的分歧:目标 A 用 `make build` 出本机产物;目标 B/C 用交叉编译矩阵出对应平台产物。前端和 bundled-skills 架构无关,全平台只重复最后的 `go build` —— 详见 `cross-compile.md`。

### 分叉:按目标走阶段 4+

**目标 A(升级本机)** —— 续用 methodology 的阶段 4–6:

| 阶段 | 目标 | 关键命令 |
|---|---|---|
| 4. 安装 | 覆盖到 `~/.local/bin`,先查运行中进程 | `install -d` + `install -m 0755`(可跳过重复 web 构建) |
| 5. 版本验证 | 确认 PATH 生效的版本号正确 | `hash -r && fastclaw version` |
| 6. 启动健康验证 | 进程 / 端口 / HTTP / 迁移日志 / 沙箱 | `pgrep`、`lsof -iTCP:18953`、`curl --noproxy '*'`、看日志 ERROR/WARN |

**目标 B(投送远程 VPS)** —— 读 `references/remote-deploy.md`:确认架构匹配 → 用户手动备份 DB → `systemctl --user stop` → 用户手动 scp + `mv` 覆盖 → `systemctl --user start` → 远程健康验证(`systemctl status` / `journalctl` / `curl 127.0.0.1`)。**scp 和 DB 备份由用户亲自执行,本技能只给命令。**

**目标 C(分发全平台)** —— 读 `references/cross-compile.md`:跑 6 目标矩阵 → 产物落 `bin/dist/<os>_<arch>/` → `file` 校验每个架构 → 告诉用户哪个文件给谁。无安装、无迁移,到此为止。

## 五个必须知道的坑(详见 methodology)

1. **`git describe` 的版本语义** —— 当前 HEAD 若比最近 tag 多 N 个提交,版本号是 `vX.Y.Z-N-g<sha>`,不是干净的 `vX.Y.Z`。构建前先看清楚,并让用户知道他构建的到底是哪个点。

2. **dirty 陷阱** —— `internal/agent/bundled_skills/` 被 git 追踪,而 `make build` 的 `bundle-skills` 步骤会 `cp -R skills/<n>` 覆盖它。若源与副本有 diff,`git describe` 会附带 `-dirty`,污染版本号。构建前用 `diff -rq` 验证两边一致。

3. **代理 503 假警报(最坑)** ⭐ —— 验证 Web UI 时,若环境设了 `http_proxy`/`https_proxy`(常指向本地代理端口),`curl http://localhost:18953/` 会被代理拦截返回 **503**,看起来像服务挂了,其实是假象。务必用 `curl --noproxy '*'` 或直连 `http://127.0.0.1:18953/` 才能看到真实的 **200**。判断服务死活前,先排除代理。

4. **docker sandbox 非致命** —— 启动日志出现 `system sandbox executor pool created backend=docker`,但若 Docker daemon 没运行,**不影响 gateway 启动和聊天**,只有 agent 真正调用沙箱工具(code-runner 等)时才会失败。不要因为 docker 没起就误判升级失败。

5. **scope_id 迁移 crash-loop** ⭐ —— 从旧版本升级到含 configs 重构的版本时,老 DB 首次启动会因 `idx_configs_scope` 索引引用尚不存在的 `scope_id` 列而报 `no such column: scope_id`。本机表现为反复重启,VPS(systemd `Restart=always`)表现为 crash-loop。这是 upstream 的迁移顺序 bug,本仓库已修复 —— 确保构建的 commit 含该修复。跨版本升级前务必备份 DB。

## 完成后给用户的总结

按目标简洁报告:
- **目标 A**:旧版本 → 新版本、二进制大小变化、安装路径、是否备份了 DB/旧二进制、daemon 是否需要重启、非致命项(如 docker 未运行)。
- **目标 B**:交叉编译产物路径 + 架构校验结果、给用户的投送/备份命令清单(scp、备份、stop/start)、远程验证要看什么。明确"传文件和备份 DB 由你执行"。
- **目标 C**:`bin/dist/` 下各平台产物清单 + `file` 校验结果 + 哪个文件给哪种机器。

不要逐条复述每个命令。
