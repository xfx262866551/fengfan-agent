package handler

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 营销工具组 API（阶段2）：提示词增强 + 出图。
//
// 出图端点依赖服务端环境变量（MARKETING_IMAGE_*），未配置时 /config 返回
// enabled=false，前端据此禁用按钮；直接调用出图会得到 503 + 可操作提示。

// MarketingHandler 营销工具。
type MarketingHandler struct {
	svc    service.MarketingService
	budget *service.BudgetQuotaService
}

// NewMarketingHandler constructs the handler.
func NewMarketingHandler(svc service.MarketingService, budget *service.BudgetQuotaService) *MarketingHandler {
	return &MarketingHandler{svc: svc, budget: budget}
}

// checkBudget evaluates FinOps quota for the caller. Returns true (and writes
// 429) when the caller is budget-blocked; returns false when the request may
// proceed. Fail-open: evaluation errors are logged but do not block.
//
// P0-B fix: 将 BudgetDecision 存入 context，避免下游 GetChatModel 二次
// Evaluate 导致 inflight 预留翻倍泄漏与降级池误重定向。
func (h *MarketingHandler) checkBudget(c *gin.Context) (bool, func()) {
	if h.budget == nil {
		return false, nil
	}
	caller := types.CallerFromContext(c.Request.Context())
	if caller.UserID == "" || caller.TenantID == 0 {
		return false, nil
	}
	dec, err := h.budget.Evaluate(c.Request.Context(), caller)
	if err != nil || dec == nil {
		return false, nil
	}
	// 将决策存入 context，GetChatModel / GenerateImage 检测到后跳过重复评估。
	ctx := types.WithBudgetDecision(c.Request.Context(), dec)
	c.Request = c.Request.WithContext(ctx)
	if dec.Blocked {
		dec.ReleaseInflight()
		appErr := werrors.NewTooManyRequestsError(dec.Message)
		c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": i18n.Localize(c.Request.Context(), appErr.Message)})
		c.Abort()
		return true, nil
	}
	return false, dec.ReleaseInflight
}

// Config godoc
// @Summary 营销工具配置状态
// @Tags 企业平台-营销工具
// @Router /tenants/{id}/marketing/config [get]
func (h *MarketingHandler) Config(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"image_enabled": h.svc.ImageConfigured(),
			// 任务81/A70：模型能力声明（text2image/image2image/multi_image）。
			// 画布「继续改」按 image2image 门控。
			"capabilities": h.svc.ImageCapabilities(),
		},
	})
}

// EnhancePrompt godoc
// @Summary 增强营销提示词
// @Tags 企业平台-营销工具
// @Router /tenants/{id}/marketing/prompt/enhance [post]
func (h *MarketingHandler) EnhancePrompt(c *gin.Context) {
	blocked, releaseBudget := h.checkBudget(c)
	if releaseBudget != nil {
		defer releaseBudget()
	}
	if blocked {
		return
	}
	var in types.MarketingPromptInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	// 品牌库必须走 KB 作用域端点：报告体里的 kb_id 会绕过 KBAccessRead 授权。
	if strings.TrimSpace(in.BrandKBID) != "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "brand_kb_id is only accepted on /knowledge-bases/:kb_id/marketing/prompt/enhance",
		})
		return
	}
	result, err := h.svc.EnhancePrompt(c.Request.Context(), in)
	if err != nil {
		writeMarketingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// EnhancePromptFromKB godoc
// @Summary 从部门知识库检索品牌规范并增强提示词
// @Tags 企业平台-营销工具
// @Router /tenants/{id}/knowledge-bases/{kb_id}/marketing/prompt/enhance [post]
func (h *MarketingHandler) EnhancePromptFromKB(c *gin.Context) {
	blocked, releaseBudget := h.checkBudget(c)
	if releaseBudget != nil {
		defer releaseBudget()
	}
	if blocked {
		return
	}
	var in types.MarketingPromptInput
	// 空 body 允许（brief 由 Validate 报"必填"），但坏 JSON 必须 400。
	if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	// 以路径参数为准：该端点前面有 KBAccessRead 守卫，已校验调用者读权限。
	in.BrandKBID = c.Param("kb_id")
	result, err := h.svc.EnhancePrompt(c.Request.Context(), in)
	if err != nil {
		writeMarketingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

// GenerateImage godoc
// @Summary 生成营销图片
// @Tags 企业平台-营销工具
// @Router /tenants/{id}/marketing/images [post]
func (h *MarketingHandler) GenerateImage(c *gin.Context) {
	blocked, releaseBudget := h.checkBudget(c)
	if releaseBudget != nil {
		defer releaseBudget()
	}
	if blocked {
		return
	}
	var in types.MarketingImageInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	result, err := h.svc.GenerateImage(c.Request.Context(), in)
	if err != nil {
		writeMarketingError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
}

func writeMarketingError(c *gin.Context, err error) {
	var appErr *werrors.AppError
	if errors.As(err, &appErr) && appErr != nil && appErr.HTTPCode > 0 {
		c.JSON(appErr.HTTPCode, gin.H{"success": false, "error": i18n.Localize(c.Request.Context(), appErr.Message)})
		return
	}
	switch {
	case errors.Is(err, service.ErrMarketingInvalid):
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
	case errors.Is(err, service.ErrMarketingUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "internal error"})
	}
}
