package handler

import (
	"net/http"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

// KBTierAdminHandler 是管理后台的企业平台 API 面（tasks.md 任务8）：
// 层级/分级配置、跨库读取审批、企业协议开关。
// 授权：库主租户 Admin（handler 只取身份，判定在 service）。
type KBTierAdminHandler struct {
	svc *service.KBTierAdminService
	// settings 供任务115/A67⑤ 判定 enterprise.org_structure：开启后废弃的
	// kb-access-requests 写入口返回 410（借调功能替代）。
	settings interfaces.SystemSettingService
}

// NewKBTierAdminHandler constructs the handler.
func NewKBTierAdminHandler(
	svc *service.KBTierAdminService, settings interfaces.SystemSettingService,
) *KBTierAdminHandler {
	return &KBTierAdminHandler{svc: svc, settings: settings}
}

// goneAccessRequest 任务115/A67⑤：组织架构开启后，旧审批流的写入口整体停用
// （PRD 7.2-55 定案：借调功能 kb_access_grants 替代 kb_access_requests）。
// 410 而不是 404——告诉集成方接口确实存在过、是刻意停用，该迁移到借调 API。
func (h *KBTierAdminHandler) goneAccessRequest(c *gin.Context) bool {
	if !service.OrgStructureEnabled(c.Request.Context(), h.settings) {
		return false
	}
	c.Error(&apperrors.AppError{
		Code:     apperrors.ErrNotFound,
		Message:  "该审批接口已停用，请使用知识库借调功能",
		HTTPCode: http.StatusGone,
	})
	return true
}

// callerFromContext maps the gin request context to the service caller.
// IsAdmin 判定对齐上游 RBAC（TenantRoleAdmin 及以上）。
func callerFromContext(c *gin.Context) service.AdminCaller {
	caller := types.CallerFromContext(c.Request.Context())
	return service.AdminCaller{
		TenantID: caller.TenantID,
		UserID:   caller.UserID,
		IsAdmin:  caller.Role.HasPermission(types.TenantRoleAdmin),
	}
}

// mapTierAdminError maps service errors to HTTP responses.
func mapTierAdminError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case err == service.ErrKBNotFound:
		c.JSON(404, apperrors.NewNotFoundError("knowledge base not found"))
	case err == service.ErrForbidden:
		c.JSON(403, apperrors.NewForbiddenError("forbidden"))
	case err == service.ErrInvalidTier || err == service.ErrInvalidStorageQuota ||
		err == service.ErrRequestAlreadyExists || err == repository.ErrRequestNotPending:
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
	default:
		c.JSON(500, apperrors.NewInternalServerError("internal error"))
	}
	return true
}

// PatchKBTier godoc
// @Summary      设置知识库层级、数据分级与库级存储上限
// @Description  仅库主租户管理员；变更落审计（A1 配置面）。storage_quota 单位字节，省略=不改，clear_storage_quota=true=恢复不限；库级上限本期只存不判。
// @Tags         企业平台
// @Accept       json
// @Produce      json
// @Param        id      path string true "空间ID"
// @Param        kb_id   path string true "知识库ID"
// @Param        body    body   object true "{hierarchy: enterprise|department|personal, data_level: normal|sensitive, storage_quota?: int64, clear_storage_quota?: bool}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/kbs/{kb_id}/tier [patch]
func (h *KBTierAdminHandler) PatchKBTier(c *gin.Context) {
	var body struct {
		Hierarchy         string `json:"hierarchy" binding:"required"`
		DataLevel         string `json:"data_level" binding:"required"`
		StorageQuota      *int64 `json:"storage_quota"`
		ClearStorageQuota bool   `json:"clear_storage_quota"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	err := h.svc.SetKBTier(c.Request.Context(), callerFromContext(c), c.Param("kb_id"),
		types.KBHierarchy(body.Hierarchy), types.DataLevel(body.DataLevel),
		body.StorageQuota, body.ClearStorageQuota)
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true})
}

// CreateAccessRequest godoc
// @Summary      发起跨部门/跨级别读取申请
// @Description  同人同库只允许一条 pending；库主租户管理员审批后生效（A3 入口）
// @Tags         企业平台
// @Accept       json
// @Produce      json
// @Param        id   path string true "申请人所在空间ID"
// @Param        body body   object true "{kb_id: 目标库ID, reason: 申请理由}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/kb-access-requests [post]
func (h *KBTierAdminHandler) CreateAccessRequest(c *gin.Context) {
	if h.goneAccessRequest(c) {
		return
	}
	var body struct {
		KBID   string `json:"kb_id" binding:"required"`
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	req, err := h.svc.CreateAccessRequest(c.Request.Context(), callerFromContext(c), body.KBID, body.Reason)
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "data": req})
}

// ListPendingAccessRequests godoc
// @Summary      待审队列（库主租户管理员视角）
// @Produce      json
// @Param        id path string true "空间ID"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/kb-access-requests [get]
func (h *KBTierAdminHandler) ListPendingAccessRequests(c *gin.Context) {
	rows, err := h.svc.ListPendingForOwnerTenant(c.Request.Context(), callerFromContext(c))
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "data": rows})
}

// ApproveAccessRequest godoc
// @Summary      批准跨库读取申请
// @Param        id     path string true "库主空间ID"
// @Param        req_id path string true "申请ID"
// @Param        body   body object true "{review_message, expires_at?(RFC3339)}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/kb-access-requests/{req_id}/approve [post]
func (h *KBTierAdminHandler) ApproveAccessRequest(c *gin.Context) {
	if h.goneAccessRequest(c) {
		return
	}
	var body struct {
		ReviewMessage string `json:"review_message"`
		ExpiresAt     string `json:"expires_at"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	var expiresAt *time.Time
	if body.ExpiresAt != "" {
		parsed, err := time.Parse(time.RFC3339, body.ExpiresAt)
		if err != nil {
			c.JSON(400, apperrors.NewBadRequestError("expires_at must be RFC3339"))
			return
		}
		expiresAt = &parsed
	}
	req, err := h.svc.Approve(c.Request.Context(), callerFromContext(c), c.Param("req_id"), body.ReviewMessage, expiresAt)
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "data": req})
}

// RejectAccessRequest godoc
// @Summary      拒绝跨库读取申请
// @Param        id     path string true "库主空间ID"
// @Param        req_id path string true "申请ID"
// @Param        body   body object true "{review_message}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/kb-access-requests/{req_id}/reject [post]
func (h *KBTierAdminHandler) RejectAccessRequest(c *gin.Context) {
	if h.goneAccessRequest(c) {
		return
	}
	var body struct {
		ReviewMessage string `json:"review_message"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	req, err := h.svc.Reject(c.Request.Context(), callerFromContext(c), c.Param("req_id"), body.ReviewMessage)
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "data": req})
}

// GetEnterpriseAgreement godoc
// @Summary      查询企业协议开关状态
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/settings/enterprise-agreement [get]
func (h *KBTierAdminHandler) GetEnterpriseAgreement(c *gin.Context) {
	signed, err := h.svc.AgreementSigned(c.Request.Context())
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "enterprise_agreement_signed": signed})
}

// SetEnterpriseAgreement godoc
// @Summary      翻转企业协议开关（仅管理员；落审计）
// @Param        id   path string true "空间ID"
// @Param        body body object true "{signed: true|false}"
// @Success      200 {object} map[string]any
// @Router       /tenants/{id}/settings/enterprise-agreement [put]
func (h *KBTierAdminHandler) SetEnterpriseAgreement(c *gin.Context) {
	var body struct {
		Signed *bool `json:"signed" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(400, apperrors.NewBadRequestError(err.Error()))
		return
	}
	signed, err := h.svc.SetAgreement(c.Request.Context(), callerFromContext(c), *body.Signed)
	if mapTierAdminError(c, err) {
		return
	}
	c.JSON(200, gin.H{"success": true, "enterprise_agreement_signed": signed})
}
