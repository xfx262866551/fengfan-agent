package types

import (
	"context"
	"encoding/json"
)

// 任务148/149：全链路计量的标准场景枚举与上下文载体。
//
// 为什么场景要进 context 而不是参数：调用链上有 6 类模型、十几个调用点
// （Agent 多轮 / 入库 / 重排 / 看图 / 语音 / 出图 / 自动化），逐个加参数会污染
// 所有函数签名且极易漏。场景是「这一次调用属于哪类业务」，天然适合随请求走。
//
// 这些常量是**唯一真源**：报表按它分组，前端按它本地化，任何新增场景必须先
// 加在这里，否则统计里会出现无法解释的空串。

const (
	// SceneChatRAG 普通知识库问答（quick answer）。
	SceneChatRAG = "chat_rag"
	// SceneChatAgent 智能推理 / ReAct 多轮。
	SceneChatAgent = "chat_agent"
	// SceneDocWorkflow 公文写作与审查工作流。
	SceneDocWorkflow = "doc_workflow"
	// SceneExternalDB 数据中台 NL2SQL 查数。
	SceneExternalDB = "external_db"
	// SceneMarketingImage 营销文生图 / 图生图。
	SceneMarketingImage = "marketing_image"
	// SceneAutomation 定时自动化任务。
	SceneAutomation = "automation"
	// SceneKBIngest 知识库文档入库向量化与摘要。
	SceneKBIngest = "kb_ingest"
	// SceneKBRerank 检索重排。
	SceneKBRerank = "kb_rerank"
	// SceneVLMVision 图片看图理解。
	SceneVLMVision = "vlm_vision"
	// SceneASRVoice 按住说话语音转写。
	SceneASRVoice = "asr_voice"
	// SceneWorkflow 可视化 Agent 工作流（S1）。
	SceneWorkflow = "workflow"
	// SceneEval 评测平台 Judge 打分与生成（S2）。
	SceneEval = "eval"
	// SceneAPI 对外 OpenAI 兼容 Agent API 调用（S3）。
	SceneAPI = "api"
)

// AllScenes is the enumerated set, used by tests and by the dashboard filter.
var AllScenes = []string{
	SceneChatRAG, SceneChatAgent, SceneDocWorkflow, SceneExternalDB,
	SceneMarketingImage, SceneAutomation, SceneKBIngest, SceneKBRerank,
	SceneVLMVision, SceneASRVoice, SceneWorkflow, SceneEval, SceneAPI,
}

// 计量上下文键：随请求传递「谁、在哪、用什么、做了什么」。
type (
	usageSceneKey           struct{}
	usageAgentIDKey         struct{}
	usageAgentNameKey       struct{}
	usageReasoningEffortKey struct{}
	usageToolsUsedKey       struct{}
	chatMeteringKey         struct{}
	suppressLangfuseBodyKey struct{}
)

// WithSuppressLangfuseContent marks a context so Langfuse wrappers record only model/latency/token
// telemetry without exporting raw prompt or KB context text (A72 privacy redline for S2 eval).
func WithSuppressLangfuseContent(ctx context.Context) context.Context {
	return context.WithValue(ctx, suppressLangfuseBodyKey{}, true)
}

// SuppressLangfuseContentFromContext reports whether raw prompt/completion capture must be suppressed.
func SuppressLangfuseContentFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(suppressLangfuseBodyKey{}).(bool)
	return v
}

// WithChatMetering 要求模型解析层给返回的 chat 实例套上计量装饰器。
//
// 为什么需要这个开关，而不是让 GetChatModel 一律自动计量：普通知识库问答
// 管线（chat_pipeline）已经自己调 RecordLLMUsage 落了账，若模型层再包一层
// 就会**同一通调用记两行**，报表成本直接翻倍。Agent 多轮、公文起草、NL2SQL
// 这三条路径没有自己的记账点，才需要模型层代劳——由它们显式声明。
func WithChatMetering(ctx context.Context) context.Context {
	return context.WithValue(ctx, chatMeteringKey{}, true)
}

// ChatMeteringFromContext reports whether the caller asked for metered chat.
func ChatMeteringFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(chatMeteringKey{}).(bool)
	return v
}

// WithUsageScene 标注本次调用所属的业务场景（见上方常量）。
func WithUsageScene(ctx context.Context, scene string) context.Context {
	return context.WithValue(ctx, usageSceneKey{}, scene)
}

// EnsureUsageScene 只在尚未标注时设置场景。
//
// 用途：Agent 入口默认标 chat_agent，但定时自动化任务会复用同一条 AgentQA
// 链路且必须记成 automation。若入口无条件覆盖，自动化的账就会全部算进智能
// 推理——外层更具体的场景不该被内层默认值冲掉。
func EnsureUsageScene(ctx context.Context, scene string) context.Context {
	if SceneFromContext(ctx) != "" {
		return ctx
	}
	return WithUsageScene(ctx, scene)
}

// SceneFromContext 返回本次调用场景；未标注时返回空串（由调用方决定默认）。
func SceneFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(usageSceneKey{}).(string)
	return v
}

// WithUsageAgent 记录使用哪个智能体（用于「常用智能体」统计）。
func WithUsageAgent(ctx context.Context, agentID, agentName string) context.Context {
	ctx = context.WithValue(ctx, usageAgentIDKey{}, agentID)
	return context.WithValue(ctx, usageAgentNameKey{}, agentName)
}

// AgentIDFromContext returns the agent id recorded for metering.
func AgentIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(usageAgentIDKey{}).(string)
	return v
}

// AgentNameFromContext returns the agent display name recorded for metering.
func AgentNameFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(usageAgentNameKey{}).(string)
	return v
}

// WithUsageReasoningEffort 记录员工选择的深度思考档位。
func WithUsageReasoningEffort(ctx context.Context, level string) context.Context {
	return context.WithValue(ctx, usageReasoningEffortKey{}, level)
}

// ReasoningEffortFromContext returns the thinking level recorded for metering.
func ReasoningEffortFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(usageReasoningEffortKey{}).(string)
	return v
}

// WithUsageTools 记录本回合调用的工具名列表（JSON 数组字符串）。
//
// 只存工具名，不存参数值——参数里可能带员工原文。
func WithUsageTools(ctx context.Context, toolNames []string) context.Context {
	if len(toolNames) == 0 {
		return ctx
	}
	payload, err := json.Marshal(toolNames)
	if err != nil {
		return ctx
	}
	return context.WithValue(ctx, usageToolsUsedKey{}, string(payload))
}

// ToolsUsedFromContext returns the JSON tool-name list, or "".
func ToolsUsedFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(usageToolsUsedKey{}).(string)
	return v
}
