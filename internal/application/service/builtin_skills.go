package service

import (
	"context"
	"embed"
	"strings"

	"github.com/Tencent/WeKnora/internal/agent/skills"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

// agentBrowserSkillMD teaches the model the agent-browser CLI that the desktop
// base image ships. It is a skill row synthesized per run rather than an
// installed one: the CLI and its wrapper live in the image's system paths
// (never in the tenant-writable skills tree), so there is nothing to install
// and no per-workspace step to forget.
//
//go:embed builtin_skills/agent-browser/SKILL.md
var agentBrowserSkillMD string

// officeSkillSources 是阶段2「办公写作技能组」+ 阶段2a「营销出图」：
// 纯指令型技能包，不依赖沙箱镜像或脚本，因此对**所有** sandbox config 提供，
// 而不只是 Desktop。每份 SKILL.md 是唯一事实来源；安装同名技能即可覆盖
// 内置版本（见 mergeBuiltinSkills）。
var officeSkillSources = []string{
	"builtin_skills/office-gongwen/SKILL.md",
	"builtin_skills/office-weekly/SKILL.md",
	"builtin_skills/office-report/SKILL.md",
	"builtin_skills/office-ppt/SKILL.md",
	"builtin_skills/office-email/SKILL.md",
	// 营销出图（阶段2a 任务76/A68②③⑤）：问尺寸用 ask_user、品牌规范自己查、
	// 改图走 generate_marketing_image 的图生图（reference_image="last"）。
	"builtin_skills/marketing-image/SKILL.md",
	// ERP 产供销与财务分析（任务134/135）：金蝶/用友 MCP 实时查询 + erp_center 中台问数
	// （Canvas 透视表/CSV）+ A24 敏感列屏蔽 + 采购申请草稿 ask_user 确认。
	"builtin_skills/erp-analysis/SKILL.md",
	// 阶段5 任务153/A79 企业高频 8 个内置 Skill：法务、比对、纪要、HR、财务、
	// 营销、经营简报、复盘。全部纯指令包，不依赖沙箱镜像与脚本，因此对所有
	// sandbox config 可用；描述按 ≤45 词控制，避免目录注入膨胀输入 Token。
	"builtin_skills/legal-contract-review/SKILL.md",
	"builtin_skills/doc-diff-compare/SKILL.md",
	"builtin_skills/office-meeting-minutes/SKILL.md",
	"builtin_skills/hr-policy-advisor/SKILL.md",
	"builtin_skills/finance-expense-check/SKILL.md",
	"builtin_skills/marketing-copywriting/SKILL.md",
	"builtin_skills/biz-data-briefing/SKILL.md",
	"builtin_skills/project-postmortem/SKILL.md",
}

//go:embed builtin_skills/office-gongwen/SKILL.md
//go:embed builtin_skills/office-weekly/SKILL.md
//go:embed builtin_skills/office-report/SKILL.md
//go:embed builtin_skills/office-ppt/SKILL.md
//go:embed builtin_skills/office-email/SKILL.md
//go:embed builtin_skills/marketing-image/SKILL.md
//go:embed builtin_skills/erp-analysis/SKILL.md
//go:embed builtin_skills/legal-contract-review/SKILL.md
//go:embed builtin_skills/doc-diff-compare/SKILL.md
//go:embed builtin_skills/office-meeting-minutes/SKILL.md
//go:embed builtin_skills/hr-policy-advisor/SKILL.md
//go:embed builtin_skills/finance-expense-check/SKILL.md
//go:embed builtin_skills/marketing-copywriting/SKILL.md
//go:embed builtin_skills/biz-data-briefing/SKILL.md
//go:embed builtin_skills/project-postmortem/SKILL.md
var officeSkillFS embed.FS

// builtinSkillRows returns the skills the backend itself offers on a sandbox
// config. Two classes exist:
//
//   - office writing skills (all configs): pure instruction packs with no
//     files and no sandbox dependency, so every workspace gets them;
//   - agent-browser (desktop configs only): DesktopEnabled is the switch that
//     says the base template carries Chrome and the wrapper.
//
// The rows never reach the database. They are Ready and Enabled by
// construction, and Builtin tells the skill source not to look for a bundle.
func builtinSkillRows(
	ctx context.Context, cfg *types.TenantSandboxConfig, tenantID uint64, configID string,
) []*types.TenantSkillEntity {
	rows := builtinOfficeSkillRows(ctx, tenantID, configID)
	if cfg == nil || !cfg.DesktopEnabled {
		return rows
	}
	parsed, err := skills.ParseSkillFile(agentBrowserSkillMD)
	if err != nil || !sandbox.IsValidSkillName(parsed.Name) {
		logger.Warnf(ctx, "[skill] builtin agent-browser skill is unusable: %v", err)
		return rows
	}
	rows = append(rows, &types.TenantSkillEntity{
		ID:              "builtin:" + parsed.Name,
		TenantID:        tenantID,
		SandboxConfigID: configID,
		Name:            parsed.Name,
		Description:     parsed.Description,
		Instructions:    parsed.Instructions,
		Enabled:         true,
		Status:          types.SkillStatusReady,
		Builtin:         true,
	})
	return rows
}

// builtinOfficeSkillRows parses the embedded office writing skills into rows.
// A broken SKILL.md is skipped with a warning instead of failing the run:
// losing one writing skill must not take the whole skill list down.
func builtinOfficeSkillRows(
	ctx context.Context, tenantID uint64, configID string,
) []*types.TenantSkillEntity {
	rows := make([]*types.TenantSkillEntity, 0, len(officeSkillSources))
	seen := make(map[string]bool, len(officeSkillSources))
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		if err != nil {
			logger.Warnf(ctx, "[skill] read builtin office skill %s failed: %v", source, err)
			continue
		}
		parsed, err := skills.ParseSkillFile(string(raw))
		if err != nil || !sandbox.IsValidSkillName(parsed.Name) {
			logger.Warnf(ctx, "[skill] builtin office skill %s is unusable: %v", source, err)
			continue
		}
		if seen[parsed.Name] {
			logger.Warnf(ctx, "[skill] duplicate builtin office skill name %s in %s",
				parsed.Name, source)
			continue
		}
		seen[parsed.Name] = true
		rows = append(rows, &types.TenantSkillEntity{
			ID:              "builtin:" + parsed.Name,
			TenantID:        tenantID,
			SandboxConfigID: configID,
			Name:            parsed.Name,
			Description:     parsed.Description,
			Instructions:    parsed.Instructions,
			Enabled:         true,
			Status:          types.SkillStatusReady,
			Builtin:         true,
		})
	}
	return rows
}

// mergeBuiltinSkills appends builtin rows after the installed ones. An
// installed skill of the same name wins: an administrator who installed their
// own agent-browser skill meant to replace this one.
func mergeBuiltinSkills(installed, builtin []*types.TenantSkillEntity) []*types.TenantSkillEntity {
	merged := installed
	for _, b := range builtin {
		if b == nil {
			continue
		}
		taken := false
		for _, row := range installed {
			if row != nil && row.Name == b.Name {
				taken = true
				break
			}
		}
		if !taken {
			merged = append(merged, b)
		}
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

// BuiltinSkillNames 返回企业内置技能名集合（16 个：15 个纯指令办公/营销/ERP
// 技能 + desktop 专属 agent-browser）。
//
// 任务172/A67 用它做个人技能重名防护：员工若能建一个叫 office-gongwen 的
// 个人技能，模型侧就出现了两个同名技能，注入优先级即便正确也会让使用者分不清
// 自己调的是企业规范版还是个人改写版——那正是劫持企业技能的入口，因此在创建
// 入口就按 409 挡掉。
//
// 名字从 go:embed 的 SKILL.md frontmatter 现场解析，不硬编码副本：新增一个
// 内置技能时这道防护自动跟上，不会悄悄失效。
func BuiltinSkillNames(ctx context.Context) map[string]bool {
	names := make(map[string]bool, len(officeSkillSources)+1)
	for _, source := range officeSkillSources {
		raw, err := officeSkillFS.ReadFile(source)
		if err != nil {
			continue
		}
		parsed, err := skills.ParseSkillFile(string(raw))
		if err != nil {
			continue
		}
		if name := strings.TrimSpace(parsed.Name); name != "" {
			names[name] = true
		}
	}
	// agent-browser 只对 desktop config 提供，但名字占用是全局的：个人技能在
	// 任何 config 下都看得到，若占用这个名字，desktop 用户侧就会出现两个
	// agent-browser。因此一并计入。
	if parsed, err := skills.ParseSkillFile(agentBrowserSkillMD); err == nil {
		if name := strings.TrimSpace(parsed.Name); name != "" {
			names[name] = true
		}
	}
	return names
}
