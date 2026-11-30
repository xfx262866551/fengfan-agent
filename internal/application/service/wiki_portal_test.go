package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// 任务179/A90：Wiki 只读知识门户的三档门控与四条红线。
//
// 本组锁死 reviewer 会逐条复验的硬边界：
//  1. 个人知识库发布门户必须 403；
//  2. 跨部门管理员代发必须 403；
//  3. 部门停用后已发布门户立即不可访问（与门户自身 status 无关）；
//  4. scoped_token 正负对照（错误/过期/撤销一律拒绝），且库里只存哈希。

// portalKBStub 提供门户服务需要的知识库读取与层级写门。
type portalKBStub struct {
	kbs      map[string]*types.KnowledgeBase
	writable map[string]bool
}

func (s *portalKBStub) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb, ok := s.kbs[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}

func (s *portalKBStub) CheckWritableForKB(
	_ context.Context, kbID string, _ uint64,
) (bool, error) {
	return s.writable[kbID], nil
}

func (s *portalKBStub) GetKnowledgeBaseByIDForCaller(
	_ context.Context, id string,
) (*types.KnowledgeBase, error) {
	if kb, ok := s.kbs[id]; ok {
		return kb, nil
	}
	return nil, nil
}

// portalTenantStub 提供根租户与单租户（含 status）读取。
type portalTenantStub struct {
	root *types.Tenant
	byID map[uint64]*types.Tenant
}

func (s *portalTenantStub) GetCompanyRootTenant(context.Context) (*types.Tenant, error) {
	return s.root, nil
}

func (s *portalTenantStub) GetTenantByID(_ context.Context, id uint64) (*types.Tenant, error) {
	if t, ok := s.byID[id]; ok {
		return t, nil
	}
	return nil, nil
}

// portalPageStub 提供门户目录/正文/检索所需的 wiki 读取面。
type portalPageStub struct {
	pages map[string][]*types.WikiPage
}

func (s *portalPageStub) GetBySlug(
	_ context.Context, kbID, slug string,
) (*types.WikiPage, error) {
	for _, page := range s.pages[kbID] {
		if page.Slug == slug {
			return page, nil
		}
	}
	return nil, nil
}

func (s *portalPageStub) List(
	_ context.Context, req *types.WikiPageListRequest,
) ([]*types.WikiPage, int64, error) {
	rows := s.pages[req.KnowledgeBaseID]
	return rows, int64(len(rows)), nil
}

func (s *portalPageStub) ListAllSlugs(_ context.Context, kbID string) ([]string, error) {
	out := make([]string, 0, len(s.pages[kbID]))
	for _, page := range s.pages[kbID] {
		out = append(out, page.Slug)
	}
	return out, nil
}

// portalHarness 是一套「公司 1 - 研发11 - 市场12」组织 + 三库。
func portalHarness(t *testing.T) (*WikiPortalService, *gorm.DB, *portalKBStub, *portalTenantStub, *portalPageStub) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: gormlogger.Discard})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.WikiPortal{}))

	rootID := uint64(1)
	kbStub := &portalKBStub{
		kbs: map[string]*types.KnowledgeBase{
			"kb-company": {ID: "kb-company", TenantID: 1, Name: "公司库", Hierarchy: types.KBHierarchyEnterprise},
			"kb-dept11":  {ID: "kb-dept11", TenantID: 11, Name: "研发部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-dept12":  {ID: "kb-dept12", TenantID: 12, Name: "市场部库", Hierarchy: types.KBHierarchyDepartment},
			"kb-mine":    {ID: "kb-mine", TenantID: 11, Name: "我的库", CreatorID: "user-me", Hierarchy: types.KBHierarchyPersonal},
		},
		writable: map[string]bool{
			"kb-company": true, "kb-dept11": true, "kb-dept12": false, "kb-mine": true,
		},
	}
	tenantStub := &portalTenantStub{
		root: &types.Tenant{ID: 1, Name: "风帆科技"},
		byID: map[uint64]*types.Tenant{
			1:  {ID: 1, Name: "风帆科技", Status: "active"},
			11: {ID: 11, Name: "研发部", Status: "active", ParentID: &rootID},
			12: {ID: 12, Name: "市场部", Status: "active", ParentID: &rootID},
		},
	}
	pageStub := &portalPageStub{pages: map[string][]*types.WikiPage{
		"kb-dept11": {
			{Slug: "index", Title: "研发部知识索引", PageType: "index", Summary: "研发部制度总览", Content: "研发部制度总览正文"},
			{Slug: "entity/leave", Title: "年假制度", PageType: "entity", Summary: "年假 15 天", Content: "年假为 15 天", ParentSlug: "index", InLinks: types.StringArray{"index"}},
			{Slug: "concept/travel", Title: "出差报销", PageType: "concept", Summary: "差旅报销标准", Content: "高铁二等座，住宿 500 元上限", ParentSlug: "index"},
		},
	}}
	svc := &WikiPortalService{
		repo:    repository.NewWikiPortalRepository(db),
		pages:   pageStub,
		kbRead:  kbStub,
		tenants: tenantStub,
		scope:   kbStub,
	}
	return svc, db, kbStub, tenantStub, pageStub
}

func portalCallerCtx(tenantID uint64, userID string, role types.TenantRole) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: tenantID, UserID: userID, Role: role,
	})
}

// A90 红线①：个人知识库严禁发布门户。
func TestPortalPersonalKnowledgeBaseIsRejected(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	// 即便调用者是本人（写门放行），个人库也不得发布。
	owner := portalCallerCtx(11, "user-me", types.TenantRoleContributor)
	_, err := svc.PublishPortal(owner, types.PortalPublishInput{
		KBID: "kb-mine", Title: "我的私人知识",
	})
	require.Error(t, err, "personal KB must never be publishable as a portal")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)

	// 正对照：同样调用者发布的部门库允许（写门放行 + 非个人库）。
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户"})
	require.NoError(t, err)
	assert.True(t, portal.HasScopedToken() == false, "no token issued until explicitly rotated")
	assert.Equal(t, types.PortalAccessDepartment, portal.AccessMode, "default mode must be department_auth")
}

// A90 红线②：跨部门管理员发布他部门库必须 403。
func TestPortalCrossDepartmentPublishIsRejected(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	deptAdmin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	_, err := svc.PublishPortal(deptAdmin, types.PortalPublishInput{KBID: "kb-dept12", Title: "市场部门户"})
	require.Error(t, err, "a department admin must not publish another department's KB")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)
}

// A90 未装配写门时 fail-closed。
func TestPortalPublishFailsClosedWithoutWriteGate(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	svc.scope = nil
	_, err := svc.PublishPortal(portalCallerCtx(11, "admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "x"})
	require.Error(t, err, "missing write gate must fail closed")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)
}

// A90 红线③：部门停用后已发布门户立即冻结不可访问。
func TestPortalFrozenWhenDepartmentDisabled(t *testing.T) {
	svc, _, _, tenants, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户"})
	require.NoError(t, err)

	// 停用前：本部门成员可访问。
	viewer := portalCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	resolved, err := svc.ResolvePortalAccess(viewer, portal.Slug, "")
	require.NoError(t, err, "an active department member must be able to read the portal")
	assert.Equal(t, "kb-dept11", resolved.Portal.KBID)

	// 停用部门：同一请求立即 403，且错误必须能区分「被冻结」。
	tenants.byID[11].Status = "disabled"
	_, err = svc.ResolvePortalAccess(viewer, portal.Slug, "")
	require.Error(t, err, "a disabled department must freeze its published portal immediately")
	assert.True(t, errors.Is(err, types.ErrPortalFrozen), "got %v", err)

	// 恢复启用后重新可访问（冻结不是单向删除）。
	tenants.byID[11].Status = "active"
	_, err = svc.ResolvePortalAccess(viewer, portal.Slug, "")
	assert.NoError(t, err, "re-enabling the department must restore access")
}

// A90 档位一：department_auth 只允许本部门成员。
func TestPortalDepartmentAuthScope(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户",
			AccessMode: types.PortalAccessDepartment})
	require.NoError(t, err)

	_, err = svc.ResolvePortalAccess(portalCallerCtx(11, "user-lisi", types.TenantRoleViewer), portal.Slug, "")
	assert.NoError(t, err, "same-department member must pass")

	_, err = svc.ResolvePortalAccess(portalCallerCtx(12, "user-market", types.TenantRoleViewer), portal.Slug, "")
	require.Error(t, err, "another department must be rejected")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)

	// 未登录（无 caller）也必须拒。
	_, err = svc.ResolvePortalAccess(context.Background(), portal.Slug, "")
	require.Error(t, err, "an anonymous request must not read a department portal")
}

// A90 档位二：company_auth 允许本公司成员（含子部门），拒绝外公司。
func TestPortalCompanyAuthScope(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(1, "user-root-owner", types.TenantRoleOwner),
		types.PortalPublishInput{KBID: "kb-company", Title: "公司制度门户",
			AccessMode: types.PortalAccessCompany})
	require.NoError(t, err)

	_, err = svc.ResolvePortalAccess(portalCallerCtx(1, "user-root", types.TenantRoleViewer), portal.Slug, "")
	assert.NoError(t, err, "root tenant member must pass")

	// 部门 11 的 parent 指向根租户 1 → 属于本公司。
	_, err = svc.ResolvePortalAccess(portalCallerCtx(11, "user-lisi", types.TenantRoleViewer), portal.Slug, "")
	assert.NoError(t, err, "a child department belongs to the company")

	// 外公司租户（无 parent 或 parent 不为根）必须拒。
	_, err = svc.ResolvePortalAccess(portalCallerCtx(99, "user-outside", types.TenantRoleViewer), portal.Slug, "")
	require.Error(t, err, "a foreign tenant must not read a company portal")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)
}

// A90 档位三：scoped_token 正负对照（含过期与撤销）。
func TestPortalScopedTokenPositiveAndNegative(t *testing.T) {
	svc, db, _, _, _ := portalHarness(t)
	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	portal, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户"})
	require.NoError(t, err)

	issue, err := svc.RotateToken(admin, "kb-dept11", nil)
	require.NoError(t, err)
	require.NotEmpty(t, issue.Token, "the plaintext token is returned exactly once")

	// 关键断言：库里只有哈希，明文绝不落库。
	var stored types.WikiPortal
	require.NoError(t, db.Where("kb_id = ?", "kb-dept11").First(&stored).Error)
	assert.NotEqual(t, issue.Token, stored.TokenHash, "plaintext token must never be persisted")
	assert.Len(t, stored.TokenHash, 64, "SHA-256 hex digest is 64 chars")
	assert.Equal(t, types.PortalAccessScopedToken, stored.AccessMode, "issuing a token switches the mode")

	// 正：正确令牌可访问（即便调用者不在本部门——这正是令牌的意义）。
	outsider := portalCallerCtx(99, "user-outside", types.TenantRoleViewer)
	resolved, err := svc.ResolvePortalAccess(outsider, portal.Slug, issue.Token)
	require.NoError(t, err, "a valid token must grant access regardless of tenant membership")
	assert.True(t, resolved.ViaToken)

	// 负①：错误令牌。
	_, err = svc.ResolvePortalAccess(outsider, portal.Slug, "deadbeef")
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrPortalTokenInvalid), "got %v", err)

	// 负②：不带令牌。
	_, err = svc.ResolvePortalAccess(outsider, portal.Slug, "")
	require.Error(t, err)
	assert.True(t, errors.Is(err, types.ErrPortalTokenInvalid), "got %v", err)

	// 负③：令牌已过期。
	past := time.Now().Add(-time.Hour)
	issue2, err := svc.RotateToken(admin, "kb-dept11", &past)
	require.NoError(t, err)
	_, err = svc.ResolvePortalAccess(outsider, portal.Slug, issue2.Token)
	require.Error(t, err, "an expired token must be rejected")
	assert.True(t, errors.Is(err, types.ErrPortalTokenInvalid), "got %v", err)

	// 负④：撤销后旧令牌失效，档位降回部门档。
	fresh, err := svc.RotateToken(admin, "kb-dept11", nil)
	require.NoError(t, err)
	revoked, err := svc.RevokeToken(admin, "kb-dept11")
	require.NoError(t, err)
	assert.False(t, revoked.HasScopedToken(), "revoking must clear the hash")
	assert.Equal(t, types.PortalAccessDepartment, revoked.AccessMode, "mode falls back to department")

	_, err = svc.ResolvePortalAccess(outsider, portal.Slug, fresh.Token)
	require.Error(t, err, "a revoked token must stop working")
}

// A90：已下线门户一律拒绝（与档位无关）。
func TestPortalRevokedPortalIsInaccessible(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	portal, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户"})
	require.NoError(t, err)

	_, err = svc.RevokePortal(admin, "kb-dept11")
	require.NoError(t, err)

	_, err = svc.ResolvePortalAccess(portalCallerCtx(11, "user-lisi", types.TenantRoleViewer), portal.Slug, "")
	require.Error(t, err, "a revoked portal must be inaccessible even for its own department")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)
}

// A90：目录树按父子关系装配，正文与检索可用（门户功能面）。
func TestPortalCatalogPageAndSearch(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	portal, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部制度门户"})
	require.NoError(t, err)

	viewer := portalCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	resolved, err := svc.ResolvePortalAccess(viewer, portal.Slug, "")
	require.NoError(t, err)

	catalog, err := svc.PortalCatalog(context.Background(), resolved)
	require.NoError(t, err)
	require.Len(t, catalog, 1, "only the index page is a root node")
	assert.Equal(t, "index", catalog[0].Slug)
	assert.Len(t, catalog[0].Children, 2, "both child pages must hang under the index")

	page, err := svc.PortalPage(context.Background(), resolved, "entity/leave")
	require.NoError(t, err)
	assert.Equal(t, "年假制度", page.Title)
	assert.Contains(t, page.Content, "15 天")
	require.Len(t, page.Backlinks, 1, "in_links must be resolved to backlinks")
	assert.Equal(t, "研发部知识索引", page.Backlinks[0].Title)

	hits, err := svc.PortalSearch(context.Background(), resolved, "年假", 10)
	require.NoError(t, err)
	require.NotEmpty(t, hits, "in-portal search must find the page by content")
	assert.Equal(t, "entity/leave", hits[0].Slug)

	// 负对照：查不到的词返回空，不返回整库。
	empty, err := svc.PortalSearch(context.Background(), resolved, "不存在的关键词xyz", 10)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

// A90：重复发布同一知识库走更新，不产生第二行（kb_id 唯一）。
func TestPortalPublishIsIdempotentPerKB(t *testing.T) {
	svc, db, _, _, _ := portalHarness(t)
	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	first, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "初版"})
	require.NoError(t, err)

	second, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "改版"})
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "re-publishing must update the same row")
	assert.Equal(t, "改版", second.Title)

	var count int64
	require.NoError(t, db.Model(&types.WikiPortal{}).Count(&count).Error)
	assert.Equal(t, int64(1), count, "one portal per knowledge base")
}

// A90：审计必须覆盖发布/更新/下线/令牌四个动作。
func TestPortalAuditTrail(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	audit := &expiryAuditStub{}
	svc.audit = audit

	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	_, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "v1"})
	require.NoError(t, err)
	_, err = svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "v2"})
	require.NoError(t, err)
	_, err = svc.RotateToken(admin, "kb-dept11", nil)
	require.NoError(t, err)
	_, err = svc.RevokeToken(admin, "kb-dept11")
	require.NoError(t, err)
	_, err = svc.RevokePortal(admin, "kb-dept11")
	require.NoError(t, err)
	require.NoError(t, svc.UnpublishPortal(admin, "kb-dept11"))

	actions := make([]string, 0, len(audit.entries))
	for _, entry := range audit.entries {
		actions = append(actions, string(entry.Action))
	}
	for _, want := range []string{
		string(PortalAuditPublished), string(PortalAuditUpdated), string(PortalAuditTokenReset),
		string(PortalAuditTokenRevoked), string(PortalAuditRevoked), string(PortalAuditUnpublished),
	} {
		assert.Contains(t, actions, want, "audit must record %s", want)
	}
	// 审计里不得出现令牌哈希（否则等于把素材写进日志）。
	for _, entry := range audit.entries {
		assert.NotContains(t, string(entry.Details), "token_hash",
			"audit details must never include the token hash column")
	}
}
