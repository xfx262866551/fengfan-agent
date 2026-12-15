// Package access resolves resource permissions independently of HTTP routing.
// Tenant roles, API-key capabilities, and resource ownership guards remain
// separate checks; a KB grant does not replace them.
package access

import (
	"context"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
)

// Resource access errors retain distinct adapter response mappings.
var (
	ErrUnauthorized       = errors.New("kb_access: unauthorized")
	ErrNotFound           = errors.New("kb_access: not found")
	ErrForbidden          = errors.New("kb_access: forbidden")
	ErrInvalidAgentSource = errors.New("kb_access: invalid agent source")
)

// KBRequest keeps the authenticated caller separate from the resource tenant.
// AgentSourceTenantID is parsed only when the explicit-agent fallback is used.
type KBRequest struct {
	Caller              types.Caller
	AgentID             string
	AgentSourceTenantID string
	// TierLookup 阶段 1d（design D3）：同租户 Admin 捷径对个人库不生效——
	// 只有创建者本人直接授权，其他人（含部门管理者）落入共享/agent 判定
	// （个人库无共享 → 拒绝）。nil = 调用方无层级来源，保持旧行为。
	TierLookup KBMetaLookup
	// OrgReadable 阶段 1d（任务63/64/68）：组织读取门——跨租户时把
	// 冻结/借调/分享/再分配/公司库可见性统一交给分层门判定。
	// nil = 未接线（旧行为：仅组织共享路径）。
	OrgReadable func(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

// KBOrgReadLookup 由知识库服务实现，供 ResolveKB 的跨租户路径使用。
type KBOrgReadLookup interface {
	CheckOrgReadable(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

// KBAccess binds a resolved resource permission to its original caller.
type KBAccess struct {
	KnowledgeBase     *types.KnowledgeBase
	Caller            types.Caller
	EffectiveTenantID uint64
	Permission        types.OrgMemberRole
	// A read resolution must not mint a write grant even for the KB owner.
	operationPermission types.OrgMemberRole
}

// Context scopes resource operations without changing the authenticated caller.
func (a *KBAccess) Context(ctx context.Context) context.Context {
	if a == nil || a.KnowledgeBase == nil {
		return ctx
	}
	scoped := a.WithGrant(ctx)
	if types.CallerFromContext(scoped) != a.Caller.Normalize() {
		return ctx
	}
	return types.WithExecutionTenant(scoped, a.EffectiveTenantID)
}

// WithGrant carries this authorization without changing execution scope.
func (a *KBAccess) WithGrant(ctx context.Context) context.Context {
	if a == nil || a.KnowledgeBase == nil {
		return ctx
	}
	caller := a.Caller.Normalize()
	if existing, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok && existing != caller {
		return ctx // A grant cannot replace an already authenticated caller.
	}
	grants, _ := ctx.Value(types.KBGrantsContextKey).([]kbGrant)
	permission := a.Permission
	if a.operationPermission.IsValid() && permission.HasPermission(a.operationPermission) {
		permission = a.operationPermission
	}
	grants = append(
		append([]kbGrant(nil), grants...),
		kbGrant{caller: caller, kbID: a.KnowledgeBase.ID, tenantID: a.EffectiveTenantID, permission: permission},
	)
	return context.WithValue(types.WithCaller(ctx, caller), types.KBGrantsContextKey, grants)
}

// KBShareLookup resolves organization sharing with the caller role cap.
type KBShareLookup interface {
	CheckTenantKBPermission(context.Context, string, uint64, types.TenantRole) (types.OrgMemberRole, bool, error)
}

// SharedAgentLookup verifies access to a particular shared agent.
type SharedAgentLookup interface {
	GetSharedAgentForTenant(context.Context, uint64, types.TenantRole, string, ...uint64) (*types.CustomAgent, error)
}

// AgentShareLookup also supports read access through any reachable agent.
type AgentShareLookup interface {
	SharedAgentLookup
	TenantCanAccessKBViaSomeSharedAgent(context.Context, uint64, types.TenantRole, *types.KnowledgeBase) (bool, error)
}

// ResolveKB authorizes a server-loaded KB (or a document's persisted KB/tenant
// reference). Its tenant is authoritative; resolving the owner from a share
// record again would add a lookup and a second source of truth. It never treats
// an effective resource tenant as the caller.
// Share lookup errors do not grant access; an independent agent grant may still
// allow reading. An explicit agent selector never falls back to another agent.
func ResolveKB(ctx context.Context, request KBRequest, kb *types.KnowledgeBase, required types.OrgMemberRole,
	shares KBShareLookup, agents AgentShareLookup,
) (*KBAccess, error) {
	if request.Caller.TenantID == 0 {
		return nil, ErrUnauthorized
	}
	if kb == nil || kb.ID == "" {
		return nil, ErrNotFound
	}
	if err := types.AuthorizeTenantAPIKeyKnowledgeBases(ctx, kb.ID); err != nil {
		return nil, err
	}
	request.Caller = request.Caller.Normalize()
	if caller, ok := ctx.Value(types.CallerContextKey).(types.Caller); ok && caller != request.Caller {
		return nil, ErrForbidden
	}
	denyWrite := func() {
		if required.HasPermission(types.OrgRoleEditor) {
			if auditor, ok := request.TierLookup.(interface {
				RecordKBWriteDenied(context.Context, string, uint64)
			}); ok {
				auditor.RecordKBWriteDenied(ctx, kb.ID, kb.TenantID)
			}
		}
	}
	grant := func(permission types.OrgMemberRole) (*KBAccess, error) {
		return &KBAccess{
			KnowledgeBase: kb, Caller: request.Caller,
			EffectiveTenantID: kb.TenantID, Permission: permission, operationPermission: required,
		}, nil
	}
	// The organization lookup can veto tier privacy before same-tenant,
	// sharing or agent shortcuts. A plain false still permits legacy sharing.
	orgReadable := false
	if request.OrgReadable != nil {
		var err error
		orgReadable, err = request.OrgReadable(ctx, kb.ID, kb.TenantID)
		if err != nil {
			denyWrite()
			return nil, err
		}
	}
	if kb.TenantID == request.Caller.TenantID {
		// 阶段 1d（design D3）：个人库不走同租户 Admin 捷径——S3 的漏洞会把
		// 部门内其他人的个人库直接授成 Admin。层级未知（TierLookup 未接线）
		// 时保持旧行为；查询出错时同样保持旧行为（fail-open，内容路径另有
		// readableByTier 的 fail-closed 个人库规则兜底）。
		if request.TierLookup != nil {
			meta, ok, metaErr := request.TierLookup.GetKBTierMeta(ctx, kb.ID)
			if metaErr == nil && ok && meta.Hierarchy == types.KBHierarchyPersonal &&
				meta.CreatorID != request.Caller.UserID {
				// 个人库非创建者：不授 Admin，落入共享/agent 判定。
			} else {
				return grant(types.OrgRoleAdmin)
			}
		} else {
			return grant(types.OrgRoleAdmin)
		}
	}
	if shares != nil {
		permissions := NewKBSharePermissions(ctx, shares, request.Caller.TenantID, request.Caller.Role)
		permission, shared, err := permissions.Permission(kb.ID)
		if err == nil && shared && permission.HasPermission(required) {
			return grant(permission)
		}
	}
	// 阶段 1d（任务63/64/68）：组织读取门——借调/分享/再分配授权、
	// 停用部门的公司管理者例外、公司库全公司可见。只授只读权限
	// （写仍由 CheckWritableForKBTier 按层级收紧，写 ⊆ 读）。
	if orgReadable && required == types.OrgRoleViewer {
		return grant(types.OrgRoleViewer)
	}
	if required != types.OrgRoleViewer || agents == nil {
		denyWrite()
		return nil, ErrForbidden
	}
	if request.AgentID != "" {
		source, err := types.ParseAgentSourceTenantID(request.AgentSourceTenantID)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrInvalidAgentSource, err)
		}
		agent, err := agents.GetSharedAgentForTenant(
			ctx,
			request.Caller.TenantID,
			request.Caller.Role,
			request.AgentID,
			source,
		)
		if err == nil && types.SharedAgentIncludesKB(agent, kb) {
			return grant(types.OrgRoleViewer)
		}
	} else {
		allowed,
			err := agents.TenantCanAccessKBViaSomeSharedAgent(ctx,
			request.Caller.TenantID,
			request.Caller.Role,
			kb)
		if err == nil && allowed {
			return grant(types.OrgRoleViewer)
		}
	}
	return nil, ErrForbidden
}
