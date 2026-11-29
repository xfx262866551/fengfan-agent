package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

// skillImageConfigReader reads the sandbox config an agent selected. Narrowed
// to the one method this derivation needs so a chat turn cannot reach the
// config write surface.
type skillImageConfigReader interface {
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.TenantSandboxConfigEntity, error)
}

// installedSkillLister lists the skills installed onto one sandbox config.
type installedSkillLister interface {
	ListSkillsByConfig(ctx context.Context, tenantID uint64, configID string) ([]*types.TenantSkillEntity, error)
}

// skillsForRun returns the sandbox config this run's sandbox boots and the
// installed skills that config offers.
//
// The config is not simply the agent's. A session's remote sandbox is
// long-lived and stays on the config it was pinned to, so an agent re-pointed
// mid-conversation still runs on the pinned image; deriving skills from the
// agent's current choice would announce skills the running image does not
// carry, which is exactly the failure this derivation exists to prevent.
//
// A pin we cannot read leaves us unable to say which image boots, and the
// agent's config is precisely the wrong guess in the case that matters, so
// that path offers nothing.
func skillsForRun(
	ctx context.Context,
	pinner *SessionSandboxPinner,
	configs skillImageConfigReader,
	skills installedSkillLister,
	personal PersonalSkillLister,
	tenantID uint64,
	sessionID string,
	agentConfigID string,
) (string, []*types.TenantSkillEntity) {
	configID := agentConfigID
	pinned, err := sandboxConfigForExistingSandbox(ctx, pinner, sessionID)
	if err != nil {
		logger.Warnf(ctx, "[skill] read the pinned sandbox config of session %s failed: %v",
			sessionID, err)
		return "", nil
	}
	if !pinned.IsZero() {
		configID = pinned.ConfigID
		// A config is read in the workspace that owns it, which for a shared
		// agent is the lending one. tenantID is that same workspace on every
		// path today (the chat turn runs there); taking it from the pin is
		// what keeps the two from drifting apart again.
		tenantID = pinned.TenantOr(tenantID)
	}
	return configID, effectiveTenantSkills(ctx, configs, skills, personal, tenantID, configID)
}

// effectiveTenantSkills returns the installed skills this run can actually
// invoke, which is the only set worth telling a model about.
//
// Two conditions have to hold for an INSTALLED skill, and both are about the
// same thing - whether the files exist where the call would look for them:
//
//   - The stored snapshot must be the image sessions boot. When the backend
//     cannot snapshot, or the credentials no longer resolve the recorded
//     snapshot, sessions boot the BASE template, which carries none of these
//     skills. Announcing them then costs the model several turns on calls that
//     can only fail, so ZERO installed skills are returned - not a degraded
//     subset.
//   - The row must be enabled and the image must serve a version of it: the
//     row itself when ready, or the version kept while a newer install is in
//     flight or has failed (see TenantSkillEntity.ServedView). Anything else is
//     either not in the image yet, not in it any more, or deliberately hidden
//     by an administrator.
//
// The built-in office instruction packs are a different class: their body is
// the row's Instructions column (go:embed), served by
// TenantSkillSource.LoadSkillInstructions without touching the filesystem. They
// depend on neither a sandbox config nor a skill image, so every failure below
// - a missing config reader, an unreadable config, a config-less agent - still
// offers them (任务108: the standard build has no sandbox config rows at all,
// and gating the built-ins behind one left it with no skills whatsoever). What
// every failure path still refuses is agent-browser: it teaches a CLI that
// lives in the Desktop base image, which requires reading the config to know.
func effectiveTenantSkills(
	ctx context.Context,
	configs skillImageConfigReader,
	skills installedSkillLister,
	personal PersonalSkillLister,
	tenantID uint64,
	configID string,
) []*types.TenantSkillEntity {
	if tenantID == 0 {
		return nil
	}
	// 内置技能是 go:embed 指令包，正文在 row.Instructions，不依赖 sandbox
	// config 存在，也不依赖技能镜像。没有 config 时只少了「装到该 config 上的
	// 技能」，内置的照样要提供（任务108：标准构建下 tenant_sandbox_configs
	// 可以整表为空，configID 为空不等于没有技能）。
	if configs == nil || skills == nil || configID == "" {
		return mergePersonalSkills(
			builtinOfficeSkillRows(ctx, tenantID, configID),
			callerPersonalSkillRows(ctx, personal),
		)
	}

	cfgEntity, err := configs.GetByID(ctx, tenantID, configID)
	if err != nil {
		logger.Warnf(ctx, "[skill] load sandbox config %s for skill injection failed: %v",
			configID, err)
		return mergePersonalSkills(
			builtinOfficeSkillRows(ctx, tenantID, configID),
			callerPersonalSkillRows(ctx, personal),
		)
	}
	if cfgEntity == nil || cfgEntity.Config == nil {
		return mergePersonalSkills(
			builtinOfficeSkillRows(ctx, tenantID, configID),
			callerPersonalSkillRows(ctx, personal),
		)
	}
	// Server-provided skills do not depend on the skill image: they describe
	// tools that are in the base template itself.
	builtin := builtinSkillRows(ctx, cfgEntity.Config, tenantID, configID)
	if !sandbox.SkillImageActive(cfgEntity.Config) {
		if image := cfgEntity.Config.SkillImage; image != nil && image.SnapshotID != "" {
			logger.Warnf(ctx,
				"[skill] sandbox config %s boots its base template rather than skill image %s; "+
					"no installed skills are offered to the agent",
				configID, image.SnapshotID)
		}
		return mergePersonalSkills(builtin, callerPersonalSkillRows(ctx, personal))
	}

	rows, err := skills.ListSkillsByConfig(ctx, tenantID, configID)
	if err != nil {
		logger.Warnf(ctx, "[skill] list skills of sandbox config %s failed: %v", configID, err)
		return mergePersonalSkills(builtin, callerPersonalSkillRows(ctx, personal))
	}
	usable := make([]*types.TenantSkillEntity, 0, len(rows)+len(builtin))
	for _, row := range rows {
		if row == nil || !row.Enabled {
			continue
		}
		if served := row.ServedView(); served != nil {
			usable = append(usable, served)
		}
	}
	return mergePersonalSkills(mergeBuiltinSkills(usable, builtin), callerPersonalSkillRows(ctx, personal))
}

// hostSkillsForRun is skillsForRun on Lite: skills installed on this machine,
// offered only while their files are actually on disk, plus the built-in
// instruction packs.
//
// The two classes have different requirements, which is why the tree is not a
// precondition for the whole function. An installed skill is only runnable if
// its files sit under the local tree, so a missing tree hides exactly those.
// The built-in skills (office writing, marketing-image) are go:embed
// instruction packs whose body is the row's Instructions column: nothing about
// them reads the filesystem (see TenantSkillSource.LoadSkillInstructions), so
// they are offered even when this machine has no skills root at all. Gating
// them behind the tree was what left a fresh Lite install with no skills
// whatsoever.
//
// agent-browser is not included: it teaches a CLI that lives in the Desktop
// base image, which the host backend does not necessarily carry.
func hostSkillsForRun(
	ctx context.Context, skills installedSkillLister, tree HostSkillTree,
	personal PersonalSkillLister, tenantID uint64,
) (string, []*types.TenantSkillEntity) {
	if tenantID == 0 {
		return sandbox.HostSkillTargetID, nil
	}
	builtin := builtinOfficeSkillRows(ctx, tenantID, sandbox.HostSkillTargetID)
	personalRows := callerPersonalSkillRows(ctx, personal)
	if skills == nil || tree == nil {
		return sandbox.HostSkillTargetID, mergePersonalSkills(builtin, personalRows)
	}
	rows, err := skills.ListSkillsByConfig(ctx, tenantID, sandbox.HostSkillTargetID)
	if err != nil {
		logger.Warnf(ctx, "[skill] list local skills failed: %v", err)
		return sandbox.HostSkillTargetID, mergePersonalSkills(builtin, personalRows)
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
	return sandbox.HostSkillTargetID,
		mergePersonalSkills(mergeBuiltinSkills(usable, builtin), personalRows)
}
