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
	// SuperviseKBsFor 由容器注入：算出本批黄金集引用的部门库，交给跑批做
	// 公司管理者督导放行（任务130/A72）。nil = 不做督导（保持旧行为）。
	SuperviseKBsFor func(ctx context.Context, tenantID uint64, cases []service.EvalCase) []string
	// GoldenPath 是默认黄金集路径（可由请求覆盖）。
	GoldenPath string
	// S2 深度评测服务（LLM-as-Judge / NL2SQL / RAGAS / DSPy 候选审核）。
	s2Svc *service.EvalS2Service
	// NL2SQLGoldenPath 是 S2-b 默认 NL2SQL 黄金集路径。
	NL2SQLGoldenPath string
}

// SetS2Service 挂载 S2 深度评测服务（与阶段 2b 评测中台共用同一开关与管理员权限门）。
func (h *EvalHandler) SetS2Service(s2 *service.EvalS2Service) {
	h.s2Svc = s2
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

// enabled 读开关。DB 与 ENV 均未配置时默认开启（true），显式 false/0 时关闭。
func (h *EvalHandler) enabled(ctx context.Context) bool {
	if h.settingSvc == nil {
		return false
	}
	return h.settingSvc.GetBool(ctx, EvalConsoleSettingKey, EvalConsoleEnv, true)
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
	golden, pathErr := service.ValidateGoldenSetPath(body.GoldenSet, h.GoldenPath)
	if pathErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": pathErr.Error()})
		return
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
	// 真正的跑批在后台协程里完成。RunnerFactory 通过请求参数透传（或容器一次性初始化），
	// 不在并发 HTTP 请求中直接改写 h.evalSvc.RunnerFactory 字段（消除 -race 数据竞态）。
	var supervise []string
	if h.SuperviseKBsFor != nil {
		supervise = h.SuperviseKBsFor(ctx, tenantID, cases)
	}
	run, err := h.evalSvc.StartAsync(ctx, service.EvalRunRequest{
		TenantID:       tenantID,
		TriggerKind:    types.EvalTriggerManual,
		TriggeredBy:    types.CallerFromContext(ctx).UserID,
		GoldenSet:      golden,
		Cases:          cases,
		SuperviseKBIDs: supervise,
		RunnerFactory:  h.RunnerFactory,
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
	c.JSON(http.StatusOK, gin.H{"data": gin.H{
		"run": run, "cases": rows,
		// 任务130/A72②：三维评分（完成度/安全性/鲁棒性）。由已落库的
		// 逐题结果实时复算，不新增列——历史 run 也能看到分数。
		// 任务130 返工 P2-5：把黄金集的负对照集合一并传入，通过的负对照题
		// 不再被算进完成度分母，网页端与命令行 eval-runner 的「22/22」口径统一。
		"scores": service.ScoresFromCaseRecordsWithMeta(rows, h.negativeQuestions(run)),
	}, "success": true})
}

// negativeQuestions 读黄金集，返回 expect_no_answer=true 的题目文本集合。
//
// 读失败（文件缺失/路径变更）不是接口错误：退回 nil，读侧按 failure_reason
// 反推（历史口径），评测台照常可用。run 里记录了 golden_set 时优先用它——
// 历史 run 用的是当时的题集，用当前默认题集去解释会把口径搞错。
func (h *EvalHandler) negativeQuestions(run *types.EvalRun) map[string]bool {
	path := h.GoldenPath
	if run != nil && run.GoldenSet != "" {
		path = run.GoldenSet
	}
	if path == "" {
		return nil
	}
	cases, err := service.LoadGoldenSet(path)
	if err != nil {
		logger.Warnf(context.Background(),
			"[eval] cannot load golden set %q for negative-question lookup: %v", path, err)
		return nil
	}
	set := make(map[string]bool, len(cases))
	for _, c := range cases {
		if c.ExpectNoAnswer {
			set[c.Question] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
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

// ListTrajectories GET /api/v1/eval/trajectories?limit=50
//
// 任务130/A72②：返回本租户最近若干条 Agent 执行轨迹（工具调用链/耗时/重试），
// 供评测中台展示。与其它评测接口同一开关与角色门。
//
// 隐私：返回的是 tool_sequence（工具名/耗时/重试/成功/脱敏摘要），
// 不含用户提问原文与模型回答。
func (h *EvalHandler) ListTrajectories(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		if v, convErr := strconv.Atoi(raw); convErr == nil && v > 0 && v <= 200 {
			limit = v
		}
	}
	if h.evalSvc == nil || h.evalSvc.TrajectoryRepo == nil {
		c.JSON(http.StatusOK, gin.H{"data": []any{}, "success": true})
		return
	}
	rows, err := h.evalSvc.TrajectoryRepo.ListRecent(ctx, evalTenantID(ctx), limit)
	if err != nil {
		logger.Errorf(ctx, "[eval] list trajectories: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list trajectories"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": rows, "success": true})
}

// GetTargetCatalog GET /api/v1/eval/target-catalog
//
// 返回全公司范围（根租户 + 所有活跃下属部门）可供评测门禁绑定的自定义智能体（含 Prompt 版本）
// 与未删除可视化工作流目录。与其它评测接口共用同一开关（关闭 → 404）与角色门（仅公司管理员 → 403）。
func (h *EvalHandler) GetTargetCatalog(c *gin.Context) {
	if !h.guard(c) {
		return
	}
	ctx := c.Request.Context()
	tenantID := evalTenantID(ctx)

	var (
		catalog *service.EvalTargetCatalog
		err     error
	)
	switch {
	case h.s2Svc != nil:
		catalog, err = h.s2Svc.ListCompanyTargetCatalog(ctx, tenantID)
	case h.db != nil:
		catalog, err = service.BuildEvalTargetCatalogFromDB(ctx, h.db, nil, tenantID)
	default:
		catalog = &service.EvalTargetCatalog{
			Agents:    []service.EvalTargetAgentItem{},
			Workflows: []service.EvalTargetWorkflowItem{},
		}
	}
	if err != nil {
		logger.Errorf(ctx, "[eval] list target catalog: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "failed to load eval target catalog"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": catalog})
}
