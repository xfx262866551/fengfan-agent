package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *orgUserStub) GetUserByEmail(_ context.Context, email string) (*types.User, error) {
	for _, u := range s.users {
		if u != nil && u.Email == email {
			return u, nil
		}
	}
	return nil, repository.ErrUserNotFound
}

func (s *orgUserStub) AdminCreateUser(
	_ context.Context, req *types.AdminCreateUserRequest, _ types.TenantProvisioningMode,
) (*types.User, string, error) {
	for _, existing := range s.users {
		if existing != nil && existing.Email == req.Email {
			return nil, "", ErrUserEmailExists
		}
		if existing != nil && existing.Username == req.Username {
			return nil, "", ErrUserUsernameExists
		}
	}
	u := &types.User{
		ID:       uuid.NewString(),
		Username: req.Username,
		Email:    req.Email,
		TenantID: 0,
		IsActive: true,
	}
	s.users[u.ID] = u
	genPwd := ""
	if req.Password == nil || *req.Password == "" {
		genPwd = "InitPass#2026"
	}
	return u, genPwd, nil
}

type orgOfficeNotifierStub struct {
	calls []string
}

func (s *orgOfficeNotifierStub) NotifyOrgChanged(companyTenantID uint64, reason string) {
	s.calls = append(s.calls, reason)
}

func TestUpdateDepartmentOfficeProfile(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	notifier := &orgOfficeNotifierStub{}
	svc.(*orgStructureService).SetOrgChangeNotifier(notifier)

	name := "研发与平台部"
	floor := 3
	updated, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{
		Name: &name,
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#12AbEf", FloorNo: floor, SortOrder: 7, ZoneStyle: "modern_glass",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, name, updated.Name)
	require.NotNil(t, updated.OfficeConfig)
	assert.Equal(t, floor, updated.OfficeConfig.FloorNo)
	assert.Equal(t, 7, updated.OfficeConfig.SortOrder)
	assert.Equal(t, []string{"department.updated:2"}, notifier.calls)

	var persisted types.Tenant
	require.NoError(t, db.First(&persisted, 2).Error)
	assert.Equal(t, name, persisted.Name)
	require.NotNil(t, persisted.OfficeConfig)
	assert.Equal(t, "#12AbEf", persisted.OfficeConfig.ZoneColor)

	audit := svc.(*orgStructureService).audit.(*stubAuditService)
	require.NotEmpty(t, audit.entries)
	assert.Equal(t, types.AuditActionDepartmentUpdated, audit.entries[len(audit.entries)-1].Action)
}

func TestUpdateDepartmentOfficeProfileRejectsNonCompanyAdmin(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	name := "非法改名"
	_, err := svc.UpdateDepartment(context.Background(), orgEmployeeCaller(), 2, types.DepartmentOfficeUpdate{Name: &name})
	requireForbidden(t, err)
}

func TestUpdateDepartmentOfficeProfileValidatesSpace(t *testing.T) {
	svc, _, _ := newOrgHarness(t, true)
	badColor := &types.TenantOfficeConfig{ZoneColor: "red", FloorNo: 1}
	_, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{OfficeConfig: badColor})
	require.Error(t, err)

	badFloor := &types.TenantOfficeConfig{ZoneColor: "#112233", FloorNo: 21}
	_, err = svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{OfficeConfig: badFloor})
	require.Error(t, err)
}

func TestUpdateDepartmentOfficeProfileRejectsDuplicateName(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	require.NoError(t, db.Create(&types.Tenant{ID: 3, Name: "市场部", ParentID: func() *uint64 { v := uint64(1); return &v }()}).Error)
	name := "市场部"
	_, err := svc.UpdateDepartment(context.Background(), orgAdminCaller(), 2, types.DepartmentOfficeUpdate{Name: &name})
	require.Error(t, err)
}

func TestListDepartmentsExposesOfficeConfigAndSeventhRoomAutoOverflowsTo2F(t *testing.T) {
	svc, _, db := newOrgHarness(t, true)
	ctx := context.Background()

	// Seed an older high-ID department (simulating seed IDs 11, 12) with nil OfficeConfig.
	parentID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 12, Name: "市场部", Status: types.DepartmentStatusActive, ParentID: &parentID,
	}).Error)

	// Root HQ (1) + Dept 2 + Dept 12 = 3 active rooms on 1F. Create 3 more to fill 1F (total 6 on 1F),
	// then create the 7th room — it MUST land on 2F with SortOrder > 12 so existing 1F rooms never get evicted!
	for _, nm := range []string{"产品部", "设计部", "运营部", "第七事业部"} {
		created, err := svc.CreateDepartment(ctx, orgAdminCaller(), nm)
		require.NoError(t, err)
		require.NotNil(t, created.OfficeConfig)
	}

	// Update color & style on root HQ (ID=1) while preserving brand fields, and update floor/style on Dept 2.
	require.NoError(t, db.Model(&types.Tenant{}).Where("id = ?", 1).Updates(&types.Tenant{
		OfficeConfig: &types.TenantOfficeConfig{
			BrandSlogan: "风帆领航", AccentColor: "#2563EB", ThemePreset: "modern_blue",
		},
	}).Error)
	_, err := svc.UpdateDepartment(ctx, orgAdminCaller(), 1, types.DepartmentOfficeUpdate{
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#EC8282", FloorNo: 1, SortOrder: 0, ZoneStyle: "executive_oak",
		},
	})
	require.NoError(t, err)
	var rootAfter types.Tenant
	require.NoError(t, db.First(&rootAfter, 1).Error)
	require.NotNil(t, rootAfter.OfficeConfig)
	assert.Equal(t, "风帆领航", rootAfter.OfficeConfig.BrandSlogan)
	assert.Equal(t, "#EC8282", rootAfter.OfficeConfig.ZoneColor)
	assert.Equal(t, "executive_oak", rootAfter.OfficeConfig.ZoneStyle)

	_, err = svc.UpdateDepartment(ctx, orgAdminCaller(), 2, types.DepartmentOfficeUpdate{
		OfficeConfig: &types.TenantOfficeConfig{
			ZoneColor: "#5FC29B", FloorNo: 2, SortOrder: 0, ZoneStyle: "tech_lab",
		},
	})
	require.NoError(t, err)

	list, err := svc.ListDepartments(ctx)
	require.NoError(t, err)
	byName := map[string]*types.DepartmentSummary{}
	for _, d := range list {
		byName[d.Name] = d
	}

	require.NotNil(t, byName["第七事业部"])
	require.NotNil(t, byName["第七事业部"].OfficeConfig)
	assert.Equal(t, 2, byName["第七事业部"].OfficeConfig.FloorNo, "7th room must auto-assign to 2F without evicting 1F rooms")
	assert.Greater(t, byName["第七事业部"].OfficeConfig.SortOrder, 12, "newly created room must sort after existing high-ID seed rooms")

	// Dept 2 in harness is named "研发部"
	var dept2 *types.DepartmentSummary
	for _, d := range list {
		if d.ID == 2 {
			dept2 = d
		}
	}
	require.NotNil(t, dept2)
	require.NotNil(t, dept2.OfficeConfig)
	assert.Equal(t, "#5FC29B", dept2.OfficeConfig.ZoneColor)
	assert.Equal(t, 2, dept2.OfficeConfig.FloorNo)
	assert.Equal(t, 0, dept2.OfficeConfig.SortOrder)
	assert.Equal(t, "tech_lab", dept2.OfficeConfig.ZoneStyle)
}

func requireHTTPCode(t *testing.T, err error, code int) {
	t.Helper()
	require.Error(t, err)
	var appErr *werrors.AppError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, code, appErr.HTTPCode, "expected HTTP %d, got %v", code, err)
}

func TestAddDepartmentMemberRBACAndClosedLoopMatrix(t *testing.T) {
	svc, kbStub, db := newOrgHarness(t, true)
	ctx := context.Background()

	// Create second active department (ID=3, 市场部) and an external company (ID=99).
	mktDept, err := svc.CreateDepartment(ctx, orgAdminCaller(), "市场部")
	require.NoError(t, err)
	require.NoError(t, db.Create(&types.Tenant{ID: 99, Name: "外部公司", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "outsider", TenantID: 99, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive,
	}).Error)

	// 1. Ordinary employee & Unassigned user -> 403 + rbac.access_denied audit.
	_, err = svc.AddDepartmentMember(ctx, orgEmployeeCaller(), 2, types.AddDepartmentMemberRequest{
		Email: "newbie@fengfan.local",
	})
	requireForbidden(t, err)

	_, err = svc.AddDepartmentMember(ctx, types.Caller{UserID: "newbie", TenantID: 0}, 2, types.AddDepartmentMemberRequest{
		Email: "newbie@fengfan.local",
	})
	requireForbidden(t, err)

	// 2. CompanyAdmin creates a brand-new system account and onboards into 研发部 (ID=2) atomically.
	createdRes, err := svc.AddDepartmentMember(ctx, orgAdminCaller(), 2, types.AddDepartmentMemberRequest{
		Email:         "zhouzimo@fengfan.local",
		Username:      "周子墨",
		CreateAccount: true,
		Role:          types.TenantRoleContributor,
		JobTitle:      "高级研发工程师",
		JobCategory:   types.JobCategoryEngineering,
	})
	require.NoError(t, err)
	assert.Equal(t, "周子墨", createdRes.Username)
	assert.Equal(t, "InitPass#2026", createdRes.GeneratedPassword)
	assert.Equal(t, uint64(2), createdRes.DepartmentID)

	var createdMember types.TenantMember
	require.NoError(t, db.Where("user_id = ? AND tenant_id = ?", createdRes.UserID, 2).First(&createdMember).Error)
	assert.Equal(t, "高级研发工程师", createdMember.JobTitle)
	assert.Equal(t, types.JobCategoryEngineering, createdMember.JobCategory)
	require.NotEmpty(t, kbStub.calls, "onboarding into a child department must provision default personal KB")

	// 3. Single-department invariant: adding an employee already in 研发部 (2) into 市场部 -> 409 Conflict.
	_, err = svc.AddDepartmentMember(ctx, orgAdminCaller(), mktDept.ID, types.AddDepartmentMemberRequest{
		Email: "emp@fengfan.local",
		Role:  types.TenantRoleContributor,
	})
	requireHTTPCode(t, err, 409)

	// 4. External company user cannot be pulled into our department -> 403 Forbidden.
	_, err = svc.AddDepartmentMember(ctx, orgAdminCaller(), 2, types.AddDepartmentMemberRequest{
		Email: "outsider@other.local",
		Role:  types.TenantRoleContributor,
	})
	requireForbidden(t, err)

	// 5. Appoint emp as DepartmentAdmin of 研发部 (ID=2), and seed a registered unassigned user + pending join request.
	_, err = svc.SetDepartmentManager(ctx, orgAdminCaller(), 2, "emp")
	require.NoError(t, err)
	deptAdminCaller := types.Caller{TenantID: 2, UserID: "emp", Role: types.TenantRoleAdmin}

	joinReq, err := svc.CreateJoinRequest(ctx, types.Caller{UserID: "newbie"}, 2, "申请加入研发部")
	require.NoError(t, err)

	// DepartmentAdmin negative controls:
	// 5a) Cross-department onboarding into 市场部 -> 403.
	_, err = svc.AddDepartmentMember(ctx, deptAdminCaller, mktDept.ID, types.AddDepartmentMemberRequest{
		Email: "newbie@fengfan.local",
	})
	requireForbidden(t, err)

	// 5b) Adding into company root HQ (ID=1) -> 403.
	_, err = svc.AddDepartmentMember(ctx, deptAdminCaller, 1, types.AddDepartmentMemberRequest{
		Email: "newbie@fengfan.local",
	})
	requireForbidden(t, err)

	// 5c) Creating a new system account -> 403 (CompanyAdmin-only).
	_, err = svc.AddDepartmentMember(ctx, deptAdminCaller, 2, types.AddDepartmentMemberRequest{
		Email:         "brandnew@fengfan.local",
		Username:      "越权建号",
		CreateAccount: true,
	})
	requireForbidden(t, err)

	// 5d) Appointing another department admin -> 403 (CompanyAdmin-only per A50①).
	_, err = svc.AddDepartmentMember(ctx, deptAdminCaller, 2, types.AddDepartmentMemberRequest{
		Email: "newbie@fengfan.local",
		Role:  types.TenantRoleAdmin,
	})
	requireForbidden(t, err)

	// 5e) Positive control: DepartmentAdmin onboards existing registered user into own department (ID=2) -> 200 + auto-closes pending join request!
	onboarded, err := svc.AddDepartmentMember(ctx, deptAdminCaller, 2, types.AddDepartmentMemberRequest{
		Email:    "newbie@fengfan.local",
		Role:     types.TenantRoleContributor,
		JobTitle: "前端工程师",
	})
	require.NoError(t, err)
	assert.Equal(t, "newbie", onboarded.UserID)
	assert.Empty(t, onboarded.GeneratedPassword)

	var updatedJoin types.DepartmentJoinRequest
	require.NoError(t, db.Where("id = ?", joinReq.ID).First(&updatedJoin).Error)
	assert.Equal(t, types.DepartmentJoinStatusApproved, updatedJoin.Status, "matching pending join request must be auto-closed on direct onboarding")

	// 6. Disabled department rejects onboarding -> 409 Conflict; after restore -> active again.
	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), mktDept.ID, types.DepartmentStatusDisabled)
	require.NoError(t, err)
	_, err = svc.AddDepartmentMember(ctx, orgAdminCaller(), mktDept.ID, types.AddDepartmentMemberRequest{
		Email:         "mktuser@fengfan.local",
		Username:      "市场专员",
		CreateAccount: true,
	})
	requireHTTPCode(t, err, 409)

	_, err = svc.SetDepartmentStatus(ctx, orgAdminCaller(), mktDept.ID, types.DepartmentStatusActive)
	require.NoError(t, err)
	mktMember, err := svc.AddDepartmentMember(ctx, orgAdminCaller(), mktDept.ID, types.AddDepartmentMemberRequest{
		Email:         "mktuser@fengfan.local",
		Username:      "市场专员",
		CreateAccount: true,
	})
	require.NoError(t, err)
	assert.Equal(t, mktDept.ID, mktMember.DepartmentID)
}

func TestOfficeAISeatMultiRoleRBACClosedLoop(t *testing.T) {
	_, _, db := newOrgHarness(t, true)
	require.NoError(t, db.AutoMigrate(&types.CustomAgent{}, &types.Automation{}))
	parentID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{
		ID: 3, Name: "市场部", Status: types.DepartmentStatusActive, ParentID: &parentID,
	}).Error)
	require.NoError(t, db.Create(&types.TenantMember{
		UserID: "dept_mgr", TenantID: 2, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive,
	}).Error)

	tenantRepo := repository.NewTenantRepository(db)
	auditStub := &stubAuditService{}
	memberSvc := NewTenantMemberService(repository.NewTenantMemberRepository(db), auditStub, nil, nil)
	collabSvc := NewOfficeCollaborationServiceForContainer(nil, memberSvc, nil, tenantRepo, auditStub)
	aiSvc := NewOfficeAISeatServiceForContainer(db, collabSvc, auditStub)

	// 1. Ordinary employee (emp in dept 2) cannot read or update AI seat config -> 403.
	empCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "emp", Role: types.TenantRoleContributor,
	})
	_, err := aiSvc.GetAISeats(empCtx, 2, 0)
	requireForbidden(t, err)
	_, err = aiSvc.UpdateAISeats(empCtx, 2, 0, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "越权AI"},
	})
	requireForbidden(t, err)

	// 2. DepartmentAdmin (dept_mgr in dept 2) can create & deploy shared AI in own dept 2,
	//    but gets 403 when targeting sibling dept 3 or root HQ 1.
	mgrCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "dept_mgr", Role: types.TenantRoleAdmin,
	})
	ownOpts, err := aiSvc.UpdateAISeats(mgrCtx, 2, 0, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "研发部代码审查员"},
	})
	require.NoError(t, err)
	require.Len(t, ownOpts.Agents, 1)
	assert.True(t, ownOpts.Agents[0].OfficeSeatEnabled)

	_, err = aiSvc.UpdateAISeats(mgrCtx, 2, 3, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "跨部门越权AI"},
	})
	require.ErrorIs(t, err, ErrOfficeForbidden)

	_, err = aiSvc.UpdateAISeats(mgrCtx, 1, 1, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "总部越权AI"},
	})
	require.ErrorIs(t, err, ErrOfficeForbidden)

	// 3. CompanyAdmin (admin in root 1) can deploy & remove AI seats on both root HQ (1) and child dept (3).
	compCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 1, UserID: "admin", Role: types.TenantRoleOwner,
	})
	hqOpts, err := aiSvc.UpdateAISeats(compCtx, 1, 1, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "总办经营参谋"},
	})
	require.NoError(t, err)
	require.Len(t, hqOpts.Agents, 1)

	mktOpts, err := aiSvc.UpdateAISeats(compCtx, 1, 3, types.OfficeAISeatUpdate{
		CreateAgent: &types.OfficeQuickSharedAgent{Name: "市场舆情哨兵"},
	})
	require.NoError(t, err)
	require.Len(t, mktOpts.Agents, 1)
	assert.True(t, mktOpts.Agents[0].OfficeSeatEnabled)

	// Unseat AI digital employee cleanly without deleting underlying shared agent.
	afterRemove, err := aiSvc.UpdateAISeats(compCtx, 1, 3, types.OfficeAISeatUpdate{
		AgentIDs: []string{}, AutomationIDs: []string{},
	})
	require.NoError(t, err)
	require.Len(t, afterRemove.Agents, 1)
	assert.False(t, afterRemove.Agents[0].OfficeSeatEnabled)
}
