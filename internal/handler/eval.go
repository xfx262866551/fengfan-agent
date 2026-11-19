package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// EvalConsoleSettingKey 是评测中台的开关（任务93/A72⑥）。
// 默认 false：关闭时五个接口一律 404（不是 403——不暴露存在性）。
const EvalConsoleSettingKey = "enterprise.eval_console"

// EvalConsoleEnv 是对应的环境变量名（与 settingSpec.EnvName 保持一致）。
const EvalConsoleEnv = "ENTERPRISE_EVAL_CONSOLE"

// EvalHandler 是评测中台的 HTTP 接口（任务93/A72②③④⑤）。
//
// 五个接口全部仅公司管理员可用，且受 enterprise.eval_console 开关保护。
type EvalHandler struct {
	evalSvc    *service.EvalService
	settingSvc interfaces.SystemSettingService
	orgSvc     interfaces.OrgStructureService
	db         *gorm.DB
	// PrepareCases 由容器注入：把黄金集 YAML 换成可跑的用例（含 @kb-* 别名解析）。
	// HTTP 侧与 CLI 共用同一份装配逻辑，避免两套口径。
	PrepareCases func(ctx context.Context, tenantID uint64, goldenPath string) ([]service.EvalCase, error)
	// RunnerFactory 由容器注入：给租户造一个判定内核（全库 HybridSearch）。
	RunnerFactory func(ctx context.Context, tenantID uint64) (*service.EvalRunner, error)
	// GoldenPath 是默认黄金集路径（可由请求覆盖）。
	GoldenPath string
}

// NewEvalHandler 构造 handler。
func NewEvalHandler(
	evalSvc *service.EvalService,
	settingSvc interfaces.SystemSettingService,
	orgSvc interfaces.OrgStructureService,
	db *gorm.DB,
) *EvalHandler {
	return &EvalHandler{evalSvc: evalSvc, settingSvc: settingSvc, orgSvc: orgSvc, db: db}
}

// enabled 读开关。DB 无行时回落默认 false。
func (h *EvalHandler) enabled(ctx context.Context) bool {
	if h.settingSvc == nil {
		return false
	}
	return h.settingSvc.GetBool(ctx, EvalConsoleSettingKey, EvalConsoleEnv, false)
}

// guard 是五个接口共用的前置判定。
//
// 顺序刻意如此：
//  1. 开关关闭 → 404。**先判开关再判角色**：关闭时连"你不是管理员"
//     都不该透露，否则等于告诉探路者这里有东西。
//  2. 不是公司管理员 → 403。
func (h *EvalHandler) guard(c *gin.Context) bool {
	ctx := c.Request.Context()
	if !h.enabled(ctx) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Not Found"})
		c.Abort()
		return false
	}
	caller := types.CallerFromContext(ctx)
	ok, err := h.orgSvc.IsCompanyAdmin(ctx, caller.UserID)
	if err != nil {
		logger.Errorf(ctx, "[eval] check company admin failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify permission"})
		c.Abort()
		return false
	}
	if !ok {
		c.JSON(http.StatusForbidden, gin.H{"error": "Forbidden: company admin only"})
		c.Abort()
		return false
	}
	return true
}

// tenantID 取当前调用者所在租户（跑批结果按租户隔离）。
func evalTenantID(ctx context.Context) uint64 {
	return types.CallerFromContext(ctx).TenantID
}

// TriggerRun POST /api/v1/eval/runs
//
// 异步：立即返回 run_id，前端轮询 status（20 题可能跑几分钟，同步会超时）。
// 并发：已有 running 时返回 409。
func (h *EvalHandler) TriggerRun(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	tenantID := evalTenantID(ctx)

	var body struct {
		GoldenSet string `json:"golden_set"`
	}
	_ = c.ShouldBindJSON(&body) // 允许空 body，用默认黄金集
	golden := body.GoldenSet
	if golden == "" {
		golden = h.GoldenPath
	}
	if golden == "" || h.PrepareCases == nil || h.RunnerFactory == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "eval runner is not configured"})
		return
	}

	cases, err := h.PrepareCases(ctx, tenantID, golden)
	if err != nil {
		logger.Errorf(ctx, "[eval] prepare cases: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load golden set: " + err.Error()})
		return
	}

	// 先同步占位（建 running 行），让并发第二次立刻拿到 409；
	// 真正的跑批在后台协程里完成。
	h.evalSvc.RunnerFactory = h.RunnerFactory
	run, err := h.evalSvc.StartAsync(ctx, service.EvalRunRequest{
		TenantID:    tenantID,
		TriggerKind: types.EvalTriggerManual,
		TriggeredBy: types.CallerFromContext(ctx).UserID,
		GoldenSet:   golden,
		Cases:       cases,
	})
	if err != nil {
		if errors.Is(err, repository.ErrEvalRunAlreadyRunning) {
			c.JSON(http.StatusConflict, gin.H{"error": "another eval run is already running"})
			return
		}
		logger.Errorf(ctx, "[eval] start run: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start eval run"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": run, "success": true})
}

// ListRuns GET /api/v1/eval/runs?limit=20
func (h *EvalHandler) ListRuns(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	limit := 20
	if raw := c.Query("limit"); raw != "" {
		if v, convErr := strconv.Atoi(raw); convErr == nil && v > 0 && v <= 200 {
			limit = v
		}
	}
	runs, err := h.evalSvc.ListRuns(ctx, evalTenantID(ctx), limit)
	if err != nil {
		logger.Errorf(ctx, "[eval] list runs: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list runs"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": runs, "success": true})
}

// GetRun GET /api/v1/eval/runs/:id
func (h *EvalHandler) GetRun(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	runID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || runID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid run id"})
		return
	}
	run, rows, err := h.evalSvc.GetRunDetail(ctx, evalTenantID(ctx), runID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
			return
		}
		logger.Errorf(ctx, "[eval] get run %d: %v", runID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load run"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": gin.H{"run": run, "cases": rows}, "success": true})
}

// CompareRun GET /api/v1/eval/runs/:id/compare
func (h *EvalHandler) CompareRun(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	runID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || runID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid run id"})
		return
	}
	cmp, err := h.evalSvc.Compare(ctx, evalTenantID(ctx), runID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
			return
		}
		logger.Errorf(ctx, "[eval] compare run %d: %v", runID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to compare"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": cmp, "success": true})
}

// Status GET /api/v1/eval/status
func (h *EvalHandler) Status(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	status, err := h.evalSvc.Status(ctx, evalTenantID(ctx))
	if err != nil {
		logger.Errorf(ctx, "[eval] status: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to read status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": status, "success": true})
}
