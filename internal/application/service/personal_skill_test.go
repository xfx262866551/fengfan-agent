package service

import (
	"context"
	stderrors "errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务172/A67：个人技能的服务层行为。重点是**绝对个人隔离**与**防劫持企业技能**
// 两条红线，因此每个正对照都配一个负对照。

func newPersonalSkillTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.PersonalSkill{}))
	return db
}

// appErrHTTPCode unwraps the HTTP status a service error carries, so a test can
// assert on 409 vs 400 rather than on message text.
func appErrHTTPCode(err error) int {
	var appErr *werrors.AppError
	if stderrors.As(err, &appErr) {
		return appErr.HTTPCode
	}
	return 0
}

func personalSkillCtx(tenantID uint64, userID string) context.Context {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, tenantID)
	ctx = types.WithCaller(ctx, types.Caller{TenantID: tenantID, UserID: userID, Role: types.TenantRoleContributor})
	return context.WithValue(ctx, types.UserIDContextKey, userID)
}

func newPersonalSkillTestService(t *testing.T) (*PersonalSkillService, *gorm.DB) {
	t.Helper()
	db := newPersonalSkillTestDB(t)
	return NewPersonalSkillService(repository.NewPersonalSkillRepository(db)), db
}

// ---- 创建：默认值与校验 ----

func TestCreatePersonalSkillDefaultsToEnabledAndScoped(t *testing.T) {
	svc, db := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	row, err := svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "my-weekly-flow",
		Description:  "我的周报流程",
		Instructions: "先列本周三件事，再各写一段。",
	})
	require.NoError(t, err)
	assert.True(t, row.Enabled, "a new personal skill is enabled by default")
	assert.Equal(t, uint64(11), row.TenantID)
	assert.Equal(t, "user-a", row.UserID, "ownership comes from the context, never the body")
	assert.NotEmpty(t, row.ID)

	var stored types.PersonalSkill
	require.NoError(t, db.Where("id = ?", row.ID).First(&stored).Error)
	assert.Equal(t, "my-weekly-flow", stored.Name)
	assert.Equal(t, "先列本周三件事，再各写一段。", stored.Instructions)
}

func TestCreatePersonalSkillRejectsInvalidName(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	for _, name := range []string{
		"",                      // 空
		"My_Flow",               // 大写 + 下划线
		"my flow",               // 空格
		"-leading-hyphen",       // 前导连字符
		"trailing-hyphen-",      // 尾随连字符
		"double--hyphen",        // 连续连字符
		"../escape",             // 路径穿越
		strings.Repeat("a", 65), // 超长
	} {
		_, err := svc.CreateSkill(ctx, PersonalSkillWrite{
			Name:         name,
			Instructions: "正文",
		})
		assert.Error(t, err, "name %q must be rejected", name)
	}
}

func TestCreatePersonalSkillRejectsBadDescriptionAndInstructions(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	_, err := svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "ok-name",
		Description:  strings.Repeat("描", 1025),
		Instructions: "正文",
	})
	assert.Error(t, err, "description over 1024 characters must be rejected")

	_, err = svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "ok-name",
		Instructions: "   ",
	})
	assert.Error(t, err, "blank instructions must be rejected")

	_, err = svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "ok-name",
		Instructions: strings.Repeat("字", 65537),
	})
	assert.Error(t, err, "instructions over 65536 bytes must be rejected")
}

// 防劫持企业技能：与 16 个内置技能重名一律 409。
func TestCreatePersonalSkillRejectsBuiltinNameCollision(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	// 精确重名。
	_, err := svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "office-gongwen",
		Instructions: "我想覆盖企业公文技能",
	})
	require.Error(t, err)
	assert.Equal(t, 409, appErrHTTPCode(err),
		"colliding with a built-in skill is a conflict, not a validation error")

	// 大小写变体：kebab-case 规则本身就把大写名挡在 400，根本到不了重名判定。
	// 这比 409 更早也更准确——问题出在格式，不在名字占用。
	_, err = svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "Office-Gongwen",
		Instructions: "大小写变体",
	})
	assert.Equal(t, 400, appErrHTTPCode(err),
		"a case variant is rejected by the name format first, never reaching the collision check")

	// agent-browser 只在 desktop config 提供，但名字占用是全局的。
	_, err = svc.CreateSkill(ctx, PersonalSkillWrite{
		Name:         "agent-browser",
		Instructions: "占用 desktop 技能名",
	})
	assert.Error(t, err, "the desktop-only built-in name is reserved everywhere")
}

// 同一用户自己的重名是 409（唯一索引兜住并发）。
func TestCreatePersonalSkillRejectsOwnDuplicateName(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	_, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "dup", Instructions: "一"})
	require.NoError(t, err)
	_, err = svc.CreateSkill(ctx, PersonalSkillWrite{Name: "dup", Instructions: "二"})
	assert.Error(t, err, "the same person cannot hold two skills of one name")

	// 别人可以用同一个名字：个人技能的命名空间是按人隔离的。
	other := personalSkillCtx(11, "user-b")
	row, err := svc.CreateSkill(other, PersonalSkillWrite{Name: "dup", Instructions: "别人的"})
	require.NoError(t, err)
	assert.Equal(t, "user-b", row.UserID)
}

// 软删后名字可复用。
func TestCreatePersonalSkillNameReusableAfterDelete(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	first, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "reuse", Instructions: "一"})
	require.NoError(t, err)
	require.NoError(t, svc.DeleteSkill(ctx, first.ID))

	second, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "reuse", Instructions: "二"})
	require.NoError(t, err, "a soft-deleted name frees the unique index")
	assert.NotEqual(t, first.ID, second.ID)
}

// 单人 50 条上限。
func TestCreatePersonalSkillEnforcesPerUserCap(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	for i := 0; i < types.MaxPersonalSkillsPerUser; i++ {
		_, err := svc.CreateSkill(ctx, PersonalSkillWrite{
			Name:         "skill-" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
			Instructions: "正文",
		})
		require.NoError(t, err, "create #%d", i)
	}
	_, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "one-too-many", Instructions: "正文"})
	assert.Error(t, err, "the 51st skill must be refused")

	// 别人的额度不受影响。
	other, err := svc.CreateSkill(personalSkillCtx(11, "user-b"),
		PersonalSkillWrite{Name: "fresh", Instructions: "正文"})
	require.NoError(t, err)
	assert.Equal(t, "user-b", other.UserID)
}

// ---- 绝对个人隔离 ----

func TestPersonalSkillIsInvisibleToOtherUsers(t *testing.T) {
	svc, db := newPersonalSkillTestService(t)
	ctxA := personalSkillCtx(11, "user-a")
	ctxB := personalSkillCtx(11, "user-b")

	row, err := svc.CreateSkill(ctxA, PersonalSkillWrite{
		Name: "a-secret", Instructions: "只有 A 能看",
	})
	require.NoError(t, err)

	// 列表：B 一条也看不到。
	rows, err := svc.ListSkills(ctxB)
	require.NoError(t, err)
	assert.Empty(t, rows, "another member must not see A's personal skills")

	// 运行期注入面同样为空。
	enabled, err := svc.ListEnabledSkills(ctxB)
	require.NoError(t, err)
	assert.Empty(t, enabled)

	// 直调：404，且与"不存在"不可区分。
	_, err = svc.GetSkill(ctxB, row.ID)
	assert.ErrorIs(t, err, ErrPersonalSkillNotFound)
	_, err = svc.UpdateSkill(ctxB, row.ID, PersonalSkillWrite{Name: "hijack", Instructions: "x"})
	assert.ErrorIs(t, err, ErrPersonalSkillNotFound)
	err = svc.DeleteSkill(ctxB, row.ID)
	assert.ErrorIs(t, err, ErrPersonalSkillNotFound)

	var stored types.PersonalSkill
	require.NoError(t, db.Where("id = ?", row.ID).First(&stored).Error)
	assert.Equal(t, "a-secret", stored.Name, "B's attempts must not have touched the row")
}

// 部门管理员/公司管理员也不是例外：隔离按人，不按角色。
func TestPersonalSkillIsInvisibleToAdmins(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctxA := personalSkillCtx(11, "user-a")
	adminCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	adminCtx = types.WithCaller(adminCtx, types.Caller{
		TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin,
	})
	adminCtx = context.WithValue(adminCtx, types.UserIDContextKey, "dept-admin")

	row, err := svc.CreateSkill(ctxA, PersonalSkillWrite{Name: "a-secret", Instructions: "x"})
	require.NoError(t, err)

	rows, err := svc.ListSkills(adminCtx)
	require.NoError(t, err)
	assert.Empty(t, rows, "an admin sees only their own personal skills")
	_, err = svc.GetSkill(adminCtx, row.ID)
	assert.ErrorIs(t, err, ErrPersonalSkillNotFound)
}

// 合成 API-key 用户没有个人技能：背后没有"人"可拥有任何东西。
func TestPersonalSkillRejectsSyntheticUser(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "system-11")

	_, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "x", Instructions: "y"})
	assert.Error(t, err, "a synthetic API-key principal has no person to own a skill")
	rows, err := svc.ListSkills(ctx)
	assert.Error(t, err)
	assert.Empty(t, rows)
}

// ---- 启停与更新 ----

func TestPersonalSkillSetEnabledAndUpdate(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := personalSkillCtx(11, "user-a")

	row, err := svc.CreateSkill(ctx, PersonalSkillWrite{Name: "toggle", Instructions: "一"})
	require.NoError(t, err)

	off, err := svc.SetEnabled(ctx, row.ID, false)
	require.NoError(t, err)
	assert.False(t, off.Enabled)
	enabled, err := svc.ListEnabledSkills(ctx)
	require.NoError(t, err)
	assert.Empty(t, enabled, "a disabled skill leaves the run-time set")

	on, err := svc.SetEnabled(ctx, row.ID, true)
	require.NoError(t, err)
	assert.True(t, on.Enabled)

	updated, err := svc.UpdateSkill(ctx, row.ID, PersonalSkillWrite{
		Name: "renamed", Description: "新描述", Instructions: "新正文",
	})
	require.NoError(t, err)
	assert.Equal(t, "renamed", updated.Name)
	assert.Equal(t, "新正文", updated.Instructions)
}

// ---- 粘贴 SKILL.md 解析 ----

func TestParsePersonalSkillMarkdown(t *testing.T) {
	svc, _ := newPersonalSkillTestService(t)
	ctx := context.Background()

	parsed, err := svc.ParseSkillMarkdown(ctx, "---\nname: pasted-flow\ndescription: 粘贴进来的技能\n---\n\n第一步做什么。\n第二步做什么。\n")
	require.NoError(t, err)
	assert.Equal(t, "pasted-flow", parsed.Name)
	assert.Equal(t, "粘贴进来的技能", parsed.Description)
	assert.Contains(t, parsed.Instructions, "第一步做什么")

	// 没有 frontmatter 时退化为「整段当正文」，名字仍由用户补。
	parsed, err = svc.ParseSkillMarkdown(ctx, "只是一段普通指令，没有 frontmatter。")
	require.NoError(t, err)
	assert.Empty(t, parsed.Name)
	assert.Contains(t, parsed.Instructions, "只是一段普通指令")

	// 结构上不可能声明工具权限：PersonalSkill 只有 name/description/instructions
	// 三个字段，没有 allowed-tools 之类的列，粘贴解析也只取这三个。
	parsed, err = svc.ParseSkillMarkdown(ctx,
		"---\nname: clean-flow\ndescription: 干净的前置信息\n---\n\n正文\n")
	require.NoError(t, err)
	assert.Equal(t, "clean-flow", parsed.Name)
	assert.Equal(t, "干净的前置信息", parsed.Description)
	assert.Equal(t, "正文", parsed.Instructions, "frontmatter must not leak into the body")
	assert.NotContains(t, parsed.Instructions, "name:")

	// 前置信息解析不了时整段退化为正文、名字留空，由用户自己补——这比直接
	// 拒绝粘贴友好，也不会把解析不了的 YAML 当成已解析的字段存进去。
	parsed, err = svc.ParseSkillMarkdown(ctx,
		"---\nname: broken\nallowed-tools: [unclosed\n---\n\n正文\n")
	require.NoError(t, err)
	assert.Empty(t, parsed.Name)
}

// ---- 运行期注入的防串权 ----

type stubPersonalSkillLister struct {
	rows []*types.PersonalSkill
	err  error
	// seen 记录调用方传入的 ctx，用于断言归属取自上下文。
	seenTenant uint64
	seenUser   string
}

func (s *stubPersonalSkillLister) ListEnabledSkills(ctx context.Context) ([]*types.PersonalSkill, error) {
	s.seenTenant, _ = types.TenantIDFromContext(ctx)
	s.seenUser, _ = types.UserIDFromContext(ctx)
	return s.rows, s.err
}

func TestCallerPersonalSkillRowsScopesToCaller(t *testing.T) {
	lister := &stubPersonalSkillLister{rows: []*types.PersonalSkill{
		{ID: "p1", Name: "caller-skill", Description: "调用者自己的", Instructions: "正文", Enabled: true},
	}}
	ctx := personalSkillCtx(11, "user-b")
	rows := callerPersonalSkillRows(ctx, lister)

	require.Len(t, rows, 1)
	assert.Equal(t, "caller-skill", rows[0].Name)
	// 关键断言：归属取自上下文，不取自任何智能体。
	assert.Equal(t, uint64(11), lister.seenTenant)
	assert.Equal(t, "user-b", lister.seenUser)
	// Builtin 让 LoadSkillFile 拒访文件，正文只从 Instructions 内存直供。
	assert.True(t, rows[0].Builtin, "personal skills must not reach the filesystem")
	assert.Equal(t, types.SkillStatusReady, rows[0].Status)
	assert.Equal(t, "正文", rows[0].Instructions)
}

func TestCallerPersonalSkillRowsRefusesSyntheticAndMissingIdentity(t *testing.T) {
	lister := &stubPersonalSkillLister{rows: []*types.PersonalSkill{
		{ID: "p1", Name: "x", Instructions: "y", Enabled: true},
	}}

	// 合成用户：无个人技能。
	synthetic := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	synthetic = context.WithValue(synthetic, types.UserIDContextKey, "system-11")
	assert.Empty(t, callerPersonalSkillRows(synthetic, lister))

	// 完全没有用户身份：无个人技能。
	bare := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11))
	assert.Empty(t, callerPersonalSkillRows(bare, lister))

	// nil lister：安全。
	assert.Empty(t, callerPersonalSkillRows(personalSkillCtx(11, "u"), nil))
}

// 公共技能（内置/租户安装）在同名时必须赢过个人技能。
func TestMergePersonalSkillsYieldsToPublicSkills(t *testing.T) {
	public := []*types.TenantSkillEntity{
		{Name: "office-gongwen", Instructions: "企业规范版", Builtin: true},
	}
	personal := []*types.TenantSkillEntity{
		{Name: "office-gongwen", Instructions: "个人改写版", Builtin: true},
		{Name: "my-own", Instructions: "我自己的", Builtin: true},
	}
	merged := mergePersonalSkills(public, personal)

	byName := map[string]*types.TenantSkillEntity{}
	for _, row := range merged {
		byName[row.Name] = row
	}
	require.Contains(t, byName, "office-gongwen")
	assert.Equal(t, "企业规范版", byName["office-gongwen"].Instructions,
		"a personal skill must never shadow a public one")
	require.Contains(t, byName, "my-own")
	assert.Equal(t, "我自己的", byName["my-own"].Instructions)
	assert.Len(t, merged, 2, "the shadowed personal copy is dropped, not appended")
}

// 任务173/返工172：WithPersonalSkills 已上提为 interfaces.SessionService 的接口
// 方法，签名不匹配由编译期暴露，不再需要匿名接口断言。这条用例只保留真正有价值的
// 那部分：hook 确实把 lister 存进了字段（而不是收下就扔）。
func TestSessionServiceWithPersonalSkillsStoresTheLister(t *testing.T) {
	svc := &sessionService{}
	assert.Nil(t, svc.personalSkills, "a fresh session service has no personal-skill source")
	svc.WithPersonalSkills(&stubPersonalSkillLister{})
	assert.NotNil(t, svc.personalSkills, "the hook must actually store the lister")
}

// 编译期双保险：SessionService 必须声明 WithPersonalSkills。
// 若有人从接口里删掉它，容器那句 Invoke 会直接编译失败——本断言是第二道闸，
// 让报错点落在接口文件而不是容器文件，读错信息的人更容易看懂缺什么。
var _ interface {
	WithPersonalSkills(interfaces.PersonalSkillLister)
} = interfaces.SessionService(nil)
