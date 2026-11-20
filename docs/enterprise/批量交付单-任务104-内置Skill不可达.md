# 交付单：内置 Skill 在 host/Lite 后端不可达（任务104）

> 给开发会话。**这是 2a 唯一的阻塞项**——修完 A68 才能终签。
>
> 复核者已定位到具体行，不需要重新排查。

## 0 现象

本机（host/Lite 后端）任何 agent 调 `read_file(path="skill://marketing-image/SKILL.md")` 都返回：

```
skills are not enabled for this reader
```

`marketing-image` 和公文/周报/汇报/PPT/邮件五个内置技能**全部不可达**。任务76 的 Skill 文件在仓库里、也被 `go:embed` 打进二进制了，但运行时一个都加载不到。

**实测证据**（2026-11-20，两次独立复核都有）：
- 开发会话 12:22 的会话日志：`error="skills are not enabled for this reader"`
- 复核者 17:06 实例（`:18090`）日志：同样两条

## 1 根因（三层，必须三层都修）

### 第一层（真正卡住的地方）：`SkillTree` 为 nil 导致提前返回

`internal/application/service/tenant_skill_effective.go:134`

```go
func hostSkillsForRun(
	ctx context.Context, skills installedSkillLister, tree HostSkillTree, tenantID uint64,
) (string, []*types.TenantSkillEntity) {
	if skills == nil || tree == nil || tenantID == 0 {
		return sandbox.HostSkillTargetID, nil   // ← 本机就死在这里
	}
```

本机 **`C:\Users\Administrator\.weknora\` 整个目录都不存在**（已实测 `ls` 报 No such file or directory），所以 `hostSkillTree` 为 nil → 直接返回空。

**关键认知**：内置技能**不需要磁盘**。它们的正文是 `row.Instructions`（`go:embed` 解析好的字符串），见 `internal/agent/skills/tenant_source.go:156-174` 的 `LoadSkillInstructions`——直接吐 `row.Instructions`，不碰文件系统。Level 3 的单文件资源（`LoadSkillFile`）对 `row.Builtin` 明确返回 not found（`:186`）。

所以 **`tree == nil` 只该挡住「本机安装的」技能，不该挡住内置技能**。

### 第二层：即使不早退，也不合并内置行

`hostSkillsForRun` 末尾（`:150` 附近）只返回 DB 里查到的 `usable`，**没有** `mergeBuiltinSkills`。

对比远端分支 `effectiveTenantSkills`（同文件 `:104` 和 `:129`）：
```go
builtin := builtinSkillRows(ctx, cfgEntity.Config, tenantID, configID)
...
return mergeBuiltinSkills(usable, builtin)
```

**`hostSkillsForRun` 缺这两处**。

### 第三层：`offerSkills` 门槛

`internal/application/service/agent_service.go:511`

```go
offerSkills := config.SkillsEnabled &&
	(len(config.SkillDirs) > 0 || len(config.TenantSkills) > 0)
```

`len(config.TenantSkills) > 0` 这一条在修好第一、二层后**自然满足**（内置行会进 `TenantSkills`），**不用改**。但要在提交说明里明确写「已确认这一条会自动满足」，否则下次有人改这里又会踩。

## 2 改法

### `hostSkillsForRun` 重写为：

```go
func hostSkillsForRun(
	ctx context.Context, skills installedSkillLister, tree HostSkillTree, tenantID uint64,
) (string, []*types.TenantSkillEntity) {
	if tenantID == 0 {
		return sandbox.HostSkillTargetID, nil
	}
	// 内置技能（公文/周报/…/marketing-image）是 go:embed 的指令包，
	// 正文在 row.Instructions 里，不依赖 skillsRoot 磁盘目录。
	// 所以 tree == nil 只跳过「本机安装的」技能，不跳过内置行。
	builtin := builtinOfficeSkillRows(ctx, tenantID, sandbox.HostSkillTargetID)
	if skills == nil || tree == nil {
		return sandbox.HostSkillTargetID, builtin
	}
	rows, err := skills.ListSkillsByConfig(ctx, tenantID, sandbox.HostSkillTargetID)
	if err != nil {
		logger.Warnf(ctx, "[skill] list local skills failed: %v", err)
		return sandbox.HostSkillTargetID, builtin
	}
	usable := make([]*types.TenantSkillEntity, 0, len(rows)+len(builtin))
	for _, row := range rows {
		if row == nil || !row.Enabled || !tree.Installed(row.Name) {
			continue
		}
		if served := row.ServedView(); served != nil {
			usable = append(usable, served)
		}
	}
	return sandbox.HostSkillTargetID, mergeBuiltinSkills(usable, builtin)
}
```

**注意**：
- `builtinOfficeSkillRows` 里的 `builtinSkillRows(ctx, cfg, ...)` 需要 `*types.TenantSandboxConfig`；host 后端没有该配置，直接用不依赖 cfg 的 `builtinOfficeSkillRows`（它本来就不看 cfg，只有 `agent-browser` 才看 `DesktopEnabled`）
- **不要**顺手把 `agent-browser` 也加进来——它依赖 Desktop 基础镜像里的 CLI，host 后端不一定有。**本批只修内置指令型技能**
- 安装同名技能仍然覆盖内置版本（`mergeBuiltinSkills` 已有这个语义，别改）

## 3 验收

| # | 验收条 | 怎么验 |
|:-- |:--- |:--- |
| ① | `read_file(skill://marketing-image/SKILL.md)` 返回**正文**，不是错误 | 同一 E2E agent 发起「做张新品海报」，看日志 `[Tool read_file] success=true` 且 output 含 SKILL.md 里的「营销出图」等字样 |
| ② | 其余五个内置技能同样可达 | 对 `office-gongwen` / `office-weekly` / `office-report` / `office-ppt` / `office-email` 各读一次 |
| ③ | 系统提示里列出这些技能 | 看发往 LLM 的 system prompt（日志里能捞到），确认含 `skill://marketing-image/SKILL.md` 的 `<available_skills>` 段 |
| ④ | **负对照：本机没装的技能仍然读不到** | 随便编个 `skill://no-such-skill/SKILL.md` → 必须报 `not available to this agent`，不能因为改动而放行任意名字 |
| ⑤ | **负对照：`tree == nil` 时安装的技能仍然不可见** | 手工往 DB 插一条 `tenant_skills`（enabled+ready，但磁盘没文件），确认它**不**出现在技能列表里 |
| ⑥ | 远端分支行为不变 | `effectiveTenantSkills` 零 diff；现有 `TestBuiltin*` / 技能相关测试全过 |

**① 是 A68③ 的前提**——修完才能补验 105（品牌库自查）。

## 4 补验 105（紧随其后做）

修好 104 后，在**绑定了含品牌规范文档的部门库**的会话里复跑「做张新品海报」：

- 期望：工具序列含 `search_knowledge`（检索品牌色/字体/logo 规则）
- 期望：`ask_user` 里**不再问**品牌色/字体（只问尺寸这类用户才能决定的）
- 若知识库查不到品牌规范，才允许问一句「有没有品牌规范文档？」

这条是 A68③ 的原文要求，之前因 104 一直没法验。

## 5 已知的坑

| 坑 | 说明 |
|:---|:---|
| 别加 `agent-browser` | 它要 Desktop 镜像里的 CLI，host 后端没有。只修指令型技能 |
| 别动 `offerSkills` | 修好后 `TenantSkills` 自然非空。改了反而可能与 `SkillDirs` 语义冲突 |
| `builtinOfficeSkillRows` 签名 | 它已经是 `(ctx, tenantID, configID)` 三参数，不吃 cfg，直接用 |
| 服务要重启 | 系统设置走内存缓存（交接文档坑表第 4 条），改了逻辑必须重启进程 |
| 验证要看日志不看界面 | 界面只显示「读取文件失败」，具体原因在服务端日志 `Tool error:` 那行 |

## 6 做完汇报什么

1. 六条验收逐条结果
2. ①②的实际日志片段（`Tool read_file ... success=true` + output 前 200 字）
3. ⑤的负对照做法（插了什么行、怎么确认它不出现）
4. `check-trace.py` 退出码
5. **紧接着补验 105 的结果**（同一份汇报里给）

## 7 与 107 的关系

**两件独立的事，分开提交**：
- 本单（104）后端，修完 A68 终签
- 任务107（logo）前端视觉，见 `批量交付单-任务107-品牌logo.md`

互不依赖，可以并行，但**验收要分开做**。
