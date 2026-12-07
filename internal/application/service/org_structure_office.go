package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

var officeHexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// notifyDepartmentChanged 从已存在的部门行取公司根租户并广播。
func (s *orgStructureService) notifyDepartmentChanged(ctx context.Context, departmentID uint64, reason string) {
	dept, err := s.GetDepartmentByID(ctx, departmentID)
	if err != nil || dept == nil || dept.ParentID == nil {
		return
	}
	notifyOrgChanged(s.orgChangeNotifier, *dept.ParentID, reason)
}

// UpdateDepartment 任务184/A95：开放公司管理员修改部门名与空间配置。
//
// 8-40 的旧「不可改名」限制由 7.2-68/8-58 正式修订；物理删除仍禁止，
// 部门「删减」只能走 SetDepartmentStatus 的软停用冻结语义。
func (s *orgStructureService) UpdateDepartment(
	ctx context.Context, caller types.Caller, departmentID uint64, req types.DepartmentOfficeUpdate,
) (*types.Tenant, error) {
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
	if req.Name == nil && req.OfficeConfig == nil {
		return nil, werrors.NewValidationError("没有需要更新的部门字段")
	}

	var dept *types.Tenant
	isRootHQ := departmentID == root.ID
	if isRootHQ {
		dept = root
	} else {
		dept, err = s.GetDepartmentByID(ctx, departmentID)
		if err != nil {
			return nil, err
		}
		if dept.ParentID == nil || *dept.ParentID != root.ID {
			return nil, werrors.NewForbiddenError("仅可修改本公司的部门")
		}
	}

	changes := make(map[string]interface{})
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || utf8.RuneCountInString(name) > departmentNameMaxRunes {
			return nil, werrors.NewValidationError("部门名称不能为空且最长 64 个字符")
		}
		if !isRootHQ && !strings.EqualFold(name, dept.Name) {
			children, listErr := s.tenantRepo.ListChildTenants(ctx, root.ID)
			if listErr != nil {
				return nil, listErr
			}
			for _, child := range children {
				if child == nil || child.ID == dept.ID || !strings.EqualFold(child.Status, types.DepartmentStatusActive) {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(child.Name), name) {
					return nil, werrors.NewValidationError("同公司已存在同名活跃部门")
				}
			}
		}
		dept.Name = name
		changes["name"] = name
	}

	if req.OfficeConfig != nil {
		cfg := *req.OfficeConfig
		if cfg.ZoneColor != "" && !officeHexColorPattern.MatchString(cfg.ZoneColor) {
			return nil, werrors.NewValidationError("分区配色必须是 #RRGGBB 格式")
		}
		if cfg.FloorNo < 1 || cfg.FloorNo > 20 {
			return nil, werrors.NewValidationError("楼层必须在 1..20 之间")
		}
		if cfg.SortOrder < 0 || cfg.SortOrder > 999 {
			return nil, werrors.NewValidationError("分区排序必须在 0..999 之间")
		}
		if cfg.ZoneStyle == "" {
			cfg.ZoneStyle = "modern_glass"
		}
		if utf8.RuneCountInString(cfg.ZoneStyle) > 32 {
			return nil, werrors.NewValidationError("分区风格标识最长 32 个字符")
		}
		if cfg.Capacity < 0 || cfg.Capacity > 99 {
			return nil, werrors.NewValidationError("空间额定人数必须在 0..99 之间")
		}
		cfg.Description = strings.TrimSpace(cfg.Description)
		if utf8.RuneCountInString(cfg.Description) > 200 {
			return nil, werrors.NewValidationError("部门空间简介最长 200 个字符")
		}
		if isRootHQ && dept.OfficeConfig != nil {
			// 根租户同时承载公司品牌字段，更新总部房间配色/风格时必须完整保留品牌字段。
			cfg.BrandLogoURL = dept.OfficeConfig.BrandLogoURL
			cfg.BrandLogoFile = dept.OfficeConfig.BrandLogoFile
			cfg.BrandSlogan = dept.OfficeConfig.BrandSlogan
			cfg.AccentColor = dept.OfficeConfig.AccentColor
			cfg.ThemePreset = dept.OfficeConfig.ThemePreset
		} else {
			// 子部门清空根租户专属品牌字段。
			cfg.BrandLogoURL = ""
			cfg.BrandLogoFile = ""
			cfg.BrandSlogan = ""
			cfg.AccentColor = ""
			cfg.ThemePreset = ""
		}
		dept.OfficeConfig = &cfg
		changes["office_config"] = cfg
	}

	if err := s.tenantRepo.UpdateTenant(ctx, dept); err != nil {
		return nil, err
	}
	s.emitOrgAudit(ctx, caller, types.AuditActionDepartmentUpdated, strconv.FormatUint(departmentID, 10), changes)
	notifyOrgChanged(s.orgChangeNotifier, root.ID, fmt.Sprintf("department.updated:%d", departmentID))
	logger.Infof(ctx, "Department office profile updated: dept=%d by user=%s", departmentID, caller.UserID)
	return dept, nil
}

func (s *orgStructureService) emitOrgAccessDenied(
	ctx context.Context, caller types.Caller, departmentID uint64, reason string,
) {
	if s == nil || s.audit == nil {
		return
	}
	details, _ := json.Marshal(map[string]any{
		"reason":        reason,
		"department_id": departmentID,
	})
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditActionAccessDenied,
		TargetType:  "department",
		TargetID:    strconv.FormatUint(departmentID, 10),
		Outcome:     types.AuditOutcomeDenied,
		Details:     types.JSON(details),
	})
}

// AddDepartmentMember 任务195/A106：统一闭环部门真实员工账号入驻与多角色权限校验。
//   - 公司管理员（及系统管理员）：可向总公司 HQ 或任意活跃子部门添加成员，支持直接新建无独立个人空间的员工账号并自动生成一次性初始密码；
//   - 部门管理员：仅可将已注册本公司/待分配账号作为 contributor/viewer 拉入自己管理的活跃子部门（禁止新建系统账号、禁止跨部门、禁止授予管理员）；
//   - 普通员工 / 未分配用户：一律 403 并记 rbac.access_denied 审计；
//   - 组织不变量：强制校验一人一子部门（跨部门须走调岗）、自动初始化部门内个人知识库、自动核销同部门待审批申请并广播 3D 场景实时刷新。
func (s *orgStructureService) AddDepartmentMember(
	ctx context.Context, caller types.Caller, departmentID uint64, req types.AddDepartmentMemberRequest,
) (*types.AddDepartmentMemberResult, error) {
	if err := s.requireOrgStructure(ctx); err != nil {
		return nil, err
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	root, err := s.EnsureCompanyRoot(ctx, "")
	if err != nil {
		return nil, err
	}

	isCompAdmin, err := s.IsCompanyAdmin(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	if !isCompAdmin && types.IsSystemAdminFromContext(ctx) {
		isCompAdmin = true
	}
	if !isCompAdmin {
		isManager, mgrErr := s.IsDepartmentManager(ctx, caller.UserID, departmentID)
		if mgrErr != nil {
			return nil, mgrErr
		}
		if !isManager || (caller.TenantID != 0 && caller.TenantID != departmentID) {
			s.emitOrgAccessDenied(ctx, caller, departmentID, "add_department_member_forbidden")
			return nil, werrors.NewForbiddenError("仅公司管理员或本部门管理员可添加部门成员")
		}
	}

	var targetTenant *types.Tenant
	isRootHQ := departmentID == root.ID
	if isRootHQ {
		if !isCompAdmin {
			s.emitOrgAccessDenied(ctx, caller, departmentID, "dept_admin_cannot_add_to_hq")
			return nil, werrors.NewForbiddenError("仅公司管理员可向总公司空间添加成员")
		}
		if !isOfficeTenantActive(root.Status) {
			return nil, werrors.NewConflictError("总公司空间已停用")
		}
		targetTenant = root
	} else {
		targetTenant, err = s.GetDepartmentByID(ctx, departmentID)
		if err != nil {
			return nil, err
		}
		if targetTenant.ParentID == nil || *targetTenant.ParentID != root.ID {
			s.emitOrgAccessDenied(ctx, caller, departmentID, "external_department")
			return nil, werrors.NewForbiddenError("仅可向本公司的下属部门添加成员")
		}
		if targetTenant.Status != types.DepartmentStatusActive {
			return nil, werrors.NewConflictError("目标部门已停用，请先恢复启用部门后再添加成员")
		}
	}

	role := req.Role
	if role == "" {
		role = types.TenantRoleContributor
	}
	if role != types.TenantRoleContributor && role != types.TenantRoleViewer && role != types.TenantRoleAdmin {
		return nil, werrors.NewValidationError("部门成员角色仅支持 contributor / viewer / admin")
	}
	if !isCompAdmin && role == types.TenantRoleAdmin {
		s.emitOrgAccessDenied(ctx, caller, departmentID, "dept_admin_cannot_grant_admin")
		return nil, werrors.NewForbiddenError("部门管理员仅可添加普通成员或只读成员，任免部门管理员须由公司管理员操作")
	}

	jobTitle := strings.TrimSpace(req.JobTitle)
	if utf8.RuneCountInString(jobTitle) > 64 {
		return nil, werrors.NewValidationError("岗位头衔最长 64 个字符")
	}
	jobCategory := req.JobCategory
	if jobCategory != "" && !types.IsValidJobCategory(jobCategory) {
		return nil, werrors.NewValidationError("岗位职业分类不合法")
	}

	email := strings.TrimSpace(req.Email)
	if email == "" {
		return nil, werrors.NewValidationError("企业登录邮箱不能为空")
	}
	if s.userService == nil {
		return nil, werrors.NewServiceUnavailableError("用户服务未配置")
	}

	var user *types.User
	var generatedPassword string
	if req.CreateAccount {
		if !isCompAdmin {
			s.emitOrgAccessDenied(ctx, caller, departmentID, "dept_admin_cannot_create_user")
			return nil, werrors.NewForbiddenError("仅公司管理员可直接新建系统员工账号")
		}
		username := strings.TrimSpace(req.Username)
		if utf8.RuneCountInString(username) < 2 || utf8.RuneCountInString(username) > 50 {
			return nil, werrors.NewValidationError("员工真实姓名长度须在 2–50 个字符之间")
		}
		var pwdPtr *string
		if req.Password != nil && strings.TrimSpace(*req.Password) != "" {
			trimmed := strings.TrimSpace(*req.Password)
			pwdPtr = &trimmed
		}
		createdUser, genPwd, createErr := s.userService.AdminCreateUser(
			ctx,
			&types.AdminCreateUserRequest{
				Username: username,
				Email:    email,
				Password: pwdPtr,
			},
			types.TenantProvisioningTenantless,
		)
		if createErr != nil {
			if errors.Is(createErr, ErrUserEmailExists) ||
				errors.Is(createErr, ErrUserUsernameExists) ||
				errors.Is(createErr, ErrUserIdentityConflict) {
				return nil, werrors.NewConflictError("该邮箱或姓名已存在系统账号，请切换「邀请已有注册账号」模式拉入")
			}
			return nil, werrors.NewValidationError(createErr.Error())
		}
		user = createdUser
		generatedPassword = genPwd
	} else {
		foundUser, lookupErr := s.userService.GetUserByEmail(ctx, email)
		if lookupErr != nil || foundUser == nil {
			if errors.Is(lookupErr, apprepo.ErrUserNotFound) || foundUser == nil {
				return nil, werrors.NewNotFoundError("该邮箱尚未注册系统账号，请由公司管理员新建账号或让员工先完成注册")
			}
			return nil, werrors.NewNotFoundError("未找到该邮箱对应的系统账号")
		}
		if !foundUser.IsActive {
			return nil, werrors.NewForbiddenError("该员工账号处于停用或离职冻结状态，无法入驻部门")
		}
		user = foundUser
	}

	belongs, empErr := s.isCompanyEmployee(ctx, user.ID)
	if empErr != nil {
		return nil, empErr
	}
	if !belongs {
		return nil, werrors.NewForbiddenError("该用户不属于本公司")
	}

	memberships, listErr := s.memberSvc.ListByUser(ctx, user.ID)
	if listErr != nil {
		return nil, listErr
	}
	for _, m := range memberships {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		if m.TenantID == departmentID {
			return nil, werrors.NewConflictError("该员工已在目标部门中")
		}
		if !isRootHQ {
			mt, tErr := s.tenantRepo.GetTenantByID(ctx, m.TenantID)
			if tErr == nil && mt != nil && mt.ParentID != nil && *mt.ParentID == root.ID {
				return nil, werrors.NewConflictError(
					fmt.Sprintf("该员工已归属部门「%s」，如需调动请使用跨部门调岗功能", mt.Name),
				)
			}
		}
	}

	invitedBy := caller.UserID
	if _, addErr := s.memberSvc.AddMember(ctx, user.ID, departmentID, role, &invitedBy); addErr != nil {
		if errors.Is(addErr, ErrMembershipAlreadyExists) {
			return nil, werrors.NewConflictError("该员工已在目标部门中")
		}
		return nil, addErr
	}

	profileUpdates := map[string]any{}
	if jobTitle != "" {
		profileUpdates["job_title"] = jobTitle
	}
	if jobCategory != "" {
		profileUpdates["job_category"] = jobCategory
	}
	if len(profileUpdates) > 0 && s.db != nil {
		if pErr := s.db.WithContext(ctx).Model(&types.TenantMember{}).
			Where("user_id = ? AND tenant_id = ? AND deleted_at IS NULL", user.ID, departmentID).
			Updates(profileUpdates).Error; pErr != nil {
			logger.Warnf(ctx, "AddDepartmentMember profile update failed: user=%s dept=%d err=%v", user.ID, departmentID, pErr)
		}
	}

	if !isRootHQ && s.personalKB != nil {
		if kbErr := s.personalKB.EnsureDefaultPersonalKB(ctx, user.ID, targetTenant); kbErr != nil {
			logger.Warnf(ctx, "AddDepartmentMember personal KB provision failed: user=%s dept=%d err=%v", user.ID, departmentID, kbErr)
		}
	}

	if !isRootHQ && s.joinRepo != nil {
		if pendingReqs, reqErr := s.joinRepo.ListByUser(ctx, user.ID); reqErr == nil {
			for _, jr := range pendingReqs {
				if jr != nil && jr.DeptTenantID == departmentID && jr.Status == types.DepartmentJoinStatusPending {
					_ = s.joinRepo.SetReviewed(ctx, jr.ID, types.DepartmentJoinStatusApproved, caller.UserID)
				}
			}
		}
	}

	if !isRootHQ && role == types.TenantRoleAdmin {
		s.emitOrgAudit(ctx, caller, types.AuditActionDepartmentManagerSet, strconv.FormatUint(departmentID, 10), map[string]interface{}{
			"user_id": user.ID,
		})
	}
	notifyOrgChanged(s.orgChangeNotifier, root.ID, fmt.Sprintf("department.member_added:%d", departmentID))
	logger.Infof(ctx, "Department member onboarded: dept=%d user=%s role=%s create=%v by=%s",
		departmentID, user.ID, role, req.CreateAccount, caller.UserID)

	return &types.AddDepartmentMemberResult{
		UserID:            user.ID,
		Username:          user.Username,
		Email:             user.Email,
		DepartmentID:      departmentID,
		DepartmentName:    targetTenant.Name,
		Role:              role,
		JobTitle:          jobTitle,
		JobCategory:       jobCategory,
		GeneratedPassword: generatedPassword,
	}, nil
}
