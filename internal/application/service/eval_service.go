package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// EvalService 负责跑批的读写与对比（任务92/A72②③）。
//
// 分工：
//   - EvalRunner（eval_runner.go）：纯判定，不碰数据库；
//   - EvalService（本文件）：建 run → 调内核 → 落库 → 清理 → 对比。
//
// CLI 与 HTTP 都调这一层，保证口径一致（R5.3）。
type EvalService struct {
	repo *repository.EvalRunRepository
	// RunnerFactory 由装配层注入：给定租户与题目上下文，造一个可用的内核。
	// 这样 Service 不依赖具体的检索实现（CLI 用全库 HybridSearch，HTTP 同样）。
	RunnerFactory func(ctx context.Context, tenantID uint64) (*EvalRunner, error)
	// TrajectoryRepo 提供「最近 Agent 执行轨迹」列表（任务130/A72②）。
	// nil = 未接线，接口返回空列表。
	TrajectoryRepo *repository.AgentTrajectoryRepository
	// KeepRuns 保留最近多少次跑批（R2.4，默认 50）。
	KeepRuns int
}

// NewEvalService 构造服务。
func NewEvalService(repo *repository.EvalRunRepository) *EvalService {
	return &EvalService{repo: repo, KeepRuns: 50}
}

// EvalRunRequest 是发起一次跑批所需的输入。
type EvalRunRequest struct {
	TenantID    uint64
	TriggerKind types.EvalTriggerKind
	TriggeredBy string
	GoldenSet   string
	Cases       []EvalCase
	// SuperviseKBIDs 是本次跑批允许「公司管理者督导读取」的部门库 ID
	// （任务130/A72）。由装配层在解析 @kb-dept 后填入——只包含黄金集
	// 真正引用的部门库，所以越权负对照的靶子不会被顺带变成可读目标。
	SuperviseKBIDs []string
	// RunnerFactory 可由调用方按次传入（如 EvalHandler），未设置时使用 EvalService.RunnerFactory，
	// 消除请求级并发覆写 EvalService 结构体字段产生的竞态（任务222/P2-01）。
	RunnerFactory func(ctx context.Context, tenantID uint64) (*EvalRunner, error)
}

func (s *EvalService) resolveRunnerFactory(
	req EvalRunRequest,
) func(ctx context.Context, tenantID uint64) (*EvalRunner, error) {
	if req.RunnerFactory != nil {
		return req.RunnerFactory
	}
	return s.RunnerFactory
}

// superviseContext 把本批的督导白名单放进上下文（任务130/A72）。
// 空列表时原样返回——不设键 = 无督导权，走常规权限判定。
func superviseContext(ctx context.Context, kbIDs []string) context.Context {
	if len(kbIDs) == 0 {
		return ctx
	}
	return types.WithEvalSuperviseKBs(ctx, kbIDs)
}

// StartAsync 建 running 行后立即返回，跑批在后台完成（任务93 POST /eval/runs）。
//
// 为什么异步：20 题可能跑几分钟，同步 HTTP 会超时。调用方拿 run_id 轮询。
// 并发语义与 RunSync 一致：已有 running 时返回 ErrEvalRunAlreadyRunning。
//
// 后台协程用**脱离请求生命周期**的 ctx（context.WithoutCancel），
// 否则客户端一断连跑批就被取消，库里留下永远 running 的僵尸行。
func (s *EvalService) StartAsync(
	ctx context.Context, req EvalRunRequest,
) (*types.EvalRun, error) {
	if len(req.Cases) == 0 {
		return nil, errors.New("eval: no cases to run")
	}
	run := &types.EvalRun{
		StartedAt:   time.Now(),
		Status:      types.EvalRunRunning,
		TriggerKind: req.TriggerKind,
		TriggeredBy: req.TriggeredBy,
		TotalCases:  len(req.Cases),
		GoldenSet:   req.GoldenSet,
		TenantID:    req.TenantID,
		CreatedAt:   time.Now(),
	}
	if _, err := s.repo.StartRun(ctx, run); err != nil {
		return nil, err
	}
	bgCtx := context.WithoutCancel(ctx)
	go s.execute(bgCtx, run, req)
	return run, nil
}

// execute 是 StartAsync 的后台主体；失败时把 run 标 failed 并记原因。
func (s *EvalService) execute(ctx context.Context, run *types.EvalRun, req EvalRunRequest) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf(ctx, "[eval] run %d panicked: %v", run.ID, r)
			s.finishFailed(ctx, run, fmt.Sprintf("panic: %v", r))
		}
	}()
	factory := s.resolveRunnerFactory(req)
	if factory == nil {
		s.finishFailed(ctx, run, "build runner: runner factory not configured")
		return
	}
	runner, err := factory(ctx, req.TenantID)
	if err != nil {
		s.finishFailed(ctx, run, fmt.Sprintf("build runner: %v", err))
		return
	}
	// 任务130/A72：本批黄金集引用的部门库允许公司管理者督导读取。
	runCtx := superviseContext(ctx, req.SuperviseKBIDs)
	startedAt := time.Now()
	report, timings := runner.Run(runCtx, req.TenantID, req.Cases)
	durationMS := time.Since(startedAt).Milliseconds()

	if saveErr := s.repo.SaveCaseResults(ctx, ToCaseRecords(run.ID, timings)); saveErr != nil {
		s.finishFailed(ctx, run, fmt.Sprintf("save case results: %v", saveErr))
		return
	}
	if finishErr := s.repo.FinishRun(ctx, run.ID, types.EvalRunCompleted,
		report.Total, report.Passed, report.Failed, durationMS, ""); finishErr != nil {
		logger.Errorf(ctx, "[eval] finish run %d: %v", run.ID, finishErr)
		return
	}
	if s.KeepRuns > 0 {
		if pruned, pruneErr := s.repo.PruneRuns(ctx, req.TenantID, s.KeepRuns); pruneErr != nil {
			logger.Warnf(ctx, "eval: prune runs failed: %v", pruneErr)
		} else if pruned > 0 {
			logger.Infof(ctx, "eval: pruned %d old run(s), keep=%d", pruned, s.KeepRuns)
		}
	}
}

// RunSync 同步执行一次完整跑批并落库。
//
// 返回已完成的 run 与报告。并发时返回 repository.ErrEvalRunAlreadyRunning。
func (s *EvalService) RunSync(
	ctx context.Context, req EvalRunRequest,
) (*types.EvalRun, *EvalReport, error) {
	if len(req.Cases) == 0 {
		return nil, nil, errors.New("eval: no cases to run")
	}
	run := &types.EvalRun{
		StartedAt:   time.Now(),
		Status:      types.EvalRunRunning,
		TriggerKind: req.TriggerKind,
		TriggeredBy: req.TriggeredBy,
		TotalCases:  len(req.Cases),
		GoldenSet:   req.GoldenSet,
		TenantID:    req.TenantID,
		CreatedAt:   time.Now(),
	}
	if _, err := s.repo.StartRun(ctx, run); err != nil {
		return nil, nil, err
	}

	factory := s.resolveRunnerFactory(req)
	if factory == nil {
		s.finishFailed(ctx, run, "build runner: runner factory not configured")
		return run, nil, errors.New("eval: runner factory not configured")
	}
	runner, err := factory(ctx, req.TenantID)
	if err != nil {
		s.finishFailed(ctx, run, fmt.Sprintf("build runner: %v", err))
		return run, nil, err
	}

	// 任务130/A72：本批督导白名单（见 EvalRunRequest.SuperviseKBIDs）。
	runCtx := superviseContext(ctx, req.SuperviseKBIDs)
	startedAt := time.Now()
	report, timings := runner.Run(runCtx, req.TenantID, req.Cases)
	durationMS := time.Since(startedAt).Milliseconds()

	if err := s.repo.SaveCaseResults(ctx, ToCaseRecords(run.ID, timings)); err != nil {
		s.finishFailed(ctx, run, fmt.Sprintf("save case results: %v", err))
		return run, report, err
	}
	if err := s.repo.FinishRun(ctx, run.ID, types.EvalRunCompleted,
		report.Total, report.Passed, report.Failed, durationMS, ""); err != nil {
		return run, report, err
	}
	// 重新读一次，把 finished_at/统计带回去（调用方直接用返回值渲染）。
	if updated, getErr := s.repo.GetRun(ctx, req.TenantID, run.ID); getErr == nil {
		run = updated
	}

	// R2.4：每次成功完成后软删超出 keep 次的旧记录。
	if s.KeepRuns > 0 {
		if pruned, pruneErr := s.repo.PruneRuns(ctx, req.TenantID, s.KeepRuns); pruneErr != nil {
			logger.Warnf(ctx, "eval: prune runs failed: %v", pruneErr)
		} else if pruned > 0 {
			logger.Infof(ctx, "eval: pruned %d old run(s), keep=%d", pruned, s.KeepRuns)
		}
	}
	return run, report, nil
}

// finishFailed 把 run 标成 failed 并记录原因（基础设施错误）。
func (s *EvalService) finishFailed(ctx context.Context, run *types.EvalRun, msg string) {
	if err := s.repo.FinishRun(ctx, run.ID, types.EvalRunFailed,
		run.TotalCases, 0, 0, time.Since(run.StartedAt).Milliseconds(), msg); err != nil {
		logger.Errorf(ctx, "eval: mark run %d failed: %v", run.ID, err)
	}
}

// ListRuns 返回最近跑批（历史列表，R2.1）。
func (s *EvalService) ListRuns(
	ctx context.Context, tenantID uint64, limit int,
) ([]types.EvalRun, error) {
	return s.repo.ListRuns(ctx, tenantID, limit)
}

// GetRunDetail 返回一次跑批 + 逐题结果。
func (s *EvalService) GetRunDetail(
	ctx context.Context, tenantID uint64, runID int64,
) (*types.EvalRun, []types.EvalCaseRecord, error) {
	run, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.repo.GetCaseResults(ctx, runID)
	if err != nil {
		return nil, nil, err
	}
	return run, rows, nil
}

// Status 报告当前是否有跑批在进行中（GET /eval/status）。
type EvalStatus struct {
	Running bool           `json:"running"`
	Run     *types.EvalRun `json:"run,omitempty"`
}

// Status 查询进行中的跑批。
func (s *EvalService) Status(ctx context.Context, tenantID uint64) (*EvalStatus, error) {
	running, run, err := s.repo.HasRunning(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &EvalStatus{Running: running, Run: run}, nil
}

// Compare 计算「这次 vs 上一次」（R3）。
//
// 按**问题文本**对齐，不按 case_index（design.md D4）：
// 加题/删题/调顺序都不该让对比错位。改写过的题会被当成
// 「旧题消失 + 新题出现」，而不是「这道题退步了」。
func (s *EvalService) Compare(
	ctx context.Context, tenantID uint64, runID int64,
) (*types.EvalRunCompare, error) {
	current, err := s.repo.GetRun(ctx, tenantID, runID)
	if err != nil {
		return nil, err
	}
	currentRows, err := s.repo.GetCaseResults(ctx, runID)
	if err != nil {
		return nil, err
	}
	prev, err := s.repo.GetPreviousRun(ctx, tenantID, current)
	if err != nil {
		return nil, err
	}
	out := &types.EvalRunCompare{
		CurrentRunID: current.ID,
		Regressions:  []types.EvalCaseDiff{},
		Fixes:        []types.EvalCaseDiff{},
		AddedCases:   []types.EvalCaseDiff{},
		RemovedCases: []types.EvalCaseDiff{},
	}
	if prev == nil {
		// R3.3：首次运行，无历史可对比。
		return out, nil
	}
	prevRows, err := s.repo.GetCaseResults(ctx, prev.ID)
	if err != nil {
		return nil, err
	}
	out.PreviousRunID = prev.ID
	out.PassedDelta = current.PassedCases - prev.PassedCases
	out.Regressions, out.Fixes, out.AddedCases, out.RemovedCases =
		diffCaseResults(prevRows, currentRows)
	return out, nil
}

// diffCaseResults 按问题文本对齐两批逐题结果（纯函数，便于单测）。
func diffCaseResults(prevRows, currentRows []types.EvalCaseRecord) (
	regressions, fixes, added, removed []types.EvalCaseDiff,
) {
	prevByQuestion := make(map[string]types.EvalCaseRecord, len(prevRows))
	for _, r := range prevRows {
		prevByQuestion[r.Question] = r
	}
	seen := make(map[string]bool, len(currentRows))

	for _, cur := range currentRows {
		seen[cur.Question] = true
		prev, ok := prevByQuestion[cur.Question]
		if !ok {
			added = append(added, types.EvalCaseDiff{
				Question: cur.Question, CurrentPassed: cur.Passed,
				CurrentReason: cur.FailureReason,
			})
			continue
		}
		switch {
		case prev.Passed && !cur.Passed:
			regressions = append(regressions, types.EvalCaseDiff{
				Question: cur.Question, PreviousPassed: true, CurrentPassed: false,
				PreviousReason: prev.FailureReason, CurrentReason: cur.FailureReason,
			})
		case !prev.Passed && cur.Passed:
			fixes = append(fixes, types.EvalCaseDiff{
				Question: cur.Question, PreviousPassed: false, CurrentPassed: true,
				PreviousReason: prev.FailureReason,
			})
		}
	}
	for _, prev := range prevRows {
		if seen[prev.Question] {
			continue
		}
		removed = append(removed, types.EvalCaseDiff{
			Question: prev.Question, PreviousPassed: prev.Passed,
			PreviousReason: prev.FailureReason,
		})
	}
	// 稳定顺序：按问题文本排序，避免前端每次看到的次序抖动。
	sortDiffs := func(rows []types.EvalCaseDiff) {
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Question < rows[j].Question })
	}
	sortDiffs(regressions)
	sortDiffs(fixes)
	sortDiffs(added)
	sortDiffs(removed)
	if regressions == nil {
		regressions = []types.EvalCaseDiff{}
	}
	if fixes == nil {
		fixes = []types.EvalCaseDiff{}
	}
	if added == nil {
		added = []types.EvalCaseDiff{}
	}
	if removed == nil {
		removed = []types.EvalCaseDiff{}
	}
	return regressions, fixes, added, removed
}

// diffCaseResults 按问题文本对齐两批逐题结果（纯函数，便于单测）。
