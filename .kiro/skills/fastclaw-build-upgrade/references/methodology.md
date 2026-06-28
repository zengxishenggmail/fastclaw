# FastClaw 源码构建与覆盖升级 —— 方法论全文

本文件是 `SKILL.md` 的执行底稿,记录从源码构建 FastClaw、覆盖升级本地二进制、并验证 gateway 正确启动的完整 SOP,以及几个真实踩过的坑。所有命令默认在仓库根目录(含 `Makefile` 的目录)执行,示例环境为 macOS / darwin-arm64。

## 目录

- 核心理念
- 阶段 0:版本对齐
- 阶段 1:工具链体检
- 阶段 2:预构建检查(防 dirty)
- 阶段 3:构建
- 阶段 4:覆盖安装
- 阶段 5:版本验证
- 阶段 6:启动健康验证
- 踩坑详解(5 条)
- 失败处理速查

## 核心理念

构建-升级的本质是**用源码产出的新二进制,替换正在使用的旧二进制,并确保升级后服务能正确起来**。整个流程有两个高影响动作:覆盖正在用的二进制、以及首次启动时自动迁移数据库 schema。因此方法论的骨架是:

1. **先对齐再动手** —— 弄清楚"现在跑的是什么"和"要构建成什么",尤其是版本号语义,别让"最新"这种模糊词导致构建错目标。
2. **预防胜于补救** —— 构建前先排除会污染版本号的因素(dirty),别等构建完才发现版本号不对。
3. **验证要穿透假象** —— 启动后的健康检查要能区分"真故障"和"环境假象"(代理 503、docker 未起),不轻易下"升级失败"的结论。

## 阶段 0:版本对齐

**目标:** 同时弄清三个版本坐标 —— 当前运行版本、仓库可选目标、以及要构建的那个 commit。

```bash
# 当前安装/运行的版本(以及它的 commit)
fastclaw version

# 仓库里所有 release tag,按版本号倒序
git tag --sort=-v:refname | head -30

# 当前 HEAD 相对最近 tag 的位置 —— 这是版本号的真相
git describe --tags --always --dirty

# 当前分支、HEAD 短 sha、HEAD 是否正好落在某个 tag 上
git rev-parse --abbrev-ref HEAD
git rev-parse --short HEAD
git tag --points-at HEAD

# 工作区是否干净
git status --short
```

**判读:**

- 把 `fastclaw version` 报告的 commit 和 `git rev-parse v0.29.0^{commit}` 对比,可确认用户当前跑的是不是某个干净 tag。
- `git describe` 若输出 `v0.45.0-2-g9f2fa0a`,表示 HEAD 比 `v0.45.0` 这个 tag 多 2 个提交,构建出来的版本号就是这一串(详见踩坑 #1)。
- HEAD 不在任何 tag 上(`git tag --points-at HEAD` 为空)时,务必让用户知道"用当前分支构建"和"checkout 干净 tag 构建"的区别,这正是确认门 1。

## 阶段 1:工具链体检

**目标:** 确认本机能完成构建,避免构建到一半因缺工具失败。

```bash
go version           # 对照 go.mod 里的 go 指令版本(如 go 1.25.0)
node -v              # 构建 Next.js 前端需要
pnpm -v              # Makefile 用 pnpm install --frozen-lockfile
uname -m             # 架构,决定产物 GOARCH(arm64 / x86_64)
which fastclaw       # 确认当前二进制位置(通常 ~/.local/bin/fastclaw)
```

**判读:**

- Go 版本需 ≥ `go.mod` 声明的版本。FastClaw 用 `go 1.25.0`。
- 前端工具链以 `Makefile` 的 `build-web` 为准:它执行 `pnpm install --frozen-lockfile && pnpm build`。所以 pnpm 必须可用,且 `web/pnpm-lock.yaml` 必须在磁盘上(即使被 gitignore 也没关系,只要文件存在)。
- 任一工具缺失先告知用户并停下,不要硬构建。

## 阶段 2:预构建检查(防 dirty)

**目标:** 确保 `make build` 过程不会修改被 git 追踪的文件,否则 `git describe` 会附带 `-dirty`,污染注入的版本号。

```bash
# 读 .gitignore,确认构建产物目录是否被忽略
#   应被忽略:/bin/、web/out/、web/.next/、internal/setup/web/
# bundle-skills 会写入的目标是否被 git 追踪?
git ls-files internal/agent/bundled_skills/ | head

# 关键:对比 bundle-skills 的源与副本是否一致(无输出=一致=不会产生 diff)
diff -rq skills/skill-creator internal/agent/bundled_skills/skill-creator
diff -rq skills/find-skills   internal/agent/bundled_skills/find-skills

# 记录构建前基线
git describe --tags --always --dirty
```

**判读:**

- `internal/setup/web/`、`web/out/`、`/bin/` 被 gitignore → 构建产物落在这些目录不污染工作区。
- `internal/agent/bundled_skills/` **被 git 追踪**,而 `make build` 的 `bundle-skills` 目标会 `cp -R skills/<name>` 覆盖它。若 `diff -rq` 有输出(源与副本不一致),构建后工作区会变 dirty,版本号变成 `...-dirty`。此时应先让用户决定是否 `git checkout` 还原 bundled_skills,或接受 dirty 版本号。
- 若构建前 `git describe` 已带 `-dirty`,说明工作区本来就有未提交改动,需先和用户确认。

详见踩坑 #2。

## 阶段 3:构建

**目标:** 编译 web 前端 + Go 二进制,版本号通过 ldflags 注入。

```bash
make build 2>&1 | tail -60
```

`make build` 依赖 `build-web` 和 `bundle-skills`,实际链路:

1. `cd web && pnpm install --frozen-lockfile && pnpm build` —— 产出 `web/out/`
2. `rm -rf internal/setup/web && cp -r web/out internal/setup/web` —— 前端嵌入 Go
3. `bundle-skills` —— 同步 skill-creator / find-skills 到 embed 树
4. `CGO_ENABLED=0 go build -ldflags "..." -o bin/fastclaw ./cmd/fastclaw`

**版本号注入规则(Makefile 顶部):**

- `VERSION = $(git describe --tags --always --dirty)`
- ldflags 同时写入 `main.version` 和 `internal/buildinfo.Version`(两处保持一致,CLI 和 agent runtime 报告同一个版本串)。
- 还注入 `commit`(短 sha)和 `date`(UTC 构建时间)。

**判读:**

- 退出码 0 即构建成功。留意 ldflags 行里打印的 `-X main.version=...`,确认就是阶段 0 看到的目标版本号。
- 构建完用 `ls -lh bin/fastclaw` 和 `./bin/fastclaw version` 验证产物,并再次 `git describe` 确认工作区没被构建弄 dirty。

## 阶段 4:覆盖安装

**目标:** 把新二进制放到 PATH 生效的位置(覆盖旧版本)。

`make install` 会因依赖 `build` 而**重新跑一遍 web 构建**(几分钟)。源码没变时,直接用 Makefile install target 的等价命令安装 `bin/fastclaw`,省去重复构建:

```bash
# 安装前:查运行中进程(macOS 覆盖运行中的二进制是安全的,
# 旧进程继续用旧 inode,但要告知用户当前状态)
pgrep -fl fastclaw

# 记录旧二进制(大小可作升级前后对照)
ls -l "$HOME/.local/bin/fastclaw"

# 等价 make install 的安装步骤(跳过重复 web 构建)
install -d "$HOME/.local/bin"
install -m 0755 bin/fastclaw "$HOME/.local/bin/fastclaw"

ls -l "$HOME/.local/bin/fastclaw"
```

**判读:**

- 二进制大小通常会随版本增长(本次 v0.29.0 的 23.3MB → v0.45.0-2 的 43.2MB),可作为"确实换了"的旁证。
- 安装路径默认 `~/.local/bin`(Makefile 的 `PREFIX ?= $(HOME)/.local`)。若用户用 `PREFIX=/usr/local` 等系统路径,需 sudo,且要先和用户确认(高影响)。
- 确认门 2 选择"备份旧二进制"时,先 `cp ~/.local/bin/fastclaw ~/.local/bin/fastclaw-<旧版本>.bak` 再覆盖。

## 阶段 5:版本验证

**目标:** 确认 PATH 里实际生效的就是新版本(而非 shell 缓存的旧路径)。

```bash
hash -r                  # 清掉 shell 的命令路径缓存
which fastclaw           # 确认指向 ~/.local/bin/fastclaw
fastclaw version         # 核对 version / commit / os/arch
```

**判读:**

- `fastclaw version` 报告的 `version` 应等于阶段 0 确定的目标(如 `v0.45.0-2-g9f2fa0a`),`commit` 等于 `git rev-parse --short HEAD`。
- 若仍显示旧版本:多半是 PATH 里有另一个更优先的 fastclaw,用 `which -a fastclaw` 排查。

## 阶段 6:启动健康验证

**目标:** 升级后启动 gateway,确认服务真的起来了,并能区分真故障与环境假象。

用户用前台方式时,让其运行 `fastclaw`;后台 daemon 模式需 `fastclaw daemon restart`。拿到启动日志后逐项核对:

```bash
# 1. 进程
pgrep -fl fastclaw

# 2. 端口监听(默认 18953,loopback)
lsof -nP -iTCP:18953 -sTCP:LISTEN

# 3. HTTP —— 必须绕过代理!(见踩坑 #3)
curl -s --noproxy '*' -o /dev/null -w "HTTP %{http_code}\n" --max-time 5 http://localhost:18953/
# 或直连 127.0.0.1(通常在 NO_PROXY 里)
curl -s -o /dev/null -w "HTTP %{http_code}\n" --max-time 5 http://127.0.0.1:18953/

# 4. 确认是 FastClaw 页面
curl -s --noproxy '*' --max-time 5 http://localhost:18953/ | grep -oE "<title>[^<]*</title>"

# 5. Docker 是否可用(仅当用到沙箱才必须,见踩坑 #4)
docker info --format '{{.ServerVersion}}' 2>&1 | head -1
```

**启动日志判读(全是 INFO、无 ERROR/WARN 即正常):**

- `installed bundled skill` × N —— bundled skills 落地成功。
- `running database migrations` 无后续报错 —— schema 迁移成功(跨大版本升级的关键正向信号)。
- `gateway starting` / `gateway started` / `web UI running url=...` —— gateway 起来了。
- `cron scheduler started` —— 调度器就绪。
- `loaded agent` / `loaded user space` —— agent 与用户空间加载成功。
- `project runtime enabled` —— 若构建的是含该特性的较新提交,会出现这行。

**关键判读原则:** HTTP 返回码必须在排除代理后再下结论。看到 503 先怀疑代理,不要先怀疑服务(踩坑 #3)。日志里 `backend=docker` 但 docker 没起,不算升级失败(踩坑 #4)。

## 踩坑详解

### 坑 #1:`git describe` 的版本号语义

`make build` 的版本号来自 `git describe --tags --always --dirty`。它的输出不一定是干净的 tag:

- `v0.45.0` —— HEAD 正好在 `v0.45.0` 这个 tag 上。
- `v0.45.0-2-g9f2fa0a` —— HEAD 比 `v0.45.0` 多 **2** 个提交,最后是短 sha `9f2fa0a`。
- `v0.45.0-2-g9f2fa0a-dirty` —— 在上面基础上,工作区还有未提交改动。

**含义:** 用户说"升到最新"时,"最新"可能指最新 release tag,也可能指 dev 分支 HEAD。两者版本号不同、内容也不同。**这就是确认门 1 存在的原因 —— 必须让用户明确选 (a) 干净 tag 还是 (b) 当前 HEAD。** 真实案例:用户当前跑 v0.29.0,仓库最新 tag 是 v0.45.0,但 dev 分支 HEAD 比 v0.45.0 多 2 个提交,最终用户选了 (b),构建出 `v0.45.0-2-g9f2fa0a`。

### 坑 #2:dirty 陷阱(bundle-skills 覆盖被追踪文件)

`make build` 会跑 `bundle-skills`,它 `cp -R skills/skill-creator` 和 `skills/find-skills` 到 `internal/agent/bundled_skills/`。这个目标目录**被 git 追踪**。如果仓库根的 `skills/<name>/` 和 embed 副本不一致,这次 cp 就会改动被追踪文件,导致 `git describe` 输出 `-dirty`,污染版本号。

**预防:** 阶段 2 用 `diff -rq skills/<name> internal/agent/bundled_skills/<name>` 验证两边一致(无输出即一致)。若有 diff,先和用户确认:是接受 dirty 版本号,还是构建后 `git checkout -- internal/agent/bundled_skills/` 还原。

### 坑 #3:代理 503 假警报 ⭐(最容易误判)

验证 Web UI 时,如果环境里设了 `http_proxy` / `https_proxy` / `all_proxy`(常见于开发机,指向本地代理端口如 `127.0.0.1:15236`),`curl http://localhost:18953/` 会把请求发给代理,而代理不认 `localhost` 这个上游目标,直接回 **503 Service Unavailable**。

**这极易被误读成"gateway 没起来 / 升级失败",但其实服务好好的。** 识别特征:

- 响应头里有 `Proxy-Connection: close`,curl verbose 显示 `Connected to 127.0.0.1 port <代理端口>` 而不是 18953。
- `env | grep -i proxy` 能看到 `http_proxy=...`。
- 所有路径(连不存在的)都返回 503 且响应体为空 —— 典型的"在路由之前就被拦截"。

**正确做法:** 用 `curl --noproxy '*' http://localhost:18953/` 或直连 `http://127.0.0.1:18953/`(127.0.0.1 通常在 NO_PROXY 白名单),才能拿到真实的 **200**。真实案例:本机 `http_proxy=http://127.0.0.1:15236`,走代理 curl 全部 503,绕过后全部 200、页面 `<title>FastClaw</title>` 正常。**判断服务死活前,永远先排除代理。**

### 坑 #4:docker sandbox 非致命

启动日志会出现:

```
system sandbox executor pool created backend=docker
system sandbox lifecycle pool enabled idleTTL=10m0s hydrate=true
```

这只是**创建了沙箱执行器池**,并不要求 Docker daemon 此刻在跑。若 docker 没起,gateway 启动、Web UI、纯对话、web_search/web_fetch 等都正常,**不算升级失败**。只有当 agent 真正调用需要沙箱隔离的工具(code-runner、data-analysis 的代码执行、project runtime 预览等)时,才会因为连不上 docker 而失败。

**处理:** 告知用户"docker 当前未运行,需要沙箱类功能时再启动 Docker Desktop 即可",不要因为这行日志或 `docker info` 报错就回滚升级。

### 坑 #5:scope_id 迁移 crash-loop ⭐(跨版本升级最致命)

从旧版本升级到含 **configs 表重构**(upstream 把 `configs` 的多态 `(scope, scope_id)` 拆成 `user_id`/`agent_id`,channels 独立成表)的版本时,老 DB 首次启动会迁移失败,二进制反复重启:

```
level=INFO msg="running database migrations"
Error: create gateway: open store: migrate: migrate: SQL logic error: no such column: scope_id (1)
SQL: CREATE INDEX IF NOT EXISTS idx_configs_scope ON configs (kind, scope_id)
[daemon] gateway crashed after 0s (attempt 2/10), restarting in 2s
```

**根因(迁移顺序 bug):** 新 schema 的 `idx_configs_scope` 索引创建语句被放在了 `migrationSQL()`(初始建表批次)里。对**全新安装**没问题(新建的 configs 表自带 `scope_id` 列);但对**老 DB**,`CREATE TABLE IF NOT EXISTS configs` 是 no-op(表已存在,且经过更早的迁移后旧 `scope_id` 列已被删),于是索引语句引用了一个还不存在的列 —— 而负责给老表补 `scope_id` 列的 `migrateConfigsMergeScopeID()` 在迁移序列里**排在该索引之后**,永远轮不到执行。

**表现差异:**
- **本机(目标 A)**:`fastclaw daemon restart` 后端口起不来,日志反复刷同一条 ERROR。
- **VPS(目标 B)**:systemd `Restart=always` 下表现为 crash-loop,`systemctl --user status` 显示 `activating (auto-restart)`,极易被 `pgrep` 误判成"在运行"(见 remote-deploy 踩坑 #2)。

**修法(本仓库已修复并 commit):** 把索引创建从 `migrationSQL()` 移除,改放到 `migrateConfigsMergeScopeID()` 末尾 —— 即**确保 `scope_id` 列已 ADD 之后再建索引**。`CREATE INDEX IF NOT EXISTS` 对全新安装是幂等 no-op(建表批次已经建过),不影响新装路径。

```go
// migrateConfigsMergeScopeID() 末尾,backfill 之后:
if _, err := d.db.ExecContext(ctx,
    `CREATE INDEX IF NOT EXISTS idx_configs_scope ON configs (kind, scope_id)`); err != nil {
    return fmt.Errorf("create idx_configs_scope: %w", err)
}
```

**给本技能的教训:**
1. 升级前**务必备份 DB**(确认门 3 的默认值就是为此)。踩了这个坑,回滚 = 换回旧二进制 + 还原备份的 DB。
2. 这是"迁移引用了尚未创建的列"的典型形态。任何 `CREATE INDEX ... ON <表> (<新列>)` 都必须排在对应的 `ADD COLUMN` 迁移**之后**,不能放进初始建表批次里 —— 那批次对老库是 no-op。
3. 确保投送/安装的二进制是**含修复的 commit**。merge upstream 后第一次升级尤其要警惕这类迁移顺序问题:先在本机升一次验证迁移通过,再交叉编译投送 VPS,避免把会 crash-loop 的二进制送上生产。

## 失败处理速查

| 现象 | 优先排查 |
|---|---|
| 版本号带 `-dirty` | 工作区有改动或 bundled_skills 被 cp 改动;`git status` + 坑 #2 |
| 版本号不是预期的 tag | 看 `git describe`,HEAD 可能比 tag 多提交;坑 #1 / 确认门 1 |
| `pnpm build` 失败 | Node/pnpm 版本;`web/pnpm-lock.yaml` 是否在磁盘;`pnpm install` 是否完成 |
| `go build` 失败 | Go 版本对照 go.mod;首次构建会 `go: downloading` 拉依赖,确保网络可达 |
| `fastclaw version` 仍是旧版 | `hash -r`;`which -a fastclaw` 查 PATH 里有没有更优先的二进制 |
| Web UI 返回 503 | **先排除代理**(坑 #3),用 `--noproxy '*'` 或 127.0.0.1 复测 |
| 日志 `backend=docker` 但 docker 没起 | 非致命(坑 #4),仅沙箱类功能受影响 |
| 启动后迁移报错 `no such column: scope_id` | configs 重构迁移顺序 bug(坑 #5);确认二进制含修复 commit,回滚则换旧二进制 + 还原备份 DB |
| 启动后其他迁移报错 | 看 `running database migrations` 后的 ERROR;若升级前备份了 DB 可回滚二进制 + 还原 DB |
| 服务反复重启 / `activating (auto-restart)` | 迁移或启动失败导致 crash-loop(坑 #5);看日志而非进程状态,别被 `pgrep` 抓到的瞬时进程骗 |
