# 远程投送 —— 升级 Linux VPS 上的 FastClaw

本文件是 `SKILL.md` 在「目标 B(投送远程)」下的执行底稿,记录把本地交叉编译好的 Linux 二进制投送到远程 VPS 并完成升级的完整 runbook。

**核心边界:文件传输(scp)和数据库备份由用户亲自执行,本技能只负责给出准确的命令和判读标准,不替用户跑 scp、不替用户碰远程 DB。** 原因:远程是用户的生产环境,投送时机、备份策略由用户掌控更安全。

## 目录

- 前提与心智模型
- 远程运行方式:systemd --user
- 升级流程(7 步)
- 远程健康验证
- systemd --user vs launchd(本地)差异
- 踩坑

## 前提与心智模型

升级远程 VPS 的本质是**只替换一个文件**:VPS 上的 `~/.local/bin/fastclaw` 二进制。其余都不动:

- **skills** 在 VPS 的 `~/.fastclaw/skills/`(文件系统),升级二进制不影响。
- **bundled-skills** 嵌在二进制里,新二进制启动时自动重装(日志 `installed bundled skill`)。
- **数据库** `~/.fastclaw/fastclaw.db` 是 VPS 上的真源,**绝不从本地覆盖过去**。新二进制首次启动会自动迁移它的 schema(`FASTCLAW_STORAGE_AUTO_MIGRATE` 默认开)。

所以投送流程 = 备份 DB(用户手动) → 停服务 → 替换二进制(用户手动 scp) → 起服务 → 验证迁移与健康。

**前置确认(动手前问清):**

- VPS 架构必须匹配产物。x86_64 → `bin/dist/fastclaw_linux_amd64/fastclaw`;ARM 服务器 → `linux_arm64`。在 VPS 上 `uname -m` 确认(`x86_64` = amd64,`aarch64` = arm64)。
- 确认 VPS 用的存储是 sqlite 还是 Postgres。sqlite 备份是复制单文件;Postgres 要 `pg_dump`,不在本文范围。

## 远程运行方式:systemd --user

FastClaw 在 Linux 上注册为 **systemd 用户级服务**(`fastclaw daemon install` 生成),关键事实(来自 `internal/daemon/service.go`):

- 单元名:`fastclaw-gateway.service`
- 单元文件:`~/.config/systemd/user/fastclaw-gateway.service`
- `ExecStart=<binary> gateway`,`Restart=always`,`RestartSec=5`
- 日志:`~/.fastclaw/logs/gateway.stdout.log` 和 `gateway.stderr.log`
- 全部用 `systemctl --user` 管理(不是系统级,不需要 sudo)

**`Restart=always` 的含义(重要):** 如果新二进制启动时迁移失败,systemd 会每 5 秒重启一次,形成 **crash-loop**。这正是迁移 bug 在 VPS 上的表现 —— 服务"一直在重启但端口起不来"。判读时看日志而非进程状态(见踩坑)。

**linger 已开:** 用户已执行 `loginctl enable-linger root`,意味着 root 的 user services 在**注销 SSH 后仍持续运行**,不需要保持登录。这是正确的服务器配置。

## 升级流程(7 步)

下面区分**[本地]**(在你 Mac 上)和 **[VPS]**(SSH 登录后,用户手动执行)。

### 1. [本地] 交叉编译 Linux 产物

按架构出对应产物(详见 `cross-compile.md`):

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" \
  -o bin/dist/fastclaw_linux_amd64/fastclaw ./cmd/fastclaw
file -b bin/dist/fastclaw_linux_amd64/fastclaw   # 应为 ELF x86-64 statically linked
```

### 2. [VPS] 查当前版本(升级前基线)

```bash
fastclaw version            # 记下旧 version/commit,升级后对照
uname -m                    # 确认架构与产物一致
```

### 3. [VPS] 备份数据库(用户手动)

sqlite 单文件,带版本号命名便于回滚定位:

```bash
cp ~/.fastclaw/fastclaw.db ~/.fastclaw/fastclaw.db.$(date +%Y%m%d-%H%M%S).bak
# 或用 sqlite 热备份(更稳,避免写入中途复制到脏页):
sqlite3 ~/.fastclaw/fastclaw.db ".backup ~/.fastclaw/fastclaw.db.$(date +%Y%m%d-%H%M%S).bak"
ls -lh ~/.fastclaw/*.bak
```

### 4. [VPS] 停服务

```bash
systemctl --user stop fastclaw-gateway.service
systemctl --user status fastclaw-gateway.service --no-pager   # 确认 inactive (dead)
```

停服务后再替换二进制 —— 避免覆盖正在运行的文件(Linux 上覆盖运行中二进制虽不立即崩,但停了更干净)。

### 5. [本地→VPS] 投送二进制(用户手动 scp)

在**本地** Mac 终端执行(不是 VPS 上)。先传到临时文件名,确认无误再覆盖,避免传一半损坏:

```bash
# 传到临时位置
scp bin/dist/fastclaw_linux_amd64/fastclaw root@<VPS_IP>:~/fastclaw.new
```

```bash
# [VPS] 校验后原子替换
chmod +x ~/fastclaw.new
~/fastclaw.new version           # 跑一下确认架构对、版本对
mv ~/fastclaw.new ~/.local/bin/fastclaw
```

> SSH 非 22 端口时:`scp -P <端口>`。Termius 里若配了别名/密钥,直接用别名:`scp ... <别名>:~/fastclaw.new`。

### 6. [VPS] 起服务

```bash
systemctl --user start fastclaw-gateway.service
```

### 7. [VPS] 验证(见下一节)

## 远程健康验证

```bash
# 1. 服务状态:应 active (running),不是 activating/auto-restart
systemctl --user status fastclaw-gateway.service --no-pager

# 2. 迁移与启动日志:看有没有 ERROR、迁移是否跑完
journalctl --user -u fastclaw-gateway.service -n 50 --no-pager
# 或直接看日志文件:
tail -n 50 ~/.fastclaw/logs/gateway.stderr.log

# 3. 版本核对:应等于刚投送的新版本
fastclaw version

# 4. 端口与 HTTP(VPS 上 FASTCLAW_BIND 决定监听地址)
ss -ltnp | grep 18953
curl -s -o /dev/null -w "HTTP %{http_code}\n" --max-time 5 http://127.0.0.1:18953/
```

**判读(全 INFO、无 ERROR 即正常):**

- `running database migrations` 后**无报错** → schema 迁移成功(跨版本升级最关键的正向信号)。
- `gateway started` / `web UI available` → 起来了。
- `systemctl status` 显示 `active (running)` 且没有反复重启计数(`Restart`)。
- 若 `status` 显示 `activating (auto-restart)` 或不断累加重启次数 → crash-loop,**立刻看日志找迁移/启动报错**(见踩坑),别等。

## systemd --user vs launchd(本地)差异

| | 本地 macOS | 远程 Linux VPS |
|---|---|---|
| 服务管理 | `fastclaw daemon restart` / launchd | `systemctl --user restart fastclaw-gateway.service` |
| 换二进制后生效 | `daemon restart` | `systemctl --user restart` |
| 日志 | `~/.fastclaw/logs/gateway.log` | `~/.fastclaw/logs/gateway.stderr.log` + `journalctl --user` |
| 失败重启 | launchd KeepAlive | systemd `Restart=always`(5s,会 crash-loop) |
| 开机/注销后存活 | 登录态 | `loginctl enable-linger` 后注销仍活(用户已开) |

## 踩坑

1. **架构不匹配** —— 把 darwin 二进制 scp 到 Linux,或 amd64 传到 arm64,会得到 `cannot execute binary file: Exec format error`。投送前 `file` 校验本地产物 + VPS 上 `uname -m` 双向确认。

2. **crash-loop 假"在运行"** ⭐ —— `Restart=always` 下,迁移失败的服务会每 5s 重启。`pgrep fastclaw` 可能恰好抓到一个刚拉起、即将再崩的进程,误以为"在跑"。**判服务死活看 `systemctl --user status` 的 `active (running)` + 日志无 ERROR,不要只看进程在不在。** 真实现象:`status` 显示 `activating (auto-restart)`,`journalctl` 里同一条迁移 ERROR 反复刷。

3. **迁移失败(scope_id)** —— 见 methodology 踩坑 #5。从旧版本升级到含 configs 重构的版本时,老 DB 首次启动会因 `idx_configs_scope` 报 `no such column: scope_id` 而 crash-loop。本地已修复并 commit,**确保投送的二进制是含修复的版本**(`git log` 里有 `idx_configs_scope` 修复 commit)。若 VPS 已踩坑:停服务 → 用新二进制(含修复)重新投送 → 再起。备份的 DB 是回滚保险。

4. **绝不从本地覆盖远程 DB** —— 升级只换二进制。本地的 `fastclaw.db` 是你 Mac 的数据,scp 过去会**冲掉 VPS 上的真实数据**。投送清单里只有二进制,没有 DB。

5. **首次启动稍慢** —— 新二进制要重装 bundled-skills + 跑迁移,`start` 后给它几秒再验证,别立刻 curl 就判失败。
