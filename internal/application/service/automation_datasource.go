package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
)

// 外部库查询型自动化（阶段3 任务42 / A27）。
//
// 与普通助理自动化的区别：不建会话、不跑 agent，直接复用任务40 的
// NL2SQL 链路（白名单 → 生成 → 静态检查 → 只读执行 → 审计），
// 把行数/耗时/SQL 摘要/阈值结果写进 run.metrics，供任务43 的推送判断。

// AutomationDBQueryRunner 是外部库查询链路（由 ExternalDBQueryService 实现）。
type AutomationDBQueryRunner interface {
	QueryForAutomation(
		ctx context.Context, tenantID uint64, userID, dataSourceID, question, metricColumn string,
	) (*ExternalDBAutomationResult, error)
}

// runDatasourceQuery 执行一次外部库查询型任务，返回运行结果与指标。
func (s *AutomationService) runDatasourceQuery(
	ctx context.Context, a *types.Automation, run *types.AutomationRun, started time.Time,
) runOutcome {
	if s.dbQuery == nil {
		return failed("the external database query runner is unavailable")
	}
	limit := s.cfg.DefaultMaxDuration
	if m := a.Limits.MaxDurationMinutes; m > 0 {
		limit = time.Duration(m) * time.Minute
	}
	remaining := limit - time.Duration(run.ExecutionDurationMS)*time.Millisecond - time.Since(started)
	if remaining <= 0 {
		return failed(fmt.Sprintf("the run took longer than %s", limit))
	}
	queryCtx, cancel := context.WithTimeout(ctx, remaining)
	defer cancel()

	// NL2SQL 需要 chat 模型：优先用任务上显式配置的，否则用工作区助理的默认模型。
	// 两步都取不到时给出可操作的错误，而不是让模型层抛一句 "no model"。
	modelID := strings.TrimSpace(a.ModelID)
	if modelID == "" {
		if cfg, err := s.runnableAssistant(ctx); err == nil {
			modelID = strings.TrimSpace(cfg.Config.ModelID)
		}
	}
	if modelID == "" {
		return failed("no chat model is available for SQL generation; set model_id on the automation")
	}
	queryCtx = context.WithValue(queryCtx, types.ChatModelIDContextKey, modelID)

	metricColumn := ""
	if a.Threshold != nil {
		metricColumn = a.Threshold.Column
	}
	result, err := s.dbQuery.QueryForAutomation(
		queryCtx, a.TenantID, a.OwnerUserID, a.DatasourceID, a.Instruction, metricColumn)
	if err != nil {
		return failed(clipRunes(err.Error(), 1000))
	}

	metrics := &types.AutomationRunMetrics{
		DataSourceID: a.DatasourceID,
		Tables:       result.Result.Tables,
		SQLDigest:    result.Result.SQLDigest,
		RowCount:     result.Result.RowCount,
		Truncated:    result.Result.Truncated,
		DurationMS:   result.Duration.Milliseconds(),
		MetricValue:  result.Metric,
	}
	metrics.ThresholdMet = a.Threshold == nil || a.Threshold.Met(result.Metric)

	return runOutcome{
		status:  types.AutomationRunSucceeded,
		answer:  formatAutomationAnswer(ctx, a, result),
		metrics: metrics,
		elapsed: time.Since(started),
	}
}

// formatAutomationAnswer 生成运行详情里的一段摘要 + 数据。
// 结果本身是给 owner 看的，不是给模型看的；仍受 maxStoredAnswerRunes 截断。
func formatAutomationAnswer(ctx context.Context, a *types.Automation, r *ExternalDBAutomationResult) string {
	if r == nil || r.Result == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, i18n.LocalizeDefault(ctx, "数据源：%s\n"), r.Result.DataSourceName)
	fmt.Fprintf(&b, i18n.LocalizeDefault(ctx, "表：%s\n"), strings.Join(r.Result.Tables, ", "))
	fmt.Fprintf(&b, i18n.LocalizeDefault(ctx, "命中 %d 行"), r.Result.RowCount)
	if r.Result.Truncated {
		b.WriteString(i18n.LocalizeDefault(ctx, "（已截断）"))
	}
	fmt.Fprintf(&b, i18n.LocalizeDefault(ctx, "，耗时 %dms，SQL 摘要 %s\n"), r.Duration.Milliseconds(), r.Result.SQLDigest)
	if a.Threshold != nil {
		verdict := i18n.LocalizeDefault(ctx, "未满足")
		if a.Threshold.Met(r.Metric) {
			verdict = i18n.LocalizeDefault(ctx, "满足")
		}
		fmt.Fprintf(&b, i18n.LocalizeDefault(ctx, "阈值：%s %s %g，实际 %.4g → %s\n"),
			thresholdMetricLabel(ctx, a.Threshold), a.Threshold.Operator, a.Threshold.Value,
			r.Metric, verdict)
	}
	b.WriteString("\n")
	b.WriteString(r.Result.Data)
	return b.String()
}

// thresholdMetricLabel 描述阈值比较的对象，便于运行详情与推送里自解释。
func thresholdMetricLabel(ctx context.Context, t *types.AutomationThreshold) string {
	if t == nil {
		return ""
	}
	if strings.TrimSpace(t.Column) == "" {
		return i18n.LocalizeDefault(ctx, "行数")
	}
	return i18n.LocalizeDefault(ctx, "列 ") + t.Column
}
