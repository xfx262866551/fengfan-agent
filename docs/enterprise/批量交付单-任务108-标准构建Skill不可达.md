# 交付单：标准构建下内置 Skill 仍不可达（任务108）

> 给开发会话。**这是任务104 的补漏**——104 只修好了 desktop/Lite 那条分支。
>
> 复核者已定位到具体行与复现方法，不需要重新排查。

## 0 现象

同一份代码（HEAD `ed54fab`），两种构建行为不同：

| 构建方式 | 结果 |
|:--- |:--- |
| `go build -tags "sqlite_fts5 desktop" ./cmd/server`（Lite） | ✅ `Skills manager initialized with 6 skills`；`read_file(skill://marketing-image/SKILL.md)` → `success=true, output=801 chars` |
| `go build -tags sqlite_fts5 ./cmd/server`（**标准，本项目实际部署方式**） | ❌ `read_file` → `success=false, error="skills are not enabled for this reader"` |

**标准构建日志里没有任何 `[skill]` 级别的输出**——说明 `effectiveTenantSkills` 在第一个 `if` 就返回了，`ListSkillsByConfig` 根本未被调用。

## 1 根因

标准构建下 `hostSandboxManager.Desktop == false`（`internal/container/sandbox_host_stub.go` 的 `provideHostSandboxManager()` 返回空结构体），所以 `session_agent_qa.go:622` 走的是**另一条分支**：

```go
if s.hostDesktop {
    skillConfigID, tenantSkills = hostSkillsForRun(...)      // ← 任务104 修的是这条
} else {
    skillConfigID, tenantSkills = skillsForRun(...)          // ← 本单要修的
}
```

`skillsForRun` → `effectiveTenantSkills`（`internal/application/service/tenant_skill_effective.go:82`）：

```go
if configs == nil || skills == nil || configID == "" || tenantID == 0 {
    return nil        // ← 标准构建死在这里
}
```

本机 `tenant_sandbox_configs` 是 **0 行**，所以 `configID == ""`，直接返回 nil —— 连后面第 104 行的 `builtinSkillRows` 都算不到。

**这和任务104 是同一个错误认知的两次表现**：把「内置指令型技能」和「装到镜像/磁盘上的技能」绑成了同一个前置条件。内置技能的正文是 `row.Instructions`（`go:embed` 解析好的），`TenantSkillSource.LoadSkillInstructions` 直接吐出、不碰文件系统（见 `internal/agent/skills/tenant_source.go:156-174`；`LoadSkillFile` 对 `row.Builtin` 明确返回 not found）。

**注意**：`effectiveTenantSkills` 本次（104）零 diff，这个缺陷是既有的，不是 104 引入的。

## 2 改法

`effectiveTenantSkills` 把「没有 sandbox config」和「没有技能」分开：

```go
func effectiveTenantSkills(
	ctx context.Context,
	configs skillImageConfigReader,
	skills installedSkillLister,
	tenantID uint64,
	configID string,
) []*types.TenantSkillEntity {
	if tenantID == 0 {
		return nil
	}
	// 内置技能是 go:embed 指令包，正文在 row.Instructions，不依赖
	// sandbox config 存在，也不依赖技能镜像。没有 config 时只少了
	// 「装到该 config 上的技能」，内置的照样要提供。
	if configs == nil || skills == nil || configID == "" {
		return builtinOfficeSkillRows(ctx, tenantID, configID)
	}

	cfgEntity, err := configs.GetByID(ctx, tenantID, configID)
	if err != nil {
		logger.Warnf(ctx, "[skill] load sandbox config %s for skill injection failed: %v",
			configID, err)
		return builtinOfficeSkillRows(ctx, tenantID, configID)
	}
	if cfgEntity == nil || cfgEntity.Config == nil {
		return builtinOfficeSkillRows(ctx, tenantID, configID)
	}

	// Server-provided skills do not depend on the skill image: they describe
	// tools that are in the base template itself.
	builtin := builtinSkillRows(ctx, cfgEntity.Config, tenantID, configID)
	// ... 以下保持不变
}
```

### 为什么用 `builtinOfficeSkillRows` 而不是 `builtinSkillRows`

- `builtinOfficeSkillRows(ctx, tenantID, configID)` —— 三个参数，**不吃 cfg**，返回六个指令型技能（公文/周报/汇报/PPT/邮件/marketing-image）
- `builtinSkillRows(ctx, cfg, tenantID, configID)` —— 吃 cfg，还会在 `cfg.DesktopEnabled` 时额外加 `agent-browser`

**`agent-browser` 教的是 Desktop 基础镜像里的 CLI**，没有 config 时无法判断有没有它，所以不加——这和任务104 的处理保持一致。

### 三处早退都要改

`GetByID` 失败、`cfgEntity == nil` 两处也必须返回内置行而非 nil，否则「有 config 但读不到」时又会退化成零技能。

## 3 验收

| # | 验收条 | 怎么验 |
|:-- |:--- |:--- |
| ① | **标准构建**下 `read_file(skill://marketing-image/SKILL.md)` 返回正文 | `go build -tags sqlite_fts5 ./cmd/server` → 起服务 → 真实 agent 回合，看日志 `success=true` 且 output 含正文 |
| ② | 标准构建下 `Skills manager initialized with 6 skills` | 日志关键字 |
| ③ | 六个内置技能逐个可读 | marketing-image + 五个办公技能各读一次 |
| ④ | **负对照：不存在仍报错** | `skill://no-such-skill/SKILL.md` → `not available to this agent` |
| ⑤ | **负对照：`agent-browser` 不能被带出来** | 六个技能里**不含** `agent-browser`；`skill://agent-browser/SKILL.md` → not available |
| ⑥ | **回归：Lite 构建不受影响** | `-tags "sqlite_fts5 desktop"` 下仍然 `6 skills` + `read_file success=true`（任务104 的成果不能丢） |
| ⑦ | **回归：有 sandbox config 的 remote 路径行为不变** | 造一条 `tenant_sandbox_configs`，确认 `effectiveTenantSkills` 走原逻辑（`SkillImageActive` 分支、装在该 config 的技能可见）；验完删掉 |
| ⑧ | `SkillsSelectionMode=none` 时仍然零技能 | 负对照：技能开关关掉后不应因本改动而出现技能 |

## 4 已知的坑

| 坑 | 说明 |
|:---|:--- |
| 两个构建都要跑 | 只测一个会漏。Lite 是 `-tags "sqlite_fts5 desktop"`，标准是 `-tags sqlite_fts5` |
| 日志判断比接口判断可靠 | 标准构建下 `[skill]` 前缀的日志才会出现；改前一条都没有，改后应能看到读取动作 |
| `configID` 为空时传给 `builtinOfficeSkillRows` | 它是 `(ctx, tenantID, configID)`，`configID` 只用于填 row 的 `SandboxConfigID` 字段，空字符串可接受（`hostSkillsForRun` 里传的是 `sandbox.HostSkillTargetID`，这里传空或传 `""` 都行，**不要传 `HostSkillTargetID`**——那是 host 后端的语义，标准构建下用它会让 row 归属混乱） |
| 别顺手改 `offerSkills` | 内置行进 `TenantSkills` 后 `len(...) > 0` 自然满足 |
| 服务要重启 | 系统设置走内存缓存 |

## 5 做完汇报什么

1. 八条验收逐条结果
2. **两个构建**的日志片段：`Skills manager initialized with N skills` + `read_file success=true, output=N chars`
3. ⑤的负对照：证明 `agent-browser` 不在列表里
4. `check-trace.py` 退出码
5. 提交信息带「任务108」

## 6 与前面任务的关系

- **104**：修的是 `hostSkillsForRun`（desktop/Lite 分支），已验收
- **108**（本单）：修的是 `effectiveTenantSkills`（标准构建分支），是 104 的**同源补漏**
- 修完两个分支都通，A68 的「技能可用」才算真正完整

**这单不阻塞 A68 出图主链路**（出图 tool / 画布 / 图生图都不依赖 Skill 加载），但影响「按品牌规范出图」那套流程在标准部署下是否生效。
