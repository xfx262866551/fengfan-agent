package service

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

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
