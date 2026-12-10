package handler

import (
	goerrors "errors"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// KnowledgeQualityHandler 暴露知识质量运营治理接口（任务156/A82）。
type KnowledgeQualityHandler struct {
	svc *service.KnowledgeQualityService
	// expiry 用于手动触发一轮有效期扫描。生产上扫描由每日 ticker 驱动，
	// 这个端点让部署后能立刻验证一次，验收时也不必等到第二天。
	expiry *service.KnowledgeExpiryRunner
}

// NewKnowledgeQualityHandler constructs the handler.
func NewKnowledgeQualityHandler(svc *service.KnowledgeQualityService) *KnowledgeQualityHandler {
	return &KnowledgeQualityHandler{svc: svc}
}

// WithExpiryRunner attaches the sweep runner for the manual trigger.
func (h *KnowledgeQualityHandler) WithExpiryRunner(r *service.KnowledgeExpiryRunner) *KnowledgeQualityHandler {
	h.expiry = r
	return h
}

// TriggerExpiryScan godoc
// @Summary      手动触发一轮文档有效期扫描
// @Description  扫出「已过期」与「7 天内到期」的文档并提醒管理员。只提醒，绝不删除文档
// @Tags         运营统计
// @Produce      json
// @Param        id path string true "空间ID"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/analytics/expiry-scan [post]
func (h *KnowledgeQualityHandler) TriggerExpiryScan(c *gin.Context) {
	caller := types.CallerFromContext(c.Request.Context())
	// 手动扫描与巡检同一权限口径：只有公司管理员可以触发，且只扫本公司作用域（任务156 审计 P1-3）。
	scopeTenantIDs, err := h.svc.CompanyScopeTenants(c.Request.Context(), caller)
	if err != nil {
		var appErr *apperrors.AppError
		if goerrors.As(err, &appErr) {
			c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": gin.H{
				"code": appErr.Code, "message": i18n.Localize(c.Request.Context(), appErr.Message), "details": appErr.Details,
			}})
			return
		}
		c.JSON(http.StatusInternalServerError,
			apperrors.NewInternalServerError("failed to trigger expiry scan"))
		return
	}
	if h.expiry == nil {
		c.JSON(http.StatusServiceUnavailable,
			apperrors.NewServiceUnavailableError("有效期扫描未接线"))
		return
	}
	res := h.expiry.SweepTenants(c.Request.Context(), scopeTenantIDs)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{
		"expired":   res.Expired,
		"upcoming":  res.Upcoming,
		"notified":  res.Notified,
		"tenants":   res.Tenants,
		"truncated": res.Truncated,
	}})
}

// ZeroHitDocs godoc
// @Summary      零命中/低命中文档巡检
// @Description  统计窗口内被问答引用次数 <= max_hits 的文档；零命中排最前。只读，不删文档
// @Tags         运营统计
// @Produce      json
// @Param        id        path  string true  "空间ID" extensions(x-agent=workspace_id)
// @Param        days      query int    false "统计窗口天数（默认 30，上限 365）" extensions(x-agent,x-agent-maximum=365)
// @Param        max_hits  query int    false "命中次数上限（默认 0 = 只看零命中）" extensions(x-agent,x-agent-maximum=1000)
// @Param        limit     query int    false "返回上限（默认 200，上限 1000）" extensions(x-agent,x-agent-maximum=1000)
// @Success      200 {object} handler.DataResponse{data=service.ZeroHitDocList}
// @Security     Bearer
// @x-agent      {"id":"quality.zero_hit_docs","role":"admin","risk":"read","max_items":200}
// @x-agent-hint "Documents nobody retrieved in the window, zero-hit first, with hit counts. Company admins only. Reads metadata, never file contents."
// @Router       /tenants/{id}/analytics/zero-hit-docs [get]
func (h *KnowledgeQualityHandler) ZeroHitDocs(c *gin.Context) {
	days := 30
	if raw := c.Query("days"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 365 {
			days = parsed
		}
	}
	maxHits := 0
	if raw := c.Query("max_hits"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 {
			maxHits = parsed
		}
	}
	limit := 200
	if raw := c.Query("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1000 {
			limit = parsed
		}
	}

	caller := types.CallerFromContext(c.Request.Context())
	res, err := h.svc.ZeroHitDocs(c.Request.Context(), caller, days, maxHits, limit)
	if err != nil {
		var appErr *apperrors.AppError
		if goerrors.As(err, &appErr) {
			c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": gin.H{
				"code": appErr.Code, "message": i18n.Localize(c.Request.Context(), appErr.Message), "details": appErr.Details,
			}})
			return
		}
		c.JSON(http.StatusInternalServerError,
			apperrors.NewInternalServerError("failed to inspect zero-hit documents"))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}
