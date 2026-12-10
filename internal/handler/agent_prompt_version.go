package handler

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// AgentPromptVersionHandler manages S4 immutable prompt versions and A/B test config.
type AgentPromptVersionHandler struct {
	svc *service.AgentPromptVersionService
}

// NewAgentPromptVersionHandler constructs the handler.
func NewAgentPromptVersionHandler(svc *service.AgentPromptVersionService) *AgentPromptVersionHandler {
	return &AgentPromptVersionHandler{svc: svc}
}

func promptVersionScope(c *gin.Context) (uint64, string, bool) {
	ctx := c.Request.Context()
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		caller := types.CallerFromContext(ctx)
		if caller.TenantID == 0 {
			c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": "missing tenant context"})
			return 0, "", false
		}
		tenantID = caller.TenantID
	}
	userID, _ := types.UserIDFromContext(ctx)
	if userID == "" {
		userID = types.CallerFromContext(ctx).UserID
	}
	return tenantID, userID, true
}

func writePromptVersionError(c *gin.Context, err error) {
	if blocked, ok := service.IsReleaseGateBlocked(err); ok {
		c.JSON(http.StatusConflict, gin.H{
			"success":     false,
			"error":       blocked.Error(),
			"gate_result": blocked.Verdict,
		})
		return
	}
	if errors.Is(err, service.ErrPromptAgentNotFound) || errors.Is(err, repository.ErrPromptVersionNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrPromptBuiltinImmutable) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if appErr, ok := werrors.IsAppError(err); ok {
		code := appErr.HTTPCode
		if code == 0 {
			code = http.StatusBadRequest
		}
		c.JSON(code, gin.H{"success": false, "error": i18n.Localize(c.Request.Context(), appErr.Message)})
		return
	}
	c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
}

// ListVersions godoc
// @Summary 列出 Agent 的所有 prompt 版本
// @Tags S4-Prompt版本
// @Router /agents/{id}/prompt-versions [get]
func (h *AgentPromptVersionHandler) ListVersions(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	versions, err := h.svc.ListVersions(c.Request.Context(), tenantID, agentID)
	if err != nil {
		writePromptVersionError(c, err)
		return
	}
	activeVersion, _ := h.svc.GetActiveVersion(c.Request.Context(), tenantID, agentID)
	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"data":           versions,
		"active_version": activeVersion,
	})
}

// CreateVersion godoc
// @Summary 创建新的 prompt 版本（不可变）
// @Tags S4-Prompt版本
// @Router /agents/{id}/prompt-versions [post]
func (h *AgentPromptVersionHandler) CreateVersion(c *gin.Context) {
	tenantID, userID, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	var body struct {
		Content     string `json:"content" binding:"required"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	v, err := h.svc.CreateVersion(c.Request.Context(), tenantID, agentID, body.Content, body.Description, userID)
	if err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": v})
}

// GetVersion godoc
// @Summary 获取指定 prompt 版本
// @Tags S4-Prompt版本
// @Router /agents/{id}/prompt-versions/{version} [get]
func (h *AgentPromptVersionHandler) GetVersion(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	versionNum, err := strconv.Atoi(c.Param("version"))
	if err != nil || versionNum <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid version number"})
		return
	}
	v, err := h.svc.GetVersion(c.Request.Context(), tenantID, agentID, versionNum)
	if err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": v})
}

// SetActiveVersion godoc
// @Summary 设置 Agent 的活跃 prompt 版本
// @Tags S4-Prompt版本
// @Router /agents/{id}/active-prompt-version [put]
func (h *AgentPromptVersionHandler) SetActiveVersion(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	var body struct {
		Version int `json:"version" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err := h.svc.SetActiveVersion(c.Request.Context(), tenantID, agentID, body.Version); err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "active_version": body.Version})
}

// GetABTest godoc
// @Summary 获取 Agent 的 A/B 测试配置
// @Tags S4-Prompt版本
// @Router /agents/{id}/ab-test [get]
func (h *AgentPromptVersionHandler) GetABTest(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	config, err := h.svc.GetABTest(c.Request.Context(), tenantID, agentID)
	if err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": config})
}

// SetABTest godoc
// @Summary 设置或清除 Agent 的 A/B 测试配置
// @Tags S4-Prompt版本
// @Router /agents/{id}/ab-test [put]
func (h *AgentPromptVersionHandler) SetABTest(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	var rawBody struct {
		Control        int     `json:"control"`
		Variant        int     `json:"variant"`
		Split          float64 `json:"split"`
		PromoteVersion int     `json:"promote_version"`
	}
	var body *types.ABTestConfig
	if err := c.ShouldBindJSON(&rawBody); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid A/B test payload: " + err.Error()})
		return
	}
	if rawBody.Control > 0 || rawBody.Variant > 0 || rawBody.Split > 0 {
		body = &types.ABTestConfig{
			Control: rawBody.Control,
			Variant: rawBody.Variant,
			Split:   rawBody.Split,
		}
	}
	// S4 P2 + 任务200/A107: Atomic winner promotion checks release gate BEFORE clearing running A/B test.
	if body == nil && rawBody.PromoteVersion > 0 {
		if err := h.svc.PromoteABWinner(c.Request.Context(), tenantID, agentID, rawBody.PromoteVersion); err != nil {
			writePromptVersionError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": nil, "active_version": rawBody.PromoteVersion})
		return
	}
	if err := h.svc.SetABTest(c.Request.Context(), tenantID, agentID, body); err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": body})
}

// PreviewReleaseGate GET /api/v1/agents/:id/release-gate?version=N
// 只读预检指定候选 Prompt 版本的发布前评测门禁状态。
func (h *AgentPromptVersionHandler) PreviewReleaseGate(c *gin.Context) {
	tenantID, _, ok := promptVersionScope(c)
	if !ok {
		return
	}
	agentID := c.Param("id")
	versionNum, err := strconv.Atoi(c.Query("version"))
	if err != nil || versionNum <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "positive query param version is required"})
		return
	}
	verdict, err := h.svc.PreviewReleaseGate(c.Request.Context(), tenantID, agentID, versionNum)
	if err != nil {
		writePromptVersionError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": verdict})
}
