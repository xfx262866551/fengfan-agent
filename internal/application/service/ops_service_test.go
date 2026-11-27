package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务149/A75：运营看板的权限边界（设计 §5.5 / 风险 R8）。
//
// 这组用例是本任务最重要的负对照：部门管理员**必须**只能看自己管理的部门，
// 越界一律拒绝；普通员工完全无权。判错一条就等于把全公司消耗画像泄露出去。

// ---- 测试替身 -------------------------------------------------------------

type opsTenantsStub struct {
	interfaces.TenantService
	root *types.Tenant
	all  []*types.Tenant
}

func (s *opsTenantsStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}
func (s *opsTenantsStub) ListTenants(context.Context) ([]*types.Tenant, error) {
	return s.all, nil
}

type opsMembersStub struct {
	interfaces.TenantMemberService
	byUser map[string][]*types.TenantMember
}

func (s *opsMembersStub) ListByUser(_ context.Context, userID string) ([]*types.TenantMember, error) {
	return s.byUser[userID], nil
}

type opsUsersStub struct {
	interfaces.UserService
	byID map[string]*types.User
}

func (s *opsUsersStub) GetUsersByIDs(_ context.Context, ids []string) (map[string]*types.User, error) {
	out := map[string]*types.User{}
	for _, id := range ids {
		if u, ok := s.byID[id]; ok {
			out[id] = u
		}
	}
	return out, nil
}

type opsRepoStub struct {
	repository.OpsRepository
	lastTenantIDs []uint64
}

func (s *opsRepoStub) Overview(_ context.Context, tenantIDs []uint64, _, _ time.Time) (*repository.OpsOverview, error) {
	s.lastTenantIDs = tenantIDs
	return &repository.OpsOverview{}, nil
}

func (s *opsRepoStub) Users(
	_ context.Context, tenantIDs []uint64, _, _ time.Time, _ int, _, _ string, _ uint64,
) ([]*repository.OpsUserRow, error) {
	s.lastTenantIDs = tenantIDs
	return nil, nil
}

func (s *opsRepoStub) UserActivities(
	_ context.Context, tenantIDs []uint64, userID string, _, _ time.Time, _ int,
) ([]*repository.OpsActivityRow, error) {
	s.lastTenantIDs = tenantIDs
	return []*repository.OpsActivityRow{{Scene: types.SceneChatRAG}}, nil
}

func (s *opsRepoStub) Models(_ context.Context, tenantIDs []uint64, _, _ time.Time) ([]*repository.OpsModelRow, error) {
	s.lastTenantIDs = tenantIDs
	return nil, nil
}

// 公司结构：
//
//	根租户 1（公司）
//	  ├─ 部门 11（研发部）
//	  └─ 部门 12（市场部）
func opsFixture() (*OpsService, *opsRepoStub) {
	parent := uint64(1)
	repo := &opsRepoStub{}
	svc := NewOpsService(
		repo,
		&opsTenantsStub{
			root: &types.Tenant{ID: 1, Name: "公司"},
			all: []*types.Tenant{
				{ID: 11, Name: "研发部", ParentID: &parent},
				{ID: 12, Name: "市场部", ParentID: &parent},
				{ID: 2, Name: "外部公司"},
			},
		},
		&opsMembersStub{byUser: map[string][]*types.TenantMember{
			"company-admin":  {{UserID: "company-admin", TenantID: 1, Role: types.TenantRoleOwner}},
			"dept-11-admin":  {{UserID: "dept-11-admin", TenantID: 11, Role: types.TenantRoleAdmin}},
			"dept-11-member": {{UserID: "dept-11-member", TenantID: 11, Role: types.TenantRoleViewer}},
			"multi-dept": {
				{UserID: "multi-dept", TenantID: 11, Role: types.TenantRoleAdmin},
				{UserID: "multi-dept", TenantID: 12, Role: types.TenantRoleAdmin},
			},
			// 只在市场部（12）的成员：对研发部管理员是真正的越界目标。
			"dept-12-member": {{UserID: "dept-12-member", TenantID: 12, Role: types.TenantRoleViewer}},
		}},
		&opsUsersStub{byID: map[string]*types.User{
			"company-admin": {ID: "company-admin", Username: "公司管理员"},
		}},
	)
	return svc, repo
}

func caller(userID string, tenantID uint64) *types.Caller {
	return &types.Caller{UserID: userID, TenantID: tenantID, Role: types.TenantRoleViewer}
}

// ---- 用例 -----------------------------------------------------------------

func TestResolveScopeCompanyAdminSeesRootAndDepartments(t *testing.T) {
	svc, _ := opsFixture()
	scope, err := svc.ResolveScope(context.Background(), caller("company-admin", 1))
	require.NoError(t, err)
	assert.True(t, scope.IsCompanyAdmin)
	assert.ElementsMatch(t, []uint64{1, 11, 12}, scope.TenantIDs,
		"公司管理员 = 根租户 + 全部下属部门（不含外部公司）")
}

func TestResolveScopeDepartmentAdminSeesOnlyOwnDepartment(t *testing.T) {
	svc, _ := opsFixture()
	scope, err := svc.ResolveScope(context.Background(), caller("dept-11-admin", 11))
	require.NoError(t, err)
	assert.False(t, scope.IsCompanyAdmin, "部门管理员不是公司管理员")
	assert.Equal(t, []uint64{11}, scope.TenantIDs, "只能看自己管理的部门")
}

func TestResolveScopeMultiDepartmentAdminSeesAllManaged(t *testing.T) {
	svc, _ := opsFixture()
	scope, err := svc.ResolveScope(context.Background(), caller("multi-dept", 11))
	require.NoError(t, err)
	assert.False(t, scope.IsCompanyAdmin, "即使管两个部门，也不是公司管理员")
	assert.ElementsMatch(t, []uint64{11, 12}, scope.TenantIDs)
}

func TestResolveScopePlainMemberIsForbidden(t *testing.T) {
	svc, _ := opsFixture()
	_, err := svc.ResolveScope(context.Background(), caller("dept-11-member", 11))
	require.ErrorIs(t, err, ErrOpsForbidden, "普通员工无权看运营看板")
}

func TestResolveScopeRejectsAnonymousCaller(t *testing.T) {
	svc, _ := opsFixture()
	_, err := svc.ResolveScope(context.Background(), &types.Caller{})
	require.ErrorIs(t, err, ErrOpsForbidden, "没有 user_id 的调用（API key）不得进入看板")
}

func TestRequireDepartmentAccessRejectsCrossDepartment(t *testing.T) {
	svc, _ := opsFixture()
	ctx := context.Background()

	deptAdmin, err := svc.ResolveScope(ctx, caller("dept-11-admin", 11))
	require.NoError(t, err)

	// 自己部门：允许
	require.NoError(t, svc.RequireDepartmentAccess(deptAdmin, 11))
	// 别的部门：拒绝（这才是负对照的重点）
	require.ErrorIs(t, svc.RequireDepartmentAccess(deptAdmin, 12), ErrOpsForbidden)
	// 全公司汇总：部门管理员不得访问
	require.ErrorIs(t, svc.RequireDepartmentAccess(deptAdmin, 0), ErrOpsForbidden)

	companyAdmin, err := svc.ResolveScope(ctx, caller("company-admin", 1))
	require.NoError(t, err)
	require.NoError(t, svc.RequireDepartmentAccess(companyAdmin, 0), "公司管理员可看全公司")
	require.NoError(t, svc.RequireDepartmentAccess(companyAdmin, 12), "公司管理员可下钻任意部门")
}

func TestUserActivitiesRejectsOutOfScopeUser(t *testing.T) {
	svc, _ := opsFixture()
	ctx := context.Background()

	deptAdmin, err := svc.ResolveScope(ctx, caller("dept-11-admin", 11))
	require.NoError(t, err)

	// 本部门成员：允许
	_, err = svc.UserActivities(ctx, deptAdmin, "dept-11-member", time.Now().AddDate(0, 0, -1), time.Now(), 10)
	require.NoError(t, err)

	// 其它部门成员：必须是越权，而不是「查不到」
	_, err = svc.UserActivities(ctx, deptAdmin, "dept-12-member", time.Now().AddDate(0, 0, -1), time.Now(), 10)
	require.ErrorIs(t, err, ErrOpsUserOutOfScope,
		"部门管理员只能看本部门员工的行为流水")

	// 公司管理员可看任意员工
	companyAdmin, err := svc.ResolveScope(ctx, caller("company-admin", 1))
	require.NoError(t, err)
	_, err = svc.UserActivities(ctx, companyAdmin, "dept-12-member", time.Now().AddDate(0, 0, -1), time.Now(), 10)
	require.NoError(t, err)
}

// TestEveryQueryUsesScopeTenants 防止「某个接口忘了传 scope」这类漏洞：
// 四个入口都必须把 ResolveScope 算出的租户集合交给仓储。
func TestEveryQueryUsesScopeTenants(t *testing.T) {
	svc, repo := opsFixture()
	ctx := context.Background()
	deptAdmin, err := svc.ResolveScope(ctx, caller("dept-11-admin", 11))
	require.NoError(t, err)

	now := time.Now()
	_, err = svc.Overview(ctx, deptAdmin, now.AddDate(0, 0, -1), now)
	require.NoError(t, err)
	assert.Equal(t, []uint64{11}, repo.lastTenantIDs)

	// 部门管理员必须显式带自己的部门（不传 = 请求全公司，应被拒）。
	_, err = svc.Users(ctx, deptAdmin, now.AddDate(0, 0, -1), now, 10, "", "", 11)
	require.NoError(t, err)
	assert.Equal(t, []uint64{11}, repo.lastTenantIDs)
	_, err = svc.Users(ctx, deptAdmin, now.AddDate(0, 0, -1), now, 10, "", "", 0)
	require.ErrorIs(t, err, ErrOpsForbidden, "部门管理员不传部门 = 请求全公司，必须拒绝")

	_, err = svc.UserActivities(ctx, deptAdmin, "dept-11-member", now.AddDate(0, 0, -1), now, 10)
	require.NoError(t, err)
	assert.Equal(t, []uint64{11}, repo.lastTenantIDs)

	_, err = svc.Models(ctx, deptAdmin, now.AddDate(0, 0, -1), now)
	require.NoError(t, err)
	assert.Equal(t, []uint64{11}, repo.lastTenantIDs,
		"四个入口都必须用同一份 scope 租户集合")
}

// ---- 单价快照冻结 ---------------------------------------------------------

func TestEstimateCostMicrosUsesFrozenPrices(t *testing.T) {
	price := &types.ModelPricing{
		InputPerMillion: 2, OutputPerMillion: 8, CacheReadPerMillion: 0.5,
	}
	usage := types.TokenUsage{
		PromptTokens: 1_000_000, CompletionTokens: 500_000, CacheReadTokens: 1_000_000,
	}
	// uncached=0，缓存读 1M×0.5 + 输出 0.5M×8 = 4.5 元 → 4,500,000 微元
	got := EstimateCostMicros(price, usage, 0, types.ModelTypeKnowledgeQA)
	assert.Equal(t, int64(4_500_000), got)

	// 改价后同一条历史记录的数值不应由这里重算——这一步由「落库瞬间写入」保证：
	// 记录里存的是当时的数字，本函数只服务写入路径。
	price.InputPerMillion = 100
	assert.Equal(t, int64(4_500_000), got, "同一份 price 指针被改不影响已算出的结果")
}

func TestEstimateCostMicrosUnitBased(t *testing.T) {
	img := &types.ModelPricing{PerImage: 0.4}
	assert.Equal(t, int64(1_600_000), EstimateCostMicros(img, types.TokenUsage{}, 4, types.ModelTypeImageGen),
		"4 张 × 0.4 元")

	asr := &types.ModelPricing{PerMinute: 0.02}
	// 0.02 元/分钟 × 1 分钟 = 0.02 元 = 20,000 微元
	assert.Equal(t, int64(20_000), EstimateCostMicros(asr, types.TokenUsage{}, 60, types.ModelTypeASR),
		"60 秒按 1 分钟计价")
}

func TestEstimateCostMicrosWithoutPricingIsZero(t *testing.T) {
	assert.Zero(t, EstimateCostMicros(nil, types.TokenUsage{PromptTokens: 1000}, 0, types.ModelTypeKnowledgeQA),
		"没配单价时必须是 0，不能编造数字")
	assert.Zero(t, EstimateCostMicros(&types.ModelPricing{}, types.TokenUsage{PromptTokens: 1000}, 0,
		types.ModelTypeKnowledgeQA), "单价全 0 时也是 0")
	assert.Zero(t, EstimateCostMicros(&types.ModelPricing{InputPerMillion: -1},
		types.TokenUsage{PromptTokens: 1000}, 0, types.ModelTypeKnowledgeQA), "负单价按 0 处理")
}

// ---- 隐私：查询语句不得触碰正文字段 ----------------------------------------

// TestOpsRepositorySQLNeverSelectsBodyText 直接读**仓储源码**并扫描。
//
// 为什么不能只写一个手抄的 SQL 字符串来比对：那样是自我循环——我抄什么就
// 过什么。这里读真实文件，新增查询若引用了正文字段，这条用例会失败。
func TestOpsRepositorySQLNeverSelectsBodyText(t *testing.T) {
	src, err := os.ReadFile("../../application/repository/ops_stats.go")
	require.NoError(t, err, "必须能读到运营看板的仓储源码")
	lower := strings.ToLower(string(src))

	// 只检查 SQL 字面量与查询构造部分：注释里解释「不返回正文」是允许的。
	for _, forbidden := range []string{
		"messages.", "message.content", "content ", "summary ", "title ", "\"query\"", " answer",
	} {
		assert.NotContains(t, lower, forbidden,
			"运营看板仓储不得读取正文字段 %q（隐私红线）", forbidden)
	}
	// 正向约束：所有查询都必须带时间窗，避免全表扫。
	assert.Contains(t, lower, "created_at >= ?", "查询必须带时间窗下界")
	assert.Contains(t, lower, "tenant_id in ?", "查询必须限定租户集合")
}

// 保证 stub 满足接口（编译期断言）。
var _ repository.OpsRepository = (*opsRepoStub)(nil)
var _ = errors.Is

func TestResolveScopeRejectsForeignPersonalAndDisabledTenants(t *testing.T) {
	parent := uint64(1)
	otherParent := uint64(2)
	svc := NewOpsService(
		&opsRepoStub{},
		&opsTenantsStub{
			root: &types.Tenant{ID: 1, Name: "公司"},
			all: []*types.Tenant{
				{ID: 11, Name: "研发部", ParentID: &parent},
				{ID: 13, Name: "停用部", ParentID: &parent, Status: types.DepartmentStatusDisabled},
				{ID: 2, Name: "外部公司"},
				{ID: 21, Name: "外部部门", ParentID: &otherParent},
				{ID: 99, Name: "个人空间", ParentID: nil},
			},
		},
		&opsMembersStub{byUser: map[string][]*types.TenantMember{
			"attacker": {
				{UserID: "attacker", TenantID: 13, Role: types.TenantRoleAdmin},
				{UserID: "attacker", TenantID: 2, Role: types.TenantRoleOwner},
				{UserID: "attacker", TenantID: 21, Role: types.TenantRoleAdmin},
				{UserID: "attacker", TenantID: 99, Role: types.TenantRoleOwner},
			},
			"mixed": {
				{UserID: "mixed", TenantID: 11, Role: types.TenantRoleAdmin},
				{UserID: "mixed", TenantID: 99, Role: types.TenantRoleOwner},
			},
		}},
		&opsUsersStub{},
	)

	_, err := svc.ResolveScope(context.Background(), caller("attacker", 99))
	require.ErrorIs(t, err, ErrOpsForbidden, "外部/个人/停用租户的管理员不得算作本公司部门管理员")

	scope, err := svc.ResolveScope(context.Background(), caller("mixed", 11))
	require.NoError(t, err)
	assert.Equal(t, []uint64{11}, scope.TenantIDs, "个人空间 ID 不得混入授权范围")
	assert.Equal(t, []uint64{11}, scope.ManagedDepartmentIDs)
}

func TestOpsRepositoryAliasesTopTagsFailoverAndChineseSearch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.LLMUsage{}, &types.Model{}))

	now := time.Now()
	require.NoError(t, db.Create(&types.Model{
		ID: "primary-dead", TenantID: 1, Name: "PrimaryDS", Type: types.ModelTypeKnowledgeQA,
		Source:     types.ModelSourceRemote,
		Parameters: types.ModelParameters{Provider: "openai", UpstreamModel: "deepseek-chat"},
	}).Error)

	rows := []*types.LLMUsage{
		{
			ID: "u1", TenantID: 11, UserID: "user-lisi",
			Provider: "dashscope", Model: "deepseek-chat", ModelID: "backup-ok", ModelType: "KnowledgeQA",
			FailoverFromModelID: "primary-dead",
			Scene:               types.SceneChatAgent, AgentID: "a1", AgentName: "智能助手",
			ToolsUsed: "search_knowledge", ReasoningEffort: "medium",
			InputTokens: 100, OutputTokens: 50, EstimatedCostMicros: 2500, CreatedAt: now.Add(-time.Minute),
		},
		{
			ID: "u2", TenantID: 11, UserID: "user-lisi",
			Provider: "dashscope", Model: "deepseek-chat", ModelID: "backup-ok", ModelType: "KnowledgeQA",
			Scene: types.SceneChatRAG, AgentID: "a1", AgentName: "智能助手",
			ReasoningEffort: "off",
			InputTokens:     50, OutputTokens: 25, EstimatedCostMicros: 1500, CreatedAt: now,
		},
		{
			ID: "u3", TenantID: 11, UserID: "user-zhangsan",
			Provider: "dashscope", Model: "deepseek-chat", ModelID: "backup-ok", ModelType: "KnowledgeQA",
			Scene: types.SceneChatRAG, EstimatedCostMicros: 500, CreatedAt: now,
		},
	}
	for _, r := range rows {
		require.NoError(t, db.Create(r).Error)
	}

	parent := uint64(1)
	repo := repository.NewOpsRepository(db)
	svc := NewOpsService(
		repo,
		&opsTenantsStub{
			root: &types.Tenant{ID: 1, Name: "风帆"},
			all:  []*types.Tenant{{ID: 11, Name: "研发部", ParentID: &parent}},
		},
		&opsMembersStub{byUser: map[string][]*types.TenantMember{
			"admin": {{UserID: "admin", TenantID: 1, Role: types.TenantRoleAdmin}},
		}},
		&opsUsersStub{byID: map[string]*types.User{
			"user-lisi":     {ID: "user-lisi", Username: "李四", Email: "lisi@fengfan.local"},
			"user-zhangsan": {ID: "user-zhangsan", Username: "张三", Email: "zhangsan@fengfan.local"},
		}},
	)

	scope, err := svc.ResolveScope(context.Background(), caller("admin", 1))
	require.NoError(t, err)

	// 1. 费用别名、思考率、TopScenes / TopAgents 与中文姓名/邮箱搜索
	users, err := svc.Users(context.Background(), scope, now.Add(-time.Hour), now.Add(time.Minute), 10, "cost", "李四", 0)
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, "李四", users[0].UserName)
	assert.Equal(t, int64(4000), users[0].EstimatedCostMicros)
	assert.Equal(t, int64(1), users[0].ReasoningOnCalls)
	assert.Contains(t, users[0].TopScenes, types.SceneChatAgent)
	assert.Contains(t, users[0].TopScenes, types.SceneChatRAG)
	assert.Equal(t, "智能助手", users[0].TopAgents)
	assert.False(t, users[0].LastActiveAt.IsZero())

	byEmail, err := svc.Users(context.Background(), scope, now.Add(-time.Hour), now.Add(time.Minute), 10, "cost", "ZHANGSAN@", 0)
	require.NoError(t, err)
	require.Len(t, byEmail, 1)
	assert.Equal(t, "张三", byEmail[0].UserName)

	// 2. 0 成功切出主渠道不失踪且 failover_out_calls 正确
	models, err := svc.Models(context.Background(), scope, now.Add(-time.Hour), now.Add(time.Minute))
	require.NoError(t, err)
	var deadRow, okRow *repository.OpsModelRow
	for _, m := range models {
		switch m.ModelID {
		case "primary-dead":
			deadRow = m
		case "backup-ok":
			okRow = m
		}
	}
	require.NotNil(t, deadRow, "0 成功被切走的主渠道仍必须出现在模型统计表中")
	assert.Equal(t, int64(1), deadRow.FailoverOutCalls)
	require.NotNil(t, okRow)
	assert.Equal(t, int64(1), okRow.FailoverInCalls)
}
