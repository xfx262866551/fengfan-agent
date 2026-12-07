package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
	// borrowable 声明「该库对任意调用者有有效读授权」，用于模拟借调场景。
	borrowable map[string]bool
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
	ctx context.Context, id string,
) (*types.KnowledgeBase, error) {
	// 真实实现的读门（CheckReadableForKB）按调用者判定。测试里按「同租户可读、
	// 跨部门不可读」模拟，否则 department_auth 的借调分支会把无授权的跨部门
	// 成员也放行（stub 无条件放行会掩盖真实语义）。
	kb, ok := s.kbs[id]
	if !ok {
		return nil, nil
	}
	if s.borrowable[id] {
		// 显式声明「该库对当前调用者有有效授权」，用于模拟借调场景。
		return kb, nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID != 0 && caller.TenantID == kb.TenantID {
		return kb, nil
	}
	return nil, types.ErrPortalForbidden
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
		// 默认无借调：跨部门成员读不到别部门库（与真实读门一致）。
		borrowable: map[string]bool{},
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

	// 未登录（无 caller）必须返回 401 ErrPortalUnauthorized。
	_, err = svc.ResolvePortalAccess(context.Background(), portal.Slug, "")
	require.Error(t, err, "an anonymous request must not read a department portal")
	assert.True(t, errors.Is(err, types.ErrPortalUnauthorized), "got %v", err)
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

	// 未登录（无 caller）访问 company_auth 必须返回 401 ErrPortalUnauthorized。
	_, err = svc.ResolvePortalAccess(context.Background(), portal.Slug, "")
	require.Error(t, err, "an anonymous request must not read a company portal")
	assert.True(t, errors.Is(err, types.ErrPortalUnauthorized), "got %v", err)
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

// A90 返工 P1-2：已发布门户不传 slug 连续更新，slug 必须保持不变。
//
// 原实现每次更新都重新生成随机 slug 并赋给 existing.Slug，但仓储 Update 不写
// slug 列 → 响应返回新 slug、DB 仍是旧值，前端拿新链接访问 404，审计也记了假
// slug。这条测试同时锁「返回值」与「DB 值」一致，并验证旧 slug 仍可访问。
func TestPortalUpdateKeepsSlugStable(t *testing.T) {
	svc, db, _, _, _ := portalHarness(t)
	admin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)

	created, err := svc.PublishPortal(admin, types.PortalPublishInput{KBID: "kb-dept11", Title: "初版"})
	require.NoError(t, err)
	originalSlug := created.Slug
	require.NotEmpty(t, originalSlug)

	// 连续两次只改标题/模式，不传 slug。
	updated1, err := svc.PublishPortal(admin, types.PortalPublishInput{
		KBID: "kb-dept11", Title: "第二版", AccessMode: types.PortalAccessCompany,
	})
	require.NoError(t, err)
	assert.Equal(t, originalSlug, updated1.Slug, "updating without a slug must keep the original one")

	updated2, err := svc.PublishPortal(admin, types.PortalPublishInput{
		KBID: "kb-dept11", Title: "第三版", AccessMode: types.PortalAccessDepartment,
	})
	require.NoError(t, err)
	assert.Equal(t, originalSlug, updated2.Slug)

	// DB 里的 slug 必须与返回值一致（这正是原 bug 的核心：内存改了 DB 没改）。
	var stored types.WikiPortal
	require.NoError(t, db.Where("kb_id = ?", "kb-dept11").First(&stored).Error)
	assert.Equal(t, originalSlug, stored.Slug, "persisted slug must match the one returned to the client")

	// 用原 slug 仍能正常解析（链接没断）。
	viewer := portalCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	resolved, err := svc.ResolvePortalAccess(viewer, originalSlug, "")
	require.NoError(t, err, "the original portal link must keep working after updates")
	assert.Equal(t, "kb-dept11", resolved.Portal.KBID)

	// 显式传入不同的 slug 必须被拒——不允许「改名」这种破坏已散发链接的操作。
	_, err = svc.PublishPortal(admin, types.PortalPublishInput{
		KBID: "kb-dept11", Slug: "another-slug", Title: "改名尝试",
	})
	require.Error(t, err, "changing the slug of a published portal must be rejected")
	assert.True(t, errors.Is(err, types.ErrPortalInvalid), "got %v", err)
}

// A90 返工 P1-3(a)：停用部门成员访问公司级 company_auth 门户必须 403。
//
// 原 belongsToCompany 只看 parent_id，不看 status——复核实测停用 tenant 11 后
// lisi@t11 访问公司级门户仍 200。
func TestPortalDisabledDepartmentMemberRejectedOnCompanyPortal(t *testing.T) {
	svc, _, _, tenants, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(1, "user-root-owner", types.TenantRoleOwner),
		types.PortalPublishInput{KBID: "kb-company", Title: "公司门户",
			AccessMode: types.PortalAccessCompany})
	require.NoError(t, err)

	// 停用前：部门成员属于本公司，可读。
	lisi := portalCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	_, err = svc.ResolvePortalAccess(lisi, portal.Slug, "")
	require.NoError(t, err)

	// 停用该部门：同一请求必须 403（他不再是「有效成员」）。
	tenants.byID[11].Status = "disabled"
	_, err = svc.ResolvePortalAccess(lisi, portal.Slug, "")
	require.Error(t, err, "a disabled department member must not read a company portal")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)

	// 根租户成员不受影响。
	_, err = svc.ResolvePortalAccess(portalCallerCtx(1, "user-root", types.TenantRoleViewer), portal.Slug, "")
	assert.NoError(t, err)
}

// A90 返工 P1-3(d)：租户缺失（已软删部门）时门户必须冻结，而不是 fail-open。
func TestPortalFrozenWhenTenantMissing(t *testing.T) {
	svc, _, _, tenants, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部门户"})
	require.NoError(t, err)

	// 模拟部门被软删：GetTenantByID 返回 nil。
	delete(tenants.byID, 11)
	_, err = svc.ResolvePortalAccess(portalCallerCtx(11, "user-lisi", types.TenantRoleViewer), portal.Slug, "")
	require.Error(t, err, "a missing tenant must freeze its portals (fail-closed)")
	assert.True(t, errors.Is(err, types.ErrPortalFrozen), "got %v", err)
}

// A90 返工 P1-A：根租户**普通员工**不得凭「同根租户」读各部门 department_auth 门户。
//
// 原实现只判 caller.TenantID == root.ID，没有校验角色，导致根租户的
// viewer/contributor 也能读遍所有部门门户。
func TestPortalDepartmentAuthRejectsRootViewer(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部门户",
			AccessMode: types.PortalAccessDepartment})
	require.NoError(t, err)

	// 根租户 viewer / contributor：必须 403。
	for _, role := range []types.TenantRole{types.TenantRoleViewer, types.TenantRoleContributor} {
		_, err = svc.ResolvePortalAccess(portalCallerCtx(1, "user-root-staff", role), portal.Slug, "")
		require.Error(t, err, "a root-tenant %s must not read a department portal", role)
		assert.True(t, errors.Is(err, types.ErrPortalForbidden), "role=%s got %v", role, err)
	}

	// 根租户 Owner / Admin：仍可审阅。
	for _, role := range []types.TenantRole{types.TenantRoleOwner, types.TenantRoleAdmin} {
		_, err = svc.ResolvePortalAccess(portalCallerCtx(1, "user-root-admin", role), portal.Slug, "")
		assert.NoError(t, err, "a root-tenant %s must still be able to review", role)
	}
}

// A90 返工 P1-B：门户访问不存在的页面必须 404（不是 500）。
//
// 仓储对不存在的页面返回 ErrWikiPageNotFound，原实现直接透传 → handler 落到
// 500。门户语义上这是 404，且不该把仓储错误细节透给公开访问者。
func TestPortalPageNotFoundMapsTo404(t *testing.T) {
	svc := &WikiPortalService{pages: &wikiPageNotFoundStub{}}
	portalCtx := &types.PortalContext{Portal: &types.WikiPortal{KBID: "kb-1"}}

	_, err := svc.PortalPage(context.Background(), portalCtx, "no-such-page")
	require.Error(t, err, "a missing page must not return a view")
	assert.True(t, errors.Is(err, types.ErrPortalNotFound),
		"repository.ErrWikiPageNotFound must map to types.ErrPortalNotFound (404), got %v", err)

	// handler 侧的映射也确认一下：ErrPortalNotFound → 404。
	assert.Equal(t, 404, portalHTTPStatusFor(err))
}

// wikiPageNotFoundStub 让 GetBySlug 返回仓储的 not-found 错误。
type wikiPageNotFoundStub struct{}

func (s *wikiPageNotFoundStub) GetBySlug(
	_ context.Context, _, _ string,
) (*types.WikiPage, error) {
	return nil, repository.ErrWikiPageNotFound
}

func (s *wikiPageNotFoundStub) List(
	_ context.Context, _ *types.WikiPageListRequest,
) ([]*types.WikiPage, int64, error) {
	return nil, 0, nil
}

func (s *wikiPageNotFoundStub) ListAllSlugs(_ context.Context, _ string) ([]string, error) {
	return nil, nil
}

// portalHTTPStatusFor 复刻 handler 的 sentinel → HTTP 状态映射，用于在服务层
// 单测里断言「这个错误最终会变成 404」。
func portalHTTPStatusFor(err error) int {
	switch {
	case errors.Is(err, types.ErrPortalUnauthorized):
		return 401
	case errors.Is(err, types.ErrPortalFrozen):
		return 403
	case errors.Is(err, types.ErrPortalForbidden), errors.Is(err, types.ErrPortalTokenInvalid):
		return 403
	case errors.Is(err, types.ErrPortalNotFound):
		return 404
	case errors.Is(err, types.ErrPortalConflict):
		return 409
	case errors.Is(err, types.ErrPortalInvalid):
		return 400
	default:
		return 500
	}
}

// A90 返工 P1-B 负对照守卫：仓储 not-found 不能被当成内部错误。
func TestPortalPageNotFoundIsNotInternalError(t *testing.T) {
	svc := &WikiPortalService{pages: &wikiPageNotFoundStub{}}
	portalCtx := &types.PortalContext{Portal: &types.WikiPortal{KBID: "kb-1"}}
	_, err := svc.PortalPage(context.Background(), portalCtx, "x")
	require.Error(t, err)
	assert.NotEqual(t, 500, portalHTTPStatusFor(err),
		"a missing page must not surface as 500")
}

// A90 返工 P1-A：department_auth 必须允许公司根管理员与合法借调者。
func TestPortalDepartmentAuthAllowsRootAdminAndBorrower(t *testing.T) {
	svc, _, kbStub, _, _ := portalHarness(t)
	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部门户",
			AccessMode: types.PortalAccessDepartment})
	require.NoError(t, err)

	// 公司根管理员：可审阅任一部门门户。
	_, err = svc.ResolvePortalAccess(portalCallerCtx(1, "user-root-admin", types.TenantRoleAdmin), portal.Slug, "")
	assert.NoError(t, err, "the company root admin must be able to read a department portal")

	// 无借调的跨部门成员：拒。
	_, err = svc.ResolvePortalAccess(portalCallerCtx(12, "user-market", types.TenantRoleViewer), portal.Slug, "")
	require.Error(t, err, "a cross-department member without a grant must be rejected")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)

	// 合法借调者：读门放行（等价于持有未过期 kb_access_grants），必须 200。
	// 这是 P1-3(b) 的另一半——原来跨部门一律 403，把有效借调也挡了。
	kbStub.borrowable["kb-dept11"] = true
	_, err = svc.ResolvePortalAccess(portalCallerCtx(12, "user-borrowed", types.TenantRoleViewer), portal.Slug, "")
	assert.NoError(t, err, "a member with a valid borrow grant must be able to read the portal")
}

// A90 返工 P1-3(b) 防御性：个人库即便被写入门户行，也必须拒绝访问。
func TestPortalPersonalKBAlwaysForbiddenOnAccess(t *testing.T) {
	svc, db, _, _, _ := portalHarness(t)
	// 绕过 PublishPortal 直接落一行（模拟数据层被误写）。
	require.NoError(t, db.Create(&types.WikiPortal{
		ID: "p-personal", KBID: "kb-mine", TenantID: 11, Slug: "kb-personal-leak",
		AccessMode: types.PortalAccessDepartment, Status: types.PortalStatusPublished,
	}).Error)

	_, err := svc.ResolvePortalAccess(portalCallerCtx(11, "user-me", types.TenantRoleContributor),
		"kb-personal-leak", "")
	require.Error(t, err, "a personal KB portal row must never be readable")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden), "got %v", err)
}

// A90 返工 P1-4：中文长正文检索片段必须是合法 UTF-8，不含替换符。
func TestPortalSearchChineseSnippetIsValidUTF8(t *testing.T) {
	long := strings.Repeat("公司行政管理制度规定员工应当遵守考勤纪律并按月提交工时报表，", 8) +
		"差旅报销需要提前三个工作日提交申请并附上发票原件。"
	pages := &portalPageStub{pages: map[string][]*types.WikiPage{
		"kb-cn": {{
			Slug: "guides/travel-policy", Title: "差旅报销规定",
			PageType: "entity", Summary: long, Content: long,
		}},
	}}
	svc := &WikiPortalService{pages: pages}
	portalCtx := &types.PortalContext{Portal: &types.WikiPortal{KBID: "kb-cn"}}

	hits, err := svc.PortalSearch(context.Background(), portalCtx, "差旅报销", 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	snippet := hits[0].Snippet
	assert.True(t, utf8.ValidString(snippet), "snippet must be valid UTF-8")
	assert.NotContains(t, snippet, "\ufffd", "snippet must not contain the replacement character")
	assert.Contains(t, snippet, "差旅报销", "snippet must contain the matched phrase")
	// 命中在长文（>80 中文字）中部，窗口必须真的被截断。
	assert.Contains(t, snippet, "…", "a match deep inside long text must be windowed")

	// 非命中也应该能安全截断（走 maxLen 分支）。
	shortHit, err := svc.PortalSearch(context.Background(), portalCtx, "考勤纪律", 10)
	require.NoError(t, err)
	if len(shortHit) > 0 {
		assert.True(t, utf8.ValidString(shortHit[0].Snippet))
		assert.NotContains(t, shortHit[0].Snippet, "\ufffd")
	}
}

// A90 返工 P1-4：层级 slug（含 /）的单页必须能读到。
func TestPortalPageWithNestedSlug(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	// 在 stub 里加一篇层级 slug 页面。
	pages := svc.pages.(*portalPageStub)
	pages.pages["kb-dept11"] = append(pages.pages["kb-dept11"], &types.WikiPage{
		Slug: "guides/travel-policy", Title: "差旅政策", PageType: "entity",
		Summary: "差旅报销标准", Content: "高铁二等座，住宿 500 元上限",
	})

	portal, err := svc.PublishPortal(portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
		types.PortalPublishInput{KBID: "kb-dept11", Title: "研发部门户"})
	require.NoError(t, err)

	viewer := portalCallerCtx(11, "user-lisi", types.TenantRoleViewer)
	resolved, err := svc.ResolvePortalAccess(viewer, portal.Slug, "")
	require.NoError(t, err)

	page, err := svc.PortalPage(context.Background(), resolved, "guides/travel-policy")
	require.NoError(t, err, "a hierarchical slug must resolve to its page")
	assert.Equal(t, "差旅政策", page.Title)
	assert.Contains(t, page.Content, "500 元")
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

// ---------------------------------------------------------------------------
// 任务190/A101（8-DEF-2）：只读门户管理面 403/404 定性
// ---------------------------------------------------------------------------

// TestPortalManagementUnpublishedIsNotAnError：写门通过但尚未发布时，
// GetPortalForManagement 必须返回 (nil, nil) 而不是 ErrPortalNotFound。
//
// 缺陷原形态（:18081 实测）：公司 Owner 打开自己公司库的「只读知识门户」
// 设置页报错。根因是"未发布"与"无权/不存在"共用 404/403，前端无法区分。
func TestPortalManagementUnpublishedIsNotAnError(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	companyOwner := portalCallerCtx(1, "user-company-owner", types.TenantRoleOwner)

	portal, err := svc.GetPortalForManagement(companyOwner, "kb-company")
	require.NoError(t, err, "有写权限但未发布不是错误")
	assert.Nil(t, portal, "未发布时门户对象为空，由 handler 转成 published:false")
}

// TestPortalManagementPublishedReturnsPortal：发布后同一入口必须返回门户。
func TestPortalManagementPublishedReturnsPortal(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	companyOwner := portalCallerCtx(1, "user-company-owner", types.TenantRoleOwner)

	_, err := svc.PublishPortal(companyOwner, types.PortalPublishInput{
		KBID: "kb-company", Title: "公司制度门户",
	})
	require.NoError(t, err)

	portal, err := svc.GetPortalForManagement(companyOwner, "kb-company")
	require.NoError(t, err)
	require.NotNil(t, portal, "发布后必须读得到门户")
	assert.Equal(t, "公司制度门户", portal.Title)
}

// TestPortalManagementStillRejectsUnauthorized（负对照）：写门不过时
// **必须仍是 403**，绝不能被"未发布不算错"这条改动放宽。
//
// 这是本修复最容易踩的坑：如果为了消除管理面的 404 而把鉴权挪到
// "门户存在才校验"，无权者就能通过响应差异探测个人库/跨部门库的存在性。
func TestPortalManagementStillRejectsUnauthorized(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)

	cases := []struct {
		name   string
		ctx    context.Context
		kbID   string
		reason string
	}{
		{
			name: "个人库（他人）", kbID: "kb-mine",
			ctx:    portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
			reason: "个人库的红线优先于未发布措辞",
		},
		{
			name: "跨部门库", kbID: "kb-dept12",
			ctx:    portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin),
			reason: "跨部门管理员不得读他部门库门户配置",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			portal, err := svc.GetPortalForManagement(tc.ctx, tc.kbID)
			require.Error(t, err, tc.reason)
			assert.Nil(t, portal)
			assert.True(t, errors.Is(err, types.ErrPortalForbidden),
				"必须是 403 ErrPortalForbidden，got %v", err)
			assert.False(t, errors.Is(err, types.ErrPortalNotFound),
				"不得退化成 404 ——那与「未发布」的语义混在一起")
		})
	}
}

// TestPortalManagementFailsClosedWithoutWriteGate：未装配写门时 fail-closed。
func TestPortalManagementFailsClosedWithoutWriteGate(t *testing.T) {
	svc, _, _, _, _ := portalHarness(t)
	svc.scope = nil
	_, err := svc.GetPortalForManagement(
		portalCallerCtx(1, "user-company-owner", types.TenantRoleOwner), "kb-company")
	require.Error(t, err, "写门缺失必须拒绝，不能因为「未发布」就放行")
	assert.True(t, errors.Is(err, types.ErrPortalForbidden))
}

// TestPortalRestrictedDocumentACLFiltered（任务222/P0-04 R1 盲审收口）：
// 存量文档生成 WikiPage 后被收紧为 restricted 时，门户目录、单页、出入链/反链与搜索必须按 DocumentACLChecker 严格过滤，
// 且 scoped_token 公开令牌门户一律禁止透出任何 restricted 文档。
func TestPortalRestrictedDocumentACLFiltered(t *testing.T) {
	svc, db, _, _, pageStub := portalHarness(t)
	require.NoError(t, db.AutoMigrate(&types.CloudKnowledgeConnector{}, &types.KBDocumentACLRule{}))

	cloudSvc := NewCloudConnectorService(
		repository.NewCloudConnectorRepository(db),
		nil, nil, nil, nil,
	)
	svc.WithDocumentACLChecker(cloudSvc)

	pageStub.pages["kb-dept11"] = []*types.WikiPage{
		{
			KnowledgeBaseID: "kb-dept11",
			Slug:            "index",
			Title:           "研发部知识索引",
			PageType:        "index",
			Summary:         "研发部制度总览",
			Content:         "研发部制度总览正文",
			InLinks:         types.StringArray{"concept/travel", "entity/leave"},
			OutLinks:        types.StringArray{"concept/travel", "entity/leave"},
		},
		{
			KnowledgeBaseID: "kb-dept11",
			Slug:            "entity/leave",
			Title:           "年假制度",
			PageType:        "entity",
			Summary:         "年假 15 天",
			Content:         "年假为 15 天",
			ParentSlug:      "index",
			SourceRefs:      types.StringArray{"doc-public-leave|年假制度.md"},
		},
		{
			KnowledgeBaseID: "kb-dept11",
			Slug:            "concept/travel",
			Title:           "高管差旅核心机密",
			PageType:        "concept",
			Summary:         "专项机密报销标准",
			Content:         "机密预算代号 PHOENIX-999",
			ParentSlug:      "index",
			SourceRefs:      types.StringArray{"doc-restricted-01|高管差旅.md"},
		},
	}

	// 将 doc-restricted-01 收紧为 restricted，仅白名单员工 user-vip 可读。
	require.NoError(t, db.Create(&types.KBDocumentACLRule{
		TenantID:        11,
		KnowledgeBaseID: "kb-dept11",
		KnowledgeID:     "doc-restricted-01",
		ACLMode:         types.DocumentACLModeRestricted,
		AllowedUserIDs:  types.StringSliceJSON{"user-vip"},
	}).Error)

	deptAdmin := portalCallerCtx(11, "user-dept11-admin", types.TenantRoleAdmin)
	published, err := svc.PublishPortal(deptAdmin, types.PortalPublishInput{
		KBID:       "kb-dept11",
		Title:      "研发门户",
		AccessMode: types.PortalAccessDepartment,
	})
	require.NoError(t, err)

	// 1) 非白名单同部门成员：目录、单页、索引反链/出链、门户搜索均不得泄露受限页。
	nonWhitelisted := portalCallerCtx(11, "user-normal", types.TenantRoleViewer)
	pCtxDenied, err := svc.ResolvePortalAccess(nonWhitelisted, published.Slug, "")
	require.NoError(t, err)

	catalogDenied, err := svc.PortalCatalog(nonWhitelisted, pCtxDenied)
	require.NoError(t, err)
	require.Len(t, catalogDenied, 1)
	require.Len(t, catalogDenied[0].Children, 1)
	assert.Equal(t, "entity/leave", catalogDenied[0].Children[0].Slug)

	_, err = svc.PortalPage(nonWhitelisted, pCtxDenied, "concept/travel")
	require.Error(t, err)
	assert.ErrorIs(t, err, types.ErrPortalNotFound)

	idxView, err := svc.PortalPage(nonWhitelisted, pCtxDenied, "index")
	require.NoError(t, err)
	assert.Equal(t, []string{"entity/leave"}, idxView.InLinks)
	assert.Equal(t, []string{"entity/leave"}, idxView.OutLinks)
	require.Len(t, idxView.Backlinks, 1)
	assert.Equal(t, "entity/leave", idxView.Backlinks[0].Slug)

	hitsDenied, err := svc.PortalSearch(nonWhitelisted, pCtxDenied, "PHOENIX-999", 10)
	require.NoError(t, err)
	assert.Empty(t, hitsDenied)

	// 2) 白名单同部门成员（正对照）：可正常检索并阅读该受限页。
	vipCaller := portalCallerCtx(11, "user-vip", types.TenantRoleViewer)
	pCtxVIP, err := svc.ResolvePortalAccess(vipCaller, published.Slug, "")
	require.NoError(t, err)

	vipPage, err := svc.PortalPage(vipCaller, pCtxVIP, "concept/travel")
	require.NoError(t, err)
	assert.Contains(t, vipPage.Content, "PHOENIX-999")

	hitsVIP, err := svc.PortalSearch(vipCaller, pCtxVIP, "PHOENIX-999", 10)
	require.NoError(t, err)
	require.Len(t, hitsVIP, 1)
	assert.Equal(t, "concept/travel", hitsVIP[0].Slug)

	// 3) scoped_token 公开令牌门户：即便请求上下文携带 user-vip，也严禁透出任何 restricted 文档。
	issue, err := svc.RotateToken(deptAdmin, "kb-dept11", nil)
	require.NoError(t, err)
	require.NotEmpty(t, issue.Token)

	pCtxToken, err := svc.ResolvePortalAccess(vipCaller, published.Slug, issue.Token)
	require.NoError(t, err)

	_, err = svc.PortalPage(vipCaller, pCtxToken, "concept/travel")
	require.Error(t, err)
	assert.ErrorIs(t, err, types.ErrPortalNotFound)

	hitsToken, err := svc.PortalSearch(vipCaller, pCtxToken, "PHOENIX-999", 10)
	require.NoError(t, err)
	assert.Empty(t, hitsToken)
}
