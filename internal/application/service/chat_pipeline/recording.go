package chatpipeline

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// RecordingPort 是 chat pipeline 的计量与无答案登记端口（A9/A11）。
// 由 service.ChatRecordingService 实现；nil 时全部跳过（向后兼容，
// 上游测试与不接计量的部署不受影响）。
type RecordingPort interface {
	// RecordLLMUsage 落一条 LLM 调用计量（best-effort，不阻塞主流程）。
	RecordLLMUsage(ctx context.Context, usage *types.LLMUsage)
	// RecordNoAnswer 登记一条无答案记录（best-effort）。
	RecordNoAnswer(
		ctx context.Context, tenantID uint64, userID, question, sessionID, channel, reason string,
	)
	// RecordQAAudit 记一条问答审计（任务20/A10）。
	// 只记结构化元数据（会话、命中数、模型、耗时、结果），不记问题与回答正文。
	RecordQAAudit(ctx context.Context, event QAAuditEvent)
	// RecordRetrievalAudit 记一条检索审计（任务20/A10 的"检索"类）。
	//
	// 与 RecordQAAudit 分开的理由：问答审计只在回合结束时写入，而检索可能
	// 发生在一个最终失败（未配置模型、超时）的回合里——那正是最需要知道
	// "到底检索到了什么"的时候。两条事件的写入时机不同，不能合并。
	RecordRetrievalAudit(ctx context.Context, event RetrievalAuditEvent)
}

// RetrievalAuditEvent 是一次检索的审计元数据（不含问题原文与命中正文）。
type RetrievalAuditEvent struct {
	TenantID  uint64
	UserID    string
	SessionID string
	KBCount   int
	HitCount  int
	TopScore  float64
}

// QAAuditEvent 是一次问答回合的审计元数据（不含正文）。
type QAAuditEvent struct {
	TenantID          uint64
	UserID            string
	SessionID         string
	Model             string
	RetrievalHitCount int
	NeedsRetrieval    bool
	Outcome           string // success / failed
	DurationMillis    int64
}

// meteringScene 计量记录的场景标签。
//
// 任务149/A75：统一到标准枚举 `chat_rag`（普通知识库问答）。历史数据里的
// `knowledge_qa` 仍能被看板识别（前端保留了映射），但新记录只写标准值——
// 否则报表会出现两个语义相同、名字不同的桶。
const meteringScene = types.SceneChatRAG

// noAnswerChannelWeb 管线内回答的默认渠道；IM 渠道经同一管线时仍标 web，
// 渠道归因由 IM 侧后续补（不在本管线推断）。
const noAnswerChannelWeb = "web"

// noAnswerReasonNoResults 检索为空：需要检索但最终引用集为空（A11）。
const noAnswerReasonNoResults = "no_results"

// newLLMUsage 把管线里的 TokenUsage 映射为计量行。
// Provider 留空：chat.Chat 接口只暴露模型名/ID，供货商标注待模型目录接入后补；
// Model 记录模型名（如 deepseek-chat），已足以做成本归因。
func newLLMUsage(
	chatManage *types.ChatManage, modelName string, usage types.TokenUsage,
) *types.LLMUsage {
	return newLLMUsageWithCtx(context.Background(), chatManage, "", modelName, usage, 0)
}

func newLLMUsageWithCtx(
	ctx context.Context,
	chatManage *types.ChatManage,
	resolvedModelID string,
	modelName string,
	usage types.TokenUsage,
	duration time.Duration,
) *types.LLMUsage {
	modelID := strings.TrimSpace(resolvedModelID)
	if modelID == "" && chatManage != nil {
		modelID = strings.TrimSpace(chatManage.ChatModelID)
	}
	if types.IsPoolRef(modelID) {
		modelID = ""
	}
	reqID, _ := types.RequestIDFromContext(ctx)
	return &types.LLMUsage{
		ID:                  uuid.NewString(),
		TenantID:            chatManage.TenantID,
		UserID:              chatManage.UserID,
		Model:               modelName,
		InputTokens:         int64(usage.PromptTokens),
		OutputTokens:        int64(usage.CompletionTokens),
		CacheReadTokens:     int64(usage.CacheReadTokens),
		CacheCreationTokens: int64(usage.CacheWriteTokens),
		Scene:               meteringScene,
		SessionID:           chatManage.SessionID,
		RequestID:           reqID,
		// 任务149/A75：真实命中的 models.id 与类型。
		ModelID:         modelID,
		ModelType:       string(types.ModelTypeKnowledgeQA),
		DurationMS:      duration.Milliseconds(),
		AgentID:         types.AgentIDFromContext(ctx),
		AgentName:       types.AgentNameFromContext(ctx),
		ReasoningEffort: types.ReasoningEffortFromContext(ctx),
		ToolsUsed:       types.ToolsUsedFromContext(ctx),
	}
}

// recordNoAnswerIfEmpty 在检索阶段结束后调用：需要检索但引用集为空时登记 no_results。
// 一次回合只调一次（两个 completion 插件各在模型调用前调用一次，二者互斥）。
func recordNoAnswerIfEmpty(recorder RecordingPort, ctx context.Context, chatManage *types.ChatManage) {
	if recorder == nil || chatManage == nil {
		return
	}
	if !chatManage.NeedsRetrieval() {
		return
	}
	if len(chatManage.MergeResult) > 0 {
		return
	}
	recorder.RecordNoAnswer(
		ctx, chatManage.TenantID, chatManage.UserID, chatManage.Query,
		chatManage.SessionID, noAnswerChannelWeb, noAnswerReasonNoResults,
	)
}

// recordUsage 记录一次 LLM 调用的计量；usage 为零值（供货商未报）时跳过，
// 避免落全零行污染聚合。
func recordUsage(
	recorder RecordingPort, ctx context.Context, chatManage *types.ChatManage,
	modelName string, usage types.TokenUsage,
) {
	recordUsageWithMeta(recorder, ctx, chatManage, "", modelName, usage, 0)
}

// recordUsageWithMeta 记录非池直连 LLM 调用的计量；若模型来自容灾池（modelID 带 pool: 前缀），
// 池内部已经记录过真实成员，此处必须跳过，防止双记或写入 pool:<id>。
func recordUsageWithMeta(
	recorder RecordingPort, ctx context.Context, chatManage *types.ChatManage,
	modelID, modelName string, usage types.TokenUsage, duration time.Duration,
) {
	if recorder == nil || chatManage == nil || types.IsPoolRef(modelID) {
		return
	}
	if usage.PromptTokens == 0 && usage.CompletionTokens == 0 {
		return
	}
	// 流式场景下调用方可能已取消 ctx；计量仍需落库，用去取消的上下文。
	recorder.RecordLLMUsage(
		context.WithoutCancel(ctx),
		newLLMUsageWithCtx(ctx, chatManage, modelID, modelName, usage, duration),
	)
}

// recordQAAudit 落一条问答审计。与计量一样用去取消的上下文：
// 用户断开连接不该让「这次问答发生过」这件事失去记录。
func recordQAAudit(
	recorder RecordingPort, ctx context.Context, chatManage *types.ChatManage,
	modelName string, outcome string, startedAt time.Time,
) {
	if recorder == nil || chatManage == nil {
		return
	}
	recorder.RecordQAAudit(context.WithoutCancel(ctx), QAAuditEvent{
		TenantID:          chatManage.TenantID,
		UserID:            chatManage.UserID,
		SessionID:         chatManage.SessionID,
		Model:             modelName,
		RetrievalHitCount: len(chatManage.MergeResult),
		NeedsRetrieval:    chatManage.NeedsRetrieval(),
		Outcome:           outcome,
		DurationMillis:    time.Since(startedAt).Milliseconds(),
	})
}

// qaOutcomeSuccess / qaOutcomeFailed 是审计结果标签。
const (
	qaOutcomeSuccess = "success"
	qaOutcomeFailed  = "failed"
)

// recordRetrievalAudit 落一条检索审计。
//
// 触发点选在 merge 完成、MergeResult 已确定的位置：那里既能看到最终命中数，
// 也不会因为后续模型调用失败而丢掉"检索发生过"这件事。
// 命中 0 条同样记录——排障时"检索没召回"与"模型没回答"是两个不同故障。
func recordRetrievalAudit(
	recorder RecordingPort, ctx context.Context, chatManage *types.ChatManage,
) {
	if recorder == nil || chatManage == nil || !chatManage.NeedsRetrieval() {
		return
	}
	topScore := 0.0
	for _, r := range chatManage.MergeResult {
		if r != nil && r.Score > topScore {
			topScore = r.Score
		}
	}
	recorder.RecordRetrievalAudit(context.WithoutCancel(ctx), RetrievalAuditEvent{
		TenantID:  chatManage.TenantID,
		UserID:    chatManage.UserID,
		SessionID: chatManage.SessionID,
		KBCount:   len(chatManage.KnowledgeBaseIDs),
		HitCount:  len(chatManage.MergeResult),
		TopScore:  topScore,
	})
}
