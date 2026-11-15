package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// countZeroKGRepo / countZeroChunkRepo 让共享目录列表的计数分支可用；本组
// 测试只关心个人库是否被剔除，不关心计数。
type countZeroKGRepo struct{ interfaces.KnowledgeRepository }

func (countZeroKGRepo) CountKnowledgeByKnowledgeBaseID(
	context.Context, uint64, string,
) (int64, error) {
	return 0, nil
}

type countZeroChunkRepo struct{ interfaces.ChunkRepository }

func (countZeroChunkRepo) CountChunksByKnowledgeBaseID(
	context.Context, uint64, string,
) (int64, error) {
	return 0, nil
}

// A31 / PRD 7.2-31：个人库禁止任何形式的共享；个人库也不进入他人的共享
// 目录（含「可见不可读」的数据源）。
func newPersonalShareHarness(t *testing.T) (*kbShareService, *gorm.DB, *stubAuditService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{}, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.KnowledgeBaseShare{}, &types.AuditLog{},
	))
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN hierarchy VARCHAR(16) NOT NULL DEFAULT 'department'").Error)
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN data_level VARCHAR(16) NOT NULL DEFAULT 'normal'").Error)

	audit := &stubAuditService{}
	svc := NewKBShareService(
		repository.NewKBShareRepository(db),
		repository.NewOrganizationRepository(db),
		repository.NewKnowledgeBaseRepository(db),
		countZeroKGRepo{}, countZeroChunkRepo{}, audit,
		repository.NewEnterpriseTierMetaRepository(db),
	).(*kbShareService)

	require.NoError(t, db.Create(&types.Organization{
		ID: "org", Name: "Org", OwnerID: "u9", OwnerTenantID: 9,
	}).Error)
	for _, member := range []*types.OrganizationTenantMember{
		{ID: "m9", OrganizationID: "org", TenantID: 9, Role: types.OrgRoleAdmin},
		{ID: "m7", OrganizationID: "org", TenantID: 7, Role: types.OrgRoleViewer},
	} {
		require.NoError(t, db.Create(member).Error)
	}

	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID: "personal-kb", TenantID: 9, Name: "我的知识库", CreatorID: "u9",
	}).Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'personal' WHERE id = ?", "personal-kb").Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID: "dept-kb", TenantID: 9, Name: "部门库", CreatorID: "u9",
	}).Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'department' WHERE id = ?", "dept-kb").Error)

	// 规则生效前的历史共享记录：用于证明读路径也会剔除个人库，而不是只靠
	// 写入拦截。
	for _, share := range []*types.KnowledgeBaseShare{
		{
			ID: "share-personal", KnowledgeBaseID: "personal-kb", OrganizationID: "org",
			SharedByUserID: "u9", SourceTenantID: 9, Permission: types.OrgRoleViewer,
		},
		{
			ID: "share-dept", KnowledgeBaseID: "dept-kb", OrganizationID: "org",
			SharedByUserID: "u9", SourceTenantID: 9, Permission: types.OrgRoleViewer,
		},
	} {
		require.NoError(t, db.Create(share).Error)
	}
	return svc, db, audit
}

func TestSharePersonalKBRejectedAndAudited(t *testing.T) {
	svc, db, audit := newPersonalShareHarness(t)

	share, err := svc.ShareKnowledgeBase(context.Background(), "personal-kb", "org", "u9", 9, types.OrgRoleViewer)
	require.ErrorIs(t, err, ErrPersonalKBNoShare)
	require.Nil(t, share)

	var count int64
	require.NoError(t, db.Model(&types.KnowledgeBaseShare{}).
		Where("knowledge_base_id = ?", "personal-kb").Count(&count).Error)
	assert.Equal(t, int64(1), count, "rejected share must not insert a new row (the seeded legacy row stays)")

	require.Len(t, audit.entries, 1)
	entry := audit.entries[0]
	assert.Equal(t, types.AuditActionKBShareDenied, entry.Action)
	assert.Equal(t, types.AuditOutcomeDenied, entry.Outcome)
	assert.Equal(t, "personal-kb", entry.TargetID)
	var details map[string]any
	require.NoError(t, json.Unmarshal([]byte(entry.Details), &details))
	assert.Equal(t, "personal_kb_no_share", details["reason"])
	assert.Equal(t, "org", details["organization_id"])
}

func TestShareDepartmentKBStillAllowed(t *testing.T) {
	svc, _, _ := newPersonalShareHarness(t)

	share, err := svc.ShareKnowledgeBase(context.Background(), "dept-kb", "org", "u9", 9, types.OrgRoleEditor)
	require.NoError(t, err)
	require.NotNil(t, share)
	assert.Equal(t, types.OrgRoleEditor, share.Permission)
}

func TestUpdateSharePermissionOnPersonalKBRejected(t *testing.T) {
	svc, _, audit := newPersonalShareHarness(t)

	err := svc.UpdateSharePermission(context.Background(), "share-personal", types.OrgRoleEditor, "u9", 9)
	require.ErrorIs(t, err, ErrPersonalKBNoShare)
	require.Len(t, audit.entries, 1)
	assert.Equal(t, types.AuditActionKBShareDenied, audit.entries[0].Action)
}

func TestListSharedKnowledgeBasesExcludesPersonal(t *testing.T) {
	svc, _, _ := newPersonalShareHarness(t)

	rows, err := svc.ListSharedKnowledgeBases(context.Background(), 7, types.TenantRoleViewer)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "dept-kb", rows[0].KnowledgeBase.ID)
}

func TestListSharedKnowledgeBasesInOrganizationExcludesPersonal(t *testing.T) {
	svc, _, _ := newPersonalShareHarness(t)

	rows, err := svc.ListSharedKnowledgeBasesInOrganization(
		context.Background(), "org", 7, types.TenantRoleViewer)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "dept-kb", rows[0].KnowledgeBase.ID)
}

func TestListSharedKnowledgeBaseIDsByOrganizationsExcludesPersonal(t *testing.T) {
	svc, _, _ := newPersonalShareHarness(t)

	byOrg, err := svc.ListSharedKnowledgeBaseIDsByOrganizations(context.Background(), []string{"org"}, 7)
	require.NoError(t, err)
	require.Len(t, byOrg["org"], 1)
	assert.Equal(t, "dept-kb", byOrg["org"][0])
}

func TestCheckTenantKBPermissionDeniesPersonal(t *testing.T) {
	svc, _, _ := newPersonalShareHarness(t)

	role, shared, err := svc.CheckTenantKBPermission(
		context.Background(), "personal-kb", 7, types.TenantRoleViewer)
	require.NoError(t, err)
	assert.Empty(t, role)
	assert.False(t, shared, "legacy personal share must not grant cross-tenant permission")

	role, shared, err = svc.CheckTenantKBPermission(
		context.Background(), "dept-kb", 7, types.TenantRoleViewer)
	require.NoError(t, err)
	assert.Equal(t, types.OrgRoleViewer, role)
	assert.True(t, shared)
}
