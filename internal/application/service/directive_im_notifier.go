package service

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// 任务181/A92 返工 P1-5②：IM 卡片投递适配器。
//
// **设计取舍**：指令的 IM 卡片不复用 im_approval_cards 表（那是审批语义的表，
// 混进来会让「审批卡」与「批示卡」的统计与清理互相污染）。这里只复用它的
// **投递管道**（IMApprovalCardDispatcher）与**回调安全模型**（一次性
// action_nonce + 过期 + 常量时间比对），安全模型由 DirectiveIMCallback 落地。
//
// 无凭据环境（本机/CI）下 DispatchApprovalCard 内部检测不到渠道即静默返回，
// 不阻断发令主流程——这是设计要求的「优雅跳过」。
//
// 任务188/A99（design D5 第 2 条）：卡片携带**免登 Deep Link**。
// 配置了 `WEKNORA_PUBLIC_BASE_URL` 时，DetailURL 指向
// `/platform/my-collaboration?directive_id=<id>`；员工在 IM 里点开时若未登录，
// 登录页会识别该站内路径并在 SSO 成功后原路返回，直接展开目标批示。

// DirectiveDeepLinkPath 返回某条指令的站内详情路径（不含域名）。
//
// 单独抽出来是为了让前端与后端**共用同一个形状**：任何拼串漂移都会让
// 卡片链接 404，而这种缺陷在 IM 里几乎无法被开发自测发现。
func DirectiveDeepLinkPath(directiveID string) string {
	id := strings.TrimSpace(directiveID)
	if id == "" {
		return ""
	}
	return "/platform/my-collaboration?directive_id=" + urlQueryEscape(id)
}

// urlQueryEscape 只转义会破坏 query 的字符（保持 `-`/`_` 等原样，链接更可读）。
func urlQueryEscape(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == '~':
			b.WriteRune(r)
		default:
			for _, byteVal := range []byte(string(r)) {
				b.WriteString("%")
				const hex = "0123456789ABCDEF"
				b.WriteByte(hex[byteVal>>4])
				b.WriteByte(hex[byteVal&0x0f])
			}
		}
	}
	return b.String()
}

// directiveDetailURL 拼出完整 Deep Link（未配置公网前缀时返回空串）。
//
// 空串是**有意的**：卡片不带链接比带一个 `http://localhost:18080/...`
// 的坏链接好得多——后者会让员工在 IM 里点到死链，还以为系统坏了。
func directiveDetailURL(directiveID string) string {
	base := secutils.ResolvePublicBaseURL()
	path := DirectiveDeepLinkPath(directiveID)
	if base == "" || path == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

// DirectiveIMNotifier 把指令投递到 IM 渠道（可选能力）。
type DirectiveIMNotifier struct {
	dispatcher IMApprovalCardDispatcher
	// detailBaseURL 是卡片「查看详情」的跳转前缀（空则不带链接）。
	detailBaseURL string
}

// NewDirectiveIMNotifier 构造 IM 投递器。dispatcher 为 nil 时全部跳过。
func NewDirectiveIMNotifier(dispatcher IMApprovalCardDispatcher) *DirectiveIMNotifier {
	return &DirectiveIMNotifier{dispatcher: dispatcher}
}

// NotifyDirective 实现 DirectiveNotifier：仅处理 IM 渠道。
//
// 接受的 channel：
//   - DirectiveChannelIM（发令时的哨兵）：交给 dispatcher 自己探测已配置渠道；
//   - DingTalk / Feishu / WeCom：显式指定渠道（供定向重投等场景复用）。
//
// web_sse 由 SSEDirectiveNotifier 负责，这里直接跳过，避免重复推。
func (n *DirectiveIMNotifier) NotifyDirective(
	ctx context.Context, directive *types.SupervisorDirective, channel types.DirectiveChannel,
) error {
	if n == nil || n.dispatcher == nil || directive == nil {
		return nil
	}
	if channel == types.DirectiveChannelWebSSE {
		return nil
	}
	// 指令摘要只带标题与类型，**不带正文**——IM 渠道的可见范围可能比站内更宽。
	summary := i18n.LocalizeDefault(ctx, "上级"+directiveTypeLabel(directive.DirectiveType)+"："+directive.Title)
	if err := n.dispatcher.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
		ApprovalType:  types.IMApprovalTypeSupervisorDirective,
		BusinessID:    directive.ID,
		TenantID:      directive.TargetDeptTenantID,
		Title:         i18n.LocalizeDefault(ctx, "上级批示"),
		Summary:       summary,
		ApplicantName: directive.SenderUserID,
		// 任务188/A99：免登直达该条批示（未配公网前缀时不带链接）。
		DetailURL: directiveDetailURL(directive.ID),
	}); err != nil {
		// 投递失败只记日志：指令已落库，站内仍可见。
		logger.Warnf(ctx, "directive IM dispatch failed id=%s channel=%s: %v",
			directive.ID, channel, err)
	}
	return nil
}

// directiveTypeLabel 是 4 种指令类型的中文短标签。
func directiveTypeLabel(t types.DirectiveType) string {
	switch t {
	case types.DirectiveTypeUrge:
		return "催办"
	case types.DirectiveTypeAssign:
		return "交办"
	case types.DirectiveTypeFeedback:
		return "审批反馈"
	default:
		return "批示"
	}
}

// DirectiveIMCallbackOutcome 是 IM 回调解析结果。
//
// Nonce 必须由调用方（handler）从既有 VerifyAndParseApprovalCallback 取得，
// 本结构不自行解析报文——验签逻辑只存在于一个地方。
type DirectiveIMCallbackOutcome struct {
	// DirectiveID 是卡片关联的指令 ID。
	DirectiveID string
	// ActorUserID 是点击卡片的员工（回调身份映射得出）。
	ActorUserID string
	// Channel 是来源渠道。
	Channel types.DirectiveChannel
	// ReplySummary 是员工在卡片里填写的回复摘要（可空）。
	ReplySummary string
}

// ApplyIMCallback 把一次已验签的 IM 回执推进到指令状态机。
//
// 安全边界：**验签与防重放由调用方在取得 nonce 之前完成**（既有
// VerifyAndParseApprovalCallback 的四步验签 + im_approval_cards 的
// action_nonce 一次性消费）。这里只做两件事：
//  1. 校验回执人就是收件人（冒充他人 403）；
//  2. 推进状态（有回复摘要 → replied，否则 → read）。
func (s *SupervisorDirectiveService) ApplyIMCallback(
	ctx context.Context, outcome DirectiveIMCallbackOutcome,
) (*types.SupervisorDirective, error) {
	if s == nil || s.repo == nil {
		return nil, types.ErrDirectiveNotFound
	}
	row, err := s.repo.GetDirective(ctx, outcome.DirectiveID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, types.ErrDirectiveNotFound
	}
	// 冒充他人：回执人不是收件人。发令人也不能借 IM 回执替员工确认。
	if outcome.ActorUserID == "" || outcome.ActorUserID != row.TargetUserID {
		return nil, types.ErrDirectiveForbidden
	}
	next := types.DirectiveStatusRead
	if outcome.ReplySummary != "" {
		next = types.DirectiveStatusReplied
	}
	channel := outcome.Channel
	if !types.IsValidDirectiveChannel(channel) {
		channel = types.DirectiveChannelWebSSE
	}
	// 走同一条状态机（只允许向前、写事件、双写审计）。
	if err := s.advance(ctx, row, next, outcome.ActorUserID, channel, "im callback"); err != nil {
		return nil, err
	}
	if outcome.ReplySummary != "" {
		if err := s.repo.SetReplySummary(ctx, row.ID, outcome.ReplySummary, s.now()); err != nil {
			return nil, err
		}
		row.ReplySummary = outcome.ReplySummary
	}
	// 触达刷新：让站内 SSE 更新角标。
	if s.notify != nil {
		_ = s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE)
	}
	return row, nil
}
