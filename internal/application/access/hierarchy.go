package access

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// KBMeta is the tier metadata the enterprise gates need per KB. It is a
// narrow view of types.KnowledgeBase so callers can back it with the GORM
// model or a test stub. CreatorID drives the personal-tier owner rule
// (D1 修订三④：个人库仅创建者可读，fail-closed)。
type KBMeta struct {
	ID        string
	Hierarchy types.KBHierarchy
	DataLevel types.DataLevel
	CreatorID string
	// Name 展示名（引用溯源卡片用）；TenantID 库所属租户（溯源判定用）。
	Name     string
	TenantID uint64
}

// TenantIDValue returns the owning tenant (access 端口内使用的取值器)。
func (m KBMeta) TenantIDValue() uint64 { return m.TenantID }

// KBMetaLookup resolves tier metadata for one KB. Returning an error or
// a missing KB fails closed (treated as not readable / not visible).
type KBMetaLookup interface {
	GetKBTierMeta(ctx context.Context, kbID string) (KBMeta, bool, error)
}

// EnterpriseAgreementGate answers whether the DeepSeek enterprise agreement
// is signed. The config implementation flips it in one place; tests stub it.
// PRD 7.2-17: until signed, sensitive-tier KBs are unreachable for everyone
// including admins (fail-safe default).
type EnterpriseAgreementGate interface {
	EnterpriseAgreementSigned() bool
}

// StaticAgreementGate is a fixed-answer gate for config wiring and tests.
type StaticAgreementGate struct{ Signed bool }

// EnterpriseAgreementSigned implements EnterpriseAgreementGate.
func (g StaticAgreementGate) EnterpriseAgreementSigned() bool { return g.Signed }

// EnterpriseGates bundles the lookups the tier decisions need. The share /
// permission decision is injected as ShareReadable so the service layer wires
// it to the canonical entry (ResolveKB) and tests can stub it: this type owns
// only the tier rules. All lookups are request-scoped — create a fresh
// EnterpriseGates per operation, do not share between goroutines.
type EnterpriseGates struct {
	Meta KBMetaLookup
	// ShareReadable reports whether the caller may read this KB through the
	// organization/share path (tenant role caps already applied by the
	// implementation the service layer chooses).
	ShareReadable func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error)
	Agreement     EnterpriseAgreementGate
	// UserGrantReadable 阶段 1d（任务64/A58③）：个人库层级规则的豁免通道——
	// 库主通过借调/分享/再分配授权（kb_access_grants）把个人库授给同事后，
	// 被授权人读内容不再被「个人库仅创建者可读」拦住。nil = 未接线（保持旧规则）。
	UserGrantReadable func(ctx context.Context, userID, kbID string) (bool, error)
}

// readableByTier applies the tier rules for one KB after the existing
// organization share check already passed:
//   - sensitive KB blocked entirely while the agreement is unsigned (A5);
//   - personal KBs readable only via the share path itself (owner tenant),
//     so cross-tenant personal KBs are rejected here (7.2-13).
func readableByTier(g EnterpriseGates, ctx context.Context, meta KBMeta, kbTenantID uint64) (bool, string) {
	if meta.DataLevel == types.DataLevelSensitive && !g.Agreement.EnterpriseAgreementSigned() {
		return false, "sensitive KB blocked until enterprise agreement signed"
	}
	if meta.Hierarchy == types.KBHierarchyPersonal {
		// D1 修订三④：个人库仅创建者可读——同租户 Admin 捷径对个人库不生效，
		// 管理员也不例外（隐私 fail-closed）。
		caller := types.CallerFromContext(ctx)
		if caller.UserID != "" && meta.CreatorID != "" && caller.UserID == meta.CreatorID {
			return true, ""
		}
		// 任务157/A83：离职员工个人库选择「归档只读」后 CreatorID 清空并移入公司根租户，
		// 仅允许所属租户管理员只读查阅。
		if meta.CreatorID == "" && caller.TenantID == kbTenantID &&
			(caller.Role == types.TenantRoleOwner || caller.Role == types.TenantRoleAdmin) {
			return true, ""
		}
		// 阶段 1d（任务64/A58③）：库主主动分享（kb_access_grants）后，
		// 被授权人也能读；转授禁令在授权入口拦截，这里只认生效授权。
		if g.UserGrantReadable != nil && caller.UserID != "" {
			granted, err := g.UserGrantReadable(ctx, caller.UserID, meta.ID)
			if err != nil {
				return false, "personal kb grant lookup failed"
			}
			if granted {
				return true, ""
			}
		}
		return false, "personal KB is readable only by its creator"
	}
	return true, ""
}

// CheckReadable is the content-path decision (retrieval and document reads):
// organization share permission first (existing mechanism), then tier gates.
// Denial reasons are returned for audit logs; the caller must not surface
// them to end users (keep the not-found anti-enumeration contract of
// AuthorizeKBAccess).
func (g EnterpriseGates) CheckReadable(
	ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole,
) (bool, string, error) {
	meta, ok, err := g.Meta.GetKBTierMeta(ctx, kbID)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "kb tier metadata missing", nil
	}
	granted, shareErr := g.ShareReadable(ctx, kbID, kbTenantID, required)
	if shareErr != nil {
		return false, "", shareErr
	}
	if !granted {
		return false, "organization share missing", nil
	}
	ok, tierReason := readableByTier(g, ctx, meta, kbTenantID)
	return ok, tierReason, nil
}

// FilterVisibleKBs implements the directory layer of "visible, not
// readable" (PRD 7.2-14): entries whose tier gates pass are returned with
// full metadata; blocked entries are returned as visibility stubs (id,
// name-level info supplied by the caller from the shared directory source)
// so users can see the KB exists and request access. Content retrieval
// never consults this list — CheckReadable stays the only content gate.
func FilterVisibleKBs(
	g EnterpriseGates, ctx context.Context, metas []KBMeta, kbTenantIDs map[string]uint64,
) (readable []KBMeta, blocked []KBMeta, err error) {
	readable = make([]KBMeta, 0, len(metas))
	blocked = make([]KBMeta, 0, len(metas))
	for _, meta := range metas {
		tenantID, ok := kbTenantIDs[meta.ID]
		if !ok {
			blocked = append(blocked, meta)
			continue
		}
		allowed, _, checkErr := g.CheckReadable(ctx, meta.ID, tenantID, types.OrgRoleViewer)
		if checkErr != nil {
			return nil, nil, checkErr
		}
		if allowed {
			readable = append(readable, meta)
		} else {
			blocked = append(blocked, meta)
		}
	}
	return readable, blocked, nil
}
