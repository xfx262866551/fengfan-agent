package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/common"
	"github.com/Tencent/WeKnora/internal/observability"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// AgentWorkflowHandler serves REST, SSE, and Webhook endpoints for S1 visual Agent workflows.
type AgentWorkflowHandler struct {
	svc *service.AgentWorkflowService
}

// NewAgentWorkflowHandler constructs an AgentWorkflowHandler.
func NewAgentWorkflowHandler(svc *service.AgentWorkflowService) *AgentWorkflowHandler {
	return &AgentWorkflowHandler{svc: svc}
}

func workflowCallerScope(c *gin.Context) (uint64, string, bool) {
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

func parsePageQuery(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}

// ListTemplates godoc
// @Summary 获取内置可视化工作流起步模板
// @Tags S1-工作流编排
// @Router /workflows/templates [get]
func (h *AgentWorkflowHandler) ListTemplates(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    h.svc.Templates(),
	})
}

// ValidateGraph godoc
// @Summary 校验可视化工作流 DAG 结构（防环/节点/边检查）
// @Tags S1-工作流编排
// @Router /workflows/validate [post]
func (h *AgentWorkflowHandler) ValidateGraph(c *gin.Context) {
	var body struct {
		Graph types.WorkflowGraph `json:"graph"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	res := h.svc.Validate(body.Graph)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    res,
	})
}

// ListWorkflows godoc
// @Summary 分页列出本租户可视化 Agent 工作流
// @Tags S1-工作流编排
// @Router /workflows [get]
func (h *AgentWorkflowHandler) ListWorkflows(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	publishedOnly := c.Query("published_only") == "true"
	page, pageSize := parsePageQuery(c)
	items, total, err := h.svc.List(c.Request.Context(), tenantID, publishedOnly, page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}

// CreateWorkflow godoc
// @Summary 创建可视化工作流草稿
// @Tags S1-工作流编排
// @Router /workflows [post]
func (h *AgentWorkflowHandler) CreateWorkflow(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Name        string              `json:"name" binding:"required"`
		Description string              `json:"description"`
		Graph       types.WorkflowGraph `json:"graph"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	def, val, err := h.svc.Create(c.Request.Context(), tenantID, userID, service.WorkflowCreateInput{
		Name:        body.Name,
		Description: body.Description,
		Graph:       body.Graph,
	})
	if errors.Is(err, service.ErrWorkflowValidationFailed) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success":    false,
			"error":      err.Error(),
			"validation": val,
		})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"success":    true,
		"data":       def,
		"validation": val,
	})
}

// GetWorkflow godoc
// @Summary 获取单个可视化工作流定义详情
// @Tags S1-工作流编排
// @Router /workflows/{id} [get]
func (h *AgentWorkflowHandler) GetWorkflow(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	def, err := h.svc.Get(c.Request.Context(), tenantID, c.Param("id"))
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": def})
}

// UpdateWorkflow godoc
// @Summary 更新可视化工作流定义（版本递增）
// @Tags S1-工作流编排
// @Router /workflows/{id} [put]
func (h *AgentWorkflowHandler) UpdateWorkflow(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Name        string              `json:"name"`
		Description string              `json:"description"`
		Graph       types.WorkflowGraph `json:"graph"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	def, val, err := h.svc.Update(c.Request.Context(), tenantID, userID, c.Param("id"), service.WorkflowUpdateInput{
		Name:        body.Name,
		Description: body.Description,
		Graph:       body.Graph,
	})
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowValidationFailed) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success":    false,
			"error":      err.Error(),
			"validation": val,
		})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"data":       def,
		"validation": val,
	})
}

// DeleteWorkflow godoc
// @Summary 软删除可视化工作流
// @Tags S1-工作流编排
// @Router /workflows/{id} [delete]
func (h *AgentWorkflowHandler) DeleteWorkflow(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	err := h.svc.Delete(c.Request.Context(), tenantID, userID, c.Param("id"))
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// PublishWorkflow godoc
// @Summary 发布或取消发布可视化工作流（支持 Webhook 密钥生成/轮换）
// @Tags S1-工作流编排
// @Router /workflows/{id}/publish [post]
func (h *AgentWorkflowHandler) PublishWorkflow(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Published    *bool `json:"published"`
		RotateSecret bool  `json:"rotate_secret"`
	}
	_ = c.ShouldBindJSON(&body)
	published := true
	if body.Published != nil {
		published = *body.Published
	}
	res, err := h.svc.Publish(c.Request.Context(), tenantID, userID, c.Param("id"), published, body.RotateSecret)
	if blocked, ok := service.IsReleaseGateBlocked(err); ok {
		c.JSON(http.StatusConflict, gin.H{
			"success":     false,
			"error":       blocked.Error(),
			"gate_result": blocked.Verdict,
		})
		return
	}
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowValidationFailed) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// PreviewReleaseGate GET /api/v1/workflows/:id/release-gate
// 只读预检当前工作流定义版本的发布前评测门禁状态。
func (h *AgentWorkflowHandler) PreviewReleaseGate(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	verdict, err := h.svc.PreviewReleaseGate(c.Request.Context(), tenantID, c.Param("id"))
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": verdict})
}

// RunWorkflow godoc
// @Summary 运行指定可视化工作流
// @Tags S1-工作流编排
// @Router /workflows/{id}/run [post]
func (h *AgentWorkflowHandler) RunWorkflow(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Inputs map[string]any `json:"inputs"`
		Sync   bool           `json:"sync"`
	}
	_ = c.ShouldBindJSON(&body)
	run, err := h.svc.StartRun(
		c.Request.Context(), tenantID, userID, c.Param("id"), types.WorkflowTriggerManual, body.Inputs, body.Sync)
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowValidationFailed) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// TriggerWebhook godoc
// @Summary 通过 Webhook 密钥触发已发布的外部工作流
// @Tags S1-工作流编排
// @Router /workflows/{id}/webhook [post]
func (h *AgentWorkflowHandler) TriggerWebhook(c *gin.Context) {
	secret := c.GetHeader("X-Workflow-Secret")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var body map[string]any
	if err := c.ShouldBindJSON(&body); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "error": "webhook payload too large"})
			return
		}
	}
	syncMode := c.Query("sync") == "true"
	run, err := h.svc.TriggerWebhook(c.Request.Context(), c.Param("id"), secret, body, syncMode)
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "published webhook workflow not found"})
		return
	}
	if errors.Is(err, service.ErrWorkflowWebhookUnauthorized) {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": run})
}

// ListRuns godoc
// @Summary 查询某工作流的历史运行列表
// @Tags S1-工作流编排
// @Router /workflows/{id}/runs [get]
func (h *AgentWorkflowHandler) ListRuns(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	page, pageSize := parsePageQuery(c)
	items, total, err := h.svc.ListRuns(c.Request.Context(), tenantID, c.Param("id"), page, pageSize)
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":     items,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}

// GetRun godoc
// @Summary 获取单次工作流运行详情及全部节点执行日志
// @Tags S1-工作流编排
// @Router /workflow-runs/{run_id} [get]
func (h *AgentWorkflowHandler) GetRun(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	run, err := h.svc.GetRun(c.Request.Context(), tenantID, c.Param("run_id"))
	if errors.Is(err, repository.ErrWorkflowRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// StreamRun godoc
// @Summary SSE 实时推送工作流运行与节点状态变化
// @Tags S1-工作流编排
// @Router /workflow-runs/{run_id}/stream [get]
func (h *AgentWorkflowHandler) StreamRun(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	runID := c.Param("run_id")
	run, err := h.svc.GetRun(c.Request.Context(), tenantID, runID)
	if errors.Is(err, repository.ErrWorkflowRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	defer observability.DefaultCollector.TrackSSEStream(c)()

	flusher, _ := c.Writer.(http.Flusher)
	writeSSE := func(eventName string, payload any) {
		b, err := json.Marshal(payload)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", eventName, b)
		if flusher != nil {
			flusher.Flush()
		}
	}

	// Subscribe BEFORE sending snapshot so no live events are dropped between snapshot and stream.
	ch, unsub := h.svc.SubscribeRunEvents(runID)
	defer unsub()

	writeSSE("snapshot", run)
	if types.WorkflowRunTerminal(run.Status) {
		return
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	// 任务203/R2-#11：跨实例或独立 Worker 执行时本机内存 hub 无事件，周期查库推送最新快照并在终态自动收流。
	dbPoll := time.NewTicker(2 * time.Second)
	defer dbPoll.Stop()
	lastUpdatedAt := run.UpdatedAt

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-common.ServerShutdownChan():
			return
		case <-keepalive.C:
			_, _ = fmt.Fprint(c.Writer, ": ping\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		case <-dbPoll.C:
			latest, pollErr := h.svc.GetRun(c.Request.Context(), tenantID, runID)
			if pollErr != nil || latest == nil {
				continue
			}
			if !latest.UpdatedAt.Equal(lastUpdatedAt) || types.WorkflowRunTerminal(latest.Status) {
				lastUpdatedAt = latest.UpdatedAt
				writeSSE("snapshot", latest)
				if types.WorkflowRunTerminal(latest.Status) {
					return
				}
			}
		case evt, open := <-ch:
			if !open {
				return
			}
			// Send the committed node states before the terminal event closes the stream.
			if evt.Type == "run_cancelled" {
				if latest, err := h.svc.GetRun(c.Request.Context(), tenantID, runID); err == nil {
					writeSSE("snapshot", latest)
				}
			}
			writeSSE(evt.Type, evt)
			if evt.Type == "run_completed" || evt.Type == "run_failed" || evt.Type == "run_cancelled" {
				return
			}
		}
	}
}

// CancelRun godoc
// @Summary 取消执行中或待审批的工作流运行
// @Tags S1-工作流编排
// @Router /workflow-runs/{run_id}/cancel [post]
func (h *AgentWorkflowHandler) CancelRun(c *gin.Context) {
	tenantID, _, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	err := h.svc.CancelRun(c.Request.Context(), tenantID, c.Param("run_id"))
	if errors.Is(err, repository.ErrWorkflowRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ApproveNode godoc
// @Summary 批准人工审批节点并从断点续跑下游 DAG
// @Tags S1-工作流编排
// @Router /workflow-runs/{run_id}/nodes/{node_id}/approve [post]
func (h *AgentWorkflowHandler) ApproveNode(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Comment string `json:"comment"`
		Sync    bool   `json:"sync"`
	}
	_ = c.ShouldBindJSON(&body)
	run, err := h.svc.ApproveNode(
		c.Request.Context(), tenantID, userID, c.Param("run_id"), c.Param("node_id"), body.Comment, body.Sync)
	if errors.Is(err, repository.ErrWorkflowRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, repository.ErrWorkflowApprovalState) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// RejectNode godoc
// @Summary 驳回人工审批节点
// @Tags S1-工作流编排
// @Router /workflow-runs/{run_id}/nodes/{node_id}/reject [post]
func (h *AgentWorkflowHandler) RejectNode(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body struct {
		Comment string `json:"comment"`
		Sync    bool   `json:"sync"`
	}
	_ = c.ShouldBindJSON(&body)
	run, err := h.svc.RejectNode(
		c.Request.Context(), tenantID, userID, c.Param("run_id"), c.Param("node_id"), body.Comment, body.Sync)
	if errors.Is(err, repository.ErrWorkflowRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, repository.ErrWorkflowApprovalState) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// DebugRunNode godoc
// @Summary 单节点独立沙箱调试运行（不写入正式运行历史，复用租户/致命三角与SSRF门禁）
// @Tags S1-工作流编排
// @Router /workflows/{id}/nodes/{node_id}/debug-run [post]
func (h *AgentWorkflowHandler) DebugRunNode(c *gin.Context) {
	tenantID, userID, ok := workflowCallerScope(c)
	if !ok {
		return
	}
	var body service.WorkflowNodeDebugInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
			return
		}
	}
	res, err := h.svc.DebugRunNode(
		c.Request.Context(), tenantID, userID, c.Param("id"), c.Param("node_id"), body)
	if errors.Is(err, repository.ErrWorkflowNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowForbidden) {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
		return
	}
	if errors.Is(err, service.ErrWorkflowValidationFailed) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}
