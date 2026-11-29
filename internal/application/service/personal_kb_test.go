package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// personalKBFakeService records the context CreateKnowledgeBase receives so
// the tests can prove the provisioner scopes creation to the personal tenant
// and attributes the KB to its owner.
type personalKBFakeService struct {
	interfaces.KnowledgeBaseService
	db           *gorm.DB
	calls        int
	gotTenantID  uint64
	gotCreatorID string
}

func (s *personalKBFakeService) CreateKnowledgeBase(
	ctx context.Context, kb *types.KnowledgeBase,
) (*types.KnowledgeBase, error) {
	s.calls++
	s.gotTenantID = types.MustTenantIDFromContext(ctx)
	if uid, ok := types.UserIDFromContext(ctx); ok {
		s.gotCreatorID = uid
	}
	kb.ID = uuid.NewString()
	kb.TenantID = s.gotTenantID
	kb.CreatorID = s.gotCreatorID
	kb.Type = types.KnowledgeBaseTypeDocument
	if err := s.db.WithContext(ctx).Create(kb).Error; err != nil {
		return nil, err
	}
	return kb, nil
}

func newPersonalKBHarness(t *testing.T) (*personalKBProvisioner, *personalKBFakeService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}))
	// hierarchy/data_level 自任务60 起在 types.KnowledgeBase 上，AutoMigrate 直接建列。

	fake := &personalKBFakeService{db: db}
	provisioner, ok := NewPersonalKBProvisioner(fake, db).(*personalKBProvisioner)
	require.True(t, ok)
	return provisioner, fake, db
}

func personalKBTenant(id uint64) *types.Tenant { return &types.Tenant{ID: id} }

// A30 正例：首次调用建库，重复调用幂等（不重复建）。
func TestEnsureDefaultPersonalKBCreatesOnce(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)
	tenant := personalKBTenant(7)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", tenant))
	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", tenant))

	assert.Equal(t, 1, fake.calls, "second ensure must be a no-op")
	assert.Equal(t, uint64(7), fake.gotTenantID, "creation must be scoped to the personal tenant")
	assert.Equal(t, "user-1", fake.gotCreatorID, "personal KB must be attributed to its owner")

	var row types.EnterpriseKBColumns
	require.NoError(t, db.Where("tenant_id = ?", 7).First(&row).Error)
	assert.Equal(t, DefaultPersonalKBName, row.Name)
	assert.Equal(t, string(types.KBHierarchyPersonal), row.Hierarchy)
	assert.Equal(t, string(types.DataLevelNormal), row.DataLevel)
	assert.Equal(t, "user-1", row.CreatorID)
}

// A30 负对照：个人库只建在自己的个人空间，不同租户互不影响。
func TestEnsureDefaultPersonalKBIsTenantScoped(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", personalKBTenant(7)))
	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-2", personalKBTenant(8)))

	assert.Equal(t, 2, fake.calls)
	var personalRows int64
	require.NoError(t, db.Model(&types.EnterpriseKBColumns{}).
		Where("hierarchy = ?", string(types.KBHierarchyPersonal)).
		Count(&personalRows).Error)
	assert.Equal(t, int64(2), personalRows)
	for _, tenantID := range []uint64{7, 8} {
		var count int64
		require.NoError(t, db.Model(&types.EnterpriseKBColumns{}).
			Where("tenant_id = ? AND hierarchy = ?", tenantID, string(types.KBHierarchyPersonal)).
			Count(&count).Error)
		assert.Equal(t, int64(1), count, "tenant %d must own exactly one personal KB", tenantID)
	}
}

// 已存在个人库（例如历史数据或管理员已手工建过）时不得再建。
func TestEnsureDefaultPersonalKBSkipsExistingPersonalKB(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "existing-personal", TenantID: 7, CreatorID: "user-1",
		Hierarchy: string(types.KBHierarchyPersonal), DataLevel: string(types.DataLevelNormal),
	}).Error)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", personalKBTenant(7)))
	assert.Equal(t, 0, fake.calls)
}

// 软删除的个人库不算「已存在」，首次登录仍应补建。
func TestEnsureDefaultPersonalKBIgnoresSoftDeletedKB(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)
	deleted := &types.KnowledgeBase{Name: DefaultPersonalKBName, TenantID: 7, CreatorID: "user-1"}
	require.NoError(t, db.Create(deleted).Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'personal', deleted_at = CURRENT_TIMESTAMP WHERE id = ?",
		deleted.ID).Error)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", personalKBTenant(7)))
	assert.Equal(t, 1, fake.calls)
}

func TestEnsureDefaultPersonalKBRejectsInvalidInput(t *testing.T) {
	provisioner, _, _ := newPersonalKBHarness(t)

	assert.Error(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", nil))
	assert.Error(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", &types.Tenant{}))
	assert.Error(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "  ", personalKBTenant(7)))
}

// 任务175/P1-1：同部门（同一 tenant_id）下多名员工必须各自建出「我的知识库」。
//
// 回归背景：personalKBID 原先只按 (tenant_id, hierarchy=personal) 查重，
// 第 2+ 名员工会被第 1 名员工的个人库短路跳过，永远建不出自己的个人库。
func TestEnsureDefaultPersonalKBPerUserInSameDepartment(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)
	dept := personalKBTenant(7)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", dept))
	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-2", dept))
	assert.Equal(t, 2, fake.calls, "second employee in the same department must still get a personal KB")

	var rows []types.EnterpriseKBColumns
	require.NoError(t, db.
		Where("tenant_id = ? AND hierarchy = ? AND deleted_at IS NULL",
			7, string(types.KBHierarchyPersonal)).
		Order("creator_id ASC").Find(&rows).Error)
	require.Len(t, rows, 2, "both employees must own a personal KB in the shared department tenant")
	assert.NotEqual(t, rows[0].ID, rows[1].ID, "personal KB ids must differ per employee")
	assert.Equal(t, "user-1", rows[0].CreatorID)
	assert.Equal(t, "user-2", rows[1].CreatorID)
	for _, row := range rows {
		assert.Equal(t, DefaultPersonalKBName, row.Name)
		assert.Equal(t, uint64(7), row.TenantID)
	}

	// 幂等：两人各自重复调用都不得再建。
	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-1", dept))
	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-2", dept))
	assert.Equal(t, 2, fake.calls, "repeated ensures must be no-ops for each employee")
}

// 任务175/P1-1 负对照：他人的个人库不得让本人跳过建库（即 creator_id 条件
// 确实生效，而不是「碰巧有行就返回」）。
func TestEnsureDefaultPersonalKBDoesNotReuseColleaguePersonalKB(t *testing.T) {
	provisioner, fake, db := newPersonalKBHarness(t)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "colleague-personal", TenantID: 7, CreatorID: "user-1",
		Hierarchy: string(types.KBHierarchyPersonal), DataLevel: string(types.DataLevelNormal),
	}).Error)

	require.NoError(t, provisioner.EnsureDefaultPersonalKB(context.Background(), "user-2", personalKBTenant(7)))
	assert.Equal(t, 1, fake.calls, "user-2 must not be short-circuited by user-1's personal KB")

	var mine types.EnterpriseKBColumns
	require.NoError(t, db.Where("creator_id = ?", "user-2").First(&mine).Error)
	assert.Equal(t, "user-2", mine.CreatorID)
	assert.Equal(t, string(types.KBHierarchyPersonal), mine.Hierarchy)
}

type fakePersonalKBProvisioner struct {
	calls  int
	userID string
	tenant *types.Tenant
	err    error
}

func (f *fakePersonalKBProvisioner) EnsureDefaultPersonalKB(
	_ context.Context, userID string, tenant *types.Tenant,
) error {
	f.calls++
	f.userID = userID
	f.tenant = tenant
	return f.err
}

// 密码注册（以及经 Register 的 OIDC / 钉钉 SSO / 管理员建号）在新建个人
// 空间后必须触发默认个人库创建。
func TestRegisterProvisionsPersonalKBForCreatedPersonalTenant(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	provisioner := &fakePersonalKBProvisioner{}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, personalKB: provisioner}

	user, err := svc.Register(context.Background(), &types.RegisterRequest{
		Username:           "alice",
		Email:              "alice@example.com",
		Password:           "supersecret",
		TenantProvisioning: types.TenantProvisioningCreatePersonal,
	})
	require.NoError(t, err)
	require.Equal(t, 1, provisioner.calls)
	assert.NotEmpty(t, provisioner.userID)
	assert.Equal(t, user.ID, provisioner.userID)
	require.NotNil(t, provisioner.tenant)
	assert.Equal(t, uint64(99), provisioner.tenant.ID)
}

// 负对照：tenantless / 邀请加入既有空间没有个人空间，不得把 personal 库
// 塞进别人的部门租户。
func TestRegisterSkipsPersonalKBWithoutCreatedTenant(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	provisioner := &fakePersonalKBProvisioner{}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, personalKB: provisioner}

	_, err := svc.Register(context.Background(), &types.RegisterRequest{
		Username:           "bob",
		Email:              "bob@example.com",
		Password:           "supersecret",
		TenantProvisioning: types.TenantProvisioningTenantless,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, provisioner.calls)
}

// 钉钉 SSO 的建号网关走的就是 provisionOIDCUser（dingtalk_sso.go 的
// UserServiceDingTalkGateway.ProvisionUser），因此同一处也覆盖 SSO 路径。
func TestProvisionOIDCUserCreatesPersonalKB(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	provisioner := &fakePersonalKBProvisioner{}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, personalKB: provisioner}

	user, err := svc.provisionOIDCUser(context.Background(), &types.OIDCUserInfo{
		Username: "ding-user",
		Email:    "ding-user@example.com",
	}, types.TenantProvisioningCreatePersonal)
	require.NoError(t, err)
	require.NotNil(t, user)
	require.Equal(t, 1, provisioner.calls)
	assert.Equal(t, user.ID, provisioner.userID)
	require.NotNil(t, provisioner.tenant)
	assert.Equal(t, uint64(99), provisioner.tenant.ID)
}

// 个人库创建失败不得阻断注册（账号已落库，登录仍可用）。
func TestRegisterToleratesPersonalKBProvisioningFailure(t *testing.T) {
	repo := &provisioningUserRepo{}
	tenantSvc := &provisioningTenantService{}
	provisioner := &fakePersonalKBProvisioner{err: errors.New("storage unavailable")}
	svc := &userService{userRepo: repo, tenantService: tenantSvc, personalKB: provisioner}

	user, err := svc.Register(context.Background(), &types.RegisterRequest{
		Username:           "carol",
		Email:              "carol@example.com",
		Password:           "supersecret",
		TenantProvisioning: types.TenantProvisioningCreatePersonal,
	})
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, 1, provisioner.calls)
	assert.NotNil(t, repo.created, "user row must still be persisted")
}
