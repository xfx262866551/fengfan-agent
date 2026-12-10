package handler

import (
	"context"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// erpDemoSeeder 是对 *service.externalDataSourceService.SeedDemoERPDataCenter 的窄接口断言，
// 避免修改共享的 ExternalDataSourceService 接口或破坏既有测试桩。
type erpDemoSeeder interface {
	SeedDemoERPDataCenter(ctx context.Context, tenantID uint64) (*types.ExternalDataSource, error)
}

// SeedDemoERPDataCenter godoc
// @Summary 一键装载风帆 ERP 产供销数据中台演练库
// @Description 幂等创建「风帆 ERP 产供销与财务数据中台（只读演练库）」：初始化
// @Description erp_center 隔离 Schema、erp_readonly 只读角色及 4 张 ERP 业务表，
// @Description 完成数据源注册 → 只读认证（A21）→ 启用 → Schema 扫描 → 语义层白名单
// @Description （4 表全开 + 中文业务字典 + A24 高敏列 unit_cost_yuan/contract_discount_rate 屏蔽）。
// @Tags 企业平台-数据中台
// @Param id path string true "空间ID"
// @Success 200 {object} map[string]any
// @Router /tenants/{id}/external-data-sources/seed-erp-demo [post]
func (h *ExternalDataSourceHandler) SeedDemoERPDataCenter(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if tenantID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "tenant required"})
		return
	}
	if !service.IsDemoSeedEnabled() {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"error":   service.ErrDemoSeedDisabled.Error(),
		})
		return
	}
	seeder, ok := h.svc.(erpDemoSeeder)
	if !ok {
		c.JSON(http.StatusNotImplemented, gin.H{
			"success": false,
			"error":   "erp demo seeder not configured",
		})
		return
	}

	ds, err := seeder.SeedDemoERPDataCenter(c.Request.Context(), tenantID)
	if err != nil {
		var appErr *apperrors.AppError
		if asAppError(err, &appErr) {
			status := appErr.HTTPCode
			if status == 0 {
				status = http.StatusInternalServerError
			}
			c.JSON(status, gin.H{"success": false, "error": i18n.Localize(c.Request.Context(), appErr.Message)})
			return
		}
		writeExternalDSError(c, err)
		return
	}

	// 使用 ds.TenantID（已解析到公司根租户）查询语义层统计，供前端 4 张指标卡直接消费。
	scopeTenantID := ds.TenantID
	if scopeTenantID == 0 {
		scopeTenantID = tenantID
	}
	tables, _ := h.svc.ListTables(c.Request.Context(), scopeTenantID, ds.ID)
	columns, _ := h.svc.ListColumns(c.Request.Context(), scopeTenantID, ds.ID)
	enabledTables, dictFields, sensitiveCols := 0, 0, 0
	for _, t := range tables {
		if t != nil && t.Enabled {
			enabledTables++
		}
	}
	for _, col := range columns {
		if col == nil {
			continue
		}
		if col.BusinessName != "" {
			dictFields++
		}
		if col.Sensitive {
			sensitiveCols++
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"datasource":        ds.View(),
			"enabled_tables":    enabledTables,
			"dict_fields":       dictFields,
			"sensitive_columns": sensitiveCols,
		},
	})
}
