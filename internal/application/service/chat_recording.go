package service

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/Tencent/WeKnora/internal/application/service/chat_pipeline"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ChatRecordingService 是 chat pipeline 的计量与登记面：
//   - RecordLLMUsage：每次 LLM 调用后落 llm_usage（A9）；
//   - RecordNoAnswer：检索无结果/依据不足时落 no_answer_records（A11 反馈闭环）；
//   - RecordQAAudit：每次问答回合落一条审计（任务20/A10）。
//
// 三个方法都 best-effort：失败仅记日志，不阻塞问答主流程。
type ChatRecordingService struct {
	usageRepo    interfaces.LLMUsageRepository
	noAnswerRepo interfaces.NoAnswerRecordRepository
	audit        interfaces.AuditLogService
	pricingMu    sync.RWMutex
	pricing      PricingSource
	onRecordedMu sync.RWMutex
	onRecorded   func(*types.LLMUsage)
}

// NewChatRecordingService constructs the recording service.
// audit 可为 nil（未接入审计的部署）：此时问答审计静默跳过。
func NewChatRecordingService(
	usageRepo interfaces.LLMUsageRepository,
	noAnswerRepo interfaces.NoAnswerRecordRepository,
	audit interfaces.AuditLogService,
) *ChatRecordingService {
	return &ChatRecordingService{usageRepo: usageRepo, noAnswerRepo: noAnswerRepo, audit: audit}
}

// SetPricingSource attaches model metadata/pricing lookup for direct RAG metering (任务152/P0-2).
func (s *ChatRecordingService) SetPricingSource(src PricingSource) {
	if s == nil {
		return
	}
	s.pricingMu.Lock()
	s.pricing = src
	s.pricingMu.Unlock()
}

// SetOnRecorded attaches a callback fired after direct llm_usage persistence succeeds.
func (s *ChatRecordingService) SetOnRecorded(fn func(*types.LLMUsage)) {
	if s == nil {
		return
	}
	s.onRecordedMu.Lock()
	s.onRecorded = fn
	s.onRecordedMu.Unlock()
}

func (s *ChatRecordingService) pricingSource() PricingSource {
	if s == nil {
		return nil
	}
	s.pricingMu.RLock()
	defer s.pricingMu.RUnlock()
	return s.pricing
}

// RecordLLMUsage 落一条 LLM 调用计量（A9 判定面）。
// 防御式兜底：若误传入 pool:<id> 路由标识，直接拒绝写入；直连路径补齐真实 Provider/Model/单价冻结成本。
func truncateUsageBytes(val string, maxBytes int) string {
	if maxBytes <= 0 || len(val) <= maxBytes {
		return val
	}
	end := maxBytes
	for end > 0 && (val[end]&0xC0) == 0x80 {
		end--
	}
	return val[:end]
}

func (s *ChatRecordingService) RecordLLMUsage(ctx context.Context, usage *types.LLMUsage) {
	if usage == nil {
		return
	}
	if types.IsPoolRef(usage.ModelID) {
		logger.Warnf(ctx, "skip direct llm_usage write with pool ref %q", usage.ModelID)
		return
	}
	usage.UserID = truncateUsageBytes(usage.UserID, 64)
	usage.RequestID = truncateUsageBytes(usage.RequestID, 128)
	if usage != nil && usage.ModelID != "" {
		if src := s.pricingSource(); src != nil {
			lookupCtx := ctx
			if _, ok := types.TenantIDFromContext(lookupCtx); !ok && usage.TenantID != 0 {
				lookupCtx = context.WithValue(lookupCtx, types.TenantIDContextKey, usage.TenantID)
			}
			if m, err := src.GetModelByID(lookupCtx, usage.ModelID); err == nil && m != nil {
				if usage.Provider == "" {
					usage.Provider = m.Parameters.Provider
				}
				if um := m.EffectiveUpstreamModel(); um != "" {
					usage.Model = um
				}
				if usage.EstimatedCostMicros == 0 && m.Parameters.Pricing != nil {
					mt := types.ModelType(usage.ModelType)
					if mt == "" {
						mt = types.ModelTypeKnowledgeQA
					}
					usage.EstimatedCostMicros = EstimateCostMicros(
						m.Parameters.Pricing,
						types.TokenUsage{
							PromptTokens:     int(usage.InputTokens),
							CompletionTokens: int(usage.OutputTokens),
							CacheReadTokens:  int(usage.CacheReadTokens),
							CacheWriteTokens: int(usage.CacheCreationTokens),
						},
						usage.UnitCount,
						mt,
					)
				}
			}
		}
	}
	if s.usageRepo != nil {
		if err := s.usageRepo.Create(ctx, usage); err != nil {
			logger.Errorf(ctx, "llm_usage recording failed: %v", err)
		}
	}
	s.onRecordedMu.RLock()
	cb := s.onRecorded
	s.onRecordedMu.RUnlock()
	if cb != nil {
		cb(usage)
	}
}

// RecordNoAnswer 登记一条无答案记录（A11 判定面）。
// reason: no_results / low_confidence / gated。
func (s *ChatRecordingService) RecordNoAnswer(
	ctx context.Context, tenantID uint64, userID, question, sessionID, channel, reason string,
) {
	rec := &types.NoAnswerRecord{
		TenantID: tenantID, UserID: truncateUsageBytes(userID, 64), Question: question,
		SessionID: sessionID, Channel: channel, Reason: reason,
	}
	if err := s.noAnswerRepo.Create(ctx, rec); err != nil {
		logger.Errorf(ctx, "no_answer recording failed: %v", err)
	}
}

// RecordQAAudit 落一条问答审计（任务20/A10 判定面）。
//
// 只记结构化元数据：谁、哪个会话、用了哪个模型、检索命中多少、耗时、结果。
// **不记问题原文、不记回答正文** —— 审计表不该变成第二份聊天记录：
// 它要回答"谁在什么时候用系统做了什么"，正文取证走会话导出（有独立权限）。
func (s *ChatRecordingService) RecordQAAudit(ctx context.Context, event chatpipeline.QAAuditEvent) {
	if s.audit == nil {
		return
	}
	details, err := json.Marshal(map[string]interface{}{
		"session_id":          event.SessionID,
		"model":               event.Model,
		"needs_retrieval":     event.NeedsRetrieval,
		"retrieval_hit_count": event.RetrievalHitCount,
		"duration_ms":         event.DurationMillis,
	})
	if err != nil {
		logger.Errorf(ctx, "qa audit details marshal failed: %v", err)
		return
	}
	entry := &types.AuditLog{
		TenantID:    event.TenantID,
		ActorUserID: event.UserID,
		Action:      types.AuditActionQAAnswered,
		ScopeType:   "session",
		ScopeID:     event.SessionID,
		Outcome:     types.AuditOutcome(event.Outcome),
		Details:     types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		// best-effort：审计失败不回滚问答，但必须留下痕迹便于排查。
		logger.Errorf(ctx, "qa audit recording failed: %v", err)
	}
}

// RecordRetrievalAudit 落一条检索审计（任务20/A10 的"检索"类）。
//
// 只记元数据：命中数、KB 数、最高分。不记问题原文与命中正文。
// 命中 0 条照记——"检索没召回"与"模型没回答"是两个不同故障，
// 只记成功会让排障时无从区分。
func (s *ChatRecordingService) RecordRetrievalAudit(
	ctx context.Context, event chatpipeline.RetrievalAuditEvent,
) {
	if s.audit == nil {
		return
	}
	details, err := json.Marshal(map[string]interface{}{
		"session_id": event.SessionID,
		"kb_count":   event.KBCount,
		"hit_count":  event.HitCount,
		"top_score":  event.TopScore,
	})
	if err != nil {
		logger.Errorf(ctx, "retrieval audit details marshal failed: %v", err)
		return
	}
	entry := &types.AuditLog{
		TenantID:    event.TenantID,
		ActorUserID: event.UserID,
		Action:      types.AuditActionRetrievalPerformed,
		ScopeType:   "session",
		ScopeID:     event.SessionID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     types.JSON(details),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Errorf(ctx, "retrieval audit recording failed: %v", err)
	}
}

// BuildUsageFromResponse 从 DeepSeek 响应构造计量记录（usage 块透传）。
func BuildUsageFromResponse(
	tenantID uint64, userID, provider, model, scene, sessionID string,
	usageJSON map[string]interface{},
) *types.LLMUsage {
	usage := &types.LLMUsage{
		ID: uuid.NewString(), TenantID: tenantID, UserID: userID,
		Provider: provider, Model: model, Scene: scene, SessionID: sessionID,
	}
	if v, ok := usageJSON["input_tokens"].(float64); ok {
		usage.InputTokens = int64(v)
	}
	if v, ok := usageJSON["output_tokens"].(float64); ok {
		usage.OutputTokens = int64(v)
	}
	if v, ok := usageJSON["cache_read_input_tokens"].(float64); ok {
		usage.CacheReadTokens = int64(v)
	}
	if v, ok := usageJSON["cache_creation_input_tokens"].(float64); ok {
		usage.CacheCreationTokens = int64(v)
	}
	if stu, ok := usageJSON["server_tool_use"].(map[string]interface{}); ok {
		if v, ok := stu["web_search_requests"].(float64); ok {
			usage.WebSearchRequests = int(v)
		}
	}
	return usage
}
