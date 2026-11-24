package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	promptTemplateTitleMaxRunes = 128
	promptTemplateBodyMaxRunes  = 20000
	scenarioCardTitleMaxRunes   = 64
	scenarioCardDescMaxRunes    = 255
)

// 两个仓储只以最小接口出现在 service 里。
//
// 为什么不用具体类型：权限判定是这层最重要的逻辑，而它需要「构造出各种作用域
// 的模板行」才能测。用具体 *repository.Xxx 就得连数据库，越权 403 这类负对照
// 会退化成集成测试。接口只列 service 真正用到的 6 个方法，不跟着仓储长大。
type promptTemplateStore interface {
	Create(ctx context.Context, row *types.PromptTemplateEntity) error
	Update(ctx context.Context, row *types.PromptTemplateEntity) error
	SoftDelete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*types.PromptTemplateEntity, error)
	ListVisible(
		ctx context.Context, companyTenantID, departmentTenantID uint64, userID string,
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
}

// NewPromptTemplateService wires the service.
//
// 构造签名必须收 interfaces.OrgStructureService / interfaces.TenantRepository 这两个
// 具体接口（而不是下面那两个小切面）：dig 只能注入它知道类型的东西，未导出的小
// 接口它不认识，装配期会直接 panic。为了让单测不必实现二十个空方法，这里把
// 大接口收起来、只把用到的两个方法暴露给 service 自己的字段。
func NewPromptTemplateService(
	repo *repository.PromptTemplateRepository,
	cardRepo *repository.WorkspaceScenarioCardRepository,
	orgSvc interfaces.OrgStructureService,
	tenantRepo interfaces.TenantRepository,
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
	return svc
}

// newPromptTemplateServiceForTest 让包内单测直接注入窄接口实现，绕开完整
// interfaces.* 那二十个方法。只在本包的 _test.go 里使用。
func newPromptTemplateServiceForTest(
	repo promptTemplateStore, cardRepo scenarioCardStore,
	orgSvc orgGate, tenantRepo tenantLookup,
) *PromptTemplateService {
	return &PromptTemplateService{
		repo:       repo,
		cardRepo:   cardRepo,
		orgSvc:     orgSvc,
		tenantRepo: tenantRepo,
	}
}

// PromptTemplateInput 是创建/更新模板的入参。
// DepartmentTenantID 只在 scope=department 时有意义，且必须由调用者显式给出；
// 服务端会校验调用者确实是该部门的管理员。
type PromptTemplateInput struct {
	Scope              string  `json:"scope"`
	DepartmentTenantID *uint64 `json:"department_tenant_id"`
	Title              string  `json:"title"`
	GroupName          string  `json:"group_name"`
	Body               string  `json:"body"`
	SortOrder          int     `json:"sort_order"`
	Enabled            *bool   `json:"enabled"`
}

// ScenarioCardInput 是创建/更新场景卡的入参。
// TenantID 由服务端按调用者权限推导：公司管理员→根租户，部门管理员→其部门。
type ScenarioCardInput struct {
	TenantID    *uint64 `json:"tenant_id"`
	Prompt      string  `json:"prompt"`
	Emoji       string  `json:"emoji"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	SortOrder   int     `json:"sort_order"`
	Enabled     *bool   `json:"enabled"`
}

// companyRootTenantID 返回公司根租户 ID。根租户 = ParentID 为空的那一个。
// 找不到就返回 0，由调用方决定是 400 还是空列表。
func (s *PromptTemplateService) companyRootTenantID(ctx context.Context, callerTenantID uint64) (uint64, error) {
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

// isCompanyAdmin 是公司管理员判定的唯一入口；orgSvc 未装配时一律拒绝（fail-closed），
// 不能因为依赖缺失就把权限放开。
func (s *PromptTemplateService) isCompanyAdmin(ctx context.Context, userID string) (bool, error) {
	if s.orgSvc == nil || userID == "" {
		return false, nil
	}
	return s.orgSvc.IsCompanyAdmin(ctx, userID)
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
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return nil, werrors.NewValidationError("模板正文不能为空")
	}
	if utf8.RuneCountInString(body) > promptTemplateBodyMaxRunes {
		return nil, werrors.NewValidationError("模板正文最长 20000 个字符")
	}

	row := &types.PromptTemplateEntity{
		TenantID:        caller.TenantID,
		Scope:           string(scope),
		Title:           title,
		GroupName:       strings.TrimSpace(in.GroupName),
		Body:            body,
		Variables:       EncodePromptTemplateVariables(ExtractPromptTemplateVariables(body)),
		SortOrder:       in.SortOrder,
		Enabled:         true,
		CreatedByUserID: caller.UserID,
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}

	switch scope {
	case types.PromptTemplateScopeCompany:
		// 公司级：必须公司管理员，且归属根租户（不是调用者当前所在部门）。
		ok, err := s.isCompanyAdmin(ctx, caller.UserID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅公司管理员可维护公司级模板")
		}
		rootID, err := s.companyRootTenantID(ctx, caller.TenantID)
		if err != nil {
			return nil, err
		}
		if rootID == 0 {
			return nil, werrors.NewValidationError("未找到公司根租户")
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
		// 个人级：任何登录员工都能建，归属自己，忽略请求体里的部门。
		row.OwnerUserID = caller.UserID
		row.DepartmentTenantID = nil
	}

	if err := s.repo.Create(ctx, row); err != nil {
		return nil, err
	}
	return row, nil
}

// Update 改模板。作用域与归属不可变，所以这里只允许「有权改这一行」的人改。
func (s *PromptTemplateService) Update(
	ctx context.Context, caller types.Caller, id string, in PromptTemplateInput,
) (*types.PromptTemplateEntity, error) {
	row, err := s.loadMutable(ctx, caller, id, "修改")
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title != "" {
		if utf8.RuneCountInString(title) > promptTemplateTitleMaxRunes {
			return nil, werrors.NewValidationError("模板标题最长 128 个字符")
		}
		row.Title = title
	}
	if body := strings.TrimSpace(in.Body); body != "" {
		if utf8.RuneCountInString(body) > promptTemplateBodyMaxRunes {
			return nil, werrors.NewValidationError("模板正文最长 20000 个字符")
		}
		row.Body = body
		row.Variables = EncodePromptTemplateVariables(ExtractPromptTemplateVariables(body))
	}
	if in.GroupName != "" {
		row.GroupName = strings.TrimSpace(in.GroupName)
	}
	if in.SortOrder != 0 {
		row.SortOrder = in.SortOrder
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.repo.Update(ctx, row); err != nil {
		return nil, err
	}
	return row, nil
}

// Delete 软删模板。
func (s *PromptTemplateService) Delete(ctx context.Context, caller types.Caller, id string) error {
	if _, err := s.loadMutable(ctx, caller, id, "删除"); err != nil {
		return err
	}
	return s.repo.SoftDelete(ctx, id)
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
		ok, err := s.isCompanyAdmin(ctx, caller.UserID)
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
	return s.repo.ListVisible(ctx, rootID, deptID, caller.UserID)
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
		ok, err := s.isCompanyAdmin(ctx, caller.UserID)
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, werrors.NewForbiddenError("仅公司管理员可维护公司首页场景卡")
		}
		return rootID, nil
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
	desc := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(desc) > scenarioCardDescMaxRunes {
		return nil, werrors.NewValidationError("场景卡描述最长 255 个字符")
	}
	row := &types.WorkspaceScenarioCardEntity{
		TenantID:        tenantID,
		Prompt:          prompt,
		Emoji:           strings.TrimSpace(in.Emoji),
		Title:           title,
		Description:     desc,
		SortOrder:       in.SortOrder,
		Enabled:         true,
		CreatedByUserID: caller.UserID,
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.cardRepo.Create(ctx, row); err != nil {
		return nil, err
	}
	return row, nil
}

// UpdateCard 改场景卡。
func (s *PromptTemplateService) UpdateCard(
	ctx context.Context, caller types.Caller, id string, in ScenarioCardInput,
) (*types.WorkspaceScenarioCardEntity, error) {
	row, err := s.loadMutableCard(ctx, caller, id, "修改")
	if err != nil {
		return nil, err
	}
	if title := strings.TrimSpace(in.Title); title != "" {
		row.Title = title
	}
	if prompt := strings.TrimSpace(in.Prompt); prompt != "" {
		row.Prompt = prompt
	}
	if in.Emoji != "" {
		row.Emoji = strings.TrimSpace(in.Emoji)
	}
	if in.Description != "" {
		row.Description = strings.TrimSpace(in.Description)
	}
	if in.SortOrder != 0 {
		row.SortOrder = in.SortOrder
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if err := s.cardRepo.Update(ctx, row); err != nil {
		return nil, err
	}
	return row, nil
}

// DeleteCard 软删场景卡。
func (s *PromptTemplateService) DeleteCard(ctx context.Context, caller types.Caller, id string) error {
	if _, err := s.loadMutableCard(ctx, caller, id, "删除"); err != nil {
		return err
	}
	return s.cardRepo.SoftDelete(ctx, id)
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
		ok, err := s.isCompanyAdmin(ctx, caller.UserID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, werrors.NewForbiddenError("仅公司管理员可" + action + "公司首页场景卡")
		}
		return row, nil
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
		rows, err := s.cardRepo.ListEnabled(ctx, caller.TenantID)
		if err != nil {
			return nil, "", err
		}
		if len(rows) > 0 {
			return rows, "department", nil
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

// ListCardsForAdmin 返回管理界面用的卡片列表（含停用）。
func (s *PromptTemplateService) ListCardsForAdmin(
	ctx context.Context, caller types.Caller, requested *uint64,
) ([]*types.WorkspaceScenarioCardEntity, error) {
	tenantID, err := s.resolveCardTenantID(ctx, caller, requested)
	if err != nil {
		return nil, err
	}
	return s.cardRepo.ListByTenant(ctx, tenantID)
}
