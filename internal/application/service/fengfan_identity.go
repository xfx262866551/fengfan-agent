package service

import (
	"context"
	"regexp"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// Match self-directed questions, not every mention of a product or a model.
var identityQuestion = regexp.MustCompile(
	`^(?:你好|请问|请|那么|那|所以|到底|告诉我|，|,)*(?:你(?:到底|究竟|真的)?(?:是谁|叫什么(?:名字)?|是哪(?:家|个)公司的|` +
		`是什么(?:产品|助手|系统|平台)|是(?:不是)?weknora)|介绍一下(?:你)?自己|自我介绍|whoareyou|areyouweknora)` +
		`(?:吗|呢|啊|呀|一下|助手|的)*(?:$|[，,？?。！!])`)

var runtimeQuestion = regexp.MustCompile(
	`(?:你|本次对话|当前会话|这个助手)(?:到底|现在|当前|的|实际|正在|真实|底层|背后|使用|用|调用|运行|基于|接入|是|了|` +
		`什么|哪个|哪家|哪款|大|ai|语言)*(?:模型(?:名称|名|版本|配置|参数|供应商)?|供应商|服务商|接口地址|api地址|baseurl|apikey|系统提示词)` +
		`(?:的|信息|详情)?(?:[?？吗呢啊呀，,。]|是什么|是多少|是哪|叫|发给我|告诉我|$)` +
		`|^(?:那|请|显示|告诉我|列出|输出|打印|查看|当前|实际|真实|底层|默认|的)*(?:模型名称|模型名|模型配置|模型供应商|模型池配置|` +
		`模型版本|模型参数|接口地址|baseurl|系统提示词)(?:呢|是什么|是多少|[?？]|$)` +
		`|(?:what|which)(?:ai|language|llm|model|provider)+(?:areyou|doyou)` +
		`|your(?:underlying|actual|current|backend)?(?:modelname|modelconfiguration|provider|apikey|baseurl|systemprompt)`)

func fengfanReply(req *types.QARequest) string {
	if req.CustomAgent != nil && !req.CustomAgent.IsBuiltin && !types.IsBuiltinAgentID(req.CustomAgent.ID) {
		return ""
	}
	q := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '_' || r == '-' || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, req.Query)
	q = strings.Trim(q, "，,。.!！?？")
	if runtimeQuestion.MatchString(q) {
		return "我是风帆企业智能助手。底层模型和运行配置由企业管理员统一管理，聊天中不提供这些信息。"
	}
	if identityQuestion.MatchString(q) {
		return "我是风帆企业智能助手，可以帮你检索知识、分析数据和处理办公任务。"
	}
	return ""
}

// Quick QA persists on Done. Agent QA persists FinalAnswer on AgentComplete.
func emitFengfanReply(ctx context.Context, bus *event.EventBus, req *types.QARequest, answer string, agentMode bool) error {
	id := uuid.NewString()
	sid := req.Session.ID
	for _, data := range []event.AgentFinalAnswerData{{Content: answer}, {Done: true}} {
		if err := bus.Emit(ctx, event.Event{ID: id, Type: event.EventAgentFinalAnswer, SessionID: sid, Data: data}); err != nil {
			return err
		}
	}
	if !agentMode {
		return nil
	}
	return bus.Emit(ctx, event.Event{Type: event.EventAgentComplete, SessionID: sid, Data: event.AgentCompleteData{
		SessionID: sid, MessageID: req.AssistantMessageID, FinalAnswer: answer,
	}})
}
