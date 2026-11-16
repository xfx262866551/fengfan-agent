package service

import (
	"context"
	"errors"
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

// agentScopeFakeKBService implements the same-package unexported gate view so
// the A35 tests can drive allow/deny without a database.
type agentScopeFakeKBService struct {
	interfaces.KnowledgeBaseService
	enabled  bool
	allowed  map[string]bool
	kbByID   map[string]*types.KnowledgeBase
	ownKBs   []*types.KnowledgeBase
	grantIDs []string
	getErr   map[string]bool
}

func (f *agentScopeFakeKBService) agentScopeByPermissionEnabled(context.Context) bool {
	return f.enabled
}

func (f *agentScopeFakeKBService) checkReadableForCaller(
	_ context.Context, kbID string, _ uint64, _ types.OrgMemberRole,
) (bool, bool, error) {
	if !f.enabled {
		return false, false, nil
	}
	return f.allowed[kbID], true, nil
}

func (f *agentScopeFakeKBService) approvedKBGrantIDs(context.Context, string) []string {
	return f.grantIDs
}

func (f *agentScopeFakeKBService) GetKnowledgeBasesByIDsOnly(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb := f.kbByID[id]; kb != nil {
			out = append(out, kb)
		}
	}
	return out, nil
}

func (f *agentScopeFakeKBService) GetKnowledgeBaseByID(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	if f.getErr[id] {
		return nil, errors.New("not found")
	}
	if kb := f.kbByID[id]; kb != nil {
		return kb, nil
	}
	return nil, errors.New("not found")
}

func (f *agentScopeFakeKBService) ListKnowledgeBases(context.Context) ([]*types.KnowledgeBase, error) {
	return f.ownKBs, nil
}

type agentScopeFakeKnowledgeService struct {
	interfaces.KnowledgeService
	items []*types.Knowledge
}

func (f *agentScopeFakeKnowledgeService) GetKnowledgeBatchWithSharedAccess(
	context.Context, uint64, []string,
) ([]*types.Knowledge, error) {
	return f.items, nil
}

func (f *agentScopeFakeKnowledgeService) ListPagedKnowledgeByKnowledgeBaseID(
	context.Context, string, *types.Pagination, types.KnowledgeListFilter,
) (*types.PageResult, error) {
	return &types.PageResult{Data: []*types.Knowledge{}, Total: 0}, nil
}

func agentScopeCtx(tenantID uint64, userID string) context.Context {
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: types.TenantRoleViewer,
	})
	return context.WithValue(ctx, types.TenantIDContextKey, tenantID)
}

func newAgentScopeFixture() (*sessionService, *agentScopeFakeKBService) {
	fake := &agentScopeFakeKBService{
		enabled: true,
		allowed: map[string]bool{
			"kb-allowed":  true,
			"kb-denied":   false,
			"kb-personal": false,
		},
		kbByID: map[string]*types.KnowledgeBase{
			"kb-allowed":  {ID: "kb-allowed", TenantID: 7, Name: "allowed"},
			"kb-denied":   {ID: "kb-denied", TenantID: 8, Name: "denied"},
			"kb-personal": {ID: "kb-personal", TenantID: 7, Name: "other personal"},
			"kb-grant":    {ID: "kb-grant", TenantID: 9, Name: "granted"},
		},
	}
	return &sessionService{knowledgeBaseService: fake}, fake
}

// A35 负对照 ①/正对照：开关打开时，越权/未知库被静默丢弃，可读库保留。
func TestBuildSearchTargetsScopeByPermissionFiltersDeniedAndUnknown(t *testing.T) {
	svc, fake := newAgentScopeFixture()
	fake.getErr = map[string]bool{"kb-personal": true}

	targets, err := svc.buildSearchTargets(
		agentScopeCtx(7, "u1"), 7,
		[]string{"kb-allowed", "kb-denied", "kb-missing"}, nil, nil)
	require.NoError(t, err)
	require.Len(t, targets, 1)
	assert.Equal(t, "kb-allowed", targets[0].KnowledgeBaseID)
	assert.Equal(t, uint64(7), targets[0].TenantID)

	// 同租户他人个人库：旧判定会放行，A35 的分层门必须拦截。
	targets, err = svc.buildSearchTargets(
		agentScopeCtx(7, "u1"), 7, []string{"kb-personal"}, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, targets)
}

// 开关关闭：回到旧行为（同租户权限放行、未知 ID 按调用者租户保留）。
func TestBuildSearchTargetsSwitchOffKeepsLegacyBehavior(t *testing.T) {
	svc, fake := newAgentScopeFixture()
	fake.enabled = false

	targets, err := svc.buildSearchTargets(
		agentScopeCtx(7, "u1"), 7, []string{"kb-personal", "kb-missing"}, nil, nil)
	require.NoError(t, err)
	require.Len(t, targets, 2)
	assert.Equal(t, "kb-personal", targets[0].KnowledgeBaseID)
	assert.Equal(t, "kb-missing", targets[1].KnowledgeBaseID)
	assert.Equal(t, uint64(7), targets[1].TenantID)
}

// A35 负对照：指定文档 ID 落在无权库里时，不能生成 partial target。
func TestBuildSearchTargetsDropsKnowledgeInDeniedKB(t *testing.T) {
	svc, _ := newAgentScopeFixture()
	svc.knowledgeService = &agentScopeFakeKnowledgeService{items: []*types.Knowledge{
		{ID: "kn-1", KnowledgeBaseID: "kb-personal", TenantID: 7},
	}}

	targets, err := svc.buildSearchTargets(agentScopeCtx(7, "u1"), 7, nil, []string{"kn-1"}, nil)
	require.NoError(t, err)
	assert.Empty(t, targets)
}

// A35 负对照 ②：提示词清单里的 KB 也要二次校验，越权/未知直接跳过。
func TestGetKnowledgeBaseInfosDropsUnreadableAndMissing(t *testing.T) {
	fake := &agentScopeFakeKBService{
		enabled: true,
		allowed: map[string]bool{"kb-allowed": true, "kb-denied": false},
		kbByID: map[string]*types.KnowledgeBase{
			"kb-allowed": {ID: "kb-allowed", TenantID: 7, Name: "allowed"},
			"kb-denied":  {ID: "kb-denied", TenantID: 8, Name: "denied"},
		},
		getErr: map[string]bool{"kb-missing": true},
	}
	svc := &agentService{
		knowledgeBaseService: fake,
		knowledgeService:     &agentScopeFakeKnowledgeService{},
	}

	infos, err := svc.getKnowledgeBaseInfos(
		agentScopeCtx(7, "u1"),
		[]string{"kb-allowed", "kb-denied", "kb-missing"}, nil)
	require.NoError(t, err)
	require.Len(t, infos, 1)
	assert.Equal(t, "kb-allowed", infos[0].ID)
}

// A35 正对照 ③：all 模式并入审批通过且未过期的授权库。
func TestResolveKnowledgeBasesFromAgentAllIncludesApprovedGrants(t *testing.T) {
	svc, fake := newAgentScopeFixture()
	fake.ownKBs = []*types.KnowledgeBase{{ID: "kb-own", TenantID: 7, Name: "own"}}
	fake.kbByID["kb-own"] = fake.ownKBs[0]
	fake.grantIDs = []string{"kb-grant"}

	agent := &types.CustomAgent{ID: "agent-1", TenantID: 7}
	agent.Config.KBSelectionMode = "all"

	ids := svc.resolveKnowledgeBasesFromAgent(agentScopeCtx(7, "u1"), agent, 7)
	assert.ElementsMatch(t, []string{"kb-own", "kb-grant"}, ids)

	// 开关关闭时不并入授权库。
	fake.enabled = false
	ids = svc.resolveKnowledgeBasesFromAgent(agentScopeCtx(7, "u1"), agent, 7)
	assert.ElementsMatch(t, []string{"kb-own"}, ids)
}

type agentScopeGrantRepo struct {
	interfaces.KBAccessRequestRepository
	rows []*types.KBAccessRequest
}

func (r *agentScopeGrantRepo) ListByRequester(context.Context, string) ([]*types.KBAccessRequest, error) {
	return r.rows, nil
}

// 只枚举 approved 且未过期的授权；拒绝/过期/他人的行都不算。
func TestApprovedKBGrantIDsFiltersStatusAndExpiry(t *testing.T) {
	now := time.Now()
	expired := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	repo := &agentScopeGrantRepo{rows: []*types.KBAccessRequest{
		{KnowledgeBaseID: "kb-ok", RequesterUserID: "u1", Status: string(types.KBAccessRequestApproved), ExpiresAt: &future},
		{KnowledgeBaseID: "kb-no-expiry", RequesterUserID: "u1", Status: string(types.KBAccessRequestApproved)},
		{KnowledgeBaseID: "kb-expired", RequesterUserID: "u1", Status: string(types.KBAccessRequestApproved), ExpiresAt: &expired},
		{KnowledgeBaseID: "kb-rejected", RequesterUserID: "u1", Status: string(types.KBAccessRequestRejected)},
		{KnowledgeBaseID: "kb-other", RequesterUserID: "u2", Status: string(types.KBAccessRequestApproved)},
	}}
	svc := &knowledgeBaseService{kbAccessRequests: repo}

	ids := svc.approvedKBGrantIDs(context.Background(), "u1")
	assert.ElementsMatch(t, []string{"kb-ok", "kb-no-expiry"}, ids)
}

type agentScopeSettingStub struct {
	interfaces.SystemSettingService
	value bool
	key   string
}

func (s *agentScopeSettingStub) GetBool(
	_ context.Context, key, _ string, _ bool,
) bool {
	s.key = key
	return s.value
}

// 开关默认开；系统设置关闭时 agent scope 判定关闭。
func TestWireEnterpriseAgentScopeReadsSystemSetting(t *testing.T) {
	settings := &agentScopeSettingStub{value: false}
	svc := &knowledgeBaseService{}
	WireEnterpriseAgentScope(svc, settings)

	assert.False(t, svc.agentScopeByPermissionEnabled(context.Background()))
	assert.Equal(t, "enterprise.agent_scope_by_permission", settings.key)

	settings.value = true
	assert.True(t, svc.agentScopeByPermissionEnabled(context.Background()))
}

// A35 端到端（服务层真实装配）：真实 sqlite + WireEnterpriseTierGate +
// WireEnterpriseAgentScope，验证个人库/无共享外库被拦、审批授权库放行。
func TestAgentScopeWithRealTierGateAndApprovedGrant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{}, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.KnowledgeBaseShare{}, &types.KBAccessRequest{}, &types.AuditLog{},
		&types.EnterprisePlatformSettings{},
	))
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN hierarchy VARCHAR(16) NOT NULL DEFAULT 'department'").Error)
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN data_level VARCHAR(16) NOT NULL DEFAULT 'normal'").Error)

	for _, kb := range []*types.KnowledgeBase{
		{ID: "kb-personal", TenantID: 7, Name: "他人个人库", CreatorID: "other", Type: "wiki"},
		{ID: "kb-foreign", TenantID: 8, Name: "无共享外库", Type: "wiki"},
		{ID: "kb-granted", TenantID: 9, Name: "审批授权库", Type: "wiki"},
	} {
		require.NoError(t, db.Create(kb).Error)
	}
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'personal' WHERE id = ?", "kb-personal").Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'department' WHERE id IN ?",
		[]string{"kb-foreign", "kb-granted"}).Error)
	require.NoError(t, db.Create(&types.KBAccessRequest{
		ID: "grant-1", KnowledgeBaseID: "kb-granted",
		RequesterUserID: "u1", RequesterTenantID: 7, OwnerTenantID: 9,
		Permission: "viewer", Status: string(types.KBAccessRequestApproved),
	}).Error)

	shareSvc := NewKBShareService(
		repository.NewKBShareRepository(db),
		repository.NewOrganizationRepository(db),
		repository.NewKnowledgeBaseRepository(db),
		nil, nil, &stubAuditService{},
		repository.NewEnterpriseTierMetaRepository(db),
	)
	kbs := &knowledgeBaseService{repo: repository.NewKnowledgeBaseRepository(db)}
	WireEnterpriseTierGate(kbs, db, shareSvc, &stubAuditService{}, nil)
	WireEnterpriseAgentScope(kbs, &agentScopeSettingStub{value: true})

	svc := &sessionService{knowledgeBaseService: kbs, kbShareService: shareSvc}
	targets, err := svc.buildSearchTargets(
		agentScopeCtx(7, "u1"), 7,
		[]string{"kb-personal", "kb-foreign", "kb-granted"}, nil, nil)
	require.NoError(t, err)
	require.Len(t, targets, 1, "only the approved-grant KB should survive")
	assert.Equal(t, "kb-granted", targets[0].KnowledgeBaseID)
	assert.Equal(t, uint64(9), targets[0].TenantID)
}
