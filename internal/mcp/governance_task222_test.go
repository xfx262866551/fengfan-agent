package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestGovernanceUnknownMinRoleFailsClosed(t *testing.T) {
	svc := &types.MCPService{
		ID:       "mcp-1",
		TenantID: 10,
		GovernanceConfig: &types.MCPGovernanceConfig{
			MinRole: "super_operator_typo",
		},
	}
	ctx := types.WithCaller(context.Background(), types.Caller{
		UserID:   "u-owner",
		TenantID: 10,
		Role:     types.TenantRoleOwner,
	})
	err := CheckCallerAuthorization(ctx, svc)
	if !errors.Is(err, ErrMCPGovernanceForbidden) {
		t.Fatalf("expected unknown non-empty min_role to fail closed with ErrMCPGovernanceForbidden, got %v", err)
	}

	svc.GovernanceConfig.MinRole = "admin"
	if err := CheckCallerAuthorization(ctx, svc); err != nil {
		t.Fatalf("expected owner to satisfy min_role=admin, got %v", err)
	}
}
