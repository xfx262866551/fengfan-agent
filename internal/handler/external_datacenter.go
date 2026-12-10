package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务124/A21,A24,A25：数据中台「一键装载演练库」与「在线问数试运行
// （Query Playground）」端点。两者均为 Admin 级（与数据源管理同一道闸）。

// SeedDemoOADataCenter godoc
// @Summary 一键装载风帆数据中台演练库
// @Description 幂等创建「风帆 OA 与考勤报销数据中台（只读演练库）」：迁移已供给
// @Description oa_center 角色与业务表，本接口完成数据源注册 → 只读认证 → 启用
// @Description → Schema 扫描 → 语义层白名单（4 表全开 + 中文业务字典 + 高敏列屏蔽）。
// @Tags 企业平台-数据中台
// @Param id path string true "空间ID"
// @Success 200 {object} map[string]any
// @Router /tenants/{id}/external-data-sources/seed-demo [post]
func (h *ExternalDataSourceHandler) SeedDemoOADataCenter(c *gin.Context) {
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
	ds, err := h.svc.SeedDemoOADataCenter(c.Request.Context(), tenantID)
	if err != nil {
		writeExternalDSError(c, err)
		return
	}

	// 附带语义层统计（前端 4 张指标卡直接消费）。
	tables, _ := h.svc.ListTables(c.Request.Context(), tenantID, ds.ID)
	columns, _ := h.svc.ListColumns(c.Request.Context(), tenantID, ds.ID)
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

// PlaygroundRequest 是问数试运行请求体。
type PlaygroundRequest struct {
	Question      string `json:"question" binding:"required"`
	DataSourceID  string `json:"data_source_id"`
	DataSourceNam string `json:"data_source_name"`
}

// Playground godoc
// @Summary 在线问数试运行（Query Playground）
// @Description 端到端执行 NL2SQL → 九重静态安全校验 → 只读执行，返回结构化
// @Description 结果（列/行/命中表/SQL 指纹），供数据中台页面当场验证问数效果。
// @Tags 企业平台-数据中台
// @Param id path string true "空间ID"
// @Param body body PlaygroundRequest true "{question, data_source_id?}"
// @Success 200 {object} map[string]any
// @Router /tenants/{id}/external-data-sources/playground [post]
func (h *ExternalDataSourceHandler) Playground(c *gin.Context) {
	tenantID := tenantIDFromContext(c)
	if tenantID == 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "tenant required"})
		return
	}
	var req PlaygroundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	question := strings.TrimSpace(req.Question)
	if question == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false, "error": "question is required"})
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	dsID := strings.TrimSpace(req.DataSourceID)
	if dsID == "" {
		// 按名称（或唯一已启用源）解析：演练场景传名即可。
		rows, listErr := h.svc.List(c.Request.Context(), tenantID)
		if listErr != nil {
			writeExternalDSError(c, listErr)
			return
		}
		want := strings.TrimSpace(req.DataSourceNam)
		for _, ds := range rows {
			if ds == nil || !ds.Enabled {
				continue
			}
			if want == "" || ds.Name == want {
				dsID = ds.ID
				break
			}
		}
		if dsID == "" {
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"error":   i18n.Localize(c.Request.Context(), "no enabled datasource; 一键装载演练库后再试"),
			})
			return
		}
	}
	// Playground 是管理员直连调试入口（无 agent 运行上下文），需要显式注入
	// chat 模型供 NL2SQL：取租户模型目录里默认/第一个 KnowledgeQA 模型。
	queryCtx := c.Request.Context()
	if modelID := h.defaultChatModelID(c.Request.Context(), tenantID); modelID != "" {
		queryCtx = context.WithValue(queryCtx, types.ChatModelIDContextKey, modelID)
	}
	res, err := h.query.RunQuery(queryCtx, tenantID, caller.UserID, dsID, question)
	if err != nil {
		var appErr *apperrors.AppError
		if asAppError(err, &appErr) {
			writeExternalDSError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"error":   err.Error(), // 安全拦截原因（A23/A24）原样给界面展示
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"data_source_name": res.DataSourceName,
			"tables":           res.Tables,
			"sql_digest":       res.SQLDigest,
			"columns":          res.Columns,
			"rows":             res.Rows,
			"row_count":        res.RowCount,
			"truncated":        res.Truncated,
			"summary":          res.Data,
		},
	})
}

// defaultChatModelID 取租户可用的 chat 模型 ID（优先 is_default，其次第一个
// KnowledgeQA 类型）。Playground 没有 agent 运行上下文，必须显式给出。
func (h *ExternalDataSourceHandler) defaultChatModelID(
	ctx context.Context, tenantID uint64,
) string {
	if h.models == nil {
		return ""
	}
	rows, err := h.models.ListModels(ctx)
	if err != nil {
		return ""
	}
	fallback := ""
	for _, m := range rows {
		if m == nil || !strings.EqualFold(string(m.Type), "KnowledgeQA") {
			continue
		}
		if m.IsDefault && m.TenantID == tenantID {
			return m.ID
		}
		if fallback == "" {
			fallback = m.ID
		}
	}
	return fallback
}

// asAppError 是 errors.As 的局部包装（避免在本文件引入 errors 包冲突）。
func asAppError(err error, target **apperrors.AppError) bool {
	for err != nil {
		if e, ok := err.(*apperrors.AppError); ok {
			*target = e
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// 确保 service 包引用（SeedDemoOADataCenter 经接口调用）。
var _ = service.ErrExternalDSNotFound
