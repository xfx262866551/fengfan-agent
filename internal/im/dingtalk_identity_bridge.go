package im

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// IdentityBridge 是渠道身份桥端口：把渠道外部 ID（钉钉 userid / 飞书 open_id /
// 企微 userid 等）映射到内部 user_id（external_identities 表）。
type IdentityBridge interface {
	// ResolveUserID returns the internal user ID for the given external
	// identity, or "" if no mapping exists.
	ResolveUserID(ctx context.Context, source, externalUserID string) string
}

// DingTalkIdentityBridge 保留旧名（兼容既有装配/测试）。
type DingTalkIdentityBridge = IdentityBridge

// IMDenyReason 枚举 IM 零信任身份门禁的拦截原因（写入 im.access_denied 审计 Details.reason）。
type IMDenyReason string

const (
	IMDenyUnmappedIdentity       IMDenyReason = "unmapped_identity"
	IMDenyAccountInactive        IMDenyReason = "account_inactive"
	IMDenyNoActiveDepartment     IMDenyReason = "no_active_department"
	IMDenyDepartmentFrozen       IMDenyReason = "department_frozen"
	IMDenyCrossDepartmentChannel IMDenyReason = "cross_department_channel"
	IMDenyResolverError          IMDenyReason = "resolver_error"
)

// IdentityResolution 描述一次 IM 入站消息的身份与真实工作区/角色裁决结果（任务204/A110）。
type IdentityResolution struct {
	Allowed      bool
	ZeroTrust    bool             // true 表示走企业零信任门禁；false 表示开关显式关闭回退合成身份
	UserID       string           // 映射后的真实内部 user_id
	Tenant       *types.Tenant    // 实时解析得到的真实有效工作区（员工活跃部门或公司根租户）
	TenantID     uint64           // 实时解析得到的真实有效 tenant_id
	Role         types.TenantRole // 实时查 tenant_members 得到的真实角色（废除硬编码 Contributor）
	DenyReason   IMDenyReason
	ReplyMessage string
}

// ZeroTrustIdentityBridge 扩展 IdentityBridge：在会话创建、斜杠命令与附件处理前实时核验
// external_identities、users.is_active 与 tenant_members 真实部门及角色。
type ZeroTrustIdentityBridge interface {
	IdentityBridge
	ResolveCaller(ctx context.Context, channel *IMChannel, msg *IncomingMessage) IdentityResolution
}

// KBWriteTierChecker 窄接口：在 IM 渠道自动把聊天附件落入 channel.KnowledgeBaseID 前校验调用者真实层级写权限（任务204 P0-1）。
type KBWriteTierChecker interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

// resolveOnlyAdapter adapts a bare resolve function to the bridge port (test/legacy compatibility).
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

// NewIdentityBridge builds the legacy bridge port from a bare resolve function.
func NewIdentityBridge(
	resolve func(ctx context.Context, source, externalUserID string) string,
) IdentityBridge {
	return resolveOnlyAdapter{resolve: resolve}
}

// EvaluateIMCaller 对入站 IM 消息执行身份映射与零信任权限裁决：
//   - 若 bridge == nil（上游纯单元测试未装桥）：保持上游 withIMIdentity 合成身份兼容；
//   - 若 bridge 实现 ZeroTrustIdentityBridge：执行零信任门禁，拒绝时 Allowed=false，
//     放行时注入实时解析的真实 TenantID、Tenant、UserID 与真实 TenantRole（绝不硬编码 Contributor）；
//   - 若仅实现旧版 IdentityBridge（单测 stub）：映射命中时按最小权限 Viewer 注入，未命中回退合成身份。
func EvaluateIMCaller(
	ctx context.Context,
	bridge IdentityBridge,
	channel *IMChannel,
	msg *IncomingMessage,
	baseCtx context.Context,
	defaultTenant *types.Tenant,
) (context.Context, IdentityResolution) {
	if channel == nil {
		return baseCtx, IdentityResolution{Allowed: false, ZeroTrust: true, DenyReason: IMDenyResolverError}
	}
	synthetic := withIMIdentity(baseCtx, channel, msg)
	fallbackRes := IdentityResolution{
		Allowed:   true,
		ZeroTrust: false,
		Tenant:    defaultTenant,
		TenantID:  channel.TenantID,
		Role:      types.TenantRoleViewer,
	}
	if bridge == nil {
		return synthetic, fallbackRes
	}

	if zt, ok := bridge.(ZeroTrustIdentityBridge); ok {
		res := zt.ResolveCaller(ctx, channel, msg)
		if !res.ZeroTrust {
			// enterprise.im_zero_trust 显式关闭：若已映射且账号有效，仍注入真实部门与真实角色；
			// 未映射时按旧兼容模式回退合成身份。
			if strings.TrimSpace(res.UserID) == "" {
				return synthetic, fallbackRes
			}
			return applyResolvedIMIdentity(synthetic, channel, defaultTenant, res), res
		}
		if !res.Allowed {
			return baseCtx, res
		}
		return applyResolvedIMIdentity(synthetic, channel, defaultTenant, res), res
	}

	if msg == nil || strings.TrimSpace(msg.UserID) == "" {
		return synthetic, fallbackRes
	}
	userID := strings.TrimSpace(bridge.ResolveUserID(ctx, string(msg.Platform), msg.UserID))
	if userID == "" {
		return synthetic, fallbackRes
	}
	legacyRes := IdentityResolution{
		Allowed:   true,
		ZeroTrust: false,
		UserID:    userID,
		Tenant:    defaultTenant,
		TenantID:  channel.TenantID,
		Role:      types.TenantRoleViewer,
	}
	return applyResolvedIMIdentity(synthetic, channel, defaultTenant, legacyRes), legacyRes
}

func applyResolvedIMIdentity(
	synthetic context.Context,
	channel *IMChannel,
	defaultTenant *types.Tenant,
	res IdentityResolution,
) context.Context {
	resolvedTenantID := res.TenantID
	if resolvedTenantID == 0 && channel != nil {
		resolvedTenantID = channel.TenantID
	}
	resolvedTenant := res.Tenant
	if resolvedTenant == nil {
		resolvedTenant = defaultTenant
	}
	resolvedRole := res.Role
	if resolvedRole == "" {
		resolvedRole = types.TenantRoleViewer
	}
	out := context.WithValue(synthetic, types.TenantIDContextKey, resolvedTenantID)
	if resolvedTenant != nil {
		out = context.WithValue(out, types.TenantInfoContextKey, resolvedTenant)
	}
	out = context.WithValue(out, types.UserIDContextKey, res.UserID)
	out = context.WithValue(out, types.TenantRoleContextKey, resolvedRole)
	return types.WithCaller(out, types.Caller{
		TenantID: resolvedTenantID,
		UserID:   res.UserID,
		Role:     resolvedRole,
	})
}

// ResolveWithBridge 保留旧辅助函数签名供既有调用方/单测使用；内部委托给 EvaluateIMCaller。
func ResolveWithBridge(
	ctx context.Context,
	bridge IdentityBridge,
	channel *IMChannel,
	msg *IncomingMessage,
	baseCtx context.Context,
) context.Context {
	var defaultTenant *types.Tenant
	if baseCtx != nil {
		if t, ok := baseCtx.Value(types.TenantInfoContextKey).(*types.Tenant); ok {
			defaultTenant = t
		}
	}
	outCtx, _ := EvaluateIMCaller(ctx, bridge, channel, msg, baseCtx, defaultTenant)
	return outCtx
}
