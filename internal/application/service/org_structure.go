package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// 组织架构开关走 types 常量（system_setting.go registry、服务层与中间件共用）。
const (
	// OrgStructureCompanyNameEnv 覆盖公司根租户名称；缺省「公司」。
	OrgStructureCompanyNameEnv = "WEKNORA_ORG_COMPANY_NAME"

	departmentNameMaxRunes = 64
	joinReasonMaxRunes     = 512
)

// orgStructureService implements interfaces.OrgStructureService.
type orgStructureService struct {
	tenantRepo  interfaces.TenantRepository
	tenantSvc   interfaces.TenantService
	memberSvc   interfaces.TenantMemberService
	settings    interfaces.SystemSettingService
	joinRepo    *repository.DepartmentJoinRequestRepository
	personalKB  PersonalKBProvisioner // nil-safe：审批通过后建「我的知识库」
	userService interfaces.UserService
	// audit 任务61/A54：组织操作（停用/恢复/管理者变更/审批）落审计。
	// nil = 不记录（部分测试装配）。
	audit interfaces.AuditLogService
	// db 任务62/A55：部门库目录的跨租户元数据查询（仅元数据，不经内容门）。
	db *gorm.DB
	// approvalDispatcher 任务159/A85：入部申请交互式审批卡片推送（可选）。
	approvalDispatcher IMApprovalCardDispatcher
	// orgChangeNotifier 任务184/A95：组织变更实时通知办公室态势（可选）。
	orgChangeNotifier OfficeOrgChangeNotifier
}

// SetApprovalCardDispatcher 注入交互式审批卡片分发器（best-effort）。
func (s *orgStructureService) SetApprovalCardDispatcher(d IMApprovalCardDispatcher) {
	s.approvalDispatcher = d
}

// SetOrgChangeNotifier 注入组织变更通知面（任务184/A95，nil-safe）。
func (s *orgStructureService) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.orgChangeNotifier = notifier
}

// NewOrgStructureService wires the org-structure service.
// joinRepo 由 db 内部构建（与 KBBorrowService 一致），避免容器必须按具体
// repo 类型注册仓库——dig 只能按接口/类型精确注入。
func NewOrgStructureService(
	tenantRepo interfaces.TenantRepository,
	tenantSvc interfaces.TenantService,
	memberSvc interfaces.TenantMemberService,
	settings interfaces.SystemSettingService,
	personalKB PersonalKBProvisioner,
	userService interfaces.UserService,
	audit interfaces.AuditLogService,
	db *gorm.DB,
) interfaces.OrgStructureService {
	return newOrgStructureService(
		tenantRepo, tenantSvc, memberSvc, settings, personalKB, userService, audit, db,
	)
}

func newOrgStructureService(
	tenantRepo interfaces.TenantRepository,
	tenantSvc interfaces.TenantService,
	memberSvc interfaces.TenantMemberService,
	settings interfaces.SystemSettingService,
	personalKB PersonalKBProvisioner,
	userService interfaces.UserService,
	audit interfaces.AuditLogService,
	db *gorm.DB,
) *orgStructureService {
	registerCompanyRootMemberLookup(tenantRepo, memberSvc)
	registerCompanyRootMemberLookup(tenantSvc, memberSvc)
	return &orgStructureService{
		tenantRepo:  tenantRepo,
		tenantSvc:   tenantSvc,
		memberSvc:   memberSvc,
		settings:    settings,
		joinRepo:    repository.NewDepartmentJoinRequestRepository(db),
		personalKB:  personalKB,
		userService: userService,
		audit:       audit,
		db:          db,
	}
}

// emitOrgAudit 任务61/A54：组织操作落审计（best-effort，nil-safe）。
// TargetType 取 "department" 或 "department_join_request"；TargetID 为对象 ID。
func (s *orgStructureService) emitOrgAudit(
	ctx context.Context, caller types.Caller, action types.AuditAction,
	targetID string, details map[string]interface{},
) {
	if s == nil || s.audit == nil {
		return
	}
	var detailJSON types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			detailJSON = types.JSON(b)
		}
	}
	actorRole := ""
	if caller.UserID != "" {
		actorRole = auditActorRole(ctx)
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   actorRole,
		Action:      action,
		TargetType:  "department",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "org audit failed: action=%s target=%s err=%v", action, targetID, err)
	}
}

// IsOrgStructureEnabled reads the enterprise.org_structure switch
// (registry entry in system_setting.go, default false).
func (s *orgStructureService) IsOrgStructureEnabled(ctx context.Context) bool {
	return OrgStructureEnabled(ctx, s.settings)
}

// OrgStructureEnabled 是开关的唯一判定入口。独立成包级函数，供 user.go（注册
// 流程）与中间件外的服务直接使用，避免它们依赖 OrgStructureService 形成环。
func OrgStructureEnabled(ctx context.Context, settings interfaces.SystemSettingService) bool {
	if settings == nil {
		return false
	}
	return settings.GetBool(ctx, types.OrgStructureSettingKey, types.OrgStructureEnvName, false)
}

// requireOrgStructure 403s every org API while the switch is off.
func (s *orgStructureService) requireOrgStructure(ctx context.Context) error {
	if !s.IsOrgStructureEnabled(ctx) {
		return werrors.NewForbiddenError("组织架构未开启")
	}
	return nil
}

// CompanyRootMemberLookup resolves a user's membership on the company root tenant.
type CompanyRootMemberLookup interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
}

var companyRootMembersByTenantRef sync.Map

func registerCompanyRootMemberLookup(ref any, members CompanyRootMemberLookup) {
	if ref == nil || members == nil {
		return
	}
	rt := reflect.TypeOf(ref)
	if rt == nil || !rt.Comparable() {
		return
	}
	if rt.Kind() == reflect.Ptr && reflect.ValueOf(ref).IsNil() {
		return
	}
	companyRootMembersByTenantRef.Store(ref, members)
}

// LookupCompanyRootMemberReader resolves the TenantMemberService bound to a
// TenantRepository or TenantService instance when wired in the same container.
func LookupCompanyRootMemberReader(ref any) CompanyRootMemberLookup {
	if ref == nil {
		return nil
	}
	rt := reflect.TypeOf(ref)
	if rt == nil || !rt.Comparable() {
		return nil
	}
	if rt.Kind() == reflect.Ptr && reflect.ValueOf(ref).IsNil() {
		return nil
	}
	if v, ok := companyRootMembersByTenantRef.Load(ref); ok {
		if m, ok := v.(CompanyRootMemberLookup); ok {
			return m
		}
	}
	return nil
}

func hasActiveCompanyRootAdminMembership(
	ctx context.Context, members CompanyRootMemberLookup, userID string, rootID uint64,
) (bool, error) {
	if members == nil || userID == "" || rootID == 0 {
		return false, nil
	}
	m, err := members.GetMembership(ctx, userID, rootID)
	if err != nil {
		return false, err
	}
	if m == nil || (m.Status != "" && m.Status != types.TenantMemberStatusActive) {
		return false, nil
	}
	return m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin, nil
}

func isContextSystemAdminForUser(ctx context.Context, userID string) bool {
	if !types.IsSystemAdminFromContext(ctx) {
		return false
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID != "" {
		return caller.UserID == userID
	}
	if ctxUID, ok := types.UserIDFromContext(ctx); ok && ctxUID != "" {
		return ctxUID == userID
	}
	return true
}

func contextActorUserID(ctx context.Context) string {
	if uid := types.CallerFromContext(ctx).UserID; uid != "" {
		return uid
	}
	uid, _ := types.UserIDFromContext(ctx)
	return uid
}

// IsCompanyAdmin reports whether the user holds an owner/admin membership
// in the company root tenant (design D2) or is a platform SystemAdmin. Roles
// resolve from the DB on every call, so grants and demotions take effect immediately (A50②).
func (s *orgStructureService) IsCompanyAdmin(ctx context.Context, userID string) (bool, error) {
	if isContextSystemAdminForUser(ctx, userID) {
		return true, nil
	}
	if userID == "" {
		return false, nil
	}
	memberships, err := s.memberSvc.ListByUser(ctx, userID)
	if err != nil {
		return false, err
	}
	adminTenantIDs := make([]uint64, 0, len(memberships))
	for _, m := range memberships {
		if (m.Status == "" || m.Status == types.TenantMemberStatusActive) &&
			(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
			adminTenantIDs = append(adminTenantIDs, m.TenantID)
		}
	}
	if len(adminTenantIDs) == 0 {
		return false, nil
	}
	tenants, err := s.tenantRepo.GetTenantsByIDs(ctx, adminTenantIDs)
	if err != nil {
		return false, err
	}
	for _, t := range tenants {
		if t != nil && t.ParentID == nil {
			return true, nil
		}
	}
	return false, nil
}

// IsDepartmentManager reports whether the user holds an owner/admin
// membership in the given department (child) tenant.
func (s *orgStructureService) IsDepartmentManager(ctx context.Context, userID string, departmentID uint64) (bool, error) {
	if userID == "" || departmentID == 0 {
		return false, nil
	}
	membership, err := s.memberSvc.GetMembership(ctx, userID, departmentID)
	if err != nil {
		return false, err
	}
	if membership == nil {
		return false, nil
	}
	// 组合判定：还必须是子租户（部门），根租户的 admin 是公司管理者。
	dept, err := s.tenantRepo.GetTenantByID(ctx, departmentID)
	if err != nil {
		return false, err
	}
	return dept.ParentID != nil && (membership.Role == types.TenantRoleOwner || membership.Role == types.TenantRoleAdmin), nil
}

// EnsureCompanyRoot returns the single company root tenant, creating it when
// missing (design 3.3 一次性初始化). bootstrapUserID gets owner membership
// only when the root is newly created or has no members at all — a live root
// with members is left untouched.
func (s *orgStructureService) EnsureCompanyRoot(ctx context.Context, bootstrapUserID string) (*types.Tenant, error) {
	root, err := s.tenantRepo.GetCompanyRootTenant(ctx)
	if err != nil {
		return nil, err
	}
	if root != nil {
		// 已有根租户：仅当它没有任何成员时才补一次 bootstrap（首启场景）。
		if bootstrapUserID != "" {
			hasMember, memberErr := s.memberSvc.HasAnyMembers(ctx, root.ID)
			if memberErr == nil && !hasMember {
				if _, ensureErr := s.memberSvc.EnsureOwner(ctx, bootstrapUserID, root.ID); ensureErr != nil {
					logger.ErrorWithFields(ctx, ensureErr, map[string]interface{}{"root_tenant_id": root.ID})
				}
			}
		}
		return root, nil
	}

	name := strings.TrimSpace(os.Getenv(OrgStructureCompanyNameEnv))
	if name == "" {
		name = "公司"
	}
	created, err := s.tenantSvc.CreateTenant(ctx, &types.Tenant{Name: name})
	if err != nil {
		return nil, err
	}
	if bootstrapUserID != "" {
		if _, err := s.memberSvc.EnsureOwner(ctx, bootstrapUserID, created.ID); err != nil {
			return nil, err
		}
	}
	logger.Infof(ctx, "Company root tenant initialized: id=%d name=%s", created.ID, created.Name)
	return created, nil
}

// requireCompanyAdmin is the shared gate for company-admin-only operations.
func (s *orgStructureService) requireCompanyAdmin(ctx context.Context, caller types.Caller) error {
	if caller.UserID == "" {
		return werrors.NewUnauthorizedError("未登录")
	}
	ok, err := s.IsCompanyAdmin(ctx, caller.UserID)
	if err != nil {
		return err
	}
	if !ok {
		return werrors.NewForbiddenError("仅公司管理者可执行此操作")
	}
	return nil
}

// CreateDepartment creates a department sub-tenant under the company root.
// Company admin only; departments cannot be physically deleted (A49③).
// 任务184/A95：允许通过 UpdateDepartment 修改显示名与空间配置。
func (s *orgStructureService) CreateDepartment(ctx context.Context, caller types.Caller, name string) (*types.Tenant, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, werrors.NewValidationError("部门名称不能为空")
	}
	if utf8.RuneCountInString(name) > departmentNameMaxRunes {
		return nil, werrors.NewValidationError("部门名称最长 64 个字符")
	}
	// 首启 bootstrap（design 3.3）：先 EnsureCompanyRoot 再查权限。这样在
	// 「根租户不存在 / 根租户无任何成员」的全新部署上，第一个调用者（通常是
	// 初始 admin）会被授予公司 owner，后续的权限检查才能通过——否则没有任何
	// 人能成为公司管理者，组织架构永远无法启用。已有成员的根租户不受影响。
	root, err := s.EnsureCompanyRoot(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	parentID := root.ID
	// 计算新部门初始楼层与稳定递增排位：
	//   1. 新部门排位严格排在现有全部部门之后（maxSort + 10），绝不因默认 0 插队到老部门前面；
	//   2. 每层最多容纳 6 间（含 1F 的总公司 HQ），当 1F 已满 6 间时新部门自动顺延落到 2F/3F，
	//      绝不把 1F 原有部门挤上 2F。
	const roomsPerFloor = 6
	floorCounts := map[int]int{}
	rootFloor := 1
	if root.OfficeConfig != nil && root.OfficeConfig.FloorNo >= 1 {
		rootFloor = root.OfficeConfig.FloorNo
	}
	floorCounts[rootFloor] = 1
	maxSort := int(root.ID)
	if existingChildren, listErr := s.tenantRepo.ListChildTenants(ctx, root.ID); listErr == nil {
		for _, ch := range existingChildren {
			if ch == nil {
				continue
			}
			effSort := int(ch.ID)
			effFloor := 1
			if ch.OfficeConfig != nil {
				effSort = ch.OfficeConfig.SortOrder
				if ch.OfficeConfig.FloorNo >= 1 {
					effFloor = ch.OfficeConfig.FloorNo
				}
			}
			if effSort > maxSort {
				maxSort = effSort
			}
			if ch.Status == types.DepartmentStatusActive {
				floorCounts[effFloor]++
			}
		}
	}
	targetFloor := 1
	for floorCounts[targetFloor] >= roomsPerFloor && targetFloor < 20 {
		targetFloor++
	}
	initOfficeCfg := &types.TenantOfficeConfig{
		FloorNo:   targetFloor,
		SortOrder: maxSort + 10,
	}

	// CreateTenant（service 层）已含三级租户校验：root 本身是根租户，必过。
	dept, err := s.tenantSvc.CreateTenant(ctx, &types.Tenant{
		Name:         name,
		ParentID:     &parentID,
		OfficeConfig: initOfficeCfg,
	})
	if err != nil {
		return nil, err
	}
	// TenantService broadcasts the committed department creation exactly once.
	return dept, nil
}

// ListDepartments returns every department (child tenant) of the company
// with active member counts. Readable by any authenticated user so the
// join-request page can list departments (A51②).
func (s *orgStructureService) ListDepartments(ctx context.Context) ([]*types.DepartmentSummary, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return nil, err
	}
	departments, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, err
	}
	summaries := make([]*types.DepartmentSummary, 0, len(departments))
	for _, dept := range departments {
		summary, err := s.departmentSummary(ctx, dept)
		if err != nil {
			return nil, err
		}
		summaries = append(summaries, summary)
	}
	return summaries, nil
}

func (s *orgStructureService) GetDepartmentSummary(
	ctx context.Context, departmentID uint64,
) (*types.DepartmentSummary, error) {
	dept, err := s.GetDepartmentByID(ctx, departmentID)
	if err != nil {
		return nil, err
	}
	return s.departmentSummary(ctx, dept)
}

func (s *orgStructureService) departmentSummary(
	ctx context.Context, dept *types.Tenant,
) (*types.DepartmentSummary, error) {
	members, err := s.memberSvc.ListByTenant(ctx, dept.ID)
	if err != nil {
		return nil, err
	}
	return &types.DepartmentSummary{
		ID: dept.ID, Name: dept.Name, ParentID: dept.ParentID, Status: dept.Status,
		MemberCount: int64(len(members)), CreatedAt: dept.CreatedAt,
		OfficeConfig: sanitizeZoneOfficeConfig(dept.OfficeConfig, int(dept.ID)),
	}, nil
}

func sanitizeZoneOfficeConfig(cfg *types.TenantOfficeConfig, fallbackSort int) *types.TenantOfficeConfig {
	if cfg == nil {
		return &types.TenantOfficeConfig{
			FloorNo:   1,
			SortOrder: fallbackSort,
		}
	}
	floor := cfg.FloorNo
	if floor < 1 {
		floor = 1
	}
	return &types.TenantOfficeConfig{
		ZoneColor: cfg.ZoneColor,
		FloorNo:   floor,
		SortOrder: cfg.SortOrder,
		ZoneStyle: cfg.ZoneStyle,
	}
}

// ListCompanyDepartmentKBs 任务62/A55：部门库列表全公司可见。
// 仅元数据（名称/所属部门/文档数）；已停用部门的库不出现（A55④）；
// 只收 department 层级——个人库绝不出现在任何人的可见列表（A58①）。
// 内容与检索不走这里：拿库 ID 调详情/检索 API 仍被权限门拦（A55③）。
func (s *orgStructureService) ListCompanyDepartmentKBs(ctx context.Context) ([]*types.DepartmentKBEntry, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return nil, err
	}
	departments, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, err
	}
	entries := make([]*types.DepartmentKBEntry, 0, len(departments))
	for _, dept := range departments {
		if dept.Status != types.DepartmentStatusActive {
			continue
		}
		var kbs []*types.KnowledgeBase
		if err := s.db.WithContext(ctx).
			Where("tenant_id = ? AND hierarchy = ? AND deleted_at IS NULL", dept.ID, types.KBHierarchyDepartment).
			Find(&kbs).Error; err != nil {
			return nil, err
		}
		for _, kb := range kbs {
			var docCount int64
			if err := s.db.WithContext(ctx).Model(&types.Knowledge{}).
				Where("tenant_id = ? AND knowledge_base_id = ? AND parse_status <> ?",
					dept.ID, kb.ID, types.ParseStatusDeleting).
				Count(&docCount).Error; err != nil {
				return nil, err
			}
			entries = append(entries, &types.DepartmentKBEntry{
				KBID:           kb.ID,
				KBName:         kb.Name,
				DepartmentID:   dept.ID,
				DepartmentName: dept.Name,
				DocumentCount:  docCount,
			})
		}
	}
	return entries, nil
}

// GetDepartmentByID returns the department tenant; an error when the id is
// not a department (missing, root, or soft-deleted).
func (s *orgStructureService) GetDepartmentByID(ctx context.Context, departmentID uint64) (*types.Tenant, error) {
	// 任务192/A103 返工 P1-1：与其它组织端点同一道开关门。
	// 组织开关关闭时所有组织 API 都应 403；新加的单条读端点不能成为例外，
	// 否则关闭组织功能后仍能按 id 探测部门存在性。
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	dept, err := s.tenantRepo.GetTenantByID(ctx, departmentID)
	if err != nil {
		return nil, werrors.NewNotFoundError("部门不存在")
	}
	if dept.ParentID == nil {
		return nil, werrors.NewValidationError("该工作区不是部门")
	}
	return dept, nil
}

// SetDepartmentStatus enables/disables a department. Company admin only.
// Cannot target the company root; KB freezing semantics land in task 59.
func (s *orgStructureService) SetDepartmentStatus(
	ctx context.Context, caller types.Caller, departmentID uint64, status string,
) (*types.Tenant, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	if status != types.DepartmentStatusActive && status != types.DepartmentStatusDisabled {
		return nil, werrors.NewValidationError("status 只能为 active 或 disabled")
	}
	if _, err := s.GetDepartmentByID(ctx, departmentID); err != nil {
		return nil, err
	}
	if err := s.tenantRepo.SetTenantStatus(ctx, departmentID, status); err != nil {
		return nil, err
	}
	// 任务61/A54 + A52 审计联动：停用/恢复都要落审计，便于事后追溯。
	action := types.AuditActionDepartmentEnabled
	if status == types.DepartmentStatusDisabled {
		action = types.AuditActionDepartmentDisabled
	}
	s.emitOrgAudit(ctx, caller, action, strconv.FormatUint(departmentID, 10), map[string]interface{}{
		"status": status,
	})
	logger.Infof(ctx, "Department status changed: dept=%d status=%s by user=%s", departmentID, status, caller.UserID)
	s.notifyDepartmentChanged(ctx, departmentID, "department.status_changed")
	return s.tenantRepo.GetTenantByID(ctx, departmentID)
}

// SetDepartmentManager grants the user an owner/admin membership in the
// department (A50①). Existing member of the department → role updated;
// otherwise a new membership row is added, so a user may be a member of one
// department and a manager of another (A50③). Effective immediately (A50②).
func (s *orgStructureService) SetDepartmentManager(
	ctx context.Context, caller types.Caller, departmentID uint64, userID string,
) (*types.DepartmentManagerInfo, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, werrors.NewValidationError("用户 ID 不能为空")
	}
	if s.userService != nil {
		user, err := s.userService.GetUserByID(ctx, userID)
		if err != nil || user == nil {
			return nil, werrors.NewValidationError("用户不存在")
		}
	}
	// 任务70/A61③：只能从公司员工中选。部门管理者与员工都不是候选，
	// 否则管理员可以把权限授给任意一个外部租户的 UUID。
	isEmployee, err := s.isCompanyEmployee(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !isEmployee {
		return nil, werrors.NewValidationError("该用户不是本公司员工")
	}
	if _, err := s.GetDepartmentByID(ctx, departmentID); err != nil {
		return nil, err
	}

	invitedBy := caller.UserID
	existing, err := s.memberSvc.GetMembership(ctx, userID, departmentID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		// 已是本部门成员：原地升为 admin（不动 last-owner 不变量，
		// 贡献者/查看者不存在该约束）。
		if err := s.memberSvc.UpdateRole(ctx, userID, departmentID, types.TenantRoleAdmin); err != nil {
			return nil, err
		}
	} else {
		if _, err := s.memberSvc.AddMember(ctx, userID, departmentID, types.TenantRoleAdmin, &invitedBy); err != nil {
			return nil, err
		}
	}
	logger.Infof(ctx, "Department manager set: dept=%d user=%s by=%s", departmentID, userID, caller.UserID)
	s.emitOrgAudit(ctx, caller, types.AuditActionDepartmentManagerSet,
		strconv.FormatUint(departmentID, 10), map[string]interface{}{"user_id": userID})
	// The member service broadcasts the committed add/role change.
	return s.managerInfo(ctx, userID, departmentID)
}

// UnsetDepartmentManager demotes the user's admin/owner membership in the
// department back to contributor. Removing the membership entirely (for
// cross-department managers) stays with the existing
// DELETE /tenants/:id/members/:user_id endpoint, which already enforces the
// last-owner invariant.
func (s *orgStructureService) UnsetDepartmentManager(
	ctx context.Context, caller types.Caller, departmentID uint64, userID string,
) error {
	if err := s.requireOrgStructure(ctx); err != nil {
		return err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return err
	}
	userID = strings.TrimSpace(userID)
	if _, err := s.GetDepartmentByID(ctx, departmentID); err != nil {
		return err
	}
	membership, err := s.memberSvc.GetMembership(ctx, userID, departmentID)
	if err != nil {
		return err
	}
	if membership == nil {
		return werrors.NewNotFoundError("该用户不是此部门成员")
	}
	if membership.Role != types.TenantRoleAdmin && membership.Role != types.TenantRoleOwner {
		return werrors.NewValidationError("该用户不是部门管理者")
	}
	if err := s.memberSvc.UpdateRole(ctx, userID, departmentID, types.TenantRoleContributor); err != nil {
		return err
	}
	logger.Infof(ctx, "Department manager unset: dept=%d user=%s by=%s", departmentID, userID, caller.UserID)
	s.emitOrgAudit(ctx, caller, types.AuditActionDepartmentManagerUnset,
		strconv.FormatUint(departmentID, 10), map[string]interface{}{"user_id": userID})
	// The member service broadcasts the committed role change.
	return nil
}

// ListDepartmentManagers lists the department's owner/admin members.
func (s *orgStructureService) ListDepartmentManagers(
	ctx context.Context, caller types.Caller, departmentID uint64,
) ([]*types.DepartmentManagerInfo, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	// 公司管理者或本部门管理者可读（普通员工无权窥探管理名单）。
	isCompanyAdmin, err := s.IsCompanyAdmin(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	if !isCompanyAdmin {
		isManager, err := s.IsDepartmentManager(ctx, caller.UserID, departmentID)
		if err != nil {
			return nil, err
		}
		if !isManager {
			return nil, werrors.NewForbiddenError("仅公司或本部门管理者可查看")
		}
	}
	if _, err := s.GetDepartmentByID(ctx, departmentID); err != nil {
		return nil, err
	}
	members, err := s.memberSvc.ListByTenant(ctx, departmentID)
	if err != nil {
		return nil, err
	}
	managers := make([]*types.DepartmentManagerInfo, 0, len(members))
	for _, m := range members {
		if m.Role == types.TenantRoleAdmin || m.Role == types.TenantRoleOwner {
			info, err := s.managerInfo(ctx, m.UserID, departmentID)
			if err != nil {
				return nil, err
			}
			managers = append(managers, info)
		}
	}
	return managers, nil
}

// isCompanyEmployee reports whether the user belongs to this company.
// A user with a membership in the company root or one of its departments is
// an employee; a newly registered user with no membership at all is also
// accepted (department-less employees must be assignable before they join a
// department). Only users whose active memberships all point at an unrelated
// tenant are rejected (A61③).
func (s *orgStructureService) isCompanyEmployee(ctx context.Context, userID string) (bool, error) {
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return false, err
	}
	memberships, err := s.memberSvc.ListByUser(ctx, userID)
	if err != nil {
		return false, err
	}
	activeCount := 0
	for _, m := range memberships {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		activeCount++
		if m.TenantID == root.ID {
			return true, nil
		}
		tenant, err := s.tenantRepo.GetTenantByID(ctx, m.TenantID)
		if err != nil || tenant == nil {
			continue
		}
		if tenant.ParentID != nil && *tenant.ParentID == root.ID {
			return true, nil
		}
	}
	// No active membership → registered but not yet in a department; that
	// person is still part of this single-company deployment.
	return activeCount == 0, nil
}

// ListCompanyMembers returns every active employee of the company for the
// department-manager picker (任务70/A61①) and personal-KB sharing
// (任务74/A66). Rows are deduplicated by user; when a user belongs to a
// department, that department is shown instead of the company-root
// placeholder. Readable by any company employee; external tenants get 403.
func (s *orgStructureService) ListCompanyMembers(
	ctx context.Context, caller types.Caller,
) ([]*types.CompanyMemberInfo, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	isEmployee, err := s.isCompanyEmployee(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	if !isEmployee {
		return nil, werrors.NewForbiddenError("仅本公司员工可查看")
	}
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return nil, err
	}
	departments, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, err
	}

	type tenantMembers struct {
		tenant *types.Tenant
		isRoot bool
		rows   []*types.TenantMember
	}
	sources := make([]tenantMembers, 0, len(departments)+1)
	// Departments first so a department membership wins over the root
	// placeholder when the same user appears in both.
	for _, dept := range departments {
		rows, err := s.memberSvc.ListByTenant(ctx, dept.ID)
		if err != nil {
			return nil, err
		}
		sources = append(sources, tenantMembers{tenant: dept, rows: rows})
	}
	rootRows, err := s.memberSvc.ListByTenant(ctx, root.ID)
	if err != nil {
		return nil, err
	}
	sources = append(sources, tenantMembers{tenant: root, isRoot: true, rows: rootRows})

	seen := make(map[string]bool)
	ids := make([]string, 0)
	raw := make([]*types.CompanyMemberInfo, 0)
	for _, src := range sources {
		for _, m := range src.rows {
			if m == nil || m.Status != types.TenantMemberStatusActive || m.UserID == "" {
				continue
			}
			if seen[m.UserID] {
				continue
			}
			seen[m.UserID] = true
			info := &types.CompanyMemberInfo{
				UserID: m.UserID, Role: string(m.Role),
				JobTitle: m.JobTitle, JobCategory: m.JobCategory, SeatIndex: m.SeatIndex,
			}
			if !src.isRoot {
				deptID := src.tenant.ID
				info.DepartmentID = &deptID
				info.DepartmentName = src.tenant.Name
			} else {
				info.DepartmentName = root.Name
			}
			raw = append(raw, info)
			ids = append(ids, m.UserID)
		}
	}

	usersByID := map[string]*types.User{}
	if s.userService != nil && len(ids) > 0 {
		if batch, err := s.userService.GetUsersByIDs(ctx, ids); err == nil {
			usersByID = batch
		} else {
			logger.Warnf(ctx, "ListCompanyMembers batch user lookup failed: %v", err)
		}
	}
	activeMembers := make([]*types.CompanyMemberInfo, 0, len(raw))
	for _, info := range raw {
		if user, ok := usersByID[info.UserID]; ok && user != nil {
			if !user.IsActive {
				continue
			}
			info.Username = user.Username
			info.Email = user.Email
		}
		activeMembers = append(activeMembers, info)
	}
	raw = activeMembers
	sort.SliceStable(raw, func(i, j int) bool {
		left := strings.ToLower(raw[i].Username + "\x00" + raw[i].Email)
		right := strings.ToLower(raw[j].Username + "\x00" + raw[j].Email)
		if left == right {
			return raw[i].UserID < raw[j].UserID
		}
		return left < right
	})
	return raw, nil
}

// managerInfo enriches a membership row with display fields, best-effort:
// a missing user record degrades to an ID-only row instead of failing the
// whole list (dangling memberships must stay visible for cleanup).
func (s *orgStructureService) managerInfo(ctx context.Context, userID string, departmentID uint64) (*types.DepartmentManagerInfo, error) {
	info := &types.DepartmentManagerInfo{
		UserID:       userID,
		DepartmentID: departmentID,
	}
	if s.userService != nil {
		if user, err := s.userService.GetUserByID(ctx, userID); err == nil && user != nil {
			info.Username = user.Username
			info.Email = user.Email
		}
	}
	return info, nil
}

// CreateJoinRequest submits a department join request. Only users without
// any department membership may apply (一人一部门；A51②). The unique partial
// index from migration 000154 additionally blocks duplicate pending
// requests for the same (user, department).
func (s *orgStructureService) CreateJoinRequest(
	ctx context.Context, caller types.Caller, departmentID uint64, reason string,
) (*types.DepartmentJoinRequest, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	if _, err := s.GetDepartmentByID(ctx, departmentID); err != nil {
		return nil, err
	}
	dept, _ := s.tenantRepo.GetTenantByID(ctx, departmentID)
	if dept.Status != types.DepartmentStatusActive {
		return nil, werrors.NewValidationError("该部门已停用，暂停接受加入申请")
	}
	// 一人一部门：已属于任何部门（含被停用部门的成员？成员资格仍在）→ 拒绝。
	memberships, err := s.memberSvc.ListByUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	for _, m := range memberships {
		tenant, err := s.tenantRepo.GetTenantByID(ctx, m.TenantID)
		if err != nil {
			continue // 租户已删的悬空成员资格不阻塞申请
		}
		if tenant.ParentID != nil {
			return nil, werrors.NewConflictError("你已属于某个部门，不能重复申请")
		}
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > joinReasonMaxRunes {
		return nil, werrors.NewValidationError("申请理由最长 512 个字符")
	}
	// 同部门已有 pending：给友好报错而不是等唯一索引报错。
	existing, err := s.joinRepo.ListByUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	for _, r := range existing {
		if r.DeptTenantID == departmentID && r.Status == types.DepartmentJoinStatusPending {
			return nil, werrors.NewConflictError("已提交过申请，等待审批中")
		}
	}
	req := &types.DepartmentJoinRequest{
		UserID:       caller.UserID,
		DeptTenantID: departmentID,
		Reason:       reason,
	}
	if err := s.joinRepo.Create(ctx, req); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "Join request created: user=%s dept=%d id=%s", caller.UserID, departmentID, req.ID)
	if s.approvalDispatcher != nil {
		applicantName := caller.UserID
		if s.userService != nil {
			if u, uErr := s.userService.GetUserByID(ctx, caller.UserID); uErr == nil && u != nil && u.Username != "" {
				applicantName = u.Username
			}
		}
		if applicantName == caller.UserID {
			applicantName = resolveApprovalApplicantName(ctx, caller.UserID, nil)
		}
		summary := req.Reason
		if summary == "" {
			summary = "申请加入部门"
		}
		dispatchTenantID := uint64(0)
		if s.tenantRepo != nil {
			if root, rErr := s.tenantRepo.GetCompanyRootTenant(ctx); rErr == nil && root != nil {
				dispatchTenantID = root.ID
			}
		}
		if dErr := s.approvalDispatcher.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
			ApprovalType:  types.IMApprovalTypeJoinRequest,
			BusinessID:    req.ID,
			TenantID:      dispatchTenantID,
			Title:         "入部申请审批",
			Summary:       summary,
			ApplicantName: applicantName,
		}); dErr != nil {
			logger.Warnf(ctx, "Join request card dispatch failed (non-blocking): id=%s err=%v", req.ID, dErr)
		}
	}
	return req, nil
}

// ListMyJoinRequests returns the caller's own join requests, newest first.
func (s *orgStructureService) ListMyJoinRequests(ctx context.Context, userID string) ([]*types.DepartmentJoinRequest, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	return s.joinRepo.ListByUser(ctx, userID)
}

// ListPendingJoinRequests returns pending requests across the company's
// departments. Company admin only (A51③).
func (s *orgStructureService) ListPendingJoinRequests(
	ctx context.Context, caller types.Caller,
) ([]*types.DepartmentJoinRequest, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return nil, err
	}
	departments, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]uint64, 0, len(departments))
	for _, d := range departments {
		ids = append(ids, d.ID)
	}
	rows, err := s.joinRepo.ListPendingByDepartments(ctx, ids)
	if err != nil {
		return nil, err
	}
	// Fallback enrichment when a join request comes from an in-memory/mock repo or missing join column.
	if s.userService != nil && len(rows) > 0 {
		missingIDs := make([]string, 0, len(rows))
		seen := make(map[string]struct{}, len(rows))
		for _, r := range rows {
			if r != nil && r.UserID != "" && (r.Username == "" || r.Email == "") {
				if _, ok := seen[r.UserID]; !ok {
					seen[r.UserID] = struct{}{}
					missingIDs = append(missingIDs, r.UserID)
				}
			}
		}
		if len(missingIDs) > 0 {
			if users, err := s.userService.GetUsersByIDs(ctx, missingIDs); err == nil {
				for _, r := range rows {
					if r == nil {
						continue
					}
					if u := users[r.UserID]; u != nil {
						if r.Username == "" {
							r.Username = u.Username
						}
						if r.Email == "" {
							r.Email = u.Email
						}
					}
				}
			}
		}
	}
	return rows, nil
}

// ReviewJoinRequest approves or rejects a pending request (A51③④⑤).
// Approval adds the user as a department contributor and provisions their
// personal KB in the department tenant (design D3). Rejection keeps the
// user department-less and allows re-applying.
func (s *orgStructureService) ReviewJoinRequest(
	ctx context.Context, caller types.Caller, requestID string, approve bool,
) (*types.DepartmentJoinRequest, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if err := s.requireCompanyAdmin(ctx, caller); err != nil {
		return nil, err
	}
	req, err := s.joinRepo.GetByID(ctx, requestID)
	if err != nil {
		if errors.Is(err, repository.ErrDepartmentJoinRequestNotFound) {
			return nil, werrors.NewNotFoundError("申请不存在")
		}
		return nil, err
	}
	if req.Status != types.DepartmentJoinStatusPending {
		return nil, werrors.NewConflictError("该申请已处理过")
	}

	if !approve {
		if err := s.joinRepo.SetReviewed(ctx, req.ID, types.DepartmentJoinStatusRejected, caller.UserID); err != nil {
			return nil, err
		}
		logger.Infof(ctx, "Join request rejected: id=%s by=%s", req.ID, caller.UserID)
		s.emitOrgAudit(ctx, caller, types.AuditActionJoinRequestRejected, req.ID, map[string]interface{}{
			"user_id": req.UserID, "dept_tenant_id": req.DeptTenantID,
		})
		return s.joinRepo.GetByID(ctx, req.ID)
	}

	// 批准前置：部门必须仍启用；申请人在等待期间不得已加入其他部门。
	dept, err := s.tenantRepo.GetTenantByID(ctx, req.DeptTenantID)
	if err != nil {
		return nil, werrors.NewNotFoundError("部门不存在")
	}
	// A49⑤ 的纵深防御：成员只能写进「挂了公司」的子租户；请求行被篡改成
	// 根租户或孤儿租户时一律拒绝。
	if dept.ParentID == nil {
		return nil, werrors.NewForbiddenError("目标工作区不是部门")
	}
	if dept.Status != types.DepartmentStatusActive {
		return nil, werrors.NewConflictError("部门已停用，无法批准；可先恢复部门再审批")
	}
	otherMemberships, err := s.memberSvc.ListByUser(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	for _, m := range otherMemberships {
		tenant, err := s.tenantRepo.GetTenantByID(ctx, m.TenantID)
		if err != nil {
			continue
		}
		if tenant.ParentID != nil {
			return nil, werrors.NewConflictError("申请人已加入其他部门，无法重复批准")
		}
	}

	invitedBy := caller.UserID
	if _, err := s.memberSvc.AddMember(ctx, req.UserID, req.DeptTenantID, types.TenantRoleContributor, &invitedBy); err != nil {
		return nil, err
	}
	// 自动建个人库（design D3：个人库落在部门租户内）。幂等：已有则跳过。
	if s.personalKB != nil {
		if err := s.personalKB.EnsureDefaultPersonalKB(ctx, req.UserID, dept); err != nil {
			logger.ErrorWithFields(ctx, err, map[string]interface{}{
				"user_id": req.UserID, "dept_tenant_id": req.DeptTenantID,
			})
			// 不回滚成员资格：入库失败可由管理员手动补建，审批结果保留。
		}
	}
	if err := s.joinRepo.SetReviewed(ctx, req.ID, types.DepartmentJoinStatusApproved, caller.UserID); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "Join request approved: id=%s user=%s dept=%d by=%s", req.ID, req.UserID, req.DeptTenantID, caller.UserID)
	s.emitOrgAudit(ctx, caller, types.AuditActionJoinRequestApproved, req.ID, map[string]interface{}{
		"user_id": req.UserID, "dept_tenant_id": req.DeptTenantID,
	})
	// AddMember already broadcasts the committed membership addition.
	return s.joinRepo.GetByID(ctx, req.ID)
}
