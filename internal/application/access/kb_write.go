package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBWriteTierChecker applies the A32 tier write rule (personal=creator,
// department=department admin, enterprise=main-tenant admin) on top of the
// read gate. It is injected into a request context by the KB access guard so
// RequireKBWrite can enforce the same rule for service-layer writes.
//
// Trusted workers granted through WithKBTaskWrite are exempt: they continue an
// operation that was already admitted, and datasource sync / extraction must
// not be re-gated by the calling user's tier role.
type KBWriteTierChecker interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
}

type kbWriteTierCheckerContextKey struct{}

// WithKBWriteTierChecker attaches the write-tier checker to one request.
func WithKBWriteTierChecker(ctx context.Context, checker KBWriteTierChecker) context.Context {
	if checker == nil {
		return ctx
	}
	return context.WithValue(ctx, kbWriteTierCheckerContextKey{}, checker)
}

func kbWriteTierCheckerFromContext(ctx context.Context) KBWriteTierChecker {
	checker, _ := ctx.Value(kbWriteTierCheckerContextKey{}).(KBWriteTierChecker)
	return checker
}

// hasTaskKBGrant reports whether ctx already carries a trusted-worker grant
// for this exact KB. Such a grant is not a human write request and bypasses
// the tier gate.
func hasTaskKBGrant(ctx context.Context, kbID string, tenantID uint64) bool {
	grants, _ := ctx.Value(types.KBGrantsContextKey).([]kbGrant)
	for _, grant := range grants {
		if grant.task && grant.kbID == kbID && grant.tenantID == tenantID {
			return true
		}
	}
	return false
}

// RequireKBWrite consumes an explicit operation grant. Tenant ownership and
// role checks belong to the entry point that resolved the grant; an execution
// tenant alone, or a shared-agent/read grant, never authorizes a mutation.
func RequireKBWrite(ctx context.Context, kb *types.KnowledgeBase) error {
	if kb == nil || kb.ID == "" || kb.TenantID == 0 {
		return ErrNotFound
	}
	if scope, ok := types.TenantAPIKeyScopeFromContext(ctx); ok && !scope.FullAccess &&
		!scope.HasCapability(types.APIKeyCapabilityIngest) {
		return ErrForbidden
	}
	if !HasKBGrant(ctx, kb.ID, kb.TenantID, types.OrgRoleEditor) {
		return ErrForbidden
	}
	if !hasTaskKBGrant(ctx, kb.ID, kb.TenantID) {
		if checker := kbWriteTierCheckerFromContext(ctx); checker != nil {
			allowed, err := checker.CheckWritableForKB(ctx, kb.ID, kb.TenantID)
			if err != nil || !allowed {
				return ErrForbidden
			}
		}
	}
	return nil
}

// WithKBTaskWrite is for trusted workers continuing an admitted operation.
// The worker supplies a server-loaded KB and verifies its child-resource
// bindings before any side effects. It grants only this KB, preserves the
// original caller (including an absent caller), and never creates an Admin.
// This is a task execution grant, not a way to authorize an incoming request.
func WithKBTaskWrite(ctx context.Context, kb *types.KnowledgeBase, expectedTenant uint64) (context.Context, error) {
	if kb == nil || kb.ID == "" || expectedTenant == 0 || kb.TenantID != expectedTenant {
		return ctx, ErrForbidden
	}
	ctx = types.WithExecutionTenant(ctx, expectedTenant)
	grant := kbGrant{
		caller:     types.CallerFromContext(ctx),
		kbID:       kb.ID,
		tenantID:   expectedTenant,
		permission: types.OrgRoleEditor,
		task:       true,
	}
	// A worker gets exactly one scope, without inheriting another task's KBs.
	return context.WithValue(ctx, types.KBGrantsContextKey, []kbGrant{grant}), nil
}
