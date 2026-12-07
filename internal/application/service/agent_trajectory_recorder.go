package service

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// AgentTrajectoryRecorder 把 Agent 回合的工具调用轨迹落库（任务130/A72②）。
//
// 与 audit_logs 的分工：审计记「谁对什么做了什么」，这里记「这一回合调了
// 哪些工具、先后顺序、各步耗时、重试次数」——用于稳定性与性能分析。
//
// 隐私红线（A72⑧，与 eval_case_results「不存答案文本」同一纪律）：
//   - 只落工具名、耗时、重试序号、成功状态；
//   - 参数只落**脱敏摘要**（资源标识 / 对象名列表），绝不落用户提问原文、
//     文件正文或模型回答。
type AgentTrajectoryRecorder struct {
	repo *repository.AgentTrajectoryRepository
}

// NewAgentTrajectoryRecorder 构造记录器。
func NewAgentTrajectoryRecorder(repo *repository.AgentTrajectoryRepository) *AgentTrajectoryRecorder {
	return &AgentTrajectoryRecorder{repo: repo}
}

// agentTrajectorySink 把记录器适配成 agent.TrajectorySink（避免 agent 包
// 反向依赖 service）。
type agentTrajectorySink struct {
	recorder *AgentTrajectoryRecorder
}

// RecordTurn 实现 agent.TrajectorySink。
func (s *agentTrajectorySink) RecordTurn(
	ctx context.Context, sessionID, messageID string,
	state *types.AgentState, outcome string,
) {
	if s == nil || s.recorder == nil {
		return
	}
	s.recorder.RecordTurn(ctx, sessionID, messageID, state, outcome)
}

// TrajectorySink 返回可注入 agent 引擎的 sink。
func (r *AgentTrajectoryRecorder) TrajectorySink() interface {
	RecordTurn(ctx context.Context, sessionID, messageID string, state *types.AgentState, outcome string)
} {
	return &agentTrajectorySink{recorder: r}
}

// RecordTurn 采集一回合的轨迹并落库。
//
// 采集口径：遍历 state.RoundSteps 的每个 ToolCall，按发生顺序编号；重试
// 次数按「同一工具在同一回合里出现多次」估算（引擎的单轮修正会重发同一
// 工具），这是不侵入引擎内部台账的近似。总耗时取各步耗时之和。
//
// 落库失败只记日志——轨迹是观测数据，不能因它回滚已经完成的回答。
func (r *AgentTrajectoryRecorder) RecordTurn(
	ctx context.Context, sessionID, messageID string,
	state *types.AgentState, outcome string,
) {
	if r == nil || r.repo == nil || state == nil {
		return
	}
	tenantID := tenantIDFromCtx(ctx)
	if tenantID == 0 {
		logger.Warnf(ctx, "[trajectory] skip: no tenant in context (session=%s)", sessionID)
		return
	}
	steps, retries, totalMS := CollectToolSequence(state)
	// 没有任何工具调用的回合不落库：这类轨迹（纯问答）对稳定性分析无信息，
	// 且会迅速把表刷满。
	if len(steps) == 0 {
		logger.Infof(ctx, "[trajectory] skip: no tool calls (session=%s rounds=%d)",
			sessionID, len(state.RoundSteps))
		return
	}
	raw, err := json.Marshal(steps)
	if err != nil {
		logger.Warnf(ctx, "[trajectory] marshal tool sequence failed: %v", err)
		return
	}
	caller := types.CallerFromContext(ctx)
	reqID, _ := types.RequestIDFromContext(ctx)
	row := &types.AgentTrajectory{
		TenantID:        tenantID,
		SessionID:       truncateField(sessionID, 64),
		RequestID:       truncateField(reqID, 128),
		MessageID:       truncateField(messageID, 64),
		UserID:          truncateField(caller.UserID, 64),
		AgentID:         truncateField(agentIDFromContext(ctx), 64),
		TotalSteps:      len(steps),
		ToolSequence:    string(raw),
		RetryCount:      retries,
		TotalDurationMS: totalMS,
		Outcome:         outcome,
	}
	if err := r.repo.Create(ctx, row); err != nil {
		logger.Warnf(ctx, "[trajectory] persist failed (session=%s): %v", sessionID, err)
	}
}

// CollectToolSequence 从一个回合的状态里抽出工具调用序列（任务130/A72②）。
//
// 返回：步骤列表、重试次数（同工具重复出现超出首次的次数）、总耗时。
// 纯函数，便于单测——采集口径一旦漂移，评测面板的数字就不可比。
func CollectToolSequence(state *types.AgentState) ([]types.ToolStep, int, int64) {
	if state == nil {
		return nil, 0, 0
	}
	steps := make([]types.ToolStep, 0, 8)
	seen := map[string]int{}
	retries := 0
	var totalMS int64
	for _, round := range state.RoundSteps {
		for _, tc := range round.ToolCalls {
			name := toolStepName(tc)
			if name == "" {
				continue
			}
			seen[name]++
			attempt := seen[name]
			if attempt > 1 {
				retries++
			}
			success := tc.Result != nil && tc.Result.Success
			steps = append(steps, types.ToolStep{
				Step:         len(steps) + 1,
				Tool:         name,
				DurationMS:   tc.Duration,
				RetryAttempt: attempt,
				Success:      success,
				ArgsDigest:   toolArgsDigest(tc),
			})
			totalMS += tc.Duration
		}
	}
	return steps, retries, totalMS
}

// toolStepName 取用于展示的工具名：优先真实目标名（proxy 场景下 Name 是
// 代理工具、Target.Name 才是实际调用的那个）。
func toolStepName(tc types.ToolCall) string {
	if tc.Target != nil && tc.Target.Name != "" {
		return tc.Target.Name
	}
	return tc.Name
}

// digestKeys 是允许进入轨迹的参数名白名单。
//
// 刻意只收「资源标识 / 对象名」这一类：它们能说明「调了什么」，又不会
// 把用户的长文本或文档内容带进观测表。任何不在名单里的参数一律丢弃——
// 宁可摘要信息少，也不能把原文漏进 trajectory。
var digestKeys = []string{
	"skill", "skill_name", "knowledge_base_id", "knowledge_base_ids",
	"document_id", "document_ids", "table", "tables", "file_path", "url",
	"agent_id", "workflow_id", "ticket_id", "datasource_id",
}

// toolArgsDigest 生成脱敏参数摘要（任务130/A72② 隐私红线）。
//
// 只保留白名单键，且每个值截断到短长度；长文本（question/content/query
// 等）即使被误加进调用的 Args 也不会落库。
func toolArgsDigest(tc types.ToolCall) string {
	if len(tc.Args) == 0 {
		return ""
	}
	picked := make(map[string]string, 4)
	for _, key := range digestKeys {
		raw, ok := tc.Args[key]
		if !ok {
			continue
		}
		value := digestValue(raw)
		if value != "" {
			picked[key] = value
		}
	}
	if len(picked) == 0 {
		return ""
	}
	encoded, err := json.Marshal(picked)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// digestValue 把单个参数值压成短字符串（列表取前若干项）。
func digestValue(raw interface{}) string {
	switch v := raw.(type) {
	case string:
		return truncateField(v, 96)
	case []string:
		if len(v) > 8 {
			v = v[:8]
		}
		return truncateField(strings.Join(v, ","), 192)
	case []interface{}:
		parts := make([]string, 0, len(v))
		for i, item := range v {
			if i >= 8 {
				break
			}
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return truncateField(strings.Join(parts, ","), 192)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64, int, int64, uint64:
		encoded, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
	return ""
}

// truncateField 按 rune 截断，避免把长文本写进定长列。
func truncateField(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// agentIDFromContext 取当前回合使用的 Agent ID（没有就空串）。
// Agent ID 没有独立的上下文键，装配层如需记录可用 WithAgentTrajectoryAgent
// 显式标注；未标注时留空不影响轨迹可用性。
func agentIDFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(agentTrajectoryAgentKey{}).(string); ok {
		return id
	}
	return ""
}

// agentTrajectoryAgentKey 是「本次回合的 Agent ID」上下文键。
type agentTrajectoryAgentKey struct{}

// WithAgentTrajectoryAgent 标注本次回合使用的 Agent ID（可选）。
func WithAgentTrajectoryAgent(ctx context.Context, agentID string) context.Context {
	if agentID == "" {
		return ctx
	}
	return context.WithValue(ctx, agentTrajectoryAgentKey{}, agentID)
}

// tenantIDFromCtx 取租户 ID；缺失返回 0（轨迹不落库）。
func tenantIDFromCtx(ctx context.Context) uint64 {
	tid, _ := types.TenantIDFromContext(ctx)
	return tid
}
