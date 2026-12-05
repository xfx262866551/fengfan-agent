package handler

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// 任务149/A75 + 阶段10 任务201-202（A108-A109）：运营看板与全链路可观测 HTTP 接口。
//
// 权限边界在 service.OpsService.ResolveScope / RequireDepartmentAccess：
//   - 公司管理员：全公司 + 任意部门下钻 + 任意员工；
//   - 部门管理员：仅自己管理的部门，跨部门或全公司一律 403（且盲区榜物理清空提问文本）；
//   - 普通员工：403。

// OpsHandler 暴露运营看板接口。
type OpsHandler struct {
	ops *service.OpsService
}

// NewOpsHandler constructs the handler.
func NewOpsHandler(ops *service.OpsService) *OpsHandler { return &OpsHandler{ops: ops} }

// parseWindow 解析 days / from / to，返回时间窗。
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

// scopeOrAbort 解析调用者范围；无权时直接 403 并记录 rbac.access_denied 审计。
func (h *OpsHandler) scopeOrAbort(c *gin.Context) (*service.OpsScope, bool) {
	if h == nil || h.ops == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": "operations service unavailable"})
		return nil, false
	}
	caller := types.CallerFromContext(c.Request.Context())
	scope, err := h.ops.ResolveScope(c.Request.Context(), &caller)
	if err != nil {
		if errors.Is(err, service.ErrOpsForbidden) {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations", c.FullPath())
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

type opsTracesResponse struct {
	Success bool                          `json:"success"`
	Data    []repository.OpsTraceListItem `json:"data" extensions:"x-agent"`
}

type opsTraceTimelineResponse struct {
	Success bool                         `json:"success"`
	Data    *repository.OpsTraceTimeline `json:"data" extensions:"x-agent"`
}

type opsOutcomesResponse struct {
	Success bool                          `json:"success"`
	Data    *repository.OpsOutcomeSummary `json:"data" extensions:"x-agent"`
}

type opsBlindSpotsResponse struct {
	Success bool                            `json:"success"`
	Data    *repository.OpsBlindSpotSummary `json:"data" extensions:"x-agent"`
}

func (h *OpsHandler) resolveOptionalDepartment(c *gin.Context, scope *service.OpsScope) (uint64, bool) {
	dept, provided, valid := parseDepartment(c)
	if !valid {
		return 0, false
	}
	if provided {
		if err := h.ops.RequireDepartmentAccess(scope, dept); err != nil {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations_department", strconv.FormatUint(dept, 10))
			_ = c.Error(apperrors.NewForbiddenError("无权查看该部门统计"))
			return 0, false
		}
	}
	return dept, true
}

// Traces godoc
// @Summary      近期执行轨迹排障列表
// @Description  按权限范围列出近期 Agent 回合与工作流运行摘要（支持按状态、慢请求阈值、容灾切换筛选，零对话正文）。
// @Tags         运营统计
// @Produce      json
// @Param        id                    path  string true  "空间ID" extensions(x-agent=dept_tenant_id)
// @Param        days                  query int    false "统计天数（1-365，默认 30）" extensions(x-agent,x-agent-maximum=365)
// @Param        department_tenant_id  query int    false "部门空间ID过滤" extensions(x-agent)
// @Param        outcome               query string false "终点状态过滤（completed|failed|aborted）" extensions(x-agent)
// @Param        min_duration_ms       query int    false "最低耗时毫秒过滤" extensions(x-agent)
// @Param        has_failover          query bool   false "仅看发生模型容灾切备的记录" extensions(x-agent)
// @Param        session_id            query string false "按会话ID精确过滤" extensions(x-agent)
// @Param        request_id            query string false "按请求ID精确过滤" extensions(x-agent)
// @Param        limit                 query int    false "返回条数上限（默认 50，最大 100）" extensions(x-agent,x-agent-maximum=100)
// @Success      200  {object}  handler.DataResponse{data=[]repository.OpsTraceListItem}
// @Security     Bearer
// @x-agent      {"id":"ops.traces","role":"viewer","risk":"read","max_items":100}
// @x-agent-hint "List recent agent turns and workflow execution traces with latency, retries, model failovers, and token cost (privacy-redacted, no raw prompts)."
// @Router       /tenants/{id}/operations/traces [get]
func (h *OpsHandler) Traces(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	dept, ok := h.resolveOptionalDepartment(c, scope)
	if !ok {
		return
	}
	minDur, _ := strconv.ParseInt(c.DefaultQuery("min_duration_ms", "0"), 10, 64)
	hasFailover := c.Query("has_failover") == "true" || c.Query("has_failover") == "1"
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	rows, err := h.ops.Traces(c.Request.Context(), scope, dept, repository.OpsTraceFilter{
		Since:         since,
		Until:         until,
		Outcome:       c.Query("outcome"),
		MinDurationMS: minDur,
		HasFailover:   hasFailover,
		SessionID:     c.Query("session_id"),
		RequestID:     c.Query("request_id"),
		Limit:         limit,
	})
	if err != nil {
		if errors.Is(err, service.ErrOpsForbidden) {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations_traces", c.FullPath())
			_ = c.Error(apperrors.NewForbiddenError("无权查看该部门轨迹"))
			return
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, opsTracesResponse{Success: true, Data: rows})
}

// TraceTimeline godoc
// @Summary      跨表统一排障时间线
// @Description  按 session_id、request_id 或 workflow_run_id 串联工具轨迹、工作流节点、模型计量与审计事件，定位耗时瓶颈与失败根因（零原文泄露）。
// @Tags         运营统计
// @Produce      json
// @Param        id               path  string true  "空间ID" extensions(x-agent=dept_tenant_id)
// @Param        session_id       query string false "会话ID" extensions(x-agent)
// @Param        request_id       query string false "请求ID" extensions(x-agent)
// @Param        workflow_run_id  query string false "工作流运行ID" extensions(x-agent)
// @Success      200  {object}  handler.DataResponse{data=repository.OpsTraceTimeline}
// @Security     Bearer
// @x-agent      {"id":"ops.trace_timeline","role":"viewer","risk":"read"}
// @x-agent-hint "Build a unified troubleshooting timeline across tool steps, workflow nodes, LLM calls, and audit events for a session_id, request_id, or workflow_run_id."
// @Router       /tenants/{id}/operations/traces/timeline [get]
func (h *OpsHandler) TraceTimeline(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	q := repository.OpsTimelineQuery{
		SessionID:     c.Query("session_id"),
		RequestID:     c.Query("request_id"),
		WorkflowRunID: c.Query("workflow_run_id"),
	}
	tl, err := h.ops.TraceTimeline(c.Request.Context(), scope, q)
	if err != nil {
		if errors.Is(err, service.ErrOpsInvalidTimelineQuery) {
			_ = c.Error(apperrors.NewBadRequestError(err.Error()))
			return
		}
		if errors.Is(err, service.ErrOpsForbidden) {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations_timeline", q.SessionID+":"+q.WorkflowRunID)
			_ = c.Error(apperrors.NewForbiddenError("无权查看该轨迹时间线"))
			return
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, opsTraceTimelineResponse{Success: true, Data: tl})
}

// Outcomes godoc
// @Summary      真实业务成果核算与单任务成本
// @Description  汇总周期内公文审结、工作流完结、自动化成功、人机指令结案、Agent 自主完结率及单闭环任务平均 Token 与微元成本。
// @Tags         运营统计
// @Produce      json
// @Param        id                    path  string true  "空间ID" extensions(x-agent=dept_tenant_id)
// @Param        days                  query int    false "统计天数（1-365，默认 30）" extensions(x-agent,x-agent-maximum=365)
// @Param        department_tenant_id  query int    false "部门空间ID过滤" extensions(x-agent)
// @Success      200  {object}  handler.DataResponse{data=repository.OpsOutcomeSummary}
// @Security     Bearer
// @x-agent      {"id":"ops.outcomes","role":"viewer","risk":"read"}
// @x-agent-hint "Real closed-loop business task outcomes (approved docs, completed workflows, automations, directives, autonomous completion rate) and unit cost per closed task."
// @Router       /tenants/{id}/operations/outcomes [get]
func (h *OpsHandler) Outcomes(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	dept, ok := h.resolveOptionalDepartment(c, scope)
	if !ok {
		return
	}
	res, err := h.ops.Outcomes(c.Request.Context(), scope, dept, since, until)
	if err != nil {
		if errors.Is(err, service.ErrOpsForbidden) {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations_outcomes", c.FullPath())
			_ = c.Error(apperrors.NewForbiddenError("无权查看该部门业务成果"))
			return
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, opsOutcomesResponse{Success: true, Data: res})
}

// BlindSpots godoc
// @Summary      知识库零命中与点踩高频盲区榜
// @Description  聚合周期内检索零命中原因分布、点踩反馈分类与非个人库零命中文档（部门管理员物理隔离员工原始提问）。
// @Tags         运营统计
// @Produce      json
// @Param        id                    path  string true  "空间ID" extensions(x-agent=dept_tenant_id)
// @Param        days                  query int    false "统计天数（1-365，默认 30）" extensions(x-agent,x-agent-maximum=365)
// @Param        department_tenant_id  query int    false "部门空间ID过滤" extensions(x-agent)
// @Success      200  {object}  handler.DataResponse{data=repository.OpsBlindSpotSummary}
// @Security     Bearer
// @x-agent      {"id":"ops.blind_spots","role":"viewer","risk":"read"}
// @x-agent-hint "Knowledge blind-spot summary: unanswered query reason counts, thumbs-down feedback categories, and zero-hit KB documents."
// @Router       /tenants/{id}/operations/blind-spots [get]
func (h *OpsHandler) BlindSpots(c *gin.Context) {
	scope, ok := h.scopeOrAbort(c)
	if !ok {
		return
	}
	since, until, ok := parseWindow(c)
	if !ok {
		return
	}
	dept, ok := h.resolveOptionalDepartment(c, scope)
	if !ok {
		return
	}
	res, err := h.ops.BlindSpots(c.Request.Context(), scope, dept, since, until)
	if err != nil {
		if errors.Is(err, service.ErrOpsForbidden) {
			h.ops.EmitAccessDeniedAudit(c.Request.Context(), "operations_blind_spots", c.FullPath())
			_ = c.Error(apperrors.NewForbiddenError("无权查看该部门知识盲区"))
			return
		}
		_ = c.Error(apperrors.NewInternalServerError(err.Error()))
		return
	}
	c.JSON(http.StatusOK, opsBlindSpotsResponse{Success: true, Data: res})
}
