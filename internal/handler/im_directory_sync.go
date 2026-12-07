package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// 任务189/A100（design D6 第 3 条）：三端 IM 组织同步的管理面。
//
// 两个端点，都是**公司管理员专属**：
//
//	GET  /api/v1/tenants/:id/im-sync/status            三端凭据就绪态 + 最近同步摘要
//	POST /api/v1/tenants/:id/im-sync/:provider/trigger 手动触发一次对账
//
// 红线：
//   - status **绝不返回任何凭据值**（只返回 configured 布尔）；
//   - trigger 非公司管理员 403、同渠道并发 409、每次落审计；
//   - 两个端点都挂 `PathTenantMatch()`（与 office 配置面一致）。

// IMDirectorySyncStatusPort 是 status 读取面。
type IMDirectorySyncStatusPort interface {
	All() []service.IMDirectorySyncStatus
}

// IMDirectorySyncTriggerPort 是手动触发面。
type IMDirectorySyncTriggerPort interface {
	Trigger(ctx context.Context, provider string, actorUserID string, tenantID uint64) (
		*service.IMDirectorySyncResultView, error)
}

// IMCompanyTenantReader 只读租户元数据，用于判定"路径租户是不是公司根租户"。
//
// 刻意定义成窄接口而不是直接吃 interfaces.TenantRepository：容器装配契约
// 要求依赖面在类型系统里可见（任务174），且本 handler 只需要这一个方法。
type IMCompanyTenantReader interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// IMCompanyRootTenantReader optionally resolves the company root tenant when
// the path tenant is a child department.
type IMCompanyRootTenantReader interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
}

// IMCompanyMemberReader optionally resolves a user's membership on the company root tenant.
type IMCompanyMemberReader interface {
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
}

// IMDirectorySyncHandler 暴露同步状态与手动触发。
type IMDirectorySyncHandler struct {
	status  IMDirectorySyncStatusPort
	trigger IMDirectorySyncTriggerPort
	tenants IMCompanyTenantReader
	members IMCompanyMemberReader
}

// NewIMDirectorySyncHandler 构造 handler。任一依赖为 nil 时对应端点返回 503。
func NewIMDirectorySyncHandler(
	status IMDirectorySyncStatusPort,
	trigger IMDirectorySyncTriggerPort,
	tenants IMCompanyTenantReader,
) *IMDirectorySyncHandler {
	return &IMDirectorySyncHandler{status: status, trigger: trigger, tenants: tenants}
}

// WithMemberReader attaches an explicit root-membership lookup (for unit tests).
func (h *IMDirectorySyncHandler) WithMemberReader(members IMCompanyMemberReader) *IMDirectorySyncHandler {
	if h != nil {
		h.members = members
	}
	return h
}

// imSyncPathTenantID 读路径租户 ID。
func imSyncPathTenantID(c *gin.Context) (uint64, bool) {
	raw := c.Param("id")
	if raw == "" {
		return 0, false
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return parsed, true
}

// GetStatus godoc
// @Summary 三端 IM 组织同步状态（公司管理员）
// @Description 返回 dingtalk/feishu/wecom 的凭据就绪态与最近一次同步摘要；绝不返回凭据
// @Tags IM组织同步
// @Router /tenants/{id}/im-sync/status [get]
func (h *IMDirectorySyncHandler) GetStatus(c *gin.Context) {
	tenantID, ok := imSyncPathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	// RBAC：仅公司管理员。这里做一次服务无关的显式校验——即使路由层漏挂守卫，
	// 也不会把"同步状态"暴露给部门管理员/员工（状态里含组织规模信息）。
	if err := h.requireCompanyAdmin(c, tenantID); err != nil {
		c.Error(err)
		return
	}
	if h == nil || h.status == nil {
		c.Error(apperrors.NewServiceUnavailableError("im directory sync is not configured"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":   true,
		"providers": h.status.All(),
	})
}

// Trigger godoc
// @Summary 手动触发一次 IM 组织同步（公司管理员）
// @Description 非公司管理员 403；同渠道并发 409；每次触发写审计
// @Tags IM组织同步
// @Router /tenants/{id}/im-sync/{provider}/trigger [post]
func (h *IMDirectorySyncHandler) Trigger(c *gin.Context) {
	tenantID, ok := imSyncPathTenantID(c)
	if !ok {
		c.Error(apperrors.NewBadRequestError("invalid tenant id"))
		return
	}
	if err := h.requireCompanyAdmin(c, tenantID); err != nil {
		c.Error(err)
		return
	}
	if h == nil || h.trigger == nil {
		c.Error(apperrors.NewServiceUnavailableError("im directory sync is not configured"))
		return
	}
	provider := strings.ToLower(strings.TrimSpace(c.Param("provider")))
	if !service.IsValidIMDirectorySource(provider) {
		c.Error(apperrors.NewBadRequestError("invalid provider"))
		return
	}
	caller := types.CallerFromContext(c.Request.Context())
	result, err := h.trigger.Trigger(c.Request.Context(), provider, caller.UserID, tenantID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrIMSyncAlreadyRunning):
			// 409：前端据此提示"同步正在进行中"，而不是重复点击。
			c.JSON(http.StatusConflict, gin.H{
				"success": false,
				"message": "sync already running",
			})
			return
		case errors.Is(err, service.ErrOfficeInvalid):
			c.Error(apperrors.NewBadRequestError("provider not configured"))
			return
		default:
			// 任务189 返工(P1-1)：同步错误可能携带含凭据的请求 URL，
			// 日志必须脱敏后再落盘。
			logger.Errorf(c.Request.Context(), "im sync trigger(%s) failed: %s",
				provider, secutils.RedactSecrets(err.Error()))
			c.Error(apperrors.NewInternalServerError("im sync failed"))
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":  true,
		"provider": provider,
		"result":   result,
	})
}

// requireCompanyAdmin 校验调用者是**路径租户所在公司**的管理员。
//
// 与 office 系列端点同口径：公司根租户的 Owner/Admin 才算公司管理员；
// 部门管理员与普通员工一律 403（requirements R6.3）。
//
// 关键：**必须同时校验"路径租户就是公司根租户"**。只比对
// `caller.TenantID == pathTenantID` 是不够的——部门管理员在他自己的部门
// 租户下角色也是 admin，那条判定会放行，等于把全公司的组织规模信息
// （部门数/成员数/离职数）暴露给部门管理者（2026-12-02 实测复现）。
func (h *IMDirectorySyncHandler) requireCompanyAdmin(c *gin.Context, pathTenantID uint64) error {
	ctx := c.Request.Context()
	caller := types.CallerFromContext(ctx)
	sysAdmin := types.IsSystemAdminFromContext(ctx)
	if !sysAdmin && (caller.UserID == "" || caller.TenantID == 0) {
		return apperrors.NewUnauthorizedError("missing caller identity")
	}
	// 系统管理员是平台级身份，不受公司根租户与当前空间角色约束（与 callerIsCompanyAdmin 一致）。
	if sysAdmin {
		if caller.TenantID != 0 && caller.TenantID != pathTenantID {
			return apperrors.NewForbiddenError("im sync requires company administrator")
		}
		return nil
	}
	if caller.TenantID != pathTenantID {
		// 路径租户必须是调用者当前的空间（部门管理员不能借他公司 ID 探测）。
		return apperrors.NewForbiddenError("im sync requires company administrator")
	}
	if h == nil || h.tenants == nil {
		// 未装配租户读取面时 fail-closed：宁可 503 也不放行未知范围。
		return apperrors.NewServiceUnavailableError("im directory sync is not configured")
	}
	tenant, err := h.tenants.GetTenantByID(ctx, pathTenantID)
	if err != nil {
		return apperrors.NewInternalServerError("tenant lookup failed")
	}
	if tenant == nil {
		return apperrors.NewForbiddenError("im sync requires company administrator")
	}
	if tenant.ParentID == nil {
		if caller.Role != types.TenantRoleOwner && caller.Role != types.TenantRoleAdmin {
			return apperrors.NewForbiddenError("im sync requires company administrator")
		}
		return nil
	}
	// 路径租户是子部门时，仅当调用者在所属公司根租户持有活跃 Owner/Admin 资格时放行。
	rootID := *tenant.ParentID
	if rootReader, ok := h.tenants.(IMCompanyRootTenantReader); ok && rootReader != nil {
		root, rootErr := rootReader.GetCompanyRootTenant(ctx)
		if rootErr != nil {
			return apperrors.NewInternalServerError("tenant lookup failed")
		}
		if root == nil || root.ID != rootID {
			return apperrors.NewForbiddenError("im sync requires company administrator")
		}
	}
	members := h.members
	if members == nil {
		members = service.LookupCompanyRootMemberReader(h.tenants)
	}
	if members != nil {
		m, mErr := members.GetMembership(ctx, caller.UserID, rootID)
		if mErr != nil {
			return apperrors.NewInternalServerError("membership lookup failed")
		}
		if m != nil && (m.Status == "" || m.Status == types.TenantMemberStatusActive) &&
			(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
			return nil
		}
	}
	return apperrors.NewForbiddenError("im sync requires company administrator")
}
