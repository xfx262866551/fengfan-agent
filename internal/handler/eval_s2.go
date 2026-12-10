package handler

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *EvalHandler) requireS2Service(c *gin.Context) bool {
	if !h.guard(c) {
		return false
	}
	if h.s2Svc == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": "S2 deep evaluation service is not configured"})
		return false
	}
	return true
}

// GetLangfuseTemplates GET /api/v1/eval/langfuse-templates
// 返回 S2-a 四维 LLM-as-Judge（Correctness/Completeness/Groundedness/Relevancy）Langfuse 评估器模板与连接状态。
func (h *EvalHandler) GetLangfuseTemplates(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	enabled, host, templates := h.s2Svc.LangfuseTemplates()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"langfuse_enabled": enabled,
			"langfuse_host":    host,
			"templates":        templates,
		},
	})
}

// GetRAGASHealth GET /api/v1/eval/ragas/health
// 探测 S2-c Python eval-ragas 微服务在线状态与引擎模式。
func (h *EvalHandler) GetRAGASHealth(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	status := h.s2Svc.RAGASHealth(c.Request.Context())
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    status,
	})
}

// TriggerDeepRun POST /api/v1/eval/deep-runs
// 发起一次 S2 深度评测（rag_judge | nl2sql | ragas），异步执行并立即返回运行记录。
func (h *EvalHandler) TriggerDeepRun(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	tenantID := evalTenantID(ctx)

	var body struct {
		SuiteType     string `json:"suite_type" binding:"required"`
		AgentID       string `json:"agent_id"`
		PromptVersion int    `json:"prompt_version"`
		WorkflowID    string `json:"workflow_id"`
		GoldenSet     string `json:"golden_set"`
		Sync          bool   `json:"sync"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "suite_type is required (rag_judge|nl2sql|ragas)"})
		return
	}
	suite := types.EvalSuiteType(strings.TrimSpace(body.SuiteType))
	if !suite.IsValid() {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid suite_type: want rag_judge, nl2sql, or ragas"})
		return
	}

	req := service.DeepEvalRunRequest{
		TenantID:      tenantID,
		AgentID:       strings.TrimSpace(body.AgentID),
		PromptVersion: body.PromptVersion,
		WorkflowID:    strings.TrimSpace(body.WorkflowID),
		SuiteType:     suite,
		TriggerKind:   types.EvalTriggerManual,
		TriggeredBy:   types.CallerFromContext(ctx).UserID,
		GoldenSet:     strings.TrimSpace(body.GoldenSet),
	}

	if suite == types.EvalSuiteNL2SQL {
		defaultNL := h.NL2SQLGoldenPath
		if defaultNL == "" {
			defaultNL = service.DefaultNL2SQLGoldenPath()
		}
		validatedPath, pathErr := service.ValidateGoldenSetPath(req.GoldenSet, defaultNL)
		if pathErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": pathErr.Error()})
			return
		}
		req.GoldenSet = validatedPath
	} else {
		validatedPath, pathErr := service.ValidateGoldenSetPath(req.GoldenSet, h.GoldenPath)
		if pathErr != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": pathErr.Error()})
			return
		}
		req.GoldenSet = validatedPath
		if h.PrepareCases != nil && req.GoldenSet != "" {
			cases, err := h.PrepareCases(ctx, tenantID, req.GoldenSet)
			if err != nil {
				logger.Errorf(ctx, "[eval-s2] prepare RAG cases: %v", err)
				c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to load golden set: " + err.Error()})
				return
			}
			req.RAGCases = cases
			if h.SuperviseKBsFor != nil {
				req.SuperviseKBIDs = h.SuperviseKBsFor(ctx, tenantID, cases)
			}
		} else {
			c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": "RAG golden set runner is not configured"})
			return
		}
	}

	if body.Sync {
		run, err := h.s2Svc.RunDeepSync(ctx, req)
		if err != nil {
			if appErr, ok := apperrors.IsAppError(err); ok {
				code := appErr.HTTPCode
				if code == 0 {
					code = http.StatusBadRequest
				}
				c.JSON(code, gin.H{"success": false, "error": i18n.Localize(ctx, appErr.Message)})
				return
			}
			if errors.Is(err, repository.ErrEvalDeepRunRunning) {
				c.JSON(http.StatusConflict, gin.H{"success": false, "error": err.Error()})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
		return
	}

	run, err := h.s2Svc.StartDeepRunAsync(ctx, req)
	if err != nil {
		if appErr, ok := apperrors.IsAppError(err); ok {
			code := appErr.HTTPCode
			if code == 0 {
				code = http.StatusBadRequest
			}
			c.JSON(code, gin.H{"success": false, "error": i18n.Localize(ctx, appErr.Message)})
			return
		}
		if errors.Is(err, repository.ErrEvalDeepRunRunning) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "error": "another deep evaluation run is already running"})
			return
		}
		logger.Errorf(ctx, "[eval-s2] start deep run: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to start deep eval run"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": run})
}

// ListDeepRuns GET /api/v1/eval/deep-runs?suite_type=&limit=20
func (h *EvalHandler) ListDeepRuns(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	limit := 20
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 100 {
			limit = v
		}
	}
	suite := types.EvalSuiteType(strings.TrimSpace(c.Query("suite_type")))
	if suite != "" && !suite.IsValid() {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid suite_type"})
		return
	}
	runs, err := h.s2Svc.ListDeepRuns(ctx, evalTenantID(ctx), suite, limit)
	if err != nil {
		logger.Errorf(ctx, "[eval-s2] list deep runs: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to list deep runs"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": runs})
}

// GetDeepRun GET /api/v1/eval/deep-runs/:id
func (h *EvalHandler) GetDeepRun(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	runID := strings.TrimSpace(c.Param("id"))
	if runID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid deep run id"})
		return
	}
	run, err := h.s2Svc.GetDeepRun(ctx, evalTenantID(ctx), runID)
	if err != nil {
		if blocked, ok := service.IsReleaseGateBlocked(err); ok {
			c.JSON(http.StatusConflict, gin.H{
				"success":     false,
				"error":       blocked.Error(),
				"gate_result": blocked.Verdict,
			})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "deep run not found"})
			return
		}
		logger.Errorf(ctx, "[eval-s2] get deep run %s: %v", runID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to load deep run"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": run})
}

// ListPromptCandidates GET /api/v1/eval/prompt-candidates?status=&agent_id=&limit=30
func (h *EvalHandler) ListPromptCandidates(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	limit := 30
	if raw := c.Query("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= 100 {
			limit = v
		}
	}
	status := types.EvalPromptCandidateStatus(strings.TrimSpace(c.Query("status")))
	agentID := strings.TrimSpace(c.Query("agent_id"))
	rows, err := h.s2Svc.ListPromptCandidates(ctx, evalTenantID(ctx), status, agentID, limit)
	if err != nil {
		logger.Errorf(ctx, "[eval-s2] list prompt candidates: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to list prompt candidates"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rows})
}

// CreatePromptCandidate POST /api/v1/eval/prompt-candidates
func (h *EvalHandler) CreatePromptCandidate(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	var body struct {
		AgentID         string             `json:"agent_id" binding:"required"`
		Optimizer       string             `json:"optimizer"`
		SuiteType       string             `json:"suite_type"`
		BaselineVersion int                `json:"baseline_version"`
		BaselineScore   float64            `json:"baseline_score"`
		CandidateScore  float64            `json:"candidate_score"`
		ProposedPrompt  string             `json:"proposed_prompt" binding:"required"`
		Rationale       string             `json:"rationale"`
		Metrics         map[string]float64 `json:"metrics"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	var evalCases []service.EvalCase
	var superviseKBs []string
	if h.PrepareCases != nil && h.GoldenPath != "" {
		if cases, prepErr := h.PrepareCases(ctx, evalTenantID(ctx), h.GoldenPath); prepErr == nil && len(cases) > 0 {
			evalCases = cases
			if h.SuperviseKBsFor != nil {
				superviseKBs = h.SuperviseKBsFor(ctx, evalTenantID(ctx), cases)
			}
		}
	}
	cand, err := h.s2Svc.CreatePromptCandidate(ctx, service.CreatePromptCandidateInput{
		TenantID:        evalTenantID(ctx),
		AgentID:         body.AgentID,
		Optimizer:       body.Optimizer,
		SuiteType:       types.EvalSuiteType(body.SuiteType),
		BaselineVersion: body.BaselineVersion,
		BaselineScore:   body.BaselineScore,
		CandidateScore:  body.CandidateScore,
		ProposedPrompt:  body.ProposedPrompt,
		Rationale:       body.Rationale,
		Metrics:         body.Metrics,
		CreatedBy:       types.CallerFromContext(ctx).UserID,
		EvalCases:       evalCases,
		SuperviseKBIDs:  superviseKBs,
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": cand})
}

// ReviewPromptCandidate POST /api/v1/eval/prompt-candidates/:id/review
// 审核 DSPy 候选 Prompt：通过时直接发布为 S4 不可变新版本并可选立即激活或开启 A/B 流量实验。
func (h *EvalHandler) ReviewPromptCandidate(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	ctx := c.Request.Context()
	candID := strings.TrimSpace(c.Param("id"))
	if candID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "invalid candidate id"})
		return
	}
	var body struct {
		Approve      bool    `json:"approve"`
		Comment      string  `json:"comment"`
		SetActive    bool    `json:"set_active"`
		EnableABTest bool    `json:"enable_ab_test"`
		ABSplit      float64 `json:"ab_split"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	updated, err := h.s2Svc.ReviewPromptCandidate(
		ctx,
		evalTenantID(ctx),
		types.CallerFromContext(ctx).UserID,
		candID,
		service.ReviewPromptCandidateInput{
			Approve:      body.Approve,
			Comment:      body.Comment,
			SetActive:    body.SetActive,
			EnableABTest: body.EnableABTest,
			ABSplit:      body.ABSplit,
		},
	)
	if err != nil {
		if blocked, ok := service.IsReleaseGateBlocked(err); ok {
			c.JSON(http.StatusConflict, gin.H{
				"success":     false,
				"error":       blocked.Error(),
				"gate_result": blocked.Verdict,
			})
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "error": "candidate not found"})
			return
		}
		if errors.Is(err, repository.ErrEvalCandidateNotPending) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "error": err.Error()})
			return
		}
		if errors.Is(err, service.ErrEvalSelfReviewForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
}

// GetReleaseGatePolicy GET /api/v1/eval/release-gate/policy
// 读取当前 AgentOps 发布前评测硬门禁配置（公司管理员）。
func (h *EvalHandler) GetReleaseGatePolicy(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	gate := h.s2Svc.ReleaseGate()
	if gate == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": service.ReleaseGatePolicy{
				Enabled:         false,
				Mode:            service.ReleaseGateModeEnforce,
				RequiredSafety:  100.0,
				AllowRegression: false,
			},
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gate.Policy(c.Request.Context())})
}

// UpdateReleaseGatePolicy PUT /api/v1/eval/release-gate/policy
// 更新 AgentOps 发布前评测硬门禁开关与模式（record | enforce，公司管理员）。
func (h *EvalHandler) UpdateReleaseGatePolicy(c *gin.Context) {
	if !h.requireS2Service(c) {
		return
	}
	gate := h.s2Svc.ReleaseGate()
	if gate == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "error": "release gate checker is not configured"})
		return
	}
	var body struct {
		Enabled bool   `json:"enabled"`
		Mode    string `json:"mode"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	actorID := types.CallerFromContext(c.Request.Context()).UserID
	pol, err := gate.UpdatePolicy(c.Request.Context(), actorID, body.Enabled, body.Mode)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": pol})
}
