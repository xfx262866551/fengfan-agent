package im

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// IdentityBridge 是渠道身份桥端口：把渠道外部 ID（钉钉 userid / 飞书 open_id /
// 企微 userid 等）映射到内部 user_id（external_identities 表），替换合成用户。
// 生产实现查 DB；测试注入 stub。未映射的用户降级为合成 ID（与上游行为一致）。
type IdentityBridge interface {
	// ResolveUserID returns the internal user ID for the given external
	// identity, or "" if no mapping exists (caller falls back to synthetic).
	ResolveUserID(ctx context.Context, source, externalUserID string) string
}

// DingTalkIdentityBridge 保留旧名（兼容既有装配/测试）。
type DingTalkIdentityBridge = IdentityBridge

// resolveOnlyAdapter adapts a bare resolve function to the bridge port.
type resolveOnlyAdapter struct {
	resolve func(ctx context.Context, source, externalUserID string) string
}

func (a resolveOnlyAdapter) ResolveUserID(
	ctx context.Context, source, externalUserID string,
) string {
	if a.resolve == nil {
		return ""
	}
	return a.resolve(ctx, source, externalUserID)
}

// NewIdentityBridge builds the bridge port from a resolve function
// (the container wires it to the external_identities repository).
func NewIdentityBridge(
	resolve func(ctx context.Context, source, externalUserID string) string,
) IdentityBridge {
	return resolveOnlyAdapter{resolve: resolve}
}

// ResolveWithBridge wraps the channel identity injection: applies the
// upstream synthetic identity first (tenant / locale / principal / role),
// then overrides the user with the mapped internal account when one exists.
// An unmapped user keeps the synthetic behavior (backward compatible).
// Sources: dingtalk / feishu / wecom (external_identities.source).
func ResolveWithBridge(
	ctx context.Context,
	bridge IdentityBridge,
	channel *IMChannel,
	msg *IncomingMessage,
	baseCtx context.Context,
) context.Context {
	synthetic := withIMIdentity(baseCtx, channel, msg)
	if bridge == nil || msg == nil || msg.UserID == "" {
		return synthetic
	}
	userID := bridge.ResolveUserID(ctx, string(msg.Platform), msg.UserID)
	if userID == "" {
		return synthetic
	}
	// 真实用户替换合成 ID：权限走 TenantMember 实时判定。
	synthetic = context.WithValue(synthetic, types.UserIDContextKey, userID)
	synthetic = context.WithValue(synthetic, types.TenantRoleContextKey, types.TenantRoleContributor)
	return types.WithCaller(synthetic, types.Caller{
		TenantID: channel.TenantID, UserID: userID,
		Role: types.TenantRoleContributor,
	})
}
