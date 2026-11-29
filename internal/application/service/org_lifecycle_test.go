package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/authrevocation"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type lifecycleHarness struct {
	db        *gorm.DB
	svc       interfaces.OrgLifecycleService
	userSvc   interfaces.UserService
	store     *authrevocation.Store
	auditStub *stubAuditService
}

func newLifecycleHarness(t *testing.T) *lifecycleHarness {
	t.Helper()
	t.Setenv("JWT_SECRET", "test-jwt-secret-157-at-least-32-chars!!")
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.Tenant{},
		&types.TenantMember{},
		&types.User{},
		&types.AuthToken{},
		&types.KnowledgeBase{},
		&types.Knowledge{},
		&types.Chunk{},
		&types.CustomAgent{},
		&types.KBBorrowGrant{},
		&types.KBBorrowRequest{},
		&types.DepartmentJoinRequest{},
		// 任务172/A67：个人技能也走同一套离职/调岗事务。
		&types.PersonalSkill{},
	))

	rootID := uint64(1)
	for _, ten := range []*types.Tenant{
		{ID: 1, Name: "风帆总公司", Status: types.DepartmentStatusActive},
		{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive},
		{ID: 12, Name: "市场部", ParentID: &rootID, Status: types.DepartmentStatusActive},
		{ID: 13, Name: "停用部门", ParentID: &rootID, Status: types.DepartmentStatusDisabled},
	} {
		require.NoError(t, db.Create(ten).Error)
	}

	now := time.Now().UTC()
	for _, u := range []*types.User{
		{ID: "admin-1", Username: "公司管理员", Email: "admin@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true, IsSystemAdmin: true},
		{ID: "dept-mgr", Username: "部门管理员张三", Email: "zhangsan@fengfan.local", PasswordHash: "x", TenantID: 11, IsActive: true},
		{ID: "emp-a", Username: "离职员工A", Email: "emp-a@fengfan.local", PasswordHash: "x", TenantID: 11, IsActive: true},
		{ID: "emp-b", Username: "主管李四", Email: "lisi@fengfan.local", PasswordHash: "x", TenantID: 12, IsActive: true},
	} {
		require.NoError(t, db.Create(u).Error)
	}

	for _, m := range []*types.TenantMember{
		{UserID: "admin-1", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "dept-mgr", TenantID: 11, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp-a", TenantID: 11, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now},
		{UserID: "emp-b", TenantID: 12, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now},
	} {
		require.NoError(t, db.Create(m).Error)
	}

	tenantRepo := repository.NewTenantRepository(db)
	memberRepo := repository.NewTenantMemberRepository(db)
	memberSvc := NewTenantMemberService(memberRepo, nil, nil, nil)
	userRepo := repository.NewUserRepository(db)
	tokenRepo := repository.NewAuthTokenRepository(db)
	auditStub := &stubAuditService{}
	store := authrevocation.NewStore(nil)

	userSvc := NewUserService(nil, userRepo, tokenRepo, NewTenantService(tenantRepo, nil, nil), memberSvc, nil)
	WireUserTokenRevocationStore(userSvc, store)

	svc := NewOrgLifecycleService(db, tenantRepo, memberSvc, auditStub, store)
	return &lifecycleHarness{
		db:        db,
		svc:       svc,
		userSvc:   userSvc,
		store:     store,
		auditStub: auditStub,
	}
}

func TestOrgLifecycleOffboardTransferAndInstantRevocation(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()

	// 给 emp-a 签发有效 JWT 与 RefreshToken
	var empA types.User
	require.NoError(t, h.db.Where("id = ?", "emp-a").First(&empA).Error)
	accessTok, refreshTok, err := h.userSvc.GenerateTokens(ctx, &empA)
	require.NoError(t, err)
	uBefore, _, err := h.userSvc.ValidateToken(ctx, accessTok)
	require.NoError(t, err)
	require.Equal(t, "emp-a", uBefore.ID)

	// 创建 emp-a 的个人知识库、文档、自定义智能体以及多类 kb_access_grants
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID:        "kb-emp-a",
		Name:      "A的个人库",
		Type:      "document",
		TenantID:  11,
		CreatorID: "emp-a",
		Hierarchy: types.KBHierarchyPersonal,
		DataLevel: types.DataLevelNormal,
	}).Error)
	require.NoError(t, h.db.Create(&types.Knowledge{
		ID:              "doc-emp-a",
		TenantID:        11,
		KnowledgeBaseID: "kb-emp-a",
		Type:            "file",
		Title:           "交接文档",
		Source:          "upload",
	}).Error)
	// 任务171/A67：显式 private —— 存量/新建智能体现在默认 department（部门公共
	// 资产，离职也留在原部门），要测「个人资产随离职移交」必须把可见性写明。
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID:         "agent-emp-a",
		Name:       "A的助手",
		TenantID:   11,
		CreatedBy:  "emp-a",
		IsBuiltin:  false,
		Visibility: types.AgentVisibilityPrivate,
	}).Error)

	uidA := "emp-a"
	dept11 := uint64(11)
	parentGrantID := "grant-dept-11"
	for _, g := range []*types.KBBorrowGrant{
		{ID: parentGrantID, KBID: "kb-dept-12", GrantKind: types.KBGrantKindBorrow, GranteeTenantID: &dept11, GrantedBy: "dept-mgr", Status: types.KBGrantStatusActive},
		{ID: "grant-borrow-a", KBID: "kb-dept-12", GrantKind: types.KBGrantKindBorrow, GranteeUserID: &uidA, GrantedBy: "emp-a", Status: types.KBGrantStatusActive},
		{ID: "grant-assign-a", KBID: "kb-dept-12", GrantKind: types.KBGrantKindAssign, GranteeUserID: &uidA, ParentGrantID: &parentGrantID, GrantedBy: "dept-mgr", Status: types.KBGrantStatusActive},
		{ID: "grant-share-from-a", KBID: "kb-emp-a", GrantKind: types.KBGrantKindShare, GranteeUserID: strPtr("dept-mgr"), GrantedBy: "emp-a", Status: types.KBGrantStatusActive},
	} {
		require.NoError(t, h.db.Create(g).Error)
	}

	caller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
	start := time.Now()
	res, err := h.svc.OffboardMember(ctx, caller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyTransfer,
		TargetUserID:  "emp-b",
		Reason:        "合同到期离职",
	})
	require.NoError(t, err)
	require.Less(t, time.Since(start), time.Second)
	assert.Equal(t, int64(3), res.RevokedGrantsCount)
	assert.Equal(t, []string{"kb-emp-a"}, res.TransferredKBIDs)
	assert.Equal(t, []string{"agent-emp-a"}, res.TransferredAgentIDs)

	// 旧 JWT 与 RefreshToken 在 1s 内即刻失效
	_, _, valErr := h.userSvc.ValidateToken(ctx, accessTok)
	require.Error(t, valErr)
	_, _, refErr := h.userSvc.RefreshToken(ctx, refreshTok)
	require.Error(t, refErr)

	// 用户置非活跃且写入吊销水位
	var reloaded types.User
	require.NoError(t, h.db.Where("id = ?", "emp-a").First(&reloaded).Error)
	assert.False(t, reloaded.IsActive)
	require.NotNil(t, reloaded.TokensRevokedAfter)

	// kb_access_grants 归零（部门级 parent grant 不误删）
	var activeUserGrants int64
	require.NoError(t, h.db.Model(&types.KBBorrowGrant{}).
		Where("status = ? AND (grantee_user_id = ? OR (granted_by = ? AND grant_kind = ?))",
			types.KBGrantStatusActive, "emp-a", "emp-a", types.KBGrantKindShare).
		Count(&activeUserGrants).Error)
	assert.Zero(t, activeUserGrants)

	// 个人库、文档与自定义智能体均移交到 emp-b（租户 12）
	var movedKB types.KnowledgeBase
	require.NoError(t, h.db.Where("id = ?", "kb-emp-a").First(&movedKB).Error)
	assert.Equal(t, "emp-b", movedKB.CreatorID)
	assert.Equal(t, uint64(12), movedKB.TenantID)

	var movedDoc types.Knowledge
	require.NoError(t, h.db.Where("id = ?", "doc-emp-a").First(&movedDoc).Error)
	assert.Equal(t, uint64(12), movedDoc.TenantID)

	var movedAgent types.CustomAgent
	require.NoError(t, h.db.Where("id = ?", "agent-emp-a").First(&movedAgent).Error)
	assert.Equal(t, "emp-b", movedAgent.CreatedBy)
	assert.Equal(t, uint64(12), movedAgent.TenantID)

	// 审计记录完整落库
	require.NotEmpty(t, h.auditStub.entries)
	lastAudit := h.auditStub.entries[len(h.auditStub.entries)-1]
	assert.Equal(t, types.AuditActionMemberOffboarded, lastAudit.Action)
	var details map[string]any
	require.NoError(t, json.Unmarshal(lastAudit.Details, &details))
	assert.Equal(t, "emp-b", details["target_recipient_user_id"])
	assert.Equal(t, float64(3), details["revoked_grants_count"])
}

func TestOrgLifecycleOffboardArchiveReadOnlyAndGuards(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	// 负对照：部门管理员 & 普通员工均 403
	for _, badCaller := range []types.Caller{
		{TenantID: 11, UserID: "dept-mgr", Role: types.TenantRoleAdmin},
		{TenantID: 11, UserID: "emp-a", Role: types.TenantRoleContributor},
	} {
		_, err := h.svc.OffboardMember(ctx, badCaller, "emp-a", &types.OffboardMemberRequest{
			AssetStrategy: types.OffboardAssetStrategyArchive,
		})
		requireForbiddenError(t, err)
		_, err = h.svc.TransferDepartment(ctx, badCaller, "emp-a", &types.TransferDepartmentRequest{
			TargetDepartmentID: 12,
		})
		requireForbiddenError(t, err)
	}

	// 防自杀 & 防停用最后一个根 owner
	_, err := h.svc.OffboardMember(ctx, adminCaller, "admin-1", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	requireAppCode(t, err, http.StatusBadRequest)

	require.NoError(t, h.db.Create(&types.User{
		ID: "admin-2", Username: "副管理员", Email: "admin2@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true,
	}).Error)
	require.NoError(t, h.db.Create(&types.TenantMember{
		UserID: "admin-2", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: time.Now(),
	}).Error)
	_, err = h.svc.OffboardMember(ctx, types.Caller{TenantID: 1, UserID: "admin-2", Role: types.TenantRoleAdmin}, "admin-1", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	requireAppCode(t, err, http.StatusConflict)

	// 归档只读策略：个人库 CreatorID 清空挂到根租户 1，自定义智能体 ArchivedReadOnly=true
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID: "kb-archive", Name: "我的笔记", Type: "document", TenantID: 11, CreatorID: "emp-a", Hierarchy: types.KBHierarchyPersonal,
	}).Error)
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-archive", Name: "我的智能体", TenantID: 11, CreatedBy: "emp-a", IsBuiltin: false,
		// 任务171/A67：个人私密资产才走归档；department 资产会留在部门里。
		Visibility: types.AgentVisibilityPrivate,
	}).Error)

	res, err := h.svc.OffboardMember(ctx, adminCaller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"kb-archive"}, res.ArchivedKBIDs)
	assert.Equal(t, []string{"ag-archive"}, res.ArchivedAgentIDs)

	var archivedKB types.KnowledgeBase
	require.NoError(t, h.db.Where("id = ?", "kb-archive").First(&archivedKB).Error)
	assert.Equal(t, "", archivedKB.CreatorID)
	assert.Equal(t, uint64(1), archivedKB.TenantID)
	assert.Contains(t, archivedKB.Name, "[已归档只读]")

	var archivedAgent types.CustomAgent
	require.NoError(t, h.db.Where("id = ?", "ag-archive").First(&archivedAgent).Error)
	assert.Equal(t, "", archivedAgent.CreatedBy)
	assert.Equal(t, uint64(1), archivedAgent.TenantID)
	assert.True(t, archivedAgent.Config.ArchivedReadOnly)

	// 归档只读智能体禁止再修改或删除
	agSvc := NewCustomAgentService(repository.NewCustomAgentRepository(h.db), nil, nil, nil, nil, nil, nil, nil)
	rootCtx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	_, updErr := agSvc.UpdateAgent(rootCtx, &types.CustomAgent{ID: "ag-archive", Name: "改名"}, nil, nil)
	requireForbiddenError(t, updErr)
	delErr := agSvc.DeleteAgent(rootCtx, "ag-archive")
	requireForbiddenError(t, delErr)
}

// 任务171/A67：可见性决定离职时智能体的去向。
//   - department（部门公共资产）：留在原部门，created_by 移交接收人，不进
//     TransferredAgentIDs / ArchivedAgentIDs；
//   - private（个人资产）：随策略移交或归档（由其它用例覆盖）。
//
// 这条是「存量智能体迁移后默认 department」的直接后果：一个全部门都在用的
// 助手不该因为创建者离职就从部门里消失。
func TestOrgLifecycleKeepsDepartmentAgentsInPlaceOnOffboard(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()

	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-dept-asset", Name: "部门制度助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityDepartment,
	}).Error)
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-personal", Name: "我的草稿助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityPrivate,
	}).Error)

	caller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
	res, err := h.svc.OffboardMember(ctx, caller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyTransfer,
		TargetUserID:  "emp-b",
		Reason:        "任务171验证",
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"ag-personal"}, res.TransferredAgentIDs,
		"only the personal agent follows its owner")
	assert.Contains(t, res.PreservedAgentIDs, "ag-dept-asset",
		"a department agent is workspace property and stays put")

	var kept types.CustomAgent
	require.NoError(t, h.db.Where("id = ?", "ag-dept-asset").First(&kept).Error)
	assert.Equal(t, uint64(11), kept.TenantID, "department agent must not be relocated")
	// 接收人 emp-b 不在该智能体所属租户 11，按既有语义 created_by 置空（只把
	// 所有权交给同部门的接收人）；关键是智能体本身留在部门、未被归档。
	assert.Empty(t, kept.CreatedBy, "a cross-department recipient does not take ownership")
	assert.False(t, kept.Config.ArchivedReadOnly, "a department agent is not archived on its creator's exit")
	assert.Equal(t, types.AgentVisibilityDepartment, kept.Visibility)
}

func TestOrgLifecycleTransferDepartmentRevokesOrKeepsGrants(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	// emp-a 在研发部 11 持有个人库及来自研发部 11 的再分配授权
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID: "kb-move", Name: "A个人库", Type: "document", TenantID: 11, CreatorID: "emp-a", Hierarchy: types.KBHierarchyPersonal,
	}).Error)
	uidA := "emp-a"
	dept11 := uint64(11)
	deptParentGrant := "grant-parent-11"
	require.NoError(t, h.db.Create(&types.KBBorrowGrant{
		ID: deptParentGrant, KBID: "kb-shared", GrantKind: types.KBGrantKindBorrow, GranteeTenantID: &dept11, GrantedBy: "dept-mgr", Status: types.KBGrantStatusActive,
	}).Error)
	require.NoError(t, h.db.Create(&types.KBBorrowGrant{
		ID: "grant-assign-old", KBID: "kb-shared", GrantKind: types.KBGrantKindAssign, GranteeUserID: &uidA, ParentGrantID: &deptParentGrant, GrantedBy: "dept-mgr", Status: types.KBGrantStatusActive,
	}).Error)

	// 调入停用部门应被拒绝
	_, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 13,
	})
	require.Error(t, err)

	// 默认收回原部门再分配授权并迁移到部门 12
	res, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID:      12,
		KeepOldDepartmentGrants: false,
		Role:                    "contributor",
		Reason:                  "跨部门支援转正",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(12), res.TargetDepartmentID)
	assert.Equal(t, int64(1), res.RevokedGrantsCount)
	assert.Equal(t, []string{"kb-move"}, res.MovedPersonalKBIDs)

	var empA types.User
	require.NoError(t, h.db.Where("id = ?", "emp-a").First(&empA).Error)
	assert.Equal(t, uint64(12), empA.TenantID)

	var oldGrant types.KBBorrowGrant
	require.NoError(t, h.db.Where("id = ?", "grant-assign-old").First(&oldGrant).Error)
	assert.Equal(t, types.KBGrantStatusRevoked, oldGrant.Status)

	// 再测试保留开关 keep_old_department_grants = true
	dept12 := uint64(12)
	parent12 := "grant-parent-12"
	require.NoError(t, h.db.Create(&types.KBBorrowGrant{
		ID: parent12, KBID: "kb-shared-2", GrantKind: types.KBGrantKindBorrow, GranteeTenantID: &dept12, GrantedBy: "emp-b", Status: types.KBGrantStatusActive,
	}).Error)
	require.NoError(t, h.db.Create(&types.KBBorrowGrant{
		ID: "grant-assign-keep", KBID: "kb-shared-2", GrantKind: types.KBGrantKindAssign, GranteeUserID: &uidA, ParentGrantID: &parent12, GrantedBy: "emp-b", Status: types.KBGrantStatusActive,
	}).Error)

	res2, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID:      11,
		KeepOldDepartmentGrants: true,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), res2.RevokedGrantsCount)

	var keptGrant types.KBBorrowGrant
	require.NoError(t, h.db.Where("id = ?", "grant-assign-keep").First(&keptGrant).Error)
	assert.Equal(t, types.KBGrantStatusActive, keptGrant.Status)
}

func TestOrgLifecycleTransferDepartmentSQLiteUniqueIndexRoundTripAndInactiveRevival(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	// Simulate SQLite production unique index on (user_id, tenant_id) without partial WHERE clause.
	require.NoError(t, h.db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_tenant_members_user_tenant_unique ON tenant_members(user_id, tenant_id)").Error)

	// 11 -> 12 -> 11 round-trip must succeed by reviving the soft-deleted row.
	_, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 12,
		Role:               "contributor",
	})
	require.NoError(t, err)

	resBack, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 11,
		Role:               "admin",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(11), resBack.TargetDepartmentID)

	// Inactive historical row in target department (dept 12) must also revive to active instead of failing UNIQUE constraint.
	updRes := h.db.Unscoped().Model(&types.TenantMember{}).
		Where("user_id = ? AND tenant_id = ?", "emp-a", uint64(12)).
		Updates(map[string]any{"deleted_at": nil, "status": "suspended"})
	require.NoError(t, updRes.Error)
	assert.Equal(t, int64(1), updRes.RowsAffected)
	resRevive, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 12,
		Role:               "viewer",
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(12), resRevive.TargetDepartmentID)

	var revived types.TenantMember
	require.NoError(t, h.db.Where("user_id = ? AND tenant_id = ?", "emp-a", uint64(12)).First(&revived).Error)
	assert.Equal(t, types.TenantMemberStatusActive, revived.Status)
	assert.Equal(t, types.TenantRoleViewer, revived.Role)
}

func TestOrgLifecycleOffboardPreventsPrivilegeEscalation(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	now := time.Now().UTC()

	// Create second root Owner (who is also a SystemAdmin) and a plain root Admin.
	require.NoError(t, h.db.Create(&types.User{
		ID: "owner-2", Username: "RootOwner2", Email: "owner2@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true, IsSystemAdmin: true,
	}).Error)
	require.NoError(t, h.db.Create(&types.User{
		ID: "root-admin-plain", Username: "RootAdmin", Email: "radmin@fengfan.local", PasswordHash: "x", TenantID: 1, IsActive: true, IsSystemAdmin: false,
	}).Error)
	require.NoError(t, h.db.Create(&types.User{
		ID: "sysadmin-2", Username: "SysAdmin2", Email: "sys2@fengfan.local", PasswordHash: "x", TenantID: 11, IsActive: true, IsSystemAdmin: true,
	}).Error)
	require.NoError(t, h.db.Create(&types.TenantMember{
		UserID: "owner-2", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive, JoinedAt: now,
	}).Error)
	require.NoError(t, h.db.Create(&types.TenantMember{
		UserID: "root-admin-plain", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive, JoinedAt: now,
	}).Error)
	require.NoError(t, h.db.Create(&types.TenantMember{
		UserID: "sysadmin-2", TenantID: 11, Role: types.TenantRoleContributor, Status: types.TenantMemberStatusActive, JoinedAt: now,
	}).Error)

	plainAdminCaller := types.Caller{TenantID: 1, UserID: "root-admin-plain", Role: types.TenantRoleAdmin}

	// Root Admin trying to offboard root Owner (even with 2 active root Owners) -> 403 Forbidden.
	_, err := h.svc.OffboardMember(ctx, plainAdminCaller, "owner-2", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	requireForbiddenError(t, err)

	// Root Admin (non-SystemAdmin) trying to offboard a SystemAdmin (even with 2+ SystemAdmins) -> 403 Forbidden.
	_, err = h.svc.OffboardMember(ctx, plainAdminCaller, "sysadmin-2", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	requireForbiddenError(t, err)
}

func TestOrgLifecycleTransferDepartmentRevokesOldTokenAndRelocatesToNewDept(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	var empBefore types.User
	require.NoError(t, h.db.Where("id = ?", "emp-a").First(&empBefore).Error)
	oldAccess, oldRefresh, err := h.userSvc.GenerateTokens(ctx, &empBefore)
	require.NoError(t, err)
	require.NoError(t, h.db.Create(&types.AuthToken{
		ID: "tok-tr-1", UserID: "emp-a", Token: oldAccess, TokenType: "access_token", ExpiresAt: time.Now().Add(time.Hour),
	}).Error)
	require.NoError(t, h.db.Create(&types.AuthToken{
		ID: "tok-tr-ref", UserID: "emp-a", Token: oldRefresh, TokenType: "refresh_token", ExpiresAt: time.Now().Add(time.Hour),
	}).Error)

	res, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 12,
	})
	require.NoError(t, err)
	assert.Equal(t, uint64(12), res.TargetDepartmentID)

	// Old JWT issued before transfer must be rejected with revocation watermark (401 on middleware, not 403 loop).
	_, _, valErr := h.userSvc.ValidateToken(ctx, oldAccess)
	require.Error(t, valErr)
	_, _, refErr := h.userSvc.RefreshToken(ctx, oldRefresh)
	require.Error(t, refErr)

	// User now belongs to target department 12.
	var empAfter types.User
	require.NoError(t, h.db.Where("id = ?", "emp-a").First(&empAfter).Error)
	assert.Equal(t, uint64(12), empAfter.TenantID)
	require.NotNil(t, empAfter.TokensRevokedAfter)
}

func TestOrgLifecyclePreservesSharedAgentsAndRelocatesWikiTables(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	require.NoError(t, h.db.Exec(`
		CREATE TABLE IF NOT EXISTS agent_shares (
			id TEXT PRIMARY KEY, agent_id TEXT, source_tenant_id INTEGER, organization_id TEXT,
			shared_by_user_id TEXT, permission TEXT, deleted_at DATETIME
		);
		CREATE TABLE IF NOT EXISTS wiki_folders (
			id TEXT PRIMARY KEY, tenant_id INTEGER, knowledge_base_id TEXT, name TEXT, updated_at DATETIME, deleted_at DATETIME
		);
		CREATE TABLE IF NOT EXISTS wiki_page_revisions (
			id TEXT PRIMARY KEY, tenant_id INTEGER, knowledge_base_id TEXT, page_id TEXT, slug TEXT, version INTEGER
		);
	`).Error)
	require.NoError(t, h.db.Create(&types.KnowledgeBase{
		ID: "kb-wiki", Name: "Wiki库", Type: "wiki", TenantID: 11, CreatorID: "emp-a", Hierarchy: types.KBHierarchyPersonal,
	}).Error)
	require.NoError(t, h.db.Exec(`INSERT INTO wiki_folders (id, tenant_id, knowledge_base_id, name) VALUES ('wf-1', 11, 'kb-wiki', 'Docs')`).Error)
	require.NoError(t, h.db.Exec(`INSERT INTO wiki_page_revisions (id, tenant_id, knowledge_base_id, page_id, slug, version) VALUES ('wpr-1', 11, 'kb-wiki', 'wp-1', 'home', 1)`).Error)

	// Shared dept agent vs unshared personal agent
	// 任务171/A67：部门共享资产（有 agent_shares 行，且可见性就是 department）
	// 与个人私密资产分道扬镳——前者留在原部门，后者随调岗搬走。
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-shared", Name: "部门共享助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityDepartment,
	}).Error)
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-private", Name: "个人私有助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityPrivate,
	}).Error)
	require.NoError(t, h.db.Exec(`INSERT INTO agent_shares (id, agent_id, source_tenant_id, organization_id, shared_by_user_id, permission) VALUES ('sh-1', 'ag-shared', 11, 'org-1', 'emp-a', 'viewer')`).Error)

	// Transfer emp-a 11 -> 12: shared agent stays at 11, private agent moves to 12, wiki child tables move to 12.
	trRes, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{TargetDepartmentID: 12})
	require.NoError(t, err)
	assert.Equal(t, []string{"ag-private"}, trRes.MovedCustomAgentIDs)
	assert.Equal(t, []string{"ag-shared"}, trRes.PreservedAgentIDs)

	var agShared, agPrivate types.CustomAgent
	require.NoError(t, h.db.Where("id = ?", "ag-shared").First(&agShared).Error)
	require.NoError(t, h.db.Where("id = ?", "ag-private").First(&agPrivate).Error)
	assert.Equal(t, uint64(11), agShared.TenantID)
	assert.Equal(t, uint64(12), agPrivate.TenantID)

	var wfTenant, wprTenant uint64
	require.NoError(t, h.db.Raw("SELECT tenant_id FROM wiki_folders WHERE id = 'wf-1'").Scan(&wfTenant).Error)
	require.NoError(t, h.db.Raw("SELECT tenant_id FROM wiki_page_revisions WHERE id = 'wpr-1'").Scan(&wprTenant).Error)
	assert.Equal(t, uint64(12), wfTenant)
	assert.Equal(t, uint64(12), wprTenant)

	// Now offboard emp-a (archive): shared agent at 11 keeps tenant_id=11, ArchivedReadOnly=false, agent_shares intact; private archived at root 1.
	offRes, err := h.svc.OffboardMember(ctx, adminCaller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ag-shared"}, offRes.PreservedAgentIDs)
	assert.Equal(t, []string{"ag-private"}, offRes.ArchivedAgentIDs)
	require.NoError(t, h.db.Where("id = ?", "ag-shared").First(&agShared).Error)
	assert.Equal(t, uint64(11), agShared.TenantID)
	assert.False(t, agShared.Config.ArchivedReadOnly)
	var shareCount int64
	require.NoError(t, h.db.Raw("SELECT count(*) FROM agent_shares WHERE id = 'sh-1' AND deleted_at IS NULL").Scan(&shareCount).Error)
	assert.Equal(t, int64(1), shareCount)

	// ArchivedReadOnly flag is stripped on CreateAgent/CopyAgent.
	agSvc := NewCustomAgentService(repository.NewCustomAgentRepository(h.db), nil, nil, nil, nil, nil, nil, nil)
	ctx12 := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(12))
	created, err := agSvc.CreateAgent(ctx12, &types.CustomAgent{
		Name:   "测试新建",
		Config: types.CustomAgentConfig{AgentMode: types.AgentModeQuickAnswer, ArchivedReadOnly: true},
	})
	require.NoError(t, err)
	assert.False(t, created.Config.ArchivedReadOnly)

	// ListCompanyMembers excludes inactive (offboarded) users.
	orgSvc := NewOrgStructureService(
		repository.NewTenantRepository(h.db), nil,
		NewTenantMemberService(repository.NewTenantMemberRepository(h.db), nil, nil, nil),
		&stubOrgEnabledSettings{}, nil, h.userSvc, nil, h.db,
	)
	members, err := orgSvc.ListCompanyMembers(ctx, adminCaller)
	require.NoError(t, err)
	for _, m := range members {
		assert.NotEqual(t, "emp-a", m.UserID)
	}
}

func TestOrgLifecycleCustomAgentWithDefaultRunnableByViewerAndSoftDeletedShare(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()
	adminCaller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}

	// Match PG/SQLite production schema: runnable_by_viewer defaults to TRUE and agent_shares exists.
	require.NoError(t, h.db.Exec(`
		ALTER TABLE custom_agents ADD COLUMN runnable_by_viewer BOOLEAN NOT NULL DEFAULT 1;
		CREATE TABLE IF NOT EXISTS agent_shares (
			id TEXT PRIMARY KEY, agent_id TEXT, source_tenant_id INTEGER, organization_id TEXT,
			shared_by_user_id TEXT, permission TEXT, deleted_at DATETIME
		);
	`).Error)

	// Unshared custom agents with default runnable_by_viewer = 1 + a soft-deleted share row
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-default-move", Name: "默认可运行迁移助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityPrivate,
	}).Error)
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-default-archive", Name: "默认可运行归档助手", TenantID: 11, CreatedBy: "emp-a",
		Visibility: types.AgentVisibilityPrivate,
	}).Error)
	require.NoError(t, h.db.Exec(`
		INSERT INTO agent_shares (id, agent_id, source_tenant_id, organization_id, shared_by_user_id, permission, deleted_at)
		VALUES
			('sh-del-1', 'ag-default-move', 11, 'org-1', 'emp-a', 'viewer', CURRENT_TIMESTAMP),
			('sh-del-2', 'ag-default-archive', 11, 'org-1', 'emp-a', 'viewer', CURRENT_TIMESTAMP)
	`).Error)

	// 1. Cross-department transfer moves both agents cleanly and purges soft-deleted share records.
	trRes, err := h.svc.TransferDepartment(ctx, adminCaller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 12,
	})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"ag-default-move", "ag-default-archive"}, trRes.MovedCustomAgentIDs)
	assert.Empty(t, trRes.PreservedAgentIDs)

	var delCount int64
	require.NoError(t, h.db.Raw("SELECT count(*) FROM agent_shares WHERE id IN ('sh-del-1', 'sh-del-2')").Scan(&delCount).Error)
	assert.Equal(t, int64(0), delCount)

	// 2. Offboard transfer hands ag-default-move cleanly to emp-b in dept 12.
	require.NoError(t, h.db.Model(&types.CustomAgent{}).Where("id = ?", "ag-default-archive").Update("created_by", "other-owner").Error)
	offTransfer, err := h.svc.OffboardMember(ctx, adminCaller, "emp-a", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyTransfer,
		TargetUserID:  "emp-b",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ag-default-move"}, offTransfer.TransferredAgentIDs)
	assert.Empty(t, offTransfer.PreservedAgentIDs)

	// 3. Offboard archive sets dept-mgr's default runnable_by_viewer=1 agent to read-only under root 1.
	require.NoError(t, h.db.Create(&types.CustomAgent{
		ID: "ag-mgr-archive", Name: "主管离职归档助手", TenantID: 11, CreatedBy: "dept-mgr",
		Visibility: types.AgentVisibilityPrivate,
	}).Error)
	offArchive, err := h.svc.OffboardMember(ctx, adminCaller, "dept-mgr", &types.OffboardMemberRequest{
		AssetStrategy: types.OffboardAssetStrategyArchive,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ag-mgr-archive"}, offArchive.ArchivedAgentIDs)
	assert.Empty(t, offArchive.PreservedAgentIDs)

	var archived types.CustomAgent
	require.NoError(t, h.db.Where("id = ?", "ag-mgr-archive").First(&archived).Error)
	assert.Equal(t, uint64(1), archived.TenantID)
	assert.True(t, archived.Config.ArchivedReadOnly)
}

// 任务172/A67：离职时名下个人技能一律软删。两种资产策略结论相同——个人技能
// 是某个人的工作笔记，不存在"交接给接收人"这回事。
func TestOrgLifecycleOffboardClearsPersonalSkills(t *testing.T) {
	for _, strategy := range []string{
		types.OffboardAssetStrategyTransfer,
		types.OffboardAssetStrategyArchive,
	} {
		t.Run(strategy, func(t *testing.T) {
			h := newLifecycleHarness(t)
			ctx := context.Background()

			require.NoError(t, h.db.Create(&types.PersonalSkill{
				ID: "ps-1", TenantID: 11, UserID: "emp-a",
				Name: "my-flow", Instructions: "正文", Enabled: true,
			}).Error)
			// 别人的个人技能绝不能被这次离职带走。
			require.NoError(t, h.db.Create(&types.PersonalSkill{
				ID: "ps-other", TenantID: 11, UserID: "dept-mgr",
				Name: "boss-flow", Instructions: "正文", Enabled: true,
			}).Error)

			caller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
			_, err := h.svc.OffboardMember(ctx, caller, "emp-a", &types.OffboardMemberRequest{
				AssetStrategy: strategy,
				TargetUserID:  "emp-b",
				Reason:        "任务172验证",
			})
			require.NoError(t, err)

			var gone types.PersonalSkill
			require.NoError(t, h.db.Unscoped().Where("id = ?", "ps-1").First(&gone).Error)
			assert.True(t, gone.DeletedAt.Valid, "the departing member's skill must be soft-deleted")

			var kept types.PersonalSkill
			require.NoError(t, h.db.Where("id = ?", "ps-other").First(&kept).Error)
			assert.False(t, kept.DeletedAt.Valid, "another member's skill must survive")
		})
	}
}

// 任务172/A67：调岗时个人技能随人迁到目标部门租户——与个人库、私密智能体
// 同一套语义。不迁的话新部门的上下文里查不到，旧部门的残留行又永远读不到。
func TestOrgLifecycleTransferMovesPersonalSkills(t *testing.T) {
	h := newLifecycleHarness(t)
	ctx := context.Background()

	require.NoError(t, h.db.Create(&types.PersonalSkill{
		ID: "ps-move", TenantID: 11, UserID: "emp-a",
		Name: "my-flow", Instructions: "正文", Enabled: true,
	}).Error)

	caller := types.Caller{TenantID: 1, UserID: "admin-1", Role: types.TenantRoleOwner}
	res, err := h.svc.TransferDepartment(ctx, caller, "emp-a", &types.TransferDepartmentRequest{
		TargetDepartmentID: 12,
		Role:               string(types.TenantRoleContributor),
		Reason:             "任务172验证",
	})
	require.NoError(t, err)
	require.Contains(t, res.FromDepartmentIDs, uint64(11))

	var moved types.PersonalSkill
	require.NoError(t, h.db.Where("id = ?", "ps-move").First(&moved).Error)
	assert.Equal(t, uint64(12), moved.TenantID, "the skill must follow its owner to the new department")
	assert.Equal(t, "emp-a", moved.UserID, "ownership does not change on a department move")
}

func requireForbiddenError(t *testing.T, err error) {
	t.Helper()
	requireAppCode(t, err, http.StatusForbidden)
}

func requireAppCode(t *testing.T, err error, want int) {
	t.Helper()
	require.Error(t, err)
	var appErr *werrors.AppError
	require.True(t, errors.As(err, &appErr), "expected AppError, got %T: %v", err, err)
	assert.Equal(t, want, appErr.HTTPCode)
}
