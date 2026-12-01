package service

import (
	"context"
	"encoding/json"
	"fmt"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const officeAISeatMaxPerDepartment = 8

// OfficeAISeatService 管理部门共享 Agent 与定时自动化的 AI 工位勾选。
type OfficeAISeatService struct {
	db       *gorm.DB
	scope    *OfficeCollaborationService
	audit    OfficeAuditSink
	notifier OfficeOrgChangeNotifier
}

// NewOfficeAISeatServiceForContainer 构造强类型 AI 工位管理服务。
func NewOfficeAISeatServiceForContainer(
	db *gorm.DB,
	scope *OfficeCollaborationService,
	audit interfaces.AuditLogService,
) *OfficeAISeatService {
	var sink OfficeAuditSink
	if audit != nil {
		sink = audit
	}
	return &OfficeAISeatService{db: db, scope: scope, audit: sink}
}

// SetOrgChangeNotifier 注入组织变更广播面。
func (s *OfficeAISeatService) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.notifier = notifier
}

// GetAISeats 返回目标部门可选共享智能体与自动化，绝不加载提示词或运行正文。
func (s *OfficeAISeatService) GetAISeats(
	ctx context.Context, pathTenantID, requestedDeptTenantID uint64,
) (*types.OfficeAISeatOptions, error) {
	scope, err := s.resolveDepartmentScope(ctx, pathTenantID, requestedDeptTenantID)
	if err != nil {
		return nil, err
	}
	return s.loadAISeatOptions(ctx, scope.DeptTenantID)
}

// UpdateAISeats 在部门行锁内校验并原子替换目标部门的 AI 工位勾选。
func (s *OfficeAISeatService) UpdateAISeats(
	ctx context.Context, pathTenantID, requestedDeptTenantID uint64, req types.OfficeAISeatUpdate,
) (*types.OfficeAISeatOptions, error) {
	scope, err := s.resolveDepartmentScope(ctx, pathTenantID, requestedDeptTenantID)
	if err != nil {
		return nil, err
	}
	if len(req.AgentIDs)+len(req.AutomationIDs) > officeAISeatMaxPerDepartment {
		return nil, werrors.NewValidationError("单个部门最多启用 8 个 AI 工位")
	}
	if err := validateUniqueAISeatIDs(req.AgentIDs); err != nil {
		return nil, err
	}
	if err := validateUniqueAISeatIDs(req.AutomationIDs); err != nil {
		return nil, err
	}
	if s.db == nil {
		return nil, werrors.NewServiceUnavailableError("AI 工位存储服务未配置")
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var department types.Tenant
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND parent_id IS NOT NULL", scope.DeptTenantID).
			First(&department).Error; err != nil {
			return err
		}
		if !isOfficeTenantActive(department.Status) {
			return werrors.NewForbiddenError("目标部门已停用")
		}
		if len(req.AgentIDs) > 0 {
			var matched int64
			if err := tx.Model(&types.CustomAgent{}).
				Where("tenant_id = ? AND id IN ? AND visibility = ? AND is_builtin = ?",
					scope.DeptTenantID, req.AgentIDs, types.AgentVisibilityDepartment, false).
				Count(&matched).Error; err != nil {
				return err
			}
			if matched != int64(len(req.AgentIDs)) {
				return werrors.NewForbiddenError("仅可启用本部门非内置的共享智能体")
			}
		}
		if len(req.AutomationIDs) > 0 {
			var matched int64
			if err := tx.Model(&types.Automation{}).
				Where("tenant_id = ? AND id IN ? AND enabled = ?", scope.DeptTenantID, req.AutomationIDs, true).
				Count(&matched).Error; err != nil {
				return err
			}
			if matched != int64(len(req.AutomationIDs)) {
				return werrors.NewForbiddenError("仅可启用本部门已启用的定时自动化")
			}
		}
		if err := tx.Model(&types.CustomAgent{}).
			Where("tenant_id = ?", scope.DeptTenantID).
			Update("office_seat_enabled", false).Error; err != nil {
			return err
		}
		if len(req.AgentIDs) > 0 {
			if err := tx.Model(&types.CustomAgent{}).
				Where("tenant_id = ? AND id IN ?", scope.DeptTenantID, req.AgentIDs).
				Update("office_seat_enabled", true).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&types.Automation{}).
			Where("tenant_id = ?", scope.DeptTenantID).
			Update("office_seat_enabled", false).Error; err != nil {
			return err
		}
		if len(req.AutomationIDs) > 0 {
			if err := tx.Model(&types.Automation{}).
				Where("tenant_id = ? AND id IN ?", scope.DeptTenantID, req.AutomationIDs).
				Update("office_seat_enabled", true).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	caller := types.CallerFromContext(ctx)
	details, _ := json.Marshal(map[string]any{
		"dept_tenant_id": scope.DeptTenantID,
		"agent_ids":      req.AgentIDs, "automation_ids": req.AutomationIDs,
	})
	if s.audit != nil {
		if err := s.audit.Log(ctx, &types.AuditLog{
			TenantID: scope.CompanyTenantID, ActorUserID: caller.UserID, ActorRole: string(caller.Role),
			Action: types.AuditActionOfficeAISeatUpdated, TargetType: "office_ai_seats",
			TargetID: fmt.Sprintf("%d", scope.DeptTenantID), Outcome: types.AuditOutcomeSuccess,
			Details: types.JSON(details),
		}); err != nil {
			logger.Warnf(ctx, "office AI seat audit failed: dept=%d err=%v", scope.DeptTenantID, err)
		}
	}
	notifyOrgChanged(s.notifier, scope.CompanyTenantID, "office.ai_seat_updated")
	return s.loadAISeatOptions(ctx, scope.DeptTenantID)
}

func (s *OfficeAISeatService) resolveDepartmentScope(
	ctx context.Context, pathTenantID, requestedDeptTenantID uint64,
) (*OfficeScope, error) {
	if s.scope == nil {
		return nil, werrors.NewServiceUnavailableError("office scope service is not configured")
	}
	scope, err := s.scope.ResolveScope(ctx, pathTenantID, requestedDeptTenantID)
	if err != nil {
		return nil, err
	}
	switch scope.Kind {
	case "department":
		return scope, nil
	case "company":
		return nil, werrors.NewValidationError("公司管理员必须通过 dept_tenant_id 指定目标部门")
	default:
		return nil, werrors.NewForbiddenError("仅公司管理员或部门管理员可管理 AI 工位")
	}
}

func (s *OfficeAISeatService) loadAISeatOptions(
	ctx context.Context, deptTenantID uint64,
) (*types.OfficeAISeatOptions, error) {
	options := &types.OfficeAISeatOptions{
		Agents:      make([]types.OfficeAISeatCandidate, 0),
		Automations: make([]types.OfficeAISeatCandidate, 0),
	}
	var agents []types.OfficeAISeatCandidate
	if err := s.db.WithContext(ctx).Model(&types.CustomAgent{}).
		Select("id", "name", "office_seat_enabled").
		Where("tenant_id = ? AND visibility = ? AND is_builtin = ?",
			deptTenantID, types.AgentVisibilityDepartment, false).
		Order("id ASC").Scan(&agents).Error; err != nil {
		return nil, err
	}
	options.Agents = append(options.Agents, agents...)
	var automations []types.OfficeAISeatCandidate
	if err := s.db.WithContext(ctx).Model(&types.Automation{}).
		Select("id", "name", "office_seat_enabled", "enabled").
		Where("tenant_id = ? AND enabled = ?", deptTenantID, true).
		Order("id ASC").Scan(&automations).Error; err != nil {
		return nil, err
	}
	options.Automations = append(options.Automations, automations...)
	return options, nil
}

func validateUniqueAISeatIDs(ids []string) error {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if id == "" {
			return werrors.NewValidationError("AI 工位实体 ID 不能为空")
		}
		if _, exists := seen[id]; exists {
			return werrors.NewValidationError("AI 工位实体 ID 不能重复")
		}
		seen[id] = struct{}{}
	}
	return nil
}
