package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务149/A75：运营看板 4 视图的 HTTP 接口。
//
// 权限边界在 service.OpsService.ResolveScope / RequireDepartmentAccess：
//   - 公司管理员：全公司 + 任意部门下钻 + 任意员工；
//   - 部门管理员：仅自己管理的部门，跨部门或全公司一律 403；
//   - 普通员工：403（后续可单独做「我的用量」）。
//
// 本文件只做参数解析与错误映射，不含任何权限判断——避免两处规则漂移。

// OpsHandler 暴露运营看板接口。
type OpsHandler struct {
	ops *service.OpsService
}

// NewOpsHandler constructs the handler.
func NewOpsHandler(ops *service.OpsService) *OpsHandler { return &OpsHandler{ops: ops} }

// parseWindow 解析 days / from / to，返回时间窗。
//
// 优先使用显式 from/to（自定义范围），否则按 days 回推。
func parseWindow(c *gin.Context) (time.Time, time.Time, bool) {
	now := time.Now()
	if rawFrom := c.Query("from"); rawFrom != "" {
		from, err1 := time.Parse(time.RFC3339, rawFrom)
		to, err2 := time.Parse(time.RFC3339, c.Query("to"))
		if err1 != nil || err2 != nil || to.Before(from) {
			_ = c.Error(apperrors.NewBadRequestError("from/to must be RFC3339 and to >= from"))
			return time.Time{}, time.Time{}, false
		}
		return from, to, true
	}
	days, ok := parseDays(c)
	if !ok {
		return time.Time{}, time.Time{}, false
	}
	return now.AddDate(0, 0, -days), now, true
}

// scopeOrAbort 解析调用者范围；无权时直接 403。
func (h *OpsHandler) scopeOrAbort(c *gin.Context) (*service.OpsScope, bool) {
	caller := types.CallerFromContext(c.Request.Context())
	scope, err := h.ops.ResolveScope(c.Request.Context(), &caller)
	if err != nil {
		if errors.Is(err, service.ErrOpsForbidden) {
			_ = c.Error(apperrors.NewForbiddenError("无权查看运营统计"))
			return nil, false
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return nil, false
	}
	return scope, true
}

// parseDepartment 解析 department_tenant_id；(0, false, true) = 参数缺失，(val, true, true) = 显式传参。
func parseDepartment(c *gin.Context) (uint64, bool, bool) {
	raw := c.Query("department_tenant_id")
	if raw == "" {
		return 0, false, true
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid department_tenant_id"))
		return 0, true, false
	}
	return id, true, true
}

// Overview GET /tenants/:id/operations/overview
func (h *OpsHandler) Overview(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	out, err := h.ops.Overview(c.Request.Context(), scope, since, until)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": out})
}

// Users GET /tenants/:id/operations/users
func (h *OpsHandler) Users(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	dept, provided, valid := parseDepartment(c)
	if !valid {
		return
	}
	// 部门管理员未传 department_tenant_id 时默认看「自己管理的部门」；
	// 显式传 department_tenant_id=0 请求全公司汇总时必须交由 RequireDepartmentAccess 返回 403。
	if !provided && !scope.IsCompanyAdmin && len(scope.ManagedDepartmentIDs) > 0 {
		dept = scope.ManagedDepartmentIDs[0]
	}
	if err := h.ops.RequireDepartmentAccess(scope, dept); err != nil {
		_ = c.Error(apperrors.NewForbiddenError("无权查看该部门统计"))
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	rows, err := h.ops.Users(
		c.Request.Context(), scope, since, until, limit,
		c.Query("order_by"), c.Query("search"), dept)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// UserActivities GET /tenants/:id/operations/users/:user_id/activities
//
// 隐私红线：返回体只有计量元数据（场景/工具名/模型/Token/耗时/费用），
// 不含任何对话正文或检索原文。
func (h *OpsHandler) UserActivities(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	userID := c.Param("user_id")
	if userID == "" {
		_ = c.Error(apperrors.NewBadRequestError("user_id is required"))
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	rows, err := h.ops.UserActivities(c.Request.Context(), scope, userID, since, until, limit)
	if err != nil {
		if errors.Is(err, service.ErrOpsUserOutOfScope) {
			// 越权看他人行为画像：必须是 403，不能因为「查不到」而 404，
			// 否则可以靠状态码探测某用户是否存在。
			_ = c.Error(apperrors.NewForbiddenError("无权查看该员工的行为记录"))
			return
		}
		if errors.Is(err, service.ErrOpsForbidden) {
			_ = c.Error(apperrors.NewForbiddenError("无权查看运营统计"))
			return
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// Models GET /tenants/:id/operations/models
func (h *OpsHandler) Models(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	rows, err := h.ops.Models(c.Request.Context(), scope, since, until)
	if err != nil {
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}
