package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
) // --- 测试替身 ---

// fakePromptTemplateRepo 是内存版模板仓库，只为让 service 的权限判定可测。
type fakePromptTemplateRepo struct {
	rows     map[string]*types.PromptTemplateEntity
	seq      int
	lastList struct {
		companyID    uint64
		departmentID uint64
		userID       string
	}
}

func newFakePromptTemplateRepo() *fakePromptTemplateRepo {
	return &fakePromptTemplateRepo{rows: map[string]*types.PromptTemplateEntity{}}
}

func (f *fakePromptTemplateRepo) Create(_ context.Context, row *types.PromptTemplateEntity) error {
	f.seq++
	row.ID = "tpl-" + string(rune('a'+f.seq))
	f.rows[row.ID] = row
	return nil
}

func (f *fakePromptTemplateRepo) Update(_ context.Context, row *types.PromptTemplateEntity) error {
	if _, ok := f.rows[row.ID]; !ok {
		return repository.ErrPromptTemplateNotFound
	}
	f.rows[row.ID] = row
	return nil
}

func (f *fakePromptTemplateRepo) SoftDelete(_ context.Context, id string) error {
	if _, ok := f.rows[id]; !ok {
		return repository.ErrPromptTemplateNotFound
	}
	delete(f.rows, id)
	return nil
}

func (f *fakePromptTemplateRepo) GetByID(_ context.Context, id string) (*types.PromptTemplateEntity, error) {
	row, ok := f.rows[id]
	if !ok {
		return nil, repository.ErrPromptTemplateNotFound
	}
	return row, nil
}

func (f *fakePromptTemplateRepo) ListVisible(
	_ context.Context, companyTenantID, departmentTenantID uint64, userID string,
) ([]*types.PromptTemplateEntity, error) {
	f.lastList.companyID = companyTenantID
	f.lastList.departmentID = departmentTenantID
	f.lastList.userID = userID
	out := make([]*types.PromptTemplateEntity, 0, len(f.rows))
	for _, row := range f.rows {
		switch types.PromptTemplateScope(row.Scope) {
		case types.PromptTemplateScopeCompany:
			if row.TenantID == companyTenantID {
				out = append(out, row)
			}
		case types.PromptTemplateScopeDepartment:
			if departmentTenantID != 0 && row.DepartmentTenantID != nil &&
				*row.DepartmentTenantID == departmentTenantID {
				out = append(out, row)
			}
		case types.PromptTemplateScopePersonal:
			if row.OwnerUserID == userID {
				out = append(out, row)
			}
		}
	}
	return out, nil
}

func (f *fakePromptTemplateRepo) ListByScope(
	_ context.Context, _ types.PromptTemplateScope, _, _ uint64,
) ([]*types.PromptTemplateEntity, error) {
	return nil, nil
}

// fakeScenarioCardRepo 是内存版卡片仓库。
type fakeScenarioCardRepo struct {
	rows map[string]*types.WorkspaceScenarioCardEntity
	seq  int
}

func newFakeScenarioCardRepo() *fakeScenarioCardRepo {
	return &fakeScenarioCardRepo{rows: map[string]*types.WorkspaceScenarioCardEntity{}}
}

func (f *fakeScenarioCardRepo) Create(_ context.Context, row *types.WorkspaceScenarioCardEntity) error {
	f.seq++
	row.ID = "card-" + string(rune('a'+f.seq))
	f.rows[row.ID] = row
	return nil
}

func (f *fakeScenarioCardRepo) Update(_ context.Context, row *types.WorkspaceScenarioCardEntity) error {
	if _, ok := f.rows[row.ID]; !ok {
		return repository.ErrScenarioCardNotFound
	}
	f.rows[row.ID] = row
	return nil
}

func (f *fakeScenarioCardRepo) SoftDelete(_ context.Context, id string) error {
	if _, ok := f.rows[id]; !ok {
		return repository.ErrScenarioCardNotFound
	}
	delete(f.rows, id)
	return nil
}

func (f *fakeScenarioCardRepo) GetByID(_ context.Context, id string) (*types.WorkspaceScenarioCardEntity, error) {
	row, ok := f.rows[id]
	if !ok {
		return nil, repository.ErrScenarioCardNotFound
	}
	return row, nil
}

func (f *fakeScenarioCardRepo) ListEnabled(
	_ context.Context, tenantID uint64,
) ([]*types.WorkspaceScenarioCardEntity, error) {
	out := make([]*types.WorkspaceScenarioCardEntity, 0, len(f.rows))
	for _, row := range f.rows {
		if row.TenantID == tenantID && row.Enabled {
			out = append(out, row)
		}
	}
	return out, nil
}

func (f *fakeScenarioCardRepo) ListByTenant(
	_ context.Context, tenantID uint64,
) ([]*types.WorkspaceScenarioCardEntity, error) {
	out := make([]*types.WorkspaceScenarioCardEntity, 0, len(f.rows))
	for _, row := range f.rows {
		if row.TenantID == tenantID {
			out = append(out, row)
		}
	}
	return out, nil
}

// fakeOrgService 让测试直接声明「谁是公司管理员 / 谁是某部门管理员」。
// 因为 service 只依赖两方法的小接口，这里不需要再补二十个空实现。
type fakeOrgService struct {
	companyAdmins    map[string]bool
	departmentAdmins map[string]map[uint64]bool
}

func (f *fakeOrgService) IsCompanyAdmin(_ context.Context, userID string) (bool, error) {
	return f.companyAdmins[userID], nil
}

func (f *fakeOrgService) IsDepartmentManager(_ context.Context, userID string, deptID uint64) (bool, error) {
	if m, ok := f.departmentAdmins[userID]; ok {
		return m[deptID], nil
	}
	return false, nil
}

// fakeTenantRepo 只关心 GetTenantByID 的父子关系。
type fakeTenantRepo struct {
	tenants map[uint64]*types.Tenant
}

func (f *fakeTenantRepo) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := f.tenants[id]; ok {
		return t, nil
	}
	return nil, errors.New("tenant not found")
}

// --- 夹具 ---

const (
	testRootTenant  = uint64(1)
	testDeptATenant = uint64(11)
	testDeptBTenant = uint64(12)

	userCompanyAdmin = "u-company-admin"
	userDeptAAdmin   = "u-dept-a-admin"
	userEmployeeA    = "u-employee-a"
	userEmployeeB    = "u-employee-b"
)

func newPromptTemplateServiceWithFakes() (*PromptTemplateService, *fakePromptTemplateRepo, *fakeScenarioCardRepo) {
	rootID := testRootTenant
	repo := newFakePromptTemplateRepo()
	cards := newFakeScenarioCardRepo()
	svc := newPromptTemplateServiceForTest(
		repo,
		cards,
		&fakeOrgService{
			companyAdmins: map[string]bool{userCompanyAdmin: true},
			departmentAdmins: map[string]map[uint64]bool{
				userDeptAAdmin: {testDeptATenant: true},
			},
		},
		&fakeTenantRepo{tenants: map[uint64]*types.Tenant{
			testRootTenant:  {ID: testRootTenant},
			testDeptATenant: {ID: testDeptATenant, ParentID: &rootID},
			testDeptBTenant: {ID: testDeptBTenant, ParentID: &rootID},
		}},
	)
	return svc, repo, cards
}

func isForbidden(err error) bool {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.HTTPCode == 403
	}
	return false
}

func isUnauthorized(err error) bool {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.HTTPCode == 401
	}
	return false
}

func isValidation(err error) bool {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		return appErr.HTTPCode == 400
	}
	return false
}

// --- 负对照：越权一律 403 ---

// 员工建公司级模板必须 403：否则任何人一次 POST 就能向全公司注入提示词。
func TestPromptTemplateEmployeeCannotCreateCompanyTemplate(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}

	_, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope: string(types.PromptTemplateScopeCompany),
		Title: "越权公司模板",
		Body:  "正文",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "员工建公司级模板必须 403，实际: %v", err)
}

// 员工建部门级模板必须 403。
func TestPromptTemplateEmployeeCannotCreateDepartmentTemplate(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	deptID := uint64(testDeptATenant)

	_, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope:              string(types.PromptTemplateScopeDepartment),
		DepartmentTenantID: &deptID,
		Title:              "越权部门模板",
		Body:               "正文",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "员工建部门级模板必须 403，实际: %v", err)
}

// 部门 A 的管理员不能给部门 B 建模板（跨部门 403）。
func TestPromptTemplateDeptACannotCreateForDeptB(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userDeptAAdmin}
	deptB := uint64(testDeptBTenant)

	_, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope:              string(types.PromptTemplateScopeDepartment),
		DepartmentTenantID: &deptB,
		Title:              "跨部门模板",
		Body:               "正文",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "A 部门管理员给 B 部门建模板必须 403，实际: %v", err)
}

// 部门管理员不能改公司级模板。
func TestPromptTemplateDeptAdminCannotUpdateCompanyTemplate(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	companyRow := &types.PromptTemplateEntity{
		ID: "tpl-company", TenantID: testRootTenant,
		Scope: string(types.PromptTemplateScopeCompany),
		Title: "公司模板", Body: "正文", Enabled: true,
	}
	repo.rows[companyRow.ID] = companyRow

	caller := types.Caller{TenantID: testDeptATenant, UserID: userDeptAAdmin}
	_, err := svc.Update(context.Background(), caller, "tpl-company", PromptTemplateInput{
		Title: "篡改后的标题",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "部门管理员改公司级模板必须 403，实际: %v", err)

	// 负对照：原记录未被改动。
	require.Equal(t, "公司模板", repo.rows["tpl-company"].Title)
}

// 员工不能改别人的个人模板。
func TestPromptTemplateEmployeeCannotUpdateOthersPersonalTemplate(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	personal := &types.PromptTemplateEntity{
		ID: "tpl-personal", TenantID: testDeptATenant,
		Scope:       string(types.PromptTemplateScopePersonal),
		OwnerUserID: userEmployeeB,
		Title:       "B 的个人模板", Body: "正文", Enabled: true,
	}
	repo.rows[personal.ID] = personal

	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	_, err := svc.Update(context.Background(), caller, "tpl-personal", PromptTemplateInput{
		Title: "A 想改 B 的",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "改他人个人模板必须 403，实际: %v", err)
	require.Equal(t, "B 的个人模板", repo.rows["tpl-personal"].Title)
}

// 员工不能删别人的个人模板。
func TestPromptTemplateEmployeeCannotDeleteOthersPersonalTemplate(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	repo.rows["tpl-b"] = &types.PromptTemplateEntity{
		ID: "tpl-b", TenantID: testDeptATenant,
		Scope:       string(types.PromptTemplateScopePersonal),
		OwnerUserID: userEmployeeB, Title: "B 的", Body: "正文", Enabled: true,
	}
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	err := svc.Delete(context.Background(), caller, "tpl-b")
	require.Error(t, err)
	require.True(t, isForbidden(err))
	require.Contains(t, repo.rows, "tpl-b", "越权删除后记录必须还在")
}

// 未登录调用一律 401（而不是 403）：区分「没登录」与「登录了但没权限」。
func TestPromptTemplateAnonymousGetsUnauthorized(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	_, err := svc.Create(context.Background(), types.Caller{}, PromptTemplateInput{
		Scope: string(types.PromptTemplateScopePersonal),
		Title: "匿名", Body: "正文",
	})
	require.Error(t, err)
	require.True(t, isUnauthorized(err), "未登录必须 401，实际: %v", err)

	_, err = svc.ListVisible(context.Background(), types.Caller{})
	require.Error(t, err)
	require.True(t, isUnauthorized(err))
}

// 未知 scope 必须 400，不能静默落成个人模板。
func TestPromptTemplateRejectsUnknownScope(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	for _, scope := range []string{"companyy", "dept", "", "public"} {
		_, err := svc.Create(context.Background(), caller, PromptTemplateInput{
			Scope: scope, Title: "x", Body: "y",
		})
		require.Error(t, err, "scope=%q 必须被拒绝", scope)
		require.True(t, isValidation(err), "scope=%q 应返回 400，实际: %v", scope, err)
	}
}

// --- 正对照：有权限的路径要能走通 ---

// 员工建个人模板应成功，且归属被强制成自己、部门为空。
func TestPromptTemplateEmployeeCreatesPersonalTemplate(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	// 请求体里塞一个别的部门，服务端必须忽略。
	otherDept := uint64(testDeptBTenant)

	row, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope:              string(types.PromptTemplateScopePersonal),
		DepartmentTenantID: &otherDept,
		Title:              "我的周报模板",
		Body:               "请帮我写一份 {{周期}} 的周报，重点说明 {{重点事项}}",
	})
	require.NoError(t, err)
	require.Equal(t, userEmployeeA, row.OwnerUserID)
	require.Nil(t, row.DepartmentTenantID, "个人模板不得带部门归属")
	require.Equal(t, `["周期","重点事项"]`, row.Variables)
	require.Contains(t, repo.rows, row.ID)
}

// 公司管理员建公司级模板：归属被强制成根租户，即使调用者当前在部门里。
func TestPromptTemplateCompanyAdminCreatesCompanyTemplate(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	// 公司管理员当前在 A 部门租户下工作，但公司级模板必须落到根租户。
	caller := types.Caller{TenantID: testDeptATenant, UserID: userCompanyAdmin}

	row, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope: string(types.PromptTemplateScopeCompany),
		Title: "全公司公文模板",
		Body:  "起草一份关于 {{事由}} 的通知",
	})
	require.NoError(t, err)
	require.Equal(t, testRootTenant, row.TenantID, "公司级模板必须落根租户")
	require.Equal(t, `["事由"]`, row.Variables)
}

// 部门管理员建本部门模板应成功。
func TestPromptTemplateDeptAdminCreatesOwnDepartmentTemplate(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userDeptAAdmin}
	deptA := uint64(testDeptATenant)

	row, err := svc.Create(context.Background(), caller, PromptTemplateInput{
		Scope:              string(types.PromptTemplateScopeDepartment),
		DepartmentTenantID: &deptA,
		Title:              "研发部评审模板",
		Body:               "评审 {{模块名}} 的设计方案",
	})
	require.NoError(t, err)
	require.NotNil(t, row.DepartmentTenantID)
	require.Equal(t, testDeptATenant, *row.DepartmentTenantID)
}

// --- 可见性：A 部门看不到 B 部门的模板 ---

func TestPromptTemplateVisibilityIsolatesDepartments(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	deptA := uint64(testDeptATenant)
	deptB := uint64(testDeptBTenant)
	repo.rows["company-1"] = &types.PromptTemplateEntity{
		ID: "company-1", TenantID: testRootTenant,
		Scope: string(types.PromptTemplateScopeCompany), Title: "公司模板", Enabled: true,
	}
	repo.rows["dept-a-1"] = &types.PromptTemplateEntity{
		ID: "dept-a-1", TenantID: testDeptATenant, DepartmentTenantID: &deptA,
		Scope: string(types.PromptTemplateScopeDepartment), Title: "A 部门模板", Enabled: true,
	}
	repo.rows["dept-b-1"] = &types.PromptTemplateEntity{
		ID: "dept-b-1", TenantID: testDeptBTenant, DepartmentTenantID: &deptB,
		Scope: string(types.PromptTemplateScopeDepartment), Title: "B 部门模板", Enabled: true,
	}
	repo.rows["personal-a"] = &types.PromptTemplateEntity{
		ID: "personal-a", TenantID: testDeptATenant,
		Scope: string(types.PromptTemplateScopePersonal), OwnerUserID: userEmployeeA,
		Title: "A 的个人模板", Enabled: true,
	}
	repo.rows["personal-b"] = &types.PromptTemplateEntity{
		ID: "personal-b", TenantID: testDeptATenant,
		Scope: string(types.PromptTemplateScopePersonal), OwnerUserID: userEmployeeB,
		Title: "B 的个人模板", Enabled: true,
	}

	// A 部门员工：应看到 公司 + A 部门 + 自己的个人，看不到 B 部门与 B 的个人。
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	rows, err := svc.ListVisible(context.Background(), caller)
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, r := range rows {
		ids[r.ID] = true
	}
	require.True(t, ids["company-1"], "公司模板必须可见")
	require.True(t, ids["dept-a-1"], "本部门模板必须可见")
	require.True(t, ids["personal-a"], "自己的个人模板必须可见")
	require.False(t, ids["dept-b-1"], "B 部门模板不得可见（负对照）")
	require.False(t, ids["personal-b"], "他人个人模板不得可见（负对照）")
}

// 公司管理员在根租户下工作时，不应因为「没有所属部门」而误看到某个部门的模板。
func TestPromptTemplateCompanyAdminSeesNoDepartmentTemplates(t *testing.T) {
	svc, repo, _ := newPromptTemplateServiceWithFakes()
	deptA := uint64(testDeptATenant)
	repo.rows["dept-a-1"] = &types.PromptTemplateEntity{
		ID: "dept-a-1", TenantID: testDeptATenant, DepartmentTenantID: &deptA,
		Scope: string(types.PromptTemplateScopeDepartment), Title: "A 部门模板", Enabled: true,
	}
	caller := types.Caller{TenantID: testRootTenant, UserID: userCompanyAdmin}
	rows, err := svc.ListVisible(context.Background(), caller)
	require.NoError(t, err)
	for _, r := range rows {
		require.NotEqual(t, "dept-a-1", r.ID, "根租户身份不应看到具体部门模板")
	}
	require.Zero(t, repo.lastList.departmentID, "根租户身份 departmentID 必须为 0")
}

// --- 场景卡：回退与越权 ---

// 部门配了卡就用部门的；没配回退公司；都没有返回 default 让前端用自己的默认 4 卡。
func TestScenarioCardFallbackChain(t *testing.T) {
	svc, _, cards := newPromptTemplateServiceWithFakes()
	deptCaller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}

	// 1) 都没配 → default
	rows, source, err := svc.ListEffectiveCards(context.Background(), deptCaller)
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Equal(t, "default", source)

	// 2) 只配公司 → company
	cards.rows["c1"] = &types.WorkspaceScenarioCardEntity{
		ID: "c1", TenantID: testRootTenant, Title: "公司卡", Prompt: "公司提示", Enabled: true,
	}
	rows, source, err = svc.ListEffectiveCards(context.Background(), deptCaller)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "company", source)

	// 3) 部门也配了 → 用部门的（覆盖而非合并）
	cards.rows["c2"] = &types.WorkspaceScenarioCardEntity{
		ID: "c2", TenantID: testDeptATenant, Title: "部门卡", Prompt: "部门提示", Enabled: true,
	}
	rows, source, err = svc.ListEffectiveCards(context.Background(), deptCaller)
	require.NoError(t, err)
	require.Len(t, rows, 1, "部门配了卡就只用部门的，不合并公司卡")
	require.Equal(t, "department", source)
	require.Equal(t, "c2", rows[0].ID)

	// 4) 停用后不算「配了」
	cards.rows["c2"].Enabled = false
	rows, source, err = svc.ListEffectiveCards(context.Background(), deptCaller)
	require.NoError(t, err)
	require.Equal(t, "company", source)
}

// 员工不能给公司配首页卡（会改变全公司人看到的首页）。
func TestScenarioCardEmployeeCannotCreateCompanyCard(t *testing.T) {
	svc, _, _ := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testDeptATenant, UserID: userEmployeeA}
	_, err := svc.CreateCard(context.Background(), caller, ScenarioCardInput{
		Title: "越权卡", Prompt: "提示",
	})
	require.Error(t, err)
	require.True(t, isForbidden(err), "员工配公司首页卡必须 403，实际: %v", err)
}

// 部门 A 管理员不能改部门 B 的卡。
func TestScenarioCardDeptACannotUpdateDeptBCard(t *testing.T) {
	svc, _, cards := newPromptTemplateServiceWithFakes()
	cards.rows["b-card"] = &types.WorkspaceScenarioCardEntity{
		ID: "b-card", TenantID: testDeptBTenant, Title: "B 的卡", Prompt: "B 提示", Enabled: true,
	}
	caller := types.Caller{TenantID: testDeptATenant, UserID: userDeptAAdmin}
	_, err := svc.UpdateCard(context.Background(), caller, "b-card", ScenarioCardInput{Title: "A 想改"})
	require.Error(t, err)
	require.True(t, isForbidden(err), "跨部门改卡必须 403，实际: %v", err)
	require.Equal(t, "B 的卡", cards.rows["b-card"].Title, "越权失败后原值必须不变")
}

// 公司管理员可以给公司配卡。
func TestScenarioCardCompanyAdminCanCreateCompanyCard(t *testing.T) {
	svc, _, cards := newPromptTemplateServiceWithFakes()
	caller := types.Caller{TenantID: testRootTenant, UserID: userCompanyAdmin}
	row, err := svc.CreateCard(context.Background(), caller, ScenarioCardInput{
		Title: "全公司场景卡", Prompt: "公司提示", Emoji: "📘",
	})
	require.NoError(t, err)
	require.Equal(t, testRootTenant, row.TenantID)
	require.Contains(t, cards.rows, row.ID)
}
