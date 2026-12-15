package service

import (
	"context"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// A14: only the configured root and its active departments belong to the company.
// Neither users.tenant_id nor the absence of a membership establishes employment.
type kbCompany struct {
	root    uint64
	tenants interfaces.TenantRepository
	members interfaces.TenantMemberService
}

func loadKBCompany(ctx context.Context, tenants interfaces.TenantRepository,
	members interfaces.TenantMemberService,
) (kbCompany, error) {
	if tenants != nil && members != nil {
		root, err := tenants.GetCompanyRootTenant(ctx)
		if err != nil {
			return kbCompany{}, err
		}
		if root != nil && root.ID != 0 && root.ParentID == nil && root.Status == types.DepartmentStatusActive {
			return kbCompany{root.ID, tenants, members}, nil
		}
	}
	return kbCompany{}, werrors.NewForbiddenError("无法确认知识库所属公司")
}

func (c kbCompany) contains(ctx context.Context, tenantID uint64) bool {
	if tenantID == 0 {
		return false
	}
	if tenantID == c.root {
		return true
	}
	t, err := c.tenants.GetTenantByID(ctx, tenantID)
	return err == nil && t != nil && t.ParentID != nil && *t.ParentID == c.root &&
		t.Status == types.DepartmentStatusActive
}

// Prefer an active department for delivery and department loans. An employee
// with only root membership can still receive a personal grant.
func (c kbCompany) recipient(ctx context.Context, userID string) (uint64, error) {
	memberships, err := c.members.ListByUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	var fallback uint64
	for _, m := range memberships {
		if m == nil || m.Status != types.TenantMemberStatusActive || userID == "" {
			continue
		}
		if m.TenantID == c.root {
			fallback = c.root
			continue
		}
		if c.contains(ctx, m.TenantID) {
			return m.TenantID, nil
		}
	}
	if fallback != 0 {
		return fallback, nil
	}
	return 0, werrors.NewForbiddenError("目标用户不是本公司员工")
}

func (c kbCompany) requireCaller(ctx context.Context, caller types.Caller) error {
	if caller.UserID != "" && c.contains(ctx, caller.TenantID) {
		m, err := c.members.GetMembership(ctx, caller.UserID, caller.TenantID)
		if err != nil {
			return err
		}
		if m != nil && m.Status == types.TenantMemberStatusActive {
			return nil
		}
	}
	return werrors.NewForbiddenError("仅本公司有效成员可以操作知识库授权")
}

func (s *kbBorrowService) grantCompany(ctx context.Context, caller types.Caller) (kbCompany, error) {
	c, err := loadKBCompany(ctx, s.tenantRepo, s.memberSvc)
	if err != nil {
		return c, err
	}
	return c, c.requireCaller(ctx, caller)
}

// An organization can span tenants. Check the entire audience before writing,
// then check both endpoints on reads in case membership changes later.
func (s *kbShareService) requireCompanyShare(ctx context.Context, orgID, userID string, tenantID, sourceID uint64) error {
	g := s.companyGate
	if g == nil || !g.orgEnabled(ctx) {
		return nil
	}
	company, err := loadKBCompany(ctx, g.tenantRepo, g.memberSvc)
	if err != nil {
		return err
	}
	if err := company.requireCaller(ctx, types.Caller{TenantID: tenantID, UserID: userID}); err != nil {
		return err
	}
	members, err := s.orgRepo.ListTenantMembers(ctx, orgID)
	if err != nil {
		return err
	}
	if !company.contains(ctx, sourceID) || len(members) == 0 {
		return ErrSharePermissionDenied
	}
	for _, m := range members {
		if m == nil || !company.contains(ctx, m.TenantID) {
			return ErrSharePermissionDenied
		}
	}
	return nil
}

func (s *kbShareService) companyShares(ctx context.Context, tenantID uint64,
	shares []*types.KnowledgeBaseShare,
) []*types.KnowledgeBaseShare {
	g := s.companyGate
	if g == nil || len(shares) == 0 || !g.orgEnabled(ctx) {
		return shares
	}
	company, err := loadKBCompany(ctx, g.tenantRepo, g.memberSvc)
	if err != nil || !company.contains(ctx, tenantID) {
		return nil
	}
	visible := make([]*types.KnowledgeBaseShare, 0, len(shares))
	for _, share := range shares {
		if share != nil && company.contains(ctx, share.SourceTenantID) {
			visible = append(visible, share)
		}
	}
	return visible
}
