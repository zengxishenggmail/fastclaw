# 技能系统 (internal/agent/skills.go + internal/skills + bundled)

## 模块职责

技能(skill)= 一个带 frontmatter 的 Markdown(SKILL.md)+ 可选脚本目录,描述 agent 何时/如何使用某项能力。`internal/agent/skills.go` 负责**加载与渐进式披露**(把磁盘技能解析成给 LLM 的摘要,按需展开全文);`internal/skills` 负责**安装与同步**(从 ClawHub / GitHub / skills.sh 拉取,以及多 pod 下的对象存储同步);`internal/agent/bundled_skills.go` 负责把内置技能铺到磁盘。

## 关键文件

| 相对路径 | 职责 |
|---|---|
| `internal/agent/skills.go` | `LoadSkills`(:164)、`BuildSkillsSummary`(:301,渐进式披露)、frontmatter 解析、技能目录发现、`ParseSkillMetadata`(:618) |
| `internal/agent/bundled_skills.go` | `InstallBundledSkills`(:60)把内置技能写到磁盘、hash 比对决定是否升级 |
| `internal/agent/skills_learner.go` | 从对话中自动提取新技能(skills learner) |
| `internal/agent/tools/load_skill.go` | `load_skill` 工具(运行时按需加载技能全文) |
| `internal/agent/tools/skill_install.go` | `skill_install` 工具 |
| `internal/skills/install.go` | `InstallAuto`(:153)分发到各安装源、解压 |
| `internal/skills/clawhub.go` | ClawHub 安装源(search/install/update/info) |
| `internal/skills/github.go` | GitHub repo 安装 |
| `internal/skills/skillssh.go` | skills.sh 安装源 |
| `internal/skills/objectstore.go` | 多 pod:技能上传/下载对象存储(hydrate/mirror) |
| `internal/skills/tarball.go` | tar 解包 |

## 核心类型与符号

| 符号 | 文件:行号 | 作用 |
|---|---|---|
| `SkillsLoader.LoadSkills` | `internal/agent/skills.go:164` | 发现并加载技能(返回 Meta 列表) |
| `BuildSkillsSummary` | `internal/agent/skills.go:301` | 构建给 LLM 的技能摘要(渐进式披露,默认只放摘要不放全文) |
| `ParseSkillMetadata` | `internal/agent/skills.go:618` | 解析 SKILL.md frontmatter |
| `SplitSkillFrontmatter` | `internal/agent/skills.go`(SplitSkillFrontmatter) | 拆 frontmatter / 正文 |
| `InstallBundledSkills` | `internal/agent/bundled_skills.go:60` | 启动时铺内置技能(decideBundledInstall 判断升级) |
| `InstallAuto` | `internal/skills/install.go:153` | 按 ref 自动选安装源 |
| `NewClawHubClient` | `internal/skills/clawhub.go`(NewClawHubClient) | ClawHub 客户端 |
| `HydrateSkillsDown` / `MirrorSkillsUp` | `internal/skills/objectstore.go` | 多 pod 技能同步 |

## 关键调用链 / 数据流

### 启动铺内置技能
```
runGateway → agent.InstallBundledSkills()              (main.go, bundled_skills.go:60)
  → embedTreeHash vs diskTreeHash 比对                  (bundled_skills.go)
  → decideBundledInstall:未改动则升级,用户改过则跳过
  → copyEmbedTree 写到 ~/.fastclaw/skills/
```

### 加载技能进上下文(每轮对话拼提示时)
```
ctxBuilder.BuildSystemPrompt(context.go)
  → SkillsLoader.LoadSkills(发现磁盘技能)               (skills.go:164)
  → BuildSkillsSummary(只放 name+描述,渐进式披露)        (skills.go:301)
  → 注入系统提示
运行时 LLM 想用某技能 → load_skill 工具加载全文          (tools/load_skill.go)
```

### 安装技能(Dashboard/CLI)
```
POST /api/skills/install(setup/skill_install.go) 或 CLI fastclaw skill install
  → skills.InstallAuto(ref)                            (skills/install.go:153)
  → 按 ref 选源:ClawHub / GitHub / skills.sh
  → 下载解包到 skills 目录(全局)或 agents/<id>/agent/skills/(私有)
  → 多 pod:MirrorSkillsUp 上传对象存储                  (skills/objectstore.go)
```

## 扩展点

### 加一个内置技能
1. 放进 `internal/agent/bundled_skills/`(go:embed 的源)下新建 `<skill>/SKILL.md` + 脚本。
2. `InstallBundledSkills`(:60)启动时自动铺到磁盘;hash 变化触发升级(用户未改动的话)。
3. SKILL.md 的 frontmatter(name/description/触发条件)决定渐进式披露摘要 —— 描述写好触发词很关键。

### 加一个技能安装源
1. 在 `internal/skills/` 仿 `clawhub.go`/`github.go` 写客户端。
2. 在 `install.go` 的 `InstallAuto`(:153)加 ref 识别分支。

### 改技能在提示里的呈现
- `BuildSkillsSummary`(skills.go:301)控制渐进式披露;`skillAlwaysLoads`/`alwaysLoadSet` 决定哪些技能全文常驻。

## 坑与注意事项

1. **渐进式披露**:默认只把技能"摘要"放进系统提示,全文靠 `load_skill` 工具按需拉(省 token)。`BuildSkillsSummary`(:301)+ `LoadSkills` 默认不保留 body(skills_test.go 验证)。
2. **内置技能升级有保护**:用户改过的技能不会被覆盖(`decideBundledInstall` 比对 hash + sidecar)。
3. **全局 vs 私有技能**:全局在 `skills/`,agent 私有在 `agents/<id>/agent/skills/`(仅文件系统,不在 DB)。
4. **多 pod 要对象存储**:技能是磁盘文件,多 pod 部署靠 `objectstore.go` 同步,否则各 pod 技能不一致。
5. **frontmatter 格式**:YAML frontmatter,`ParseSkillMetadata`(:618)/`parseFrontmatter` 解析;格式错会被跳过。
6. **技能可带 env**:`SkillEnvVars` 注入(如 image-gen 需要 REPLICATE_API_TOKEN),agent-scope 配置。

## 相关检索命令
```bash
# 加载与披露
grep -n "func.*LoadSkills\|BuildSkillsSummary\|alwaysLoad" internal/agent/skills.go
# 内置技能铺设
grep -n "InstallBundledSkills\|decideBundledInstall\|embedTreeHash" internal/agent/bundled_skills.go
# 安装源
grep -rn "InstallAuto\|InstallFrom" internal/skills/
# 多 pod 同步
grep -n "HydrateSkillsDown\|MirrorSkillsUp" internal/skills/objectstore.go
```
