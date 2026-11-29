package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// effectiveFixture is one sandbox config whose image is usable, carrying one
// skill of every lifecycle state.
type effectiveFixture struct {
	configs *installConfigRepo
	skills  *installSkillRepo
}

// usableSkillImageConfig is a config whose stored snapshot is the image its
// sessions boot, which is the precondition for offering any installed skill.
func usableSkillImageConfig(id string, tenantID uint64) *types.TenantSandboxConfigEntity {
	fingerprint := sandbox.SkillImageFingerprint("e2b", "key-1", "https://e2b.example")
	return &types.TenantSandboxConfigEntity{
		ID:          id,
		TenantID:    tenantID,
		SandboxType: string(sandbox.SandboxTypeE2B),
		Config: &types.TenantSandboxConfig{
			SandboxType: string(sandbox.SandboxTypeE2B),
			E2B: &types.E2BSandboxConfig{
				APIURL: "https://e2b.example", APIKey: "key-1", TemplateID: "base-template",
			},
			SkillImage: &types.SkillImageConfig{
				SnapshotID: "snap-3", Generation: 3,
				BaseTemplateID: "base-template", OwnerFingerprint: fingerprint,
			},
		},
	}
}

func newEffectiveFixture(t *testing.T) *effectiveFixture {
	t.Helper()
	fx := &effectiveFixture{
		configs: &installConfigRepo{entity: usableSkillImageConfig("cfg-1", 7)},
		skills:  newInstallSkillRepo(),
	}
	rows := []*types.TenantSkillEntity{
		{ID: "sk-1", Name: "ready-enabled", Status: types.SkillStatusReady, Enabled: true},
		{ID: "sk-2", Name: "ready-disabled", Status: types.SkillStatusReady, Enabled: false},
		{ID: "sk-3", Name: "installing", Status: types.SkillStatusInstalling, Enabled: true},
		{ID: "sk-4", Name: "failed", Status: types.SkillStatusFailed, Enabled: true},
		{ID: "sk-5", Name: "removing", Status: types.SkillStatusRemoving, Enabled: true},
		{ID: "sk-6", Name: "second-ready", Status: types.SkillStatusReady, Enabled: true},
	}
	for _, row := range rows {
		row.TenantID = 7
		row.SandboxConfigID = "cfg-1"
		require.NoError(t, fx.skills.CreateSkill(context.Background(), row))
	}
	return fx
}

func (fx *effectiveFixture) derive(ctx context.Context) []*types.TenantSkillEntity {
	return effectiveTenantSkills(ctx, fx.configs, fx.skills, nil, 7, "cfg-1")
}

func skillNames(rows []*types.TenantSkillEntity) []string {
	names := make([]string, 0, len(rows))
	for _, row := range rows {
		names = append(names, row.Name)
	}
	return names
}

func TestEffectiveTenantSkillsKeepsOnlyReadyAndEnabledSkills(t *testing.T) {
	fx := newEffectiveFixture(t)

	got := fx.derive(context.Background())

	expected := append([]string{"ready-enabled", "second-ready"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(got))
}

func TestListUsableSkillsMatchesTheEffectiveSet(t *testing.T) {
	fx := newEffectiveFixture(t)
	svc := &TenantSkillService{configs: fx.configs, skills: fx.skills}

	got := svc.ListUsableSkills(context.Background(), 7, "cfg-1")

	expected := append([]string{"ready-enabled", "second-ready"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(got))
}

// The image is what carries the skills. When the live credentials cannot
// resolve the stored snapshot, sessions boot the base template, which has none
// of them - so announcing any would burn turns on calls that cannot work.
func TestEffectiveTenantSkillsInjectsNothingWhenTheFingerprintDisagrees(t *testing.T) {
	fx := newEffectiveFixture(t)
	fx.configs.entity.Config.E2B.APIKey = "rotated-key"

	require.ElementsMatch(t, officeSkillNames(), skillRowNames(fx.derive(context.Background())))
}

func TestEffectiveTenantSkillsInjectsNothingWhenTheBackendCannotSnapshot(t *testing.T) {
	fx := newEffectiveFixture(t)
	fx.configs.entity.SandboxType = "disabled"
	fx.configs.entity.Config.SandboxType = "disabled"

	require.ElementsMatch(t, officeSkillNames(), skillRowNames(fx.derive(context.Background())))
}

func TestEffectiveTenantSkillsInjectsReadySkillsOnDocker(t *testing.T) {
	fx := newEffectiveFixture(t)
	host := "unix:///var/run/docker.sock"
	fx.configs.entity.SandboxType = "docker"
	fx.configs.entity.Config.SandboxType = "docker"
	fx.configs.entity.Config.E2B = nil
	fx.configs.entity.Config.Docker = &types.DockerSandboxConfig{Image: "weknora/sandbox:base", Host: host}
	fx.configs.entity.Config.SkillImage = &types.SkillImageConfig{
		SnapshotID:       "weknora-skill/weknora-sk-cfg1-g1",
		Generation:       1,
		OwnerFingerprint: sandbox.SkillImageFingerprint("docker", "", host),
	}

	expected := append([]string{"ready-enabled", "second-ready"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(fx.derive(context.Background())))
}

func TestEffectiveTenantSkillsInjectsNothingWithoutAnImage(t *testing.T) {
	fx := newEffectiveFixture(t)
	fx.configs.entity.Config.SkillImage = nil

	// 没有技能镜像时，已安装技能不能被宣告（文件不在镜像里）；
	// 办公写作技能是纯指令包，不依赖镜像，仍然可用。
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(fx.derive(context.Background())))
}

func TestEffectiveTenantSkillsOffersBuiltinsWithoutASelectedConfig(t *testing.T) {
	fx := newEffectiveFixture(t)

	// 任务108：configID 为空（标准构建下 tenant_sandbox_configs 可整表为空）
	// 不等于没有技能——内置指令包照样要提供，只是没有装在 config 上的技能。
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(effectiveTenantSkills(
		context.Background(), fx.configs, fx.skills, nil, 7, "")))
	// config 不存在或属于别的 workspace：装在该 config 上的技能不可见，
	// 内置技能仍按该 workspace 自己的行提供（无跨库泄漏——行是现生成的）。
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(effectiveTenantSkills(
		context.Background(), fx.configs, fx.skills, nil, 7, "cfg-other")),
		"a config that does not exist for this workspace has no installed skills")
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(effectiveTenantSkills(
		context.Background(), fx.configs, fx.skills, nil, 9, "cfg-1")),
		"another workspace must not see these installed skills")

	rows := effectiveTenantSkills(context.Background(), fx.configs, fx.skills, nil, 9, "cfg-1")
	for _, row := range rows {
		require.Equal(t, uint64(9), row.TenantID, "builtin rows must belong to the caller's workspace")
	}
	require.NotContains(t, skillRowNames(rows), "agent-browser")
}

func TestEffectiveTenantSkillsWithoutATenantOffersNothing(t *testing.T) {
	fx := newEffectiveFixture(t)

	// tenant 0：连工作区都没有，无从提供任何技能。
	require.Empty(t, effectiveTenantSkills(
		context.Background(), fx.configs, fx.skills, nil, 0, "cfg-1"))
	require.Empty(t, effectiveTenantSkills(
		context.Background(), fx.configs, fx.skills, nil, 0, ""))
}

// failingConfigRepo is the config read erroring the way the gorm repository
// does on a dead connection or a cancelled query.
//
// It hands back the entity as well as the error on purpose: a scan that fails
// part way leaves the destination struct populated, so the error - not the
// emptiness of the result - has to be what stops the derivation.
type failingConfigRepo struct {
	entity *types.TenantSandboxConfigEntity
	err    error
}

func (r failingConfigRepo) GetByID(
	context.Context, uint64, string,
) (*types.TenantSandboxConfigEntity, error) {
	return r.entity, r.err
}

// Without the config we cannot tell whether the image sessions boot carries
// the installed skills, so the derivation must stop there rather than list
// rows and offer them. The built-in instruction packs do not come from the
// image, so they survive (任务108).
func TestEffectiveTenantSkillsInjectsNothingWhenTheConfigLookupFails(t *testing.T) {
	fx := newEffectiveFixture(t)

	failing := failingConfigRepo{
		entity: usableSkillImageConfig("cfg-1", 7),
		err:    errors.New("connection refused"),
	}

	require.ElementsMatch(t, officeSkillNames(), skillRowNames(effectiveTenantSkills(
		context.Background(), failing, fx.skills, nil, 7, "cfg-1")))
	require.Zero(t, fx.skills.listCalls,
		"a config we could not read says nothing about which skills are usable")
}

// The other half of the same rule, one step later: the config read succeeded
// and listing the rows is what failed. Installed rows stay hidden; the office
// writing packs do not come from the image, so they survive.
func TestEffectiveTenantSkillsInjectsNothingWhenTheSkillListingFails(t *testing.T) {
	fx := newEffectiveFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ElementsMatch(t, officeSkillNames(), skillRowNames(fx.derive(ctx)))
	require.Equal(t, 1, fx.skills.listCalls)
}

// multiConfigRepo answers for several sandbox configs at once, which the
// install fake - built around the single config an install runs against -
// cannot do.
type multiConfigRepo struct {
	entities map[string]*types.TenantSandboxConfigEntity
}

func (r *multiConfigRepo) GetByID(
	_ context.Context, tenantID uint64, id string,
) (*types.TenantSandboxConfigEntity, error) {
	entity, ok := r.entities[id]
	if !ok || entity.TenantID != tenantID {
		return nil, nil
	}
	return entity, nil
}

// twoConfigFixture holds two usable configs with one ready skill each, so a
// test can tell which of them the derivation actually used.
func twoConfigFixture(t *testing.T) (*multiConfigRepo, *installSkillRepo) {
	t.Helper()
	configs := &multiConfigRepo{entities: map[string]*types.TenantSandboxConfigEntity{
		"cfg-a": usableSkillImageConfig("cfg-a", 7),
		"cfg-b": usableSkillImageConfig("cfg-b", 7),
	}}
	skills := newInstallSkillRepo()
	for configID, name := range map[string]string{"cfg-a": "skill-of-a", "cfg-b": "skill-of-b"} {
		require.NoError(t, skills.CreateSkill(context.Background(), &types.TenantSkillEntity{
			ID: "sk-" + configID, Name: name, TenantID: 7, SandboxConfigID: configID,
			Status: types.SkillStatusReady, Enabled: true,
		}))
	}
	return configs, skills
}

// A session's sandbox is long-lived and boots the config it was pinned to. If
// the derivation followed the agent's current choice instead, re-pointing an
// agent mid-conversation would announce skills the running image does not
// carry - the exact hole this derivation exists to close.
func TestSkillsForRunPrefersThePinnedConfigOverTheAgents(t *testing.T) {
	pinner := NewSessionSandboxPinner(newPinTestDB(t))
	ctx := context.Background()
	_, err := pinner.Pin(ctx, "s-1", SandboxPin{ConfigID: "cfg-a"})
	require.NoError(t, err)
	configs, skills := twoConfigFixture(t)

	configID, rows := skillsForRun(ctx, pinner, configs, skills, nil, 7, "s-1", "cfg-b")

	require.Equal(t, "cfg-a", configID)
	expected := append([]string{"skill-of-a"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(rows))
}

// Without a pin the session has no sandbox yet, so its first one will boot the
// agent's config.
func TestSkillsForRunFallsBackToTheAgentConfigWhenUnpinned(t *testing.T) {
	pinner := NewSessionSandboxPinner(newPinTestDB(t))
	configs, skills := twoConfigFixture(t)

	configID, rows := skillsForRun(
		context.Background(), pinner, configs, skills, nil, 7, "s-1", "cfg-b")

	require.Equal(t, "cfg-b", configID)
	expected := append([]string{"skill-of-b"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(rows))
}

// When the pin cannot be read we do not know which image boots, and guessing
// the agent's config is exactly the wrong guess for a re-pointed agent. Offer
// nothing.
func TestSkillsForRunOffersNothingWhenThePinCannotBeRead(t *testing.T) {
	db := newPinTestDB(t)
	pinner := NewSessionSandboxPinner(db)
	require.NoError(t, db.Migrator().DropTable(&types.Session{}))
	configs, skills := twoConfigFixture(t)

	configID, rows := skillsForRun(
		context.Background(), pinner, configs, skills, nil, 7, "s-1", "cfg-b")

	require.Empty(t, configID)
	require.Empty(t, rows)
	require.Zero(t, skills.listCalls)
}

// 缺依赖（configs/skills 任一为 nil）时已安装技能无从谈起；内置指令包
// 不吃这两个依赖，照样提供（任务108）。
func TestEffectiveTenantSkillsToleratesMissingDependencies(t *testing.T) {
	fx := newEffectiveFixture(t)

	require.ElementsMatch(t, officeSkillNames(), skillRowNames(
		effectiveTenantSkills(context.Background(), nil, fx.skills, nil, 7, "cfg-1")))
	require.ElementsMatch(t, officeSkillNames(), skillRowNames(
		effectiveTenantSkills(context.Background(), fx.configs, nil, nil, 7, "cfg-1")))
}

type listerFunc func(context.Context, uint64, string) ([]*types.TenantSkillEntity, error)

func (f listerFunc) ListSkillsByConfig(
	ctx context.Context, tenantID uint64, configID string,
) ([]*types.TenantSkillEntity, error) {
	return f(ctx, tenantID, configID)
}

type installedTree struct {
	HostSkillTree
	installed map[string]bool
}

func (t installedTree) Installed(name string) bool { return t.installed[name] }

func hostSkillRows() []*types.TenantSkillEntity {
	return []*types.TenantSkillEntity{
		{ID: "a", TenantID: 7, SandboxConfigID: "host", Name: "pdf", Enabled: true, Status: types.SkillStatusReady},
		{ID: "b", TenantID: 7, SandboxConfigID: "host", Name: "docx", Enabled: true, Status: types.SkillStatusReady},
		{ID: "c", TenantID: 7, SandboxConfigID: "host", Name: "xlsx", Enabled: false, Status: types.SkillStatusReady},
	}
}

func hostSkillLister(t *testing.T, rows []*types.TenantSkillEntity) installedSkillLister {
	t.Helper()
	return listerFunc(func(_ context.Context, tenantID uint64, configID string) ([]*types.TenantSkillEntity, error) {
		require.Equal(t, uint64(7), tenantID)
		require.Equal(t, sandbox.HostSkillTargetID, configID)
		return rows, nil
	})
}

func TestHostSkillsForRunNeedsFilesOnDisk(t *testing.T) {
	configID, got := hostSkillsForRun(context.Background(), hostSkillLister(t, hostSkillRows()),
		installedTree{installed: map[string]bool{"pdf": true, "xlsx": true}}, nil, 7)
	require.Equal(t, sandbox.HostSkillTargetID, configID)

	// Only pdf is enabled, ready, and actually on disk; the builtin office
	// packs come along because they do not need the disk at all.
	expected := append([]string{"pdf"}, officeSkillNames()...)
	require.ElementsMatch(t, expected, skillNames(got))
}

// 负对照：tree == nil（本机没有 ~/.weknora）时，DB 里 enabled+ready 但磁盘没有
// 文件的安装行仍然不可见；内置技能则不受影响。
func TestHostSkillsForRunOffersBuiltinsWithoutAnySkillsRoot(t *testing.T) {
	configID, got := hostSkillsForRun(context.Background(), hostSkillLister(t, hostSkillRows()), nil, nil, 7)

	require.Equal(t, sandbox.HostSkillTargetID, configID)
	require.ElementsMatch(t, officeSkillNames(), skillNames(got))
	require.NotContains(t, skillNames(got), "pdf", "an installed skill without files must stay hidden")
	require.NotContains(t, skillNames(got), "docx")
	require.NotContains(t, skillNames(got), "agent-browser", "the Desktop CLI is not part of the host backend")
	for _, row := range got {
		require.True(t, row.Builtin)
		require.NotEmpty(t, row.Instructions)
		require.Equal(t, sandbox.HostSkillTargetID, row.SandboxConfigID)
		require.Equal(t, uint64(7), row.TenantID)
	}
}

func TestHostSkillsForRunOffersBuiltinsWhenTheListingFails(t *testing.T) {
	lister := listerFunc(func(context.Context, uint64, string) ([]*types.TenantSkillEntity, error) {
		return nil, errors.New("db is down")
	})

	_, got := hostSkillsForRun(context.Background(), lister,
		installedTree{installed: map[string]bool{"pdf": true}}, nil, 7)

	require.ElementsMatch(t, officeSkillNames(), skillNames(got))
}

func TestHostSkillsForRunLetsAnInstalledSkillReplaceTheBuiltin(t *testing.T) {
	rows := []*types.TenantSkillEntity{
		{ID: "own", TenantID: 7, SandboxConfigID: "host", Name: "office-weekly",
			Enabled: true, Status: types.SkillStatusReady, Instructions: "my own weekly"},
	}
	_, got := hostSkillsForRun(context.Background(), hostSkillLister(t, rows),
		installedTree{installed: map[string]bool{"office-weekly": true}}, nil, 7)

	count := 0
	for _, row := range got {
		if row.Name == "office-weekly" {
			count++
			require.False(t, row.Builtin, "the administrator's own skill must win")
			require.Equal(t, "my own weekly", row.Instructions)
		}
	}
	require.Equal(t, 1, count)
	require.Len(t, got, len(officeSkillNames()))
}

func TestHostSkillsForRunWithoutATenantOffersNothing(t *testing.T) {
	_, got := hostSkillsForRun(context.Background(), hostSkillLister(t, hostSkillRows()),
		installedTree{installed: map[string]bool{"pdf": true}}, nil, 0)
	require.Empty(t, got)
}

func desktopFixture(t *testing.T) *effectiveFixture {
	t.Helper()
	fx := newEffectiveFixture(t)
	fx.configs.entity.Config.DesktopEnabled = true
	return fx
}

func TestEffectiveTenantSkillsAddsTheBuiltinBrowserSkillOnDesktopConfigs(t *testing.T) {
	got := desktopFixture(t).derive(context.Background())

	expected := append([]string{"ready-enabled", "second-ready"}, officeSkillNames()...)
	expected = append(expected, "agent-browser")
	require.ElementsMatch(t, expected, skillNames(got))
	builtin := got[len(got)-1]
	require.Equal(t, "agent-browser", builtin.Name)
	require.True(t, builtin.Builtin)
	require.Equal(t, uint64(7), builtin.TenantID)
	require.Equal(t, "cfg-1", builtin.SandboxConfigID)
	require.Contains(t, builtin.Instructions, "agent-browser open")
}

func TestEffectiveTenantSkillsOmitsTheBuiltinBrowserSkillWithoutADesktop(t *testing.T) {
	got := newEffectiveFixture(t).derive(context.Background())

	require.NotContains(t, skillNames(got), "agent-browser")
	// 办公写作技能不依赖 Desktop：非桌面配置也应该拿到（与已安装技能共存）。
	require.Subset(t, skillNames(got), officeSkillNames())
}

func TestEffectiveTenantSkillsOffersTheBuiltinWithoutASkillImage(t *testing.T) {
	fx := desktopFixture(t)
	fx.configs.entity.Config.SkillImage = nil

	expected := append(officeSkillNames(), "agent-browser")
	require.ElementsMatch(t, expected, skillNames(fx.derive(context.Background())))
}

func TestEffectiveTenantSkillsKeepsTheBuiltinWhenTheListingFails(t *testing.T) {
	fx := desktopFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	expected := append(officeSkillNames(), "agent-browser")
	require.ElementsMatch(t, expected, skillNames(fx.derive(ctx)))
}

func TestEffectiveTenantSkillsLetsAnInstalledSkillReplaceTheBuiltin(t *testing.T) {
	fx := desktopFixture(t)
	require.NoError(t, fx.skills.CreateSkill(context.Background(), &types.TenantSkillEntity{
		ID: "sk-own", Name: "agent-browser", TenantID: 7, SandboxConfigID: "cfg-1",
		Status: types.SkillStatusReady, Enabled: true,
	}))

	got := fx.derive(context.Background())

	count := 0
	for _, row := range got {
		if row.Name == "agent-browser" {
			count++
			require.False(t, row.Builtin, "the administrator's own skill must win")
		}
	}
	require.Equal(t, 1, count)
}

func TestListUsableSkillsIncludesTheBuiltinBrowserSkill(t *testing.T) {
	fx := desktopFixture(t)
	svc := &TenantSkillService{configs: fx.configs, skills: fx.skills}

	require.Contains(t, skillNames(svc.ListUsableSkills(context.Background(), 7, "cfg-1")), "agent-browser")
}

func TestListUsableSkillsOnHostUsesDiskNotSnapshot(t *testing.T) {
	repo := newInstallSkillRepo()
	for _, row := range []*types.TenantSkillEntity{
		{ID: "a", TenantID: 7, SandboxConfigID: "host", Name: "pdf", Enabled: true, Status: types.SkillStatusReady},
		{ID: "b", TenantID: 7, SandboxConfigID: "host", Name: "docx", Enabled: true, Status: types.SkillStatusReady},
		{ID: "c", TenantID: 7, SandboxConfigID: "host", Name: "xlsx", Enabled: false, Status: types.SkillStatusReady},
	} {
		require.NoError(t, repo.CreateSkill(context.Background(), row))
	}
	desktop := &TenantSkillService{
		skills: repo,
		host: HostSandboxManager{
			Desktop:   true,
			SkillTree: installedTree{installed: map[string]bool{"pdf": true, "xlsx": true}},
		},
	}
	got := desktop.ListUsableSkills(context.Background(), 7, sandbox.HostSkillTargetID)
	require.ElementsMatch(t, append([]string{"pdf"}, officeSkillNames()...), skillNames(got))
	// docx is enabled+ready in the DB but has no files on disk: it must not
	// be offered, while the builtins beside it are.
	require.NotContains(t, skillNames(got), "docx")

	// 非 desktop（标准构建）：没有 host 技能树，装在本机的三行都不可见；
	// 内置指令包不依赖技能树，照常提供（任务108）。
	web := &TenantSkillService{skills: repo}
	webGot := web.ListUsableSkills(context.Background(), 7, sandbox.HostSkillTargetID)
	require.ElementsMatch(t, officeSkillNames(), skillNames(webGot))
	require.NotContains(t, skillNames(webGot), "pdf", "an installed row must stay invisible without the host tree")
	require.NotContains(t, skillNames(webGot), "docx")
	require.NotContains(t, skillNames(webGot), "xlsx")

	// 名义 config（desktop 下也走 effectiveTenantSkills）：configs 未接入，
	// 只提供内置包，DB 里的已安装行仍不可见。
	require.ElementsMatch(t, officeSkillNames(),
		skillNames(desktop.ListUsableSkills(context.Background(), 7, "cfg-1")))
}
