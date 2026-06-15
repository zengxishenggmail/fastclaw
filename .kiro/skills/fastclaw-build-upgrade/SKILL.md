---
name: fastclaw-build-upgrade
description: 从源码构建 FastClaw(Go + Next.js web)并覆盖升级本地已安装的二进制,然后验证 gateway 是否正确启动。当用户提到"编译 fastclaw / 升级 fastclaw / rebuild fastclaw / 更新 fastclaw 到最新 / 重新构建 fastclaw / build fastclaw from source / upgrade fastclaw"时,务必使用本技能 —— 即使用户没有明确说"用这个技能"。本技能封装了 FastClaw 专属的构建链路(make build)、版本号注入规则(git describe + ldflags)、覆盖安装到 ~/.local/bin、以及一套启动后健康验证流程,并内置三道强制确认门以避免误覆盖或丢数据。
---

# FastClaw 源码构建与覆盖升级

把 FastClaw 从源码构建成单一二进制,覆盖升级本地已安装的版本,并验证 gateway 正确启动。这是一套**运维 runbook 型技能**,不是输出文件型技能 —— 它的价值在于固化了 FastClaw 特有的构建知识和几个容易踩的坑。

完整方法论(7 阶段 SOP + 踩坑详解)在 `references/methodology.md`。**SKILL.md 是速查 + 决策门,执行细节去读 methodology。** 版本演进记录在同级的 `changelog.md`。

## 什么时候触发

用户说出下列任意意图时触发(中英文均可):

- "编译 fastclaw" / "build fastclaw from source"
- "升级 fastclaw" / "upgrade fastclaw"
- "rebuild fastclaw" / "重新构建 fastclaw"
- "更新 fastclaw 到最新"
- "把 fastclaw 升到 vX.Y.Z" / "构建最新版 fastclaw"

只要意图是"从这个仓库的源码产出新二进制并替换正在用的版本",就用本技能。

## 为什么需要确认门

构建-升级这件事有两个**不可逆或高影响**的动作:覆盖正在用的二进制、以及首次启动时自动迁移数据库 schema。FastClaw 的 `FASTCLAW_STORAGE_AUTO_MIGRATE` 默认开启,跨多个版本升级时启动即迁移。所以在动手前必须让用户对三件事拍板。**先问,得到答复再执行。**

### 确认门(执行前必须问全)

逐条向用户确认,并附上默认值。如果用户说"用默认 / 按推荐来",就采用下面的默认值。

1. **构建哪个 commit?**
   - 先跑只读检查:`git describe --tags --always --dirty`、`git tag --sort=-v:refname | head`、对比当前安装版本的 commit 是否等于某个 tag。
   - 给用户两个选项:
     - (a) checkout 干净的 release tag(如 `v0.45.0`)→ 得到纯净版本号
     - (b) 用当前分支 HEAD → 得到形如 `v0.45.0-2-g9f2fa0a` 的版本号(比 release 新,含未发布提交)
   - **默认:** 询问用户,不替他选。这一步没有安全默认值,因为"最新"有歧义。

2. **安装位置 + 是否覆盖?**
   - `make install` 默认覆盖 `~/.local/bin/fastclaw`(即当前在用的二进制)。
   - **默认:直接覆盖**,不保留旧二进制。如用户想稳妥,可先 `cp` 备份成 `fastclaw-<旧版本>.bak`。

3. **是否备份数据库 + 如何处理 daemon?**
   - 跨版本升级首次启动会自动迁移 `~/.fastclaw/fastclaw.db`。
   - **默认:备份数据库**(`cp ~/.fastclaw/fastclaw.db ~/.fastclaw/fastclaw.db.<旧版本>.bak`),这是更安全的默认。用户可显式选择不备份。
   - daemon:确认用户是用前台 `fastclaw` 还是后台 `daemon`。换二进制后,后台模式需要 `fastclaw daemon restart` 才生效;前台模式重新运行即可。

> 注意:这三道门只负责"问清楚 + 给默认值",不替用户做高影响决策。用户可以一次性说"全部按默认"来快速通过。

## 执行流程(速查)

确认门通过后,按 7 个阶段执行。每个阶段的命令、判读标准、失败处理在 `references/methodology.md` 里有详解 —— **遇到任何不确定都去读它**。

| 阶段 | 目标 | 关键命令 |
|---|---|---|
| 0. 版本对齐 | 弄清"运行中版本"vs"仓库目标",确认要构建的 commit | `fastclaw version`、`git describe`、`git tag --sort=-v:refname` |
| 1. 工具链体检 | 确认 Go / Node / pnpm / 架构满足要求 | `go version`(对 `go.mod`)、`node -v`、`pnpm -v`、`uname -m` |
| 2. 预构建检查 | 防止构建产物污染 git 导致版本号变 `-dirty` | 读 `.gitignore`、`diff -rq skills/<n> internal/agent/bundled_skills/<n>` |
| 3. 构建 | 编译 web 前端 + Go 二进制,ldflags 注入版本 | `make build` |
| 4. 安装 | 覆盖到 `~/.local/bin`,先查运行中进程 | `install -d` + `install -m 0755`(可跳过重复 web 构建) |
| 5. 版本验证 | 确认 PATH 生效的版本号正确 | `hash -r && fastclaw version` |
| 6. 启动健康验证 | 进程 / 端口 / HTTP / 迁移日志 / 沙箱 | `pgrep`、`lsof -iTCP:18953`、`curl --noproxy '*'`、看日志 ERROR/WARN |

## 四个必须知道的坑(详见 methodology)

1. **`git describe` 的版本语义** —— 当前 HEAD 若比最近 tag 多 N 个提交,版本号是 `vX.Y.Z-N-g<sha>`,不是干净的 `vX.Y.Z`。构建前先看清楚,并让用户知道他构建的到底是哪个点。

2. **dirty 陷阱** —— `internal/agent/bundled_skills/` 被 git 追踪,而 `make build` 的 `bundle-skills` 步骤会 `cp -R skills/<n>` 覆盖它。若源与副本有 diff,`git describe` 会附带 `-dirty`,污染版本号。构建前用 `diff -rq` 验证两边一致。

3. **代理 503 假警报(最坑)** ⭐ —— 验证 Web UI 时,若环境设了 `http_proxy`/`https_proxy`(常指向本地代理端口),`curl http://localhost:18953/` 会被代理拦截返回 **503**,看起来像服务挂了,其实是假象。务必用 `curl --noproxy '*'` 或直连 `http://127.0.0.1:18953/` 才能看到真实的 **200**。判断服务死活前,先排除代理。

4. **docker sandbox 非致命** —— 启动日志出现 `system sandbox executor pool created backend=docker`,但若 Docker daemon 没运行,**不影响 gateway 启动和聊天**,只有 agent 真正调用沙箱工具(code-runner 等)时才会失败。不要因为 docker 没起就误判升级失败。

## 完成后给用户的总结

升级完成后,简洁报告:旧版本 → 新版本、二进制大小变化、安装路径、是否备份了 DB/旧二进制、daemon 是否需要重启、以及任何需要用户留意的非致命项(如 docker 未运行)。不要逐条复述每个命令。
