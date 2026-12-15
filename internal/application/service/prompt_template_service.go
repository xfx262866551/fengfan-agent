package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	promptTemplateTitleMaxRunes = 128
	promptTemplateGroupMaxRunes = 64
	promptTemplateBodyMaxRunes  = 20000
	scenarioCardTitleMaxRunes   = 64
	scenarioCardDescMaxRunes    = 255
	scenarioCardEmojiMaxRunes   = 32
)

// 两个仓储只以最小接口出现在 service 里。
//
// 为什么不用具体类型：权限判定是这层最重要的逻辑，而它需要「构造出各种作用域
// 的模板行」才能测。用具体 *repository.Xxx 就得连数据库，越权 403 这类负对照
// 会退化成集成测试。接口只列 service 真正用到的 6 个方法，不跟着仓储长大。
type promptTemplateStore interface {
	Create(ctx context.Context, row *types.PromptTemplateEntity) error
	Update(ctx context.Context, row *types.PromptTemplateEntity) error
	UpdateVersion(ctx context.Context, row *types.PromptTemplateEntity, expected int,
		actor, operation string, restored *int) error
	GetVersion(ctx context.Context, templateID string, version int) (*types.PromptTemplateVersionEntity, error)
	ListVersions(ctx context.Context, templateID string, before, limit int) ([]*types.PromptTemplateVersionEntity, error)
	SoftDelete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*types.PromptTemplateEntity, error)
	ListVisible(
		ctx context.Context, companyTenantID, departmentTenantID uint64, userID string,
	) ([]*types.PromptTemplateEntity, error)
	ListManageable(
		ctx context.Context,
		companyTenantID, departmentTenantID uint64,
		userID string,
		includeDisabledCompany, includeDisabledDepartment bool,
	) ([]*types.PromptTemplateEntity, error)
}

type scenarioCardStore interface {
	Create(ctx context.Context, row *types.WorkspaceScenarioCardEntity) error
	Update(ctx context.Context, row *types.WorkspaceScenarioCardEntity) error
	SoftDelete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*types.WorkspaceScenarioCardEntity, error)
	ListEnabled(ctx context.Context, tenantID uint64) ([]*types.WorkspaceScenarioCardEntity, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.WorkspaceScenarioCardEntity, error)
}

// orgGate 与 tenantLookup 是 service 内部字段的类型：只声明真正用到的两个/一个方法。
// 生产构造时由完整接口赋进来（Go 隐式满足），单测可以只实现这几方法。
type orgGate interface {
	IsCompanyAdmin(ctx context.Context, userID string) (bool, error)
	IsDepartmentManager(ctx context.Context, userID string, departmentID uint64) (bool, error)
}

type tenantLookup interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

type tenantMemberLookup interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
}

// PromptTemplateService 维护三级提示词模板与首页场景卡（任务154/A80）。
//
// 权限模型（越权一律 403，不做静默降级）：
//   - 公司级模板：仅公司管理员可增删改；全公司只读可见。
//   - 部门级模板：仅该部门管理员可增删改；仅本部门人员只读可见。
//   - 个人级模板：任何登录员工可对自己名下的增删改；仅自己可见。
//
// 关键取舍：创建时 scope 与 department 由服务端按调用者身份校验后落库，
// 不信任请求体里的 tenant_id/department_tenant_id。否则员工把
// scope=company 一提交就能往全公司注入模板。
type PromptTemplateService struct {
	repo       promptTemplateStore
	cardRepo   scenarioCardStore
	orgSvc     orgGate
	tenantRepo tenantLookup
	memberSvc  tenantMemberLookup
}

// NewPromptTemplateService wires the service.
//
// 构造签名必须收 interfaces.OrgStructureService / interfaces.TenantRepository /
// interfaces.TenantMemberService 这些具体接口（而不是下面那几个小切面）：dig 只能
// 注入它知道类型的东西，未导出的小接口它不认识，装配期会直接 panic。
func NewPromptTemplateService(
	repo *repository.PromptTemplateRepository,
	cardRepo *repository.WorkspaceScenarioCardRepository,
	orgSvc interfaces.OrgStructureService,
	tenantRepo interfaces.TenantRepository,
	memberSvc interfaces.TenantMemberService,
) *PromptTemplateService {
	svc := &PromptTemplateService{}
	// 显式判 nil 再包：把 typed-nil 指针塞进接口字段会得到非 nil 接口，
	// 调用时 panic，而崩溃点离装配处很远。
	if repo != nil {
		svc.repo = repo
	}
	if cardRepo != nil {
		svc.cardRepo = cardRepo
	}
	if orgSvc != nil {
		svc.orgSvc = orgSvc
	}
	if tenantRepo != nil {
		svc.tenantRepo = tenantRepo
	}
	if memberSvc != nil {
		svc.memberSvc = memberSvc
	}
	return svc
}

// newPromptTemplateServiceForTest 让包内单测直接注入窄接口实现，绕开完整
// interfaces.* 那二十个方法。只在本包的 _test.go 里使用。
func newPromptTemplateServiceForTest(
	repo promptTemplateStore, cardRepo scenarioCardStore,
	orgSvc orgGate, tenantRepo tenantLookup, memberSvc tenantMemberLookup,
) *PromptTemplateService {
	return &PromptTemplateService{
		repo:       repo,
		cardRepo:   cardRepo,
		orgSvc:     orgSvc,
		tenantRepo: tenantRepo,
		memberSvc:  memberSvc,
	}
}

// PromptTemplateInput 是创建模板的入参。
// DepartmentTenantID 只在 scope=department 时有意义，且必须由调用者显式给出；
// 服务端会校验调用者确实是该部门的管理员。
type PromptTemplateInput struct {
	Scope              string  `json:"scope"`
	DepartmentTenantID *uint64 `json:"department_tenant_id"`
	Title              string  `json:"title"`
	GroupName          string  `json:"group_name"`
	Body               string  `json:"body"`
	SortOrder          *int    `json:"sort_order"`
	Enabled            *bool   `json:"enabled"`
}

// PromptTemplateUpdateInput 是更新模板的入参：指针字段区分「未传」与「显式置空/置零」，
// 从而支持清空 group_name 或将 sort_order 重置为 0。
type PromptTemplateUpdateInput struct {
	ExpectedVersion *int    `json:"expected_version"`
	Title           *string `json:"title"`
	GroupName       *string `json:"group_name"`
	Body            *string `json:"body"`
	SortOrder       *int    `json:"sort_order"`
	Enabled         *bool   `json:"enabled"`
}

// ScenarioCardInput 是创建场景卡的入参。
// TenantID 由服务端按调用者权限推导：公司管理员→根租户，部门管理员→其部门。
type ScenarioCardInput struct {
	TenantID    *uint64 `json:"tenant_id"`
	Prompt      string  `json:"prompt"`
	Emoji       string  `json:"emoji"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	SortOrder   *int    `json:"sort_order"`
	Enabled     *bool   `json:"enabled"`
}

// ScenarioCardUpdateInput 是更新场景卡的入参：指针字段允许显式清空 emoji/description 与置 sort_order=0。
type ScenarioCardUpdateInput struct {
	Title       *string `json:"title"`
	Prompt      *string `json:"prompt"`
	Emoji       *string `json:"emoji"`
	Description *string `json:"description"`
	SortOrder   *int    `json:"sort_order"`
	Enabled     *bool   `json:"enabled"`
}

// PromptTemplateManagePermissions 描述当前会话在模板管理页的操作权限。
type PromptTemplateManagePermissions struct {
	CanManageCompany    bool   `json:"can_manage_company"`
	CanManageDepartment bool   `json:"can_manage_department"`
	CanManagePersonal   bool   `json:"can_manage_personal"`
	DepartmentTenantID  uint64 `json:"department_tenant_id,omitempty"`
	IsCompanyRoot       bool   `json:"is_company_root"`
}

// PromptTemplateManageResult 是管理视图返回的模板全集（含权限可管的停用项）与权限信号。
type PromptTemplateManageResult struct {
	Items       []*types.PromptTemplateEntity   `json:"items"`
	Permissions PromptTemplateManagePermissions `json:"permissions"`
}

func mapPromptTemplateRepoErr(err error) error {
	if errors.Is(err, repository.ErrPromptTemplateVersionConflict) {
		return werrors.NewConflictError("模板版本已更新，请刷新后重试")
	}
	if errors.Is(err, repository.ErrPromptTemplateDuplicateTitle) {
		return werrors.NewConflictError("同级下已存在同名模板")
	}
	if errors.Is(err, repository.ErrPromptTemplateNotFound) {
		return werrors.NewNotFoundError("模板不存在")
	}
	return err
}

func mapScenarioCardRepoErr(err error) error {
	if errors.Is(err, repository.ErrScenarioCardDuplicateTitle) {
		return werrors.NewConflictError("同级下已存在同名场景卡")
	}
	if errors.Is(err, repository.ErrScenarioCardNotFound) {
		return werrors.NewNotFoundError("场景卡不存在")
	}
	return err
}

// companyRootTenantID 返回公司根租户 ID。根租户 = ParentID 为空的那一个。
// 找不到就返回 0，由调用方决定是 400 还是空列表。
func (s *PromptTemplateService) companyRootTenantID(ctx context.Context, callerTenantID uint64) (uint64, error) {
	if callerTenantID == 0 {
		return 0, werrors.NewBadRequestError("缺少有效的工作空间上下文")
	}
	if s.tenantRepo == nil {
		return 0, nil
	}
	tenant, err := s.tenantRepo.GetTenantByID(ctx, callerTenantID)
	if err != nil || tenant == nil {
		return 0, err
	}
	if tenant.ParentID == nil {
		return tenant.ID, nil
	}
	return *tenant.ParentID, nil
}

// isCompanyAdmin 是公司管理员判定的唯一入口，绑定当前目标 rootID：
// 必须核验 rootID 确为公司根租户（ParentID == nil）且调用者在该 rootID 持有
// owner/admin 成员资格；绝不因为用户在另一套根租户是管理员而放行（防跨根越权）。
// orgSvc/memberSvc/tenantRepo 未装配时一律拒绝（fail-closed）。
func (s *PromptTemplateService) isCompanyAdmin(ctx context.Context, userID string, rootID uint64) (bool, error) {
	if s.orgSvc == nil || s.memberSvc == nil || s.tenantRepo == nil || userID == "" || rootID == 0 {
		return false, nil
	}
	rootTenant, err := s.tenantRepo.GetTenantByID(ctx, rootID)
	if err != nil {
		return false, err
	}
	if rootTenant == nil || rootTenant.ParentID != nil {
		return false, nil
	}
	member, err := s.memberSvc.GetMembership(ctx, userID, rootID)
	if err != nil {
		return false, err
	}
	if member == nil {
		return false, nil
	}
	return member.Role == types.TenantRoleOwner || member.Role == types.TenantRoleAdmin, nil
}

// isDepartmentManager 校验调用者是否为指定部门的管理员。
func (s *PromptTemplateService) isDepartmentManager(
	ctx context.Context, userID string, departmentID uint64,
) (bool, error) {
	if s.orgSvc == nil || userID == "" || departmentID == 0 {
		return false, nil
	}
	return s.orgSvc.IsDepartmentManager(ctx, userID, departmentID)
}

// Create 建模板。作用域越权在此拦住。
func (s *PromptTemplateService) Create(
	ctx context.Context, caller types.Caller, in PromptTemplateInput,
) (*types.PromptTemplateEntity, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	scope := types.PromptTemplateScope(strings.TrimSpace(in.Scope))
	if !scope.IsValid() {
		return nil, werrors.NewValidationError("作用域必须是 company / department / personal")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, werrors.NewValidationError("模板标题不能为空")
	}
	if utf8.RuneCountInString(title) > promptTemplateTitleMaxRunes {
		return nil, werrors.NewValidationError("模板标题最长 128 个字符")
	}
	groupName := strings.TrimSpace(in.GroupName)
	if utf8.RuneCountInString(groupName) > promptTemplateGroupMaxRunes {
		return nil, werrors.NewValidationError("模板分组最长 64 个字符")
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, werrors.NewValidationError("模板正文不能为空")
	}
	if utf8.RuneCountInString(body) > promptTemplateBodyMaxRunes {
		return nil, werrors.NewValidationError("模板正文最长 20000 个字符")
	}

	sortOrder := 100
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	row := &types.PromptTemplateEntity{
		TenantID:        caller.TenantID,
		Scope:           string(scope),
		Title:           title,
		GroupName:       groupName,
		Body:            body,
		Variables:       EncodePromptTemplateVariables(ExtractPromptTemplateVariables(body)),
		CurrentVersion:  1,
		SortOrder:       sortOrder,
		Enabled:         true,
		CreatedByUserID: caller.UserID,
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}

	switch scope {
	case types.PromptTemplateScopeCompany:
		// 公司级：必须先绑定当前公司根租户，再校验调用者确为该 rootID 的公司管理员。
		rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
		if err != nil {
			return nil, err
		}
		if rootID == 0 {
			return nil, werrors.NewValidationError("未找到公司根租户")
		}
		ok, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅公司管理员可维护公司级模板")
		}
		row.TenantID = rootID

	case types.PromptTemplateScopeDepartment:
		if in.DepartmentTenantID == nil || *in.DepartmentTenantID == 0 {
			return nil, werrors.NewValidationError("部门级模板必须指定部门")
		}
		ok, err := s.isDepartmentManager(ctx, caller.UserID, *in.DepartmentTenantID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅本部门管理员可维护部门级模板")
		}
		deptID := *in.DepartmentTenantID
		row.DepartmentTenantID = &deptID
		row.TenantID = deptID

	case types.PromptTemplateScopePersonal:
		if caller.TenantID == 0 {
			return nil, werrors.NewBadRequestError("缺少有效的工作空间上下文")
		}
		// 个人级：任何登录员工都能建，归属自己，忽略请求体里的部门。
		row.OwnerUserID = caller.UserID
		row.DepartmentTenantID = nil
	}

	if err := s.repo.Create(ctx, row); err != nil {
		return nil, mapPromptTemplateRepoErr(err)
	}
	return row, nil
}

// Update 改模板。作用域与归属不可变，所以这里只允许「有权改这一行」的人改。
func (s *PromptTemplateService) Update(
	ctx context.Context, caller types.Caller, id string, in PromptTemplateUpdateInput,
) (*types.PromptTemplateEntity, error) {
	row, err := s.loadMutable(ctx, caller, id, "修改")
	if err != nil {
		return nil, err
	}
	copyRow := *row
	row = &copyRow
	expected := row.CurrentVersion
	if in.ExpectedVersion != nil {
		if *in.ExpectedVersion <= 0 {
			return nil, werrors.NewBadRequestError("expected_version 必须是正整数")
		}
		if *in.ExpectedVersion != expected {
			return nil, mapPromptTemplateRepoErr(repository.ErrPromptTemplateVersionConflict)
		}
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, werrors.NewValidationError("模板标题不能为空")
		}
		if utf8.RuneCountInString(title) > promptTemplateTitleMaxRunes {
			return nil, werrors.NewValidationError("模板标题最长 128 个字符")
		}
		row.Title = title
	}
	if in.Body != nil {
		body := strings.TrimSpace(*in.Body)
		if body == "" {
			return nil, werrors.NewValidationError("模板正文不能为空")
		}
		if utf8.RuneCountInString(body) > promptTemplateBodyMaxRunes {
			return nil, werrors.NewValidationError("模板正文最长 20000 个字符")
		}
		row.Body = body
		row.Variables = EncodePromptTemplateVariables(ExtractPromptTemplateVariables(body))
	}
	if in.GroupName != nil {
		groupName := strings.TrimSpace(*in.GroupName)
		if utf8.RuneCountInString(groupName) > promptTemplateGroupMaxRunes {
			return nil, werrors.NewValidationError("模板分组最长 64 个字符")
		}
		row.GroupName = groupName
	}
	if in.SortOrder != nil {
		row.SortOrder = *in.SortOrder
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	row.Variables = EncodePromptTemplateVariables(ExtractPromptTemplateVariables(row.Body))
	if err := s.repo.UpdateVersion(ctx, row, expected, caller.UserID, "update", nil); err != nil {
		return nil, mapPromptTemplateRepoErr(err)
	}
	return row, nil
}

// Delete 软删模板。
func (s *PromptTemplateService) Delete(ctx context.Context, caller types.Caller, id string) error {
	if _, err := s.loadMutable(ctx, caller, id, "删除"); err != nil {
		return err
	}
	return mapPromptTemplateRepoErr(s.repo.SoftDelete(ctx, id))
}

// loadMutable 取模板并校验调用者有权改它。三类作用域各按各的口径判定：
// 公司级看公司管理员、部门级看该部门管理员、个人级看是不是本人。
func (s *PromptTemplateService) loadMutable(
	ctx context.Context, caller types.Caller, id, action string,
) (*types.PromptTemplateEntity, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	row, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if err == repository.ErrPromptTemplateNotFound {
			return nil, werrors.NewNotFoundError("模板不存在")
		}
		return nil, err
	}
	switch types.PromptTemplateScope(row.Scope) {
	case types.PromptTemplateScopeCompany:
		rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
		if err != nil {
			return nil, err
		}
		if rootID == 0 || row.TenantID != rootID {
			return nil, werrors.NewForbiddenError("无权" + action + "其他企业的公司级模板")
		}
		ok, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅公司管理员可" + action + "公司级模板")
		}
	case types.PromptTemplateScopeDepartment:
		if row.DepartmentTenantID == nil {
			return nil, werrors.NewForbiddenError("部门级模板缺少部门归属，拒绝" + action)
		}
		ok, err := s.isDepartmentManager(ctx, caller.UserID, *row.DepartmentTenantID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅本部门管理员可" + action + "部门级模板")
		}
	case types.PromptTemplateScopePersonal:
		if row.OwnerUserID != caller.UserID {
			return nil, werrors.NewForbiddenError("只能" + action + "自己的个人模板")
		}
	default:
		// 库里有未知作用域（手工改库/未来迁移），一律拒绝而不是猜。
		return nil, werrors.NewForbiddenError("模板作用域未知，拒绝" + action)
	}
	return row, nil
}

// ListVisible 返回 / 面板要展示的模板列表。
func (s *PromptTemplateService) ListVisible(
	ctx context.Context, caller types.Caller,
) ([]*types.PromptTemplateEntity, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	// 部门可见性：调用者当前所在租户本身若是部门子租户，就用它；若当前是根租户
	// （公司管理员日常也在根租户里），则不额外放任何部门模板——他没有「所属部门」。
	deptID := uint64(0)
	if caller.TenantID != 0 && caller.TenantID != rootID {
		deptID = caller.TenantID
	}
	// P1-B：停用部门的部门级模板不纳入可见列表。
	if deptID != 0 && s.tenantRepo != nil {
		if t, err := s.tenantRepo.GetTenantByID(ctx, deptID); err == nil &&
			t != nil && t.Status == types.DepartmentStatusDisabled {
			deptID = 0
		}
	}
	return s.repo.ListVisible(ctx, rootID, deptID, caller.UserID)
}

// ListManageable 返回模板管理后台视图所需列表（按调用者权限包含已停用项）及操作权限。
func (s *PromptTemplateService) ListManageable(
	ctx context.Context, caller types.Caller,
) (*PromptTemplateManageResult, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	canCompany, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
	if err != nil {
		return nil, err
	}
	deptID := uint64(0)
	canDept := false
	if caller.TenantID != 0 && caller.TenantID != rootID {
		deptID = caller.TenantID
		canDept, err = s.isDepartmentManager(ctx, caller.UserID, deptID)
		if err != nil {
			return nil, err
		}
	}
	rows, err := s.repo.ListManageable(ctx, rootID, deptID, caller.UserID, canCompany, canDept)
	if err != nil {
		return nil, err
	}
	return &PromptTemplateManageResult{
		Items: rows,
		Permissions: PromptTemplateManagePermissions{
			CanManageCompany:    canCompany,
			CanManageDepartment: canDept,
			CanManagePersonal:   true,
			DepartmentTenantID:  deptID,
			IsCompanyRoot:       caller.TenantID == rootID,
		},
	}, nil
}

// --- 场景卡 ---

// resolveCardTenantID 把「调用者想给哪个租户配卡」翻译成实际写入的租户，并校验权限：
//   - tenant_id 为空或等于根租户 → 必须公司管理员，写根租户；
//   - tenant_id 是某个部门 → 必须是该部门管理员，写该部门。
func (s *PromptTemplateService) resolveCardTenantID(
	ctx context.Context, caller types.Caller, requested *uint64,
) (uint64, error) {
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return 0, err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	if requested == nil || *requested == 0 || *requested == rootID {
		ok, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, werrors.NewForbiddenError("仅公司管理员可维护公司首页场景卡")
		}
		return rootID, nil
	}
	if s.tenantRepo != nil && rootID != 0 {
		targetTenant, err := s.tenantRepo.GetTenantByID(ctx, *requested)
		if err != nil {
			return 0, err
		}
		if targetTenant == nil || targetTenant.ParentID == nil || *targetTenant.ParentID != rootID {
			return 0, werrors.NewForbiddenError("无权操作其他企业的场景卡")
		}
	}
	ok, err := s.isDepartmentManager(ctx, caller.UserID, *requested)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, werrors.NewForbiddenError("仅本部门管理员可维护本部门场景卡")
	}
	return *requested, nil
}

// CreateCard 建场景卡。
func (s *PromptTemplateService) CreateCard(
	ctx context.Context, caller types.Caller, in ScenarioCardInput,
) (*types.WorkspaceScenarioCardEntity, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	tenantID, err := s.resolveCardTenantID(ctx, caller, in.TenantID)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, werrors.NewValidationError("场景卡标题不能为空")
	}
	if utf8.RuneCountInString(title) > scenarioCardTitleMaxRunes {
		return nil, werrors.NewValidationError("场景卡标题最长 64 个字符")
	}
	prompt := strings.TrimSpace(in.Prompt)
	if prompt == "" {
		return nil, werrors.NewValidationError("场景卡提示词不能为空")
	}
	if utf8.RuneCountInString(prompt) > promptTemplateBodyMaxRunes {
		return nil, werrors.NewValidationError("场景卡提示词最长 20000 个字符")
	}
	emoji := strings.TrimSpace(in.Emoji)
	if utf8.RuneCountInString(emoji) > scenarioCardEmojiMaxRunes {
		return nil, werrors.NewValidationError("场景卡图标最长 32 个字符")
	}
	desc := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(desc) > scenarioCardDescMaxRunes {
		return nil, werrors.NewValidationError("场景卡描述最长 255 个字符")
	}
	sortOrder := 100
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	row := &types.WorkspaceScenarioCardEntity{
		TenantID:        tenantID,
		Prompt:          prompt,
		Emoji:           emoji,
		Title:           title,
		Description:     desc,
		SortOrder:       sortOrder,
		Enabled:         true,
		CreatedByUserID: caller.UserID,
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.cardRepo.Create(ctx, row); err != nil {
		return nil, mapScenarioCardRepoErr(err)
	}
	return row, nil
}

// UpdateCard 改场景卡。
func (s *PromptTemplateService) UpdateCard(
	ctx context.Context, caller types.Caller, id string, in ScenarioCardUpdateInput,
) (*types.WorkspaceScenarioCardEntity, error) {
	row, err := s.loadMutableCard(ctx, caller, id, "修改")
	if err != nil {
		return nil, err
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, werrors.NewValidationError("场景卡标题不能为空")
		}
		if utf8.RuneCountInString(title) > scenarioCardTitleMaxRunes {
			return nil, werrors.NewValidationError("场景卡标题最长 64 个字符")
		}
		row.Title = title
	}
	if in.Prompt != nil {
		prompt := strings.TrimSpace(*in.Prompt)
		if prompt == "" {
			return nil, werrors.NewValidationError("场景卡提示词不能为空")
		}
		if utf8.RuneCountInString(prompt) > promptTemplateBodyMaxRunes {
			return nil, werrors.NewValidationError("场景卡提示词最长 20000 个字符")
		}
		row.Prompt = prompt
	}
	if in.Emoji != nil {
		emoji := strings.TrimSpace(*in.Emoji)
		if utf8.RuneCountInString(emoji) > scenarioCardEmojiMaxRunes {
			return nil, werrors.NewValidationError("场景卡图标最长 32 个字符")
		}
		row.Emoji = emoji
	}
	if in.Description != nil {
		desc := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(desc) > scenarioCardDescMaxRunes {
			return nil, werrors.NewValidationError("场景卡描述最长 255 个字符")
		}
		row.Description = desc
	}
	if in.SortOrder != nil {
		row.SortOrder = *in.SortOrder
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.cardRepo.Update(ctx, row); err != nil {
		return nil, mapScenarioCardRepoErr(err)
	}
	return row, nil
}

// DeleteCard 软删场景卡。
func (s *PromptTemplateService) DeleteCard(ctx context.Context, caller types.Caller, id string) error {
	if _, err := s.loadMutableCard(ctx, caller, id, "删除"); err != nil {
		return err
	}
	return mapScenarioCardRepoErr(s.cardRepo.SoftDelete(ctx, id))
}

// loadMutableCard 取卡片并校验调用者是该卡所属租户（或根租户）的管理员。
func (s *PromptTemplateService) loadMutableCard(
	ctx context.Context, caller types.Caller, id, action string,
) (*types.WorkspaceScenarioCardEntity, error) {
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	row, err := s.cardRepo.GetByID(ctx, id)
	if err != nil {
		if err == repository.ErrScenarioCardNotFound {
			return nil, werrors.NewNotFoundError("场景卡不存在")
		}
		return nil, err
	}
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return nil, err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	if row.TenantID == rootID {
		ok, err := s.isCompanyAdmin(ctx, caller.UserID, rootID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅公司管理员可" + action + "公司首页场景卡")
		}
		return row, nil
	}
	if s.tenantRepo != nil && rootID != 0 {
		targetTenant, err := s.tenantRepo.GetTenantByID(ctx, row.TenantID)
		if err != nil {
			return nil, err
		}
		if targetTenant == nil || targetTenant.ParentID == nil || *targetTenant.ParentID != rootID {
			return nil, werrors.NewForbiddenError("无权" + action + "其他企业的场景卡")
		}
	}
	ok, err := s.isDepartmentManager(ctx, caller.UserID, row.TenantID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, werrors.NewForbiddenError("仅本部门管理员可" + action + "本部门场景卡")
	}
	return row, nil
}

// ListEffectiveCards 返回首页应展示的卡片：
//   - 先取调用者所在部门自己的卡（有就用）；
//   - 部门没配 → 回退公司根租户的卡；
//   - 公司也没配 → 返回空列表，前端按既有约定回退 enterpriseOverrides.ts 的默认 4 卡。
//
// 「部门覆盖公司」而不是「合并」：部门管理员配了 2 张卡就是想要这 2 张，
// 把公司 4 张拼在后面会让他的配置失去意义。
func (s *PromptTemplateService) ListEffectiveCards(
	ctx context.Context, caller types.Caller,
) ([]*types.WorkspaceScenarioCardEntity, string, error) {
	if caller.UserID == "" {
		return nil, "", werrors.NewUnauthorizedError("未登录")
	}
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return nil, "", err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	if caller.TenantID != 0 && caller.TenantID != rootID {
		// P1-B：停用部门跳过部门级卡片，直接回退到公司级。
		deptFrozen := false
		if s.tenantRepo != nil {
			if t, err := s.tenantRepo.GetTenantByID(ctx, caller.TenantID); err == nil &&
				t != nil && t.Status == types.DepartmentStatusDisabled {
				deptFrozen = true
			}
		}
		if !deptFrozen {
			rows, err := s.cardRepo.ListEnabled(ctx, caller.TenantID)
			if err != nil {
				return nil, "", err
			}
			if len(rows) > 0 {
				return rows, "department", nil
			}
		}
	}
	rows, err := s.cardRepo.ListEnabled(ctx, rootID)
	if err != nil {
		return nil, "", err
	}
	if len(rows) > 0 {
		return rows, "company", nil
	}
	// 空列表 + source=default 告诉前端「用你自己的默认卡」。
	return nil, "default", nil
}

// ListCardsForAdmin 返回管理界面用的卡片列表（含停用）及目标工作空间是否为公司根。
func (s *PromptTemplateService) ListCardsForAdmin(
	ctx context.Context, caller types.Caller, requested *uint64,
) ([]*types.WorkspaceScenarioCardEntity, bool, error) {
	if caller.UserID == "" {
		return nil, false, werrors.NewUnauthorizedError("未登录")
	}
	rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
	if err != nil {
		return nil, false, err
	}
	if rootID == 0 {
		rootID = caller.TenantID
	}
	tenantID, err := s.resolveCardTenantID(ctx, caller, requested)
	if err != nil {
		return nil, false, err
	}
	rows, err := s.cardRepo.ListByTenant(ctx, tenantID)
	if err != nil {
		return nil, false, err
	}
	return rows, tenantID == rootID, nil
}
