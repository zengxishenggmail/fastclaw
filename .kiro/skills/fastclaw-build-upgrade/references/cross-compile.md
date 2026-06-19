# 交叉编译 —— 一次构建，全平台产出

本文件是 `SKILL.md` 在「目标 B/C(投送远程 / 分发他人)」下的执行底稿,记录如何从本地(macOS)一次性交叉编译出 macOS / Linux / Windows 全平台二进制,产物落在 `bin/dist/<os>_<arch>/` 供直接拷贝分发。所有命令默认在仓库根目录(含 `Makefile` 的目录)执行。

## 目录

- 核心理念
- 为什么交叉编译这么快(关键认知)
- 编译矩阵(6 目标)
- 产物布局
- 校验产物架构
- 哪个文件给谁
- 与 `make release-local` 的区别
- 踩坑

## 核心理念

FastClaw 是 **CGO_ENABLED=0 的纯 Go 二进制 + 嵌入式前端**,所以交叉编译是"免费"的:同一套源码,改 `GOOS`/`GOARCH` 就能产出任意平台的静态二进制,无需目标平台的工具链、无需 C 交叉编译器、无 glibc 依赖。这是把 FastClaw 分发到 Linux VPS 和其他用户机器的最省事路径 —— **在你的 Mac 上一把梭,产出全平台。**

## 为什么交叉编译这么快(关键认知)

`make build` 的耗时几乎全在**前端**(`pnpm install && pnpm build` 产出 `web/out/`,再 `cp` 进 `internal/setup/web/`)和 **bundle-skills**。这两步的产物都是**架构无关**的:

- 前端是静态资源,编译进哪个平台的二进制都一样。
- bundled-skills 是 Markdown/脚本文件,同理。

所以**只需要跑一次 `make build`(或确认 `internal/setup/web/` 已存在),后面 6 个平台只是重复最后的 `go build` 链接步骤** —— 每个目标通常几秒到十几秒。不要每个平台都重跑 `make build`,那是浪费几分钟在重复编译前端。

**前置检查**(交叉编译前确认一次):

```bash
# 嵌入式前端是否已就位(没有就先 make build-web)
ls -d internal/setup/web >/dev/null 2>&1 && echo "embedded web: present" || echo "embedded web: MISSING → 先跑 make build-web"

# bundled-skills 是否与源同步(防 dirty,见 methodology 踩坑 #2)
diff -rq skills/skill-creator internal/agent/bundled_skills/skill-creator
diff -rq skills/find-skills   internal/agent/bundled_skills/find-skills
```

## 编译矩阵(6 目标)

版本号注入规则与 `make build` 完全一致(复用 Makefile 顶部的 LDFLAGS 语义,同时写 `main.*` 和 `internal/buildinfo.*`,两处保持一致)。直接跑下面这段:

```bash
set -e

VERSION=$(git describe --tags --always --dirty)
COMMIT=$(git rev-parse --short HEAD)
DATE=$(date -u +"%Y-%m-%dT%H:%M:%SZ")
BUILDINFO=github.com/fastclaw-ai/fastclaw/internal/buildinfo
LDFLAGS="-s -w \
  -X main.version=$VERSION -X main.commit=$COMMIT -X main.date=$DATE \
  -X $BUILDINFO.Version=$VERSION -X $BUILDINFO.Commit=$COMMIT -X $BUILDINFO.Date=$DATE"

mkdir -p bin/dist

# macOS
GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_darwin_arm64/fastclaw      ./cmd/fastclaw
GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_darwin_amd64/fastclaw      ./cmd/fastclaw
# Linux  ← VPS 用 linux_amd64
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_linux_amd64/fastclaw       ./cmd/fastclaw
GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_linux_arm64/fastclaw       ./cmd/fastclaw
# Windows(注意 .exe 后缀)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_windows_amd64/fastclaw.exe ./cmd/fastclaw
GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_windows_arm64/fastclaw.exe ./cmd/fastclaw
```

**只需要某一个平台时**,挑对应那一行跑即可。例如只给 VPS 出包:

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "$LDFLAGS" -o bin/dist/fastclaw_linux_amd64/fastclaw ./cmd/fastclaw
```

## 产物布局

```
bin/
  fastclaw                                  # 本地 Mac 用(make build 产物,目标 A 不动它)
  dist/
    fastclaw_darwin_arm64/fastclaw          # Apple Silicon Mac
    fastclaw_darwin_amd64/fastclaw          # Intel Mac
    fastclaw_linux_amd64/fastclaw           # ← 你的 VPS(x86_64)
    fastclaw_linux_arm64/fastclaw           # ARM 服务器(如 Graviton / 树莓派)
    fastclaw_windows_amd64/fastclaw.exe     # Windows x64
    fastclaw_windows_arm64/fastclaw.exe     # Windows ARM
```

`bin/` 被 `.gitignore` 忽略,交叉编译不污染工作区,`git describe` 不会变 `-dirty`。

## 校验产物架构

编译完务必用 `file` 核对每个产物的真实架构 —— 防止 `GOOS/GOARCH` 写错却没报错:

```bash
for f in bin/dist/*/fastclaw bin/dist/*/fastclaw.exe; do
  printf "%-48s " "$f:"; file -b "$f"
done
```

**期望输出(实测基线):**

| 产物 | `file` 应报告 |
|---|---|
| `fastclaw_darwin_arm64/fastclaw` | `Mach-O 64-bit executable arm64` |
| `fastclaw_darwin_amd64/fastclaw` | `Mach-O 64-bit executable x86_64` |
| `fastclaw_linux_amd64/fastclaw` | `ELF 64-bit LSB executable, x86-64, ... statically linked, ... stripped` |
| `fastclaw_linux_arm64/fastclaw` | `ELF 64-bit LSB executable, ARM aarch64, ... statically linked, ... stripped` |
| `fastclaw_windows_amd64/fastclaw.exe` | `PE32+ executable (console) x86-64, for MS Windows` |
| `fastclaw_windows_arm64/fastclaw.exe` | `PE32+ executable (console) Aarch64, for MS Windows` |

**关键判读:**

- Linux 产物必须是 **`statically linked`**(CGO_ENABLED=0 的结果)。这意味着它不依赖目标机的 glibc/musl 版本,扔到任何 x86-64 Linux 都能跑 —— 这正是它能直接投送到陌生 VPS 的底气。若看到 `dynamically linked`,说明 CGO 没关,排查 `CGO_ENABLED`。
- 单个产物约 41–43MB(含嵌入式前端)。明显偏小(如几 MB)往往是前端没嵌进去 —— 回去确认 `internal/setup/web/` 存在再重编。

## 哪个文件给谁

- **你的 Linux VPS(Ubuntu x86_64)** → `bin/dist/fastclaw_linux_amd64/fastclaw`。投送流程见 `remote-deploy.md`。
- **用 Intel Mac 的同事** → `bin/dist/fastclaw_darwin_amd64/fastclaw`。
- **用 Apple Silicon Mac 的同事** → `bin/dist/fastclaw_darwin_arm64/fastclaw`。
- **Windows 用户** → `bin/dist/fastclaw_windows_amd64/fastclaw.exe`(绝大多数;ARM 笔记本才用 arm64)。

提醒接收方:macOS 首次运行 Gatekeeper 可能拦截未签名二进制(`xattr -d com.apple.quarantine fastclaw` 解除);Linux 拷过去记得 `chmod +x`。

## 与 `make release-local` 的区别

Makefile 已有 `release-local` target 做**同样的 6 目标矩阵**,但有两点不同,按场景选:

| | `make release-local` | 本技能的矩阵 |
|---|---|---|
| 输出目录 | `dist/` | `bin/dist/`(与本地 `bin/fastclaw` 同根,统一管理) |
| 打包 | 额外打成 `tar.gz`(unix)/ `zip`(windows) | **不打包**,直接留裸二进制 |
| 适用 | 做正式 release、上传 GitHub Releases | **直接拷文件**给 VPS / 同事,免解压 |

你的场景是"拷文件直接用",所以用本技能的矩阵(裸二进制、不打包)。若哪天要做正式分发包,直接 `make release-local` 即可。

## 踩坑

1. **Windows 必须带 `.exe`** —— 输出路径写成 `.../fastclaw.exe`,否则 Windows 不认。
2. **别每个平台重跑 `make build`** —— 前端和 bundled-skills 架构无关,只跑一次,平台间只重复 `go build`(见上文"为什么这么快")。
3. **CGO 必须关** —— `CGO_ENABLED=0` 保证 Linux 产物静态链接,跨发行版可移植。漏写会退化成动态链接,在目标机上可能因 glibc 版本不匹配而跑不起来。
4. **版本号 dirty** —— 交叉编译前若工作区有未提交改动,`git describe` 会带 `-dirty`,污染所有平台的版本号。先 `git status --short` 确认干净(详见 methodology 踩坑 #2)。
