package im

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// DingTalkIdentityBridge 是渠道身份桥端口：把渠道外部 ID（钉钉 open-id /
// userid）映射到内部 user_id（external_identities 表），替换合成用户。
// 生产实现查 DB；测试注入 stub。
// 未映射的用户降级为合成 ID（与上游行为一致），不阻塞消息处理。
type DingTalkIdentityBridge interface {
	// ResolveUserID returns the internal user ID for the given external
	// identity, or "" if no mapping exists (caller falls back to synthetic).
	ResolveUserID(ctx context.Context, source, externalUserID string) string
}

// dingTalkIdentityBridgeAdapter 是装配层的实现（查 external_identities 表）。
// SSO / 通讯录同步先行建号 → 该桥返回真实 user_id → 权限按真实用户判定。
// 这里定义端口与适配器签名，DB 实现由 container 装配注入（import cycle 避免）。
type dingTalkIdentityBridgeAdapter struct {
	resolve func(ctx context.Context, source, externalUserID string) string
}

func (a dingTalkIdentityBridgeAdapter) ResolveUserID(
	ctx context.Context, source, externalUserID string,
) string {
	return a.resolve(ctx, source, externalUserID)
}

// ResolveWithBridge wraps the channel identity injection: resolves the
// external user ID via the bridge and overrides the synthetic user when a
// mapping exists. Otherwise falls through to the upstream synthetic behavior.
func ResolveWithBridge(
	ctx context.Context,
	bridge DingTalkIdentityBridge,
	channel *IMChannel,
	msg *IncomingMessage,
	baseCtx context.Context,
) context.Context {
	if bridge != nil && msg.UserID != "" {
		if userID := bridge.ResolveUserID(ctx, string(msg.Platform), msg.UserID); userID != "" {
			// 真实用户替换合成 ID：权限走 TenantMember 实时判定。
			ctx = context.WithValue(baseCtx, types.UserIDContextKey, userID)
			return types.WithCaller(ctx, types.Caller{
				TenantID: channel.TenantID, UserID: userID,
				Role: types.TenantRoleContributor,
			})
		}
	}
	// 未映射 → 上游合成用户行为（向后兼容）
	return withIMIdentity(baseCtx, channel, msg)
}
