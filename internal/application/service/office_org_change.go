package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// CompanyRootTenantResolver is the narrow repository read used after a member
// mutation commits. Resolution failures never turn a committed mutation into
// an error response.
type CompanyRootTenantResolver interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
}

// OfficeOrgChangeNotifier 是组织/成员变更通知面（任务184/A95）。
//
// 只传「公司根租户 + 变更原因」，不携带任何成员原文或配置正文。
// 由 TeamPresenceAggregator 实现：递增 org_version 并唤醒 SSE 订阅者。
type OfficeOrgChangeNotifier interface {
	NotifyOrgChanged(companyTenantID uint64, reason string)
}

// notifyOrgChanged 是 nil-safe 的便捷调用。
func notifyOrgChanged(notifier OfficeOrgChangeNotifier, companyTenantID uint64, reason string) {
	if notifier == nil || companyTenantID == 0 {
		return
	}
	notifier.NotifyOrgChanged(companyTenantID, reason)
}

func notifyMemberOrgChanged(ctx context.Context, notifier OfficeOrgChangeNotifier, resolver CompanyRootTenantResolver, reason string) {
	if notifier == nil || resolver == nil {
		return
	}
	root, err := resolver.GetCompanyRootTenant(ctx)
	if err != nil || root == nil {
		return
	}
	notifyOrgChanged(notifier, root.ID, reason)
}
