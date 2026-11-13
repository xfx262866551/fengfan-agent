package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ChatRecordingService 是 chat pipeline 的计量与登记面：
//   - RecordLLMUsage：每次 LLM 调用后落 llm_usage（A9）；
//   - RecordNoAnswer：检索无结果/依据不足时落 no_answer_records（A11 反馈闭环）。
// 两个方法都 best-effort：失败仅记日志，不阻塞问答主流程。
type ChatRecordingService struct {
	usageRepo    interfaces.LLMUsageRepository
	noAnswerRepo interfaces.NoAnswerRecordRepository
}

// NewChatRecordingService constructs the recording service.
func NewChatRecordingService(
	usageRepo interfaces.LLMUsageRepository,
	noAnswerRepo interfaces.NoAnswerRecordRepository,
) *ChatRecordingService {
	return &ChatRecordingService{usageRepo: usageRepo, noAnswerRepo: noAnswerRepo}
}

// RecordLLMUsage 落一条 LLM 调用计量（A9 判定面）。
// usage 由 chat pipeline 在收到 DeepSeek 响应后构造（usage 块直接透传）。
func (s *ChatRecordingService) RecordLLMUsage(ctx context.Context, usage *types.LLMUsage) {
	if err := s.usageRepo.Create(ctx, usage); err != nil {
		logger.Errorf(ctx, "llm_usage recording failed: %v", err)
	}
}

// RecordNoAnswer 登记一条无答案记录（A11 判定面）。
// reason: no_results / low_confidence / gated。
func (s *ChatRecordingService) RecordNoAnswer(
	ctx context.Context, tenantID uint64, userID, question, sessionID, channel, reason string,
) {
	rec := &types.NoAnswerRecord{
		TenantID: tenantID, UserID: userID, Question: question,
		SessionID: sessionID, Channel: channel, Reason: reason,
	}
	if err := s.noAnswerRepo.Create(ctx, rec); err != nil {
		logger.Errorf(ctx, "no_answer recording failed: %v", err)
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

// marshalDetails 与 kb_tier_admin.go 共用（同包）。
var _ = json.Marshal
var _ = time.Now
