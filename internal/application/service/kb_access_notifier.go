package service

import (
	"context"
	"fmt"
	"sort"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// KB 访问审批提醒的通知实现（M1 任务5）。
//
// 分工：
//   - 本文件负责**解析该通知谁**（KB 所属租户的 owner/admin），这部分逻辑
//     必须正确且可测，且不依赖任何外部凭据；
//   - 真正的渠道投递（钉钉/飞书/企微）由可注入的 KBReminderSender 负责。
//     未接入企业应用时注入 LogReminderSender —— 只记日志，不假装已送达。
//
// 与 LogKBAccssNotifier 的区别：后者完全不做解析，只打一行日志；
// 这里会真的查出收件人集合，因此"发给了谁"可以被验证。

// KBReminderSender 是渠道投递端口。返回错误表示投递失败，调用方不会
// 写防重标记（下一轮 sweep 会重试）。
type KBReminderSender interface {
	SendKBReminder(
		ctx context.Context, recipientUserIDs []string, req *types.KBAccessRequest, level string,
	) error
}

// ReminderRecipientResolver 解析某租户应有审批权的用户。
type ReminderRecipientResolver interface {
	ApproverUserIDs(ctx context.Context, tenantID uint64) ([]string, error)
}

// NewMemberApproverResolver 用成员表解析审批人：owner + admin，且状态为 active。
func NewMemberApproverResolver(members interfaces.TenantMemberService) ReminderRecipientResolver {
	return &memberApproverResolver{members: members}
}

type memberApproverResolver struct {
	members interfaces.TenantMemberService
}

func (r *memberApproverResolver) ApproverUserIDs(
	ctx context.Context, tenantID uint64,
) ([]string, error) {
	if r.members == nil || tenantID == 0 {
		return nil, nil
	}
	rows, err := r.members.ListByTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range rows {
		if m == nil || m.Status != types.TenantMemberStatusActive {
			continue
		}
		if m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin {
			if m.UserID != "" {
				out = append(out, m.UserID)
			}
		}
	}
	// 去重并排序：同一人不会收到两条，通知内容可复现（便于测试断言）。
	sort.Strings(out)
	dedup := out[:0]
	var prev string
	for i, id := range out {
		if i == 0 || id != prev {
			dedup = append(dedup, id)
		}
		prev = id
	}
	return dedup, nil
}

// ChannelKBAccssNotifier 解析审批人后交给 sender 投递。
type ChannelKBAccssNotifier struct {
	resolver ReminderRecipientResolver
	sender   KBReminderSender
}

// NewChannelKBAccssNotifier constructs the notifier.
func NewChannelKBAccssNotifier(
	resolver ReminderRecipientResolver, sender KBReminderSender,
) *ChannelKBAccssNotifier {
	return &ChannelKBAccssNotifier{resolver: resolver, sender: sender}
}

// NotifyKBAccssReminder 实现 interfaces.KBAccssNotifier。
//
// 注意：KB 可能属于别的租户（跨部门申请），审批人是**KB 所属租户**的
// owner/admin，不是申请人所在租户的管理员。
func (n *ChannelKBAccssNotifier) NotifyKBAccssReminder(
	ctx context.Context, req *types.KBAccessRequest, level string,
) error {
	if n == nil || req == nil {
		return nil
	}
	ownerTenant := req.OwnerTenantID
	if n.resolver == nil || n.sender == nil {
		return fmt.Errorf("kb reminder: recipient resolver or sender is not configured")
	}
	recipients, err := n.resolver.ApproverUserIDs(ctx, ownerTenant)
	if err != nil {
		return fmt.Errorf("kb reminder: resolve approvers for tenant %d: %w", ownerTenant, err)
	}
	if len(recipients) == 0 {
		// 没有任何 owner/admin：不是投递失败（重试也没用），只告警。
		logger.Warnf(ctx,
			"[kb-access-reminder] request=%s kb=%s owner_tenant=%d has no owner/admin; skip notify",
			req.ID, req.KnowledgeBaseID, ownerTenant)
		return nil
	}
	return n.sender.SendKBReminder(ctx, recipients, req, level)
}

// LogReminderSender 是 sender 的日志实现：把收件人集合打出来，
// 明确标注"未接入渠道"。不假装已送达——它返回 nil 只是让防重标记
// 得以写入，日志里如实写明 deliver=false。
type LogReminderSender struct{}

// SendKBReminder logs the resolved recipients.
func (LogReminderSender) SendKBReminder(
	ctx context.Context, recipientUserIDs []string, req *types.KBAccessRequest, level string,
) error {
	logger.Infof(ctx,
		"[kb-access-reminder] request=%s kb=%s level=%s recipients=%d %v deliver=false (IM 渠道未接入)",
		req.ID, req.KnowledgeBaseID, level, len(recipientUserIDs), recipientUserIDs)
	return nil
}
