package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A32③ / PRD 7.2-32：企业库共享强制降为 viewer。本组用例同时验证
// 「后端改写」与「agent 写工具取交集」两条路径。
func seedEnterpriseKB(t *testing.T, db *gorm.DB) {
	t.Helper()
	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID: "enterprise-kb", TenantID: 9, Name: "企业库", CreatorID: "u9",
	}).Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'enterprise' WHERE id = ?", "enterprise-kb").Error)
}

func TestShareEnterpriseKBRewritesEditorToViewer(t *testing.T) {
	svc, db, audit := newPersonalShareHarness(t)
	seedEnterpriseKB(t, db)

	share, err := svc.ShareKnowledgeBase(
		context.Background(), "enterprise-kb", "org", "u9", 9, types.OrgRoleEditor)
	require.NoError(t, err)
	require.NotNil(t, share)
	assert.Equal(t, types.OrgRoleViewer, share.Permission, "editor input must be rewritten")

	var stored types.KnowledgeBaseShare
	require.NoError(t, db.First(&stored, "id = ?", share.ID).Error)
	assert.Equal(t, types.OrgRoleViewer, stored.Permission, "the stored row must be read-only")

	// The forced rewrite is auditable: requested editor, effective viewer.
	var forced *types.AuditLog
	for _, entry := range audit.entries {
		if entry.Action == types.AuditActionKBSharePermissionForced {
			forced = entry
			break
		}
	}
	require.NotNil(t, forced, "forced rewrite must be audited")
	var details map[string]any
	require.NoError(t, json.Unmarshal([]byte(forced.Details), &details))
	assert.Equal(t, "editor", details["requested_permission"])
	assert.Equal(t, "viewer", details["effective_permission"])
	assert.Equal(t, "enterprise_kb_readonly_share", details["reason"])
}

func TestShareEnterpriseKBUpsertAlsoRewritesEditor(t *testing.T) {
	svc, db, audit := newPersonalShareHarness(t)
	seedEnterpriseKB(t, db)

	// Legacy row created before the rule: editor.
	require.NoError(t, db.Create(&types.KnowledgeBaseShare{
		ID: "share-enterprise-legacy", KnowledgeBaseID: "enterprise-kb", OrganizationID: "org",
		SharedByUserID: "u9", SourceTenantID: 9, Permission: types.OrgRoleEditor,
	}).Error)

	share, err := svc.ShareKnowledgeBase(
		context.Background(), "enterprise-kb", "org", "u9", 9, types.OrgRoleEditor)
	require.NoError(t, err)
	assert.Equal(t, "share-enterprise-legacy", share.ID)
	assert.Equal(t, types.OrgRoleViewer, share.Permission)

	var stored types.KnowledgeBaseShare
	require.NoError(t, db.First(&stored, "id = ?", share.ID).Error)
	assert.Equal(t, types.OrgRoleViewer, stored.Permission)

	var forced int
	for _, entry := range audit.entries {
		if entry.Action == types.AuditActionKBSharePermissionForced {
			forced++
			var details map[string]any
			require.NoError(t, json.Unmarshal([]byte(entry.Details), &details))
			assert.Equal(t, "share_existing", details["operation"])
		}
	}
	assert.Equal(t, 1, forced)
}

func TestUpdateSharePermissionOnEnterpriseKBRewritesEditor(t *testing.T) {
	svc, db, audit := newPersonalShareHarness(t)
	seedEnterpriseKB(t, db)
	require.NoError(t, db.Create(&types.KnowledgeBaseShare{
		ID: "share-enterprise", KnowledgeBaseID: "enterprise-kb", OrganizationID: "org",
		SharedByUserID: "u9", SourceTenantID: 9, Permission: types.OrgRoleViewer,
	}).Error)

	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 9, UserID: "u9", Role: types.TenantRoleOwner,
	})
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleOwner)

	require.NoError(t, svc.UpdateSharePermission(
		ctx, "share-enterprise", types.OrgRoleEditor, "u9", 9))

	var stored types.KnowledgeBaseShare
	require.NoError(t, db.First(&stored, "id = ?", "share-enterprise").Error)
	assert.Equal(t, types.OrgRoleViewer, stored.Permission)

	var forced int
	for _, entry := range audit.entries {
		if entry.Action == types.AuditActionKBSharePermissionForced {
			forced++
			var details map[string]any
			require.NoError(t, json.Unmarshal([]byte(entry.Details), &details))
			assert.Equal(t, "update_permission", details["operation"])
		}
	}
	assert.Equal(t, 1, forced)
}

// Negative control: department KBs keep the requested editor permission.
func TestShareDepartmentKBKeepsEditor(t *testing.T) {
	svc, db, _ := newPersonalShareHarness(t)
	require.NoError(t, db.Create(&types.KnowledgeBaseShare{
		ID: "share-dept-editor", KnowledgeBaseID: "dept-kb", OrganizationID: "org",
		SharedByUserID: "u9", SourceTenantID: 9, Permission: types.OrgRoleViewer,
	}).Error)

	share, err := svc.ShareKnowledgeBase(
		context.Background(), "dept-kb", "org", "u9", 9, types.OrgRoleEditor)
	require.NoError(t, err)
	assert.Equal(t, types.OrgRoleEditor, share.Permission)
}

// A32③ ∩ A35：企业库共享记录即使是规则生效前留下的 editor，agent 写工具
// （kbWritableIDs → wiki 写）也必须拿不到写权限；层级判定负责拦，viewer
// 权限值只负责让旧路径（开关关闭）也不放行。
func TestEnterpriseEditorShareIsNotWritableThroughAgent(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.Tenant{}, &types.EnterpriseKBColumns{}))

	parent := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "root"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "dept", ParentID: &parent}).Error)
	require.NoError(t, db.Create(&types.EnterpriseKBColumns{
		ID: "kb-enterprise", TenantID: 1, CreatorID: "u-admin", Name: "enterprise",
		Hierarchy: "enterprise", DataLevel: "normal",
	}).Error)

	svc := &knowledgeBaseService{
		tenantRepo: repository.NewTenantRepository(db),
		enterpriseGates: access.EnterpriseGates{
			Meta: &tierMetaLookupAdapter{repo: repository.NewEnterpriseTierMetaRepository(db)},
			// 共享给部门后，读路径按 share 放行；写判定再叠加层级。
			ShareReadable: func(context.Context, string, uint64, types.OrgMemberRole) (bool, error) {
				return true, nil
			},
			Agreement: access.StaticAgreementGate{Signed: true},
		},
		enterpriseTierWriteGate: func(context.Context) bool { return true },
	}
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "u-emp", Role: types.TenantRoleContributor,
	}.Normalize())
	targets := types.SearchTargets{{KnowledgeBaseID: "kb-enterprise", TenantID: 1}}

	// A viewer share alone never writes, even on the legacy path.
	viewerShares := writableShareLookup{"kb-enterprise": types.OrgRoleViewer}
	require.Empty(t, kbWritableIDs(ctx, viewerShares, targets, true, nil))

	// A legacy editor share would write on the pre-A32 path...
	editorShares := writableShareLookup{"kb-enterprise": types.OrgRoleEditor}
	require.Equal(t, []string{"kb-enterprise"}, kbWritableIDs(ctx, editorShares, targets, true, nil))

	// ...but the A32 tier gate removes it for agent wiki writes (35 ∩ 33).
	require.Empty(t, kbWritableIDs(ctx, editorShares, targets, true, svc),
		"enterprise editor share must not grant agent write")
}

// Same intersection, but with the real share lookup (CheckTenantKBPermission)
// instead of a stub: a legacy editor share row still cannot grant agent write
// to an enterprise KB.
func TestEnterpriseEditorShareWithRealShareServiceIsNotWritable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{}, &types.Organization{}, &types.OrganizationTenantMember{},
		&types.KnowledgeBaseShare{},
	))
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN hierarchy VARCHAR(16) NOT NULL DEFAULT 'department'").Error)
	require.NoError(t, db.Exec(
		"ALTER TABLE knowledge_bases ADD COLUMN data_level VARCHAR(16) NOT NULL DEFAULT 'normal'").Error)

	parent := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "root"}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 2, Name: "dept", ParentID: &parent}).Error)
	require.NoError(t, db.Create(&types.KnowledgeBase{
		ID: "kb-enterprise", TenantID: 1, Name: "enterprise", CreatorID: "u-admin",
	}).Error)
	require.NoError(t, db.Exec(
		"UPDATE knowledge_bases SET hierarchy = 'enterprise' WHERE id = ?", "kb-enterprise").Error)
	require.NoError(t, db.Create(&types.Organization{
		ID: "org", Name: "Org", OwnerID: "u-admin", OwnerTenantID: 1,
	}).Error)
	for _, member := range []*types.OrganizationTenantMember{
		{ID: "m1", OrganizationID: "org", TenantID: 1, Role: types.OrgRoleAdmin},
		{ID: "m2", OrganizationID: "org", TenantID: 2, Role: types.OrgRoleEditor},
	} {
		require.NoError(t, db.Create(member).Error)
	}
	// Legacy editor share created before A32③.
	require.NoError(t, db.Create(&types.KnowledgeBaseShare{
		ID: "share-legacy-editor", KnowledgeBaseID: "kb-enterprise", OrganizationID: "org",
		SharedByUserID: "u-admin", SourceTenantID: 1, Permission: types.OrgRoleEditor,
	}).Error)

	tierMeta := repository.NewEnterpriseTierMetaRepository(db)
	shareSvc := NewKBShareService(
		repository.NewKBShareRepository(db),
		repository.NewOrganizationRepository(db),
		repository.NewKnowledgeBaseRepository(db),
		countZeroKGRepo{}, countZeroChunkRepo{}, nil, tierMeta,
	).(*kbShareService)

	kbs := &knowledgeBaseService{
		tenantRepo: repository.NewTenantRepository(db),
		enterpriseGates: access.EnterpriseGates{
			Meta: &tierMetaLookupAdapter{repo: tierMeta},
			ShareReadable: func(ctx context.Context, kbID string, _ uint64, _ types.OrgMemberRole) (bool, error) {
				role, shared, err := shareSvc.CheckTenantKBPermission(ctx, kbID, 2, types.TenantRoleContributor)
				return shared && role.HasPermission(types.OrgRoleViewer), err
			},
			Agreement: access.StaticAgreementGate{Signed: true},
		},
		enterpriseTierWriteGate: func(context.Context) bool { return true },
	}
	ctx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "u-emp", Role: types.TenantRoleContributor,
	}.Normalize())
	targets := types.SearchTargets{{KnowledgeBaseID: "kb-enterprise", TenantID: 1}}

	// The real share lookup grants editor on the legacy path...
	require.Equal(t, []string{"kb-enterprise"}, kbWritableIDs(ctx, shareSvc, targets, true, nil))
	// ...and the real tier gate still removes it.
	require.Empty(t, kbWritableIDs(ctx, shareSvc, targets, true, kbs),
		"real share row + real tier gate must not grant agent write")
}
