package service

import (
	"context"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// 任务194/A105：AI 目标校验器（部门共享 + office_seat_enabled + 非 private + 本公司/本部门范围）。

// OfficeAITargetValidator 校验 AI 指令目标的合法性。
//
// 权限口径（任务194/A105）：
//   - 目标必须是未删除、office_seat_enabled = true 的共享 AI 工位：
//   - ai_agent      → visibility = 'department' 且 is_builtin = false；
//   - ai_automation → enabled = true；
//   - 公司根管理员（caller.TenantID == companyRootID && isOfficeAdmin(caller.Role)）可向本公司任一活跃部门的共享 AI 发令；
//   - 部门管理员与普通员工（viewer / contributor）仅可向本部门（result.TenantID == caller.TenantID）共享 AI 发令；
//   - 跨部门 AI、private 个人智能体、未启用工位、停用部门一律返回 403。
type OfficeAITargetValidator struct {
	db *gorm.DB
}

// NewOfficeAITargetValidator 构造 AI 目标校验器。
func NewOfficeAITargetValidator(db *gorm.DB) *OfficeAITargetValidator {
	return &OfficeAITargetValidator{db: db}
}

// ValidateAITarget 实现 DirectiveAITargetValidator 接口。
func (v *OfficeAITargetValidator) ValidateAITarget(
	ctx context.Context,
	targetKind types.DirectiveTargetKind,
	entityID string,
	caller types.Caller,
	companyRootID uint64,
) (uint64, error) {
	if v == nil || v.db == nil {
		return 0, werrors.NewServiceUnavailableError("AI target validation storage is not configured")
	}

	var targetTenantID uint64
	var err error
	switch targetKind {
	case types.DirectiveTargetAIAgent:
		targetTenantID, err = v.lookupEligibleAgentTenant(ctx, entityID)
	case types.DirectiveTargetAIAutomation:
		targetTenantID, err = v.lookupEligibleAutomationTenant(ctx, entityID)
	default:
		return 0, werrors.NewBadRequestError("invalid AI target kind")
	}
	if err != nil {
		return 0, err
	}

	if err := v.verifyTenantAccess(ctx, targetTenantID, caller, companyRootID); err != nil {
		return 0, err
	}
	return targetTenantID, nil
}

func (v *OfficeAITargetValidator) lookupEligibleAgentTenant(ctx context.Context, entityID string) (uint64, error) {
	var result struct {
		TenantID uint64 `gorm:"column:tenant_id"`
	}
	err := v.db.WithContext(ctx).
		Table("custom_agents").
		Select("tenant_id").
		Where("id = ? AND visibility = ? AND is_builtin = ? AND office_seat_enabled = ? AND deleted_at IS NULL",
			entityID, types.AgentVisibilityDepartment, false, true).
		Scan(&result).Error
	if err != nil {
		return 0, err
	}
	if result.TenantID == 0 {
		return 0, werrors.NewForbiddenError(
			"target AI agent not found, not shared to department, or not enabled as office seat")
	}
	return result.TenantID, nil
}

func (v *OfficeAITargetValidator) lookupEligibleAutomationTenant(ctx context.Context, entityID string) (uint64, error) {
	var result struct {
		TenantID uint64 `gorm:"column:tenant_id"`
	}
	err := v.db.WithContext(ctx).
		Table("automations").
		Select("tenant_id").
		Where("id = ? AND enabled = ? AND office_seat_enabled = ? AND deleted_at IS NULL",
			entityID, true, true).
		Scan(&result).Error
	if err != nil {
		return 0, err
	}
	if result.TenantID == 0 {
		return 0, werrors.NewForbiddenError(
			"target automation not found, not enabled, or not enabled as office seat")
	}
	return result.TenantID, nil
}

func (v *OfficeAITargetValidator) verifyTenantAccess(
	ctx context.Context, targetTenantID uint64, caller types.Caller, companyRootID uint64,
) error {
	var tenant types.Tenant
	if err := v.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", targetTenantID).
		First(&tenant).Error; err != nil {
		return werrors.NewForbiddenError("target AI department not found")
	}
	if !isOfficeTenantActive(tenant.Status) {
		return werrors.NewForbiddenError("target AI department is disabled")
	}
	// 同租户（本部门员工 / 本部门管理员 / 总部 AI）：直接放行。
	if targetTenantID == caller.TenantID {
		return nil
	}
	// 公司根管理员可向本公司名下任一活跃部门的共享 AI 发令。
	isCompanyRootAdmin := companyRootID != 0 && caller.TenantID == companyRootID && isOfficeAdmin(caller.Role)
	belongsToCompany := tenant.ID == companyRootID || (tenant.ParentID != nil && *tenant.ParentID == companyRootID)
	if isCompanyRootAdmin && belongsToCompany {
		return nil
	}
	return werrors.NewForbiddenError("cannot send directive to AI seat in another department")
}
