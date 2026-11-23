package chatpipeline

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// PluginChatCompletion implements chat completion functionality
// as a plugin that can be registered to EventManager
type PluginChatCompletion struct {
	modelService interfaces.ModelService // Interface for model operations
	// recorder 计量/无答案登记端口（A9/A11）；nil = 不记录。
	recorder RecordingPort
}

// NewPluginChatCompletion creates a new PluginChatCompletion instance
// and registers it with the EventManager
func NewPluginChatCompletion(
	eventManager *EventManager, modelService interfaces.ModelService, recorder RecordingPort,
) *PluginChatCompletion {
	res := &PluginChatCompletion{
		modelService: modelService,
		recorder:     recorder,
	}
	eventManager.Register(res)
	return res
}

// ActivationEvents returns the event types this plugin handles
func (p *PluginChatCompletion) ActivationEvents() []types.EventType {
	return []types.EventType{types.CHAT_COMPLETION}
}

// OnEvent handles chat completion events
// It prepares the chat model, messages, and calls the model to generate responses
func (p *PluginChatCompletion) OnEvent(
	ctx context.Context, eventType types.EventType, chatManage *types.ChatManage, next func() *PluginError,
) *PluginError {
	pipelineInfo(ctx, "Completion", "input", map[string]interface{}{
		"session_id":     chatManage.SessionID,
		"user_question":  chatManage.UserContent,
		"history_rounds": len(chatManage.History),
		"chat_model":     chatManage.ChatModelID,
	})

	// Prepare chat model and options
	chatModel, opt, err := prepareChatModel(ctx, p.modelService, chatManage)
	if err != nil {
		return ErrGetChatModel.WithError(err)
	}

	// Prepare messages including conversation history
	pipelineInfo(ctx, "Completion", "messages_ready", map[string]interface{}{
		"message_count": len(chatManage.History) + 2,
	})
	chatMessages, modelContext := prepareMessagesWithModelContext(ctx, chatManage)
	chatMessages = modelContext.EncodeMessages(chatMessages)
	reportModelContextLeaks(ctx, "Completion", modelContext, chatMessages)
	ctx = withPromptCacheMetadata(ctx, chatModel, chatMessages, opt, "knowledge_qa")

	// Call the chat model to generate response
	pipelineInfo(ctx, "Completion", "model_call", map[string]interface{}{
		"chat_model": chatManage.ChatModelID,
	})
	// A11：检索阶段已结束，需要检索但引用集为空 → 登记 no_results
	recordNoAnswerIfEmpty(p.recorder, ctx, chatManage)
	qaStarted := time.Now()
	chatResponse, err := chatModel.Chat(ctx, chatMessages, opt)
	if err != nil {
		pipelineError(ctx, "Completion", "model_call", map[string]interface{}{
			"chat_model": chatManage.ChatModelID,
			"error":      err.Error(),
		})
		// 任务20/A10：失败的问答同样留痕（排障与异常率都靠它）
		recordQAAudit(p.recorder, ctx, chatManage, chatModel.GetModelName(), qaOutcomeFailed, qaStarted)
		return ErrModelCall.WithError(err)
	}
	modelContext.DecodeResponse(chatResponse)
	if orphans := modelContext.OrphanResourceHandles(chatResponse.Content); len(orphans) > 0 {
		pipelineWarn(ctx, "Completion", "orphan_resource_handles", map[string]interface{}{
			"session_id": chatManage.SessionID,
			"handles":    orphans,
		})
	}

	pipelineInfo(ctx, "Completion", "output", map[string]interface{}{
		"answer_preview":    chatResponse.Content,
		"finish_reason":     chatResponse.FinishReason,
		"completion_tokens": chatResponse.Usage.CompletionTokens,
		"prompt_tokens":     chatResponse.Usage.PromptTokens,
	})
	// A9：计量落库（容灾池内部已完成下沉计量，此处只记录非池直连调用，绝不双记）
	recordUsageWithMeta(p.recorder, ctx, chatManage, chatModel.GetModelID(), chatModel.GetModelName(), chatResponse.Usage, time.Since(qaStarted))
	// 任务20/A10：问答审计（只记元数据：会话/命中数/模型/耗时，不记正文）
	recordQAAudit(p.recorder, ctx, chatManage, chatModel.GetModelName(), qaOutcomeSuccess, qaStarted)
	chatManage.ChatResponse = chatResponse
	return next()
}
