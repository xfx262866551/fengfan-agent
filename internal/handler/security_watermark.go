package handler

import (
	"encoding/json"
	"net/http"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

const securityWatermarkSettingKey = "enterprise.security_watermark_enabled"
const securityWatermarkEnvName = "WEKNORA_SECURITY_WATERMARK_ENABLED"

// SecurityWatermarkHandler exposes read and company-admin write endpoints for
// the dynamic workspace watermark switch (Task 158 / A84).
type SecurityWatermarkHandler struct {
	settingSvc interfaces.SystemSettingService
	orgSvc     interfaces.OrgStructureService
	auditSvc   interfaces.AuditLogService
}

// NewSecurityWatermarkHandler constructs a SecurityWatermarkHandler.
func NewSecurityWatermarkHandler(
	settingSvc interfaces.SystemSettingService,
	orgSvc interfaces.OrgStructureService,
	auditSvc interfaces.AuditLogService,
) *SecurityWatermarkHandler {
	return &SecurityWatermarkHandler{
		settingSvc: settingSvc,
		orgSvc:     orgSvc,
		auditSvc:   auditSvc,
	}
}

type updateSecurityWatermarkRequest struct {
	Enabled bool `json:"enabled"`
}

// GetWatermarkSetting returns whether the dynamic employee watermark is enabled
// along with the authenticated caller's display name/email for rendering.
func (h *SecurityWatermarkHandler) GetWatermarkSetting(c *gin.Context) {
	ctx := c.Request.Context()
	enabled := false
	if h.settingSvc != nil {
		enabled = h.settingSvc.GetBool(ctx, securityWatermarkSettingKey, securityWatermarkEnvName, false)
	}
	user, _ := ctx.Value(types.UserContextKey).(*types.User)
	displayName := ""
	email := ""
	if user != nil {
		displayName = user.Username
		email = user.Email
		if displayName == "" {
			displayName = user.Email
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"enabled":      enabled,
			"display_name": displayName,
			"email":        email,
		},
	})
}

// UpdateWatermarkSetting toggles the enterprise security watermark setting.
// Only company root administrators are permitted; department admins and regular
// employees receive 403 Forbidden.
func (h *SecurityWatermarkHandler) UpdateWatermarkSetting(c *gin.Context) {
	ctx := c.Request.Context()
	if !callerIsCompanyAdmin(ctx, h.orgSvc) {
		c.Error(apperrors.NewForbiddenError("仅公司管理员可配置安全水印开关"))
		return
	}
	var req updateSecurityWatermarkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(apperrors.NewBadRequestError("请求体格式错误"))
		return
	}
	if h.settingSvc == nil {
		c.Error(apperrors.NewInternalServerError("system setting service unavailable"))
		return
	}
	if _, err := h.settingSvc.Update(ctx, securityWatermarkSettingKey, req.Enabled); err != nil {
		logger.Errorf(ctx, "[security-watermark] update failed: %v", err)
		c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	if h.auditSvc != nil {
		actorID, _ := types.UserIDFromContext(ctx)
		tenantID := uint64(0)
		if t, ok := types.TenantInfoFromContext(ctx); ok && t != nil {
			tenantID = t.ID
		}
		detailsBytes, _ := json.Marshal(map[string]any{"enabled": req.Enabled})
		_ = h.auditSvc.Log(ctx, &types.AuditLog{
			TenantID:      tenantID,
			ActorUserID:   actorID,
			ActorRole:     string(types.TenantRoleFromContext(ctx)),
			Action:        types.AuditActionSystemSettingChanged,
			ScopeType:     "security",
			ScopeID:       securityWatermarkSettingKey,
			TargetType:    "system_setting",
			TargetID:      securityWatermarkSettingKey,
			RequestPath:   c.FullPath(),
			RequestMethod: c.Request.Method,
			Outcome:       types.AuditOutcomeSuccess,
			Details:       types.JSON(detailsBytes),
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"enabled": req.Enabled,
		},
	})
}
