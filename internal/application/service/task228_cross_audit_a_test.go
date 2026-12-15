package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func openTask228MemoryDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	if len(models) > 0 {
		require.NoError(t, db.AutoMigrate(models...))
	}
	return db
}

type task228RootMemberStub struct {
	rows map[string]map[uint64]*types.TenantMember
}

func (s *task228RootMemberStub) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	if s == nil || s.rows == nil {
		return nil, nil
	}
	if byTenant, ok := s.rows[userID]; ok {
		return byTenant[tenantID], nil
	}
	return nil, nil
}

// X-P0-03: DuplicateKnowledgeBase & CopyKnowledgeBase must enforce the KB hierarchy
// whitelist, preserving department/enterprise KBs for authorized managers while
// downgrading Contributor clones to personal KBs owned by the caller.
func TestTask228_KBDuplicateAndCopyEnforceHierarchyGate(t *testing.T) {
	_, db := kbHierarchyHarness(t, true)
	require.NoError(t, db.AutoMigrate(&types.KnowledgeBase{}))

	kbRepo := repository.NewKnowledgeBaseRepository(db)
	kbs := &knowledgeBaseService{
		repo: kbRepo,
		orgIdentityGate: newOrgIdentityGate(
			db,
			NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil),
			&orgFlagStub{enabled: true},
		),
	}

	sourceDeptKB := &types.KnowledgeBase{
		ID:          "src-dept-kb",
		Name:        "研发部规范库",
		Type:        types.KnowledgeBaseTypeDocument,
		TenantID:    2,
		CreatorID:   "dept-admin",
		Hierarchy:   types.KBHierarchyDepartment,
		Description: "部门规范",
	}
	sourceDeptKB.EnsureDefaults()
	require.NoError(t, kbRepo.CreateKnowledgeBase(context.Background(), sourceDeptKB))

	// 1. Department Admin duplicating a department KB keeps Hierarchy == department.
	deptAdminCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "dept-admin", Role: types.TenantRoleAdmin,
	})
	deptAdminCtx = context.WithValue(deptAdminCtx, types.TenantIDContextKey, uint64(2))
	deptAdminCtx = context.WithValue(deptAdminCtx, types.UserIDContextKey, "dept-admin")

	dupByAdmin, err := kbs.DuplicateKnowledgeBase(deptAdminCtx, sourceDeptKB.ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyDepartment, dupByAdmin.Hierarchy)
	assert.Equal(t, "dept-admin", dupByAdmin.CreatorID)

	// 2. Ordinary Contributor duplicating a department KB is downgraded to personal KB owned by emp.
	empCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 2, UserID: "emp", Role: types.TenantRoleContributor,
	})
	empCtx = context.WithValue(empCtx, types.TenantIDContextKey, uint64(2))
	empCtx = context.WithValue(empCtx, types.UserIDContextKey, "emp")

	dupByContributor, err := kbs.DuplicateKnowledgeBase(empCtx, sourceDeptKB.ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyPersonal, dupByContributor.Hierarchy,
		"Contributor must never mint a department KB via DuplicateKnowledgeBase")
	assert.Equal(t, "emp", dupByContributor.CreatorID)

	persistedDup, err := kbRepo.GetKnowledgeBaseByIDAndTenant(context.Background(), dupByContributor.ID, 2)
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyPersonal, persistedDup.Hierarchy)

	// 3. CopyKnowledgeBase (worker clone path): Department Admin keeps department; Contributor gets personal.
	adminCloneTarget := &types.KnowledgeBase{ID: "clone-target-admin", TenantID: 2, CreatorID: "dept-admin"}
	adminTaskCtx := (types.TaskInitiator{UserID: "dept-admin", Role: types.TenantRoleAdmin}).Apply(context.Background())
	adminTaskCtx = types.WithExecutionTenant(adminTaskCtx, 2)
	adminTaskCtx, err = access.WithKBTransferTask(
		adminTaskCtx, sourceDeptKB, adminCloneTarget, 2, access.KBTransferClone, "task-clone-admin", true,
	)
	require.NoError(t, err)
	_, clonedAdminKB, err := kbs.CopyKnowledgeBase(adminTaskCtx, sourceDeptKB.ID, adminCloneTarget.ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyDepartment, clonedAdminKB.Hierarchy)

	empCloneTarget := &types.KnowledgeBase{ID: "clone-target-emp", TenantID: 2, CreatorID: "emp"}
	empTaskCtx := (types.TaskInitiator{UserID: "emp", Role: types.TenantRoleContributor}).Apply(context.Background())
	empTaskCtx = types.WithExecutionTenant(empTaskCtx, 2)
	empTaskCtx, err = access.WithKBTransferTask(
		empTaskCtx, sourceDeptKB, empCloneTarget, 2, access.KBTransferClone, "task-clone-emp", true,
	)
	require.NoError(t, err)
	_, clonedEmpKB, err := kbs.CopyKnowledgeBase(empTaskCtx, sourceDeptKB.ID, empCloneTarget.ID)
	require.NoError(t, err)
	assert.Equal(t, types.KBHierarchyPersonal, clonedEmpKB.Hierarchy,
		"Contributor must never mint a department KB via CopyKnowledgeBase")
	assert.Equal(t, "emp", clonedEmpKB.CreatorID)
}

// X-P1-02 + X-P1-03: ExternalDataSourceService.Disable must enforce requireCompanyWrite,
// and requireCompanyWrite must recognize both SystemAdmin and active root Owner/Admin
// memberships when active workspace is a child department.
func TestTask228_ExternalDataSourceDisableAndRootMembership(t *testing.T) {
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	db := openTask228MemoryDB(t,
		&types.ExternalDataSource{},
		&types.ExternalDBTable{},
		&types.ExternalDBColumn{},
	)

	rootTenant := &types.Tenant{ID: 100}
	svc := NewExternalDataSourceService(
		repository.NewExternalDataSourceRepository(db),
		repository.NewExternalDBSchemaRepository(db),
		nil,
		&fakeCompanyTenants{root: rootTenant},
	)
	WithExternalDataSourceMemberLookup(svc, &task228RootMemberStub{
		rows: map[string]map[uint64]*types.TenantMember{
			"company-admin": {
				100: {UserID: "company-admin", TenantID: 100, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			},
		},
	})

	rootCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 100, UserID: "company-admin", Role: types.TenantRoleAdmin,
	})
	ds, err := svc.Create(rootCtx, 100, CreateExternalDataSourceInput{
		Name: "OA-Center", Driver: "postgres", Host: "127.0.0.1", Port: 5432,
		Database: "oa", Username: "reader", Password: testDSNPassword(),
	})
	require.NoError(t, err)
	okTrue := true
	require.NoError(t, db.Model(&types.ExternalDataSource{}).
		Where("id = ?", ds.ID).
		Updates(map[string]any{"enabled": true, "last_test_ok": &okTrue}).Error)

	// Negative: department-only admin (tenant 200, no root membership) cannot Disable!
	deptOnlyCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 200, UserID: "dept-only-admin", Role: types.TenantRoleAdmin,
	})
	err = svc.Disable(deptOnlyCtx, 200, ds.ID)
	require.Error(t, err, "department-only admin must be denied by Disable")

	// Positive 1: Company Admin currently switched into child department 200 can Disable root datasource!
	companyAdminInDeptCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 200, UserID: "company-admin", Role: types.TenantRoleAdmin,
	})
	require.NoError(t, svc.Disable(companyAdminInDeptCtx, 200, ds.ID))
	got, err := svc.Get(companyAdminInDeptCtx, 200, ds.ID)
	require.NoError(t, err)
	assert.False(t, got.Enabled)

	// Re-enable via SystemAdmin from child department 200, then Disable via SystemAdmin.
	sysAdminInDeptCtx := context.WithValue(deptOnlyCtx, types.SystemAdminContextKey, true)
	require.NoError(t, svc.Enable(sysAdminInDeptCtx, 200, ds.ID))
	require.NoError(t, svc.Disable(sysAdminInDeptCtx, 200, ds.ID))
}

type task228ModelRepoStub struct {
	interfaces.ModelRepository
	created []*types.Model
}

func (r *task228ModelRepoStub) List(_ context.Context, _ uint64, _ types.ModelType, _ types.ModelSource) ([]*types.Model, error) {
	return nil, nil
}

func (r *task228ModelRepoStub) Create(_ context.Context, model *types.Model) error {
	r.created = append(r.created, model)
	return nil
}

// X-P1-02 + X-P1-03: modelService.requireCompanyModelWrite allows SystemAdmin and
// active root Owner/Admin from child department workspace, binding created models to root.ID.
func TestTask228_ModelServiceCompanyWriteFromChildDeptAndSystemAdmin(t *testing.T) {
	modelRepo := &task228ModelRepoStub{}
	svc := NewModelService(
		modelRepo, nil, nil, nil, nil,
		&fakeCompanyTenants{root: &types.Tenant{ID: 1}},
	)
	WithModelServiceMemberLookup(svc, &task228RootMemberStub{
		rows: map[string]map[uint64]*types.TenantMember{
			"root-owner": {
				1: {UserID: "root-owner", TenantID: 1, Role: types.TenantRoleOwner, Status: types.TenantMemberStatusActive},
			},
		},
	})

	// Negative: department-only admin in tenant 11 -> 403.
	deptCtx := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "dept-admin", Role: types.TenantRoleAdmin,
	})
	deptCtx = context.WithValue(deptCtx, types.TenantIDContextKey, uint64(11))
	err := svc.CreateModel(deptCtx, &types.Model{
		Name: "dept-blocked-model", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	})
	require.Error(t, err)
	assert.Empty(t, modelRepo.created)

	// Positive 1: Company root owner currently in child dept 11 -> succeeds and binds TenantID = 1!
	rootOwnerInDept := types.WithCaller(context.Background(), types.Caller{
		TenantID: 11, UserID: "root-owner", Role: types.TenantRoleAdmin,
	})
	rootOwnerInDept = context.WithValue(rootOwnerInDept, types.TenantIDContextKey, uint64(11))
	require.NoError(t, svc.CreateModel(rootOwnerInDept, &types.Model{
		Name: "company-llm", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	}))
	require.Len(t, modelRepo.created, 1)
	assert.Equal(t, uint64(1), modelRepo.created[0].TenantID)

	// Positive 2: SystemAdmin in child dept 11 -> succeeds and binds TenantID = 1!
	sysAdminInDept := context.WithValue(deptCtx, types.SystemAdminContextKey, true)
	require.NoError(t, svc.CreateModel(sysAdminInDept, &types.Model{
		Name: "sysadmin-llm", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote,
	}))
	require.Len(t, modelRepo.created, 2)
	assert.Equal(t, uint64(1), modelRepo.created[1].TenantID)
}

// X-P1-02 + X-P1-03: KnowledgeQualityService, OrgStructureService, OrgLifecycleService,
// OfficeBrandService, and KBBorrowService honor root membership and IsSystemAdminFromContext.
func TestTask228_CompanyGlobalServicesHonorRootAdminAndSystemAdmin(t *testing.T) {
	// 1. KnowledgeQualityService: root admin in child department 2 & SystemAdmin in child department 2.
	qSvc, qRepo := newQualityService(t)
	qSvc.WithMemberLookup(&task228RootMemberStub{
		rows: map[string]map[uint64]*types.TenantMember{
			"root-admin": {
				1: {UserID: "root-admin", TenantID: 1, Role: types.TenantRoleAdmin, Status: types.TenantMemberStatusActive},
			},
		},
	})
	_, err := qSvc.ZeroHitDocs(context.Background(), types.Caller{
		TenantID: 2, UserID: "root-admin", Role: types.TenantRoleViewer,
	}, 30, 0, 50)
	require.NoError(t, err)
	require.Len(t, qRepo.scopes, 1)
	assert.ElementsMatch(t, []uint64{1, 2}, qRepo.scopes[0])

	sysCtx := context.WithValue(context.Background(), types.SystemAdminContextKey, true)
	_, err = qSvc.ZeroHitDocs(sysCtx, types.Caller{
		TenantID: 2, UserID: "sysadmin", Role: types.TenantRoleViewer,
	}, 30, 0, 50)
	require.NoError(t, err)
	require.Len(t, qRepo.scopes, 2)
	assert.ElementsMatch(t, []uint64{1, 2}, qRepo.scopes[1])

	// 2. OrgStructureService.IsCompanyAdmin, OrgLifecycleService.requireCompanyRootAdmin,
	// OfficeBrandService, and kbBorrowService.isCompanyRootAdmin with IsSystemAdminFromContext.
	db := openTask228MemoryDB(t, &types.Tenant{}, &types.TenantMember{})
	rootID := uint64(1)
	require.NoError(t, db.Create(&types.Tenant{ID: 1, Name: "风帆总部", Status: types.DepartmentStatusActive}).Error)
	require.NoError(t, db.Create(&types.Tenant{ID: 11, Name: "研发部", ParentID: &rootID, Status: types.DepartmentStatusActive}).Error)

	tenantRepo := repository.NewTenantRepository(db)
	memberSvc := NewTenantMemberService(repository.NewTenantMemberRepository(db), nil, nil, nil)
	tenantSvc := NewTenantService(tenantRepo, nil, nil)

	orgSvc := NewOrgStructureService(tenantRepo, tenantSvc, memberSvc, &orgFlagStub{enabled: true}, nil, nil, nil, db)
	sysCallerCtx := types.WithCaller(
		context.WithValue(context.Background(), types.SystemAdminContextKey, true),
		types.Caller{TenantID: 11, UserID: "sysadmin-no-membership", Role: types.TenantRoleViewer},
	)
	isComp, err := orgSvc.IsCompanyAdmin(sysCallerCtx, "sysadmin-no-membership")
	require.NoError(t, err)
	assert.True(t, isComp, "OrgStructureService.IsCompanyAdmin must honor SystemAdmin")
	otherIsComp, err := orgSvc.IsCompanyAdmin(sysCallerCtx, "ordinary-user")
	require.NoError(t, err)
	assert.False(t, otherIsComp, "SystemAdmin caller context must not elevate unrelated userID checks")

	lifecycleImpl := NewOrgLifecycleService(db, tenantRepo, memberSvc, nil, nil).(*orgLifecycleService)
	lRoot, lChildren, lMember, err := lifecycleImpl.requireCompanyRootAdmin(
		sysCallerCtx, types.Caller{TenantID: 11, UserID: "sysadmin-no-membership", Role: types.TenantRoleViewer},
	)
	require.NoError(t, err)
	require.NotNil(t, lRoot)
	assert.Equal(t, uint64(1), lRoot.ID)
	require.Len(t, lChildren, 1)
	require.NotNil(t, lMember, "synthetic membership must be non-nil for SystemAdmin")

	brandSvc := NewOfficeBrandServiceForContainer(tenantRepo, memberSvc, nil, nil, nil)
	brandName := "风帆新品牌"
	themePreset := "modern_blue"
	brand, err := brandSvc.UpdateBrand(
		sysCallerCtx,
		11,
		types.OfficeBrandUpdate{Name: &brandName, ThemePreset: &themePreset},
	)
	require.NoError(t, err)
	assert.Equal(t, "风帆新品牌", brand.Name)

	borrowImpl := &kbBorrowService{tenantRepo: tenantRepo, memberSvc: memberSvc}
	// R24: kbBorrowService.isCompanyAdmin was replaced by the root-bound
	// isCompanyRootAdmin (same SystemAdmin semantics, stricter membership check).
	assert.True(t, borrowImpl.isCompanyRootAdmin(sysCallerCtx, "sysadmin-no-membership"),
		"kbBorrowService.isCompanyRootAdmin must honor SystemAdmin")
	assert.False(t, borrowImpl.isCompanyRootAdmin(sysCallerCtx, "ordinary-user"),
		"SystemAdmin caller context must not elevate unrelated userID checks in kbBorrowService")
}

// X-P1-11: WikiPortalService returns ErrPortalUnauthorized (401) for anonymous
// company_auth/department_auth, strips [c001] citations in PortalPage/PortalSearch,
// and enforces KB + Document ACL scoping in AuthorizePortalFile.
func TestTask228_WikiPortalAuthCitationsAndFileACL(t *testing.T) {
	svc, db, _, _, pageStub := portalHarness(t)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))
	cloudSvc := NewCloudConnectorService(repository.NewCloudConnectorRepository(db), nil, nil, nil, nil)
	svc.WithDocumentACLChecker(cloudSvc)

	pageStub.pages["kb-dept11"] = []*types.WikiPage{
		{
			KnowledgeBaseID: "kb-dept11",
			Slug:            "public-guide",
			Title:           "报销说明",
			PageType:        "entity",
			Summary:         "报销流程摘要 [c001, c002]",
			Content:         "请按图示填写单据 [c001]：\n![报销图](local://11/exports/public-chart.png)\n完毕 [c010; c025]。",
			SourceRefs:      types.StringArray{"doc-public|报销.md"},
		},
		{
			KnowledgeBaseID: "kb-dept11",
			Slug:            "vip-secret",
			Title:           "高管机密",
			PageType:        "concept",
			Summary:         "受限摘要 [c003]",
			Content:         "受限架构图 ![机密图](local://11/exports/secret-arch.png) [c004]",
			SourceRefs:      types.StringArray{"doc-vip|机密.md"},
		},
	}
	require.NoError(t, db.Create(&types.KBDocumentACLRule{
		TenantID:        11,
		KnowledgeBaseID: "kb-dept11",
		KnowledgeID:     "doc-vip",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"user-vip"},
	}).Error)

	deptAdmin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	portal, err := svc.PublishPortal(deptAdmin, types.PortalPublishInput{
		KBID:       "kb-dept11",
		Title:      "研发门户",
		AccessMode: types.PortalAccessDepartment,
	})
	require.NoError(t, err)

	// 1. Anonymous request on department_auth -> ErrPortalUnauthorized (401), NOT 403.
	_, err = svc.ResolvePortalAccess(context.Background(), portal.Slug, "")
	require.ErrorIs(t, err, types.ErrPortalUnauthorized)
	_, _, err = svc.AuthorizePortalFile(context.Background(), portal.Slug, "", "local://11/exports/public-chart.png")
	require.ErrorIs(t, err, types.ErrPortalUnauthorized)

	// 2. Authenticated foreign-department user -> ErrPortalForbidden (403).
	foreignCaller := portalCallerCtx(12, "user-dept12", types.TenantRoleViewer)
	_, err = svc.ResolvePortalAccess(foreignCaller, portal.Slug, "")
	require.ErrorIs(t, err, types.ErrPortalForbidden)

	// 3. Citation stripping in PortalPage & PortalSearch without mutating stored page.
	normalCaller := portalCallerCtx(11, "user-normal", types.TenantRoleViewer)
	pCtx, err := svc.ResolvePortalAccess(normalCaller, portal.Slug, "")
	require.NoError(t, err)

	view, err := svc.PortalPage(normalCaller, pCtx, "public-guide")
	require.NoError(t, err)
	assert.Equal(t, "kb-dept11", view.KBID)
	assert.NotContains(t, view.Summary, "[c001")
	assert.NotContains(t, view.Content, "[c001")
	assert.NotContains(t, view.Content, "[c010")
	assert.Contains(t, view.Content, "local://11/exports/public-chart.png")
	assert.Contains(t, pageStub.pages["kb-dept11"][0].Content, "[c001]", "in-memory page must not be mutated")

	hits, err := svc.PortalSearch(normalCaller, pCtx, "单据", 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.NotContains(t, hits[0].Snippet, "[c001")

	// 4. AuthorizePortalFile: public image allowed; unreferenced image & restricted doc image denied for non-VIP!
	_, normRef, err := svc.AuthorizePortalFile(normalCaller, portal.Slug, "", "local://11/exports/public-chart.png")
	require.NoError(t, err)
	assert.Equal(t, "local://11/exports/public-chart.png", normRef)

	_, _, err = svc.AuthorizePortalFile(normalCaller, portal.Slug, "", "local://11/exports/unreferenced.png")
	require.ErrorIs(t, err, types.ErrPortalForbidden)

	_, _, err = svc.AuthorizePortalFile(normalCaller, portal.Slug, "", "local://11/exports/secret-arch.png")
	require.ErrorIs(t, err, types.ErrPortalForbidden, "image referenced only by ACL-denied page must be blocked")

	// Cross-KB URL smuggling must be blocked.
	_, _, err = svc.AuthorizePortalFile(normalCaller, portal.Slug, "", "/api/v1/knowledge-bases/kb-dept12/files?file_path=local%3A%2F%2F11%2Fexports%2Fpublic-chart.png")
	require.ErrorIs(t, err, types.ErrPortalForbidden)

	// Whitelisted VIP user on department_auth CAN access restricted doc image.
	vipCaller := portalCallerCtx(11, "user-vip", types.TenantRoleViewer)
	_, normSecret, err := svc.AuthorizePortalFile(vipCaller, portal.Slug, "", "local://11/exports/secret-arch.png")
	require.NoError(t, err)
	assert.Equal(t, "local://11/exports/secret-arch.png", normSecret)

	// scoped_token portal: public image allowed with valid token, restricted doc image ALWAYS blocked!
	issue, err := svc.RotateToken(deptAdmin, "kb-dept11", nil)
	require.NoError(t, err)
	_, _, err = svc.AuthorizePortalFile(context.Background(), portal.Slug, issue.Token, "local://11/exports/public-chart.png")
	require.NoError(t, err)
	_, _, err = svc.AuthorizePortalFile(vipCaller, portal.Slug, issue.Token, "local://11/exports/secret-arch.png")
	require.ErrorIs(t, err, types.ErrPortalForbidden, "scoped_token must never expose restricted doc files")
}
