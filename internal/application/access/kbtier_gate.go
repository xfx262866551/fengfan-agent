package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBTierGate is the per-KB enterprise tier decision point (design D1 修订三).
// EnterpriseGates implements it via CheckReadable; production wiring builds
// it from real lookups, tests stub it.
type KBTierGate interface {
	CheckReadableForKB(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error)
}

// CheckReadableForKB implements KBTierGate (EnterpriseGates 的方法转发)。
func (g EnterpriseGates) CheckReadableForKB(
	ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole,
) (bool, error) {
	ok, _, err := g.CheckReadable(ctx, kbID, kbTenantID, required)
	return ok, err
}
