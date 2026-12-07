package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// 任务179/A90：Wiki 只读知识门户（design D4）。
//
// 四道硬边界，任何一条漏掉都等于把内部知识放到了不该放的地方：
//
//  1. **个人知识库严禁发布门户**。个人库内容只属于员工本人；做成只读门户
//     等于把它变成部门/公司可见资源。PublishPortal 第一件事就是拒绝。
//  2. **跨部门不得代发**。发布者必须对这个库有写权限（复用 A32 层级写门），
//     部门管理员拿不到他部门库的写权限。
//  3. **部门停用即冻结**。门控读取时先看门户所属租户的 status，停用则 403，
//     与门户自己的 status 无关——停用是组织级动作，不该依赖运营去手动下线。
//  4. **令牌只存哈希**。明文只在签发/轮换响应里出现一次。

// PortalAuditAction 是门户变更的审计动作名。
type PortalAuditAction string

const (
	PortalAuditPublished    PortalAuditAction = "wiki_portal.published"
	PortalAuditUpdated      PortalAuditAction = "wiki_portal.updated"
	PortalAuditRevoked      PortalAuditAction = "wiki_portal.revoked"
	PortalAuditUnpublished  PortalAuditAction = "wiki_portal.unpublished"
	PortalAuditTokenReset   PortalAuditAction = "wiki_portal.token_reset"
	PortalAuditTokenRevoked PortalAuditAction = "wiki_portal.token_revoked"
)

// PortalScopeAuthorizer 是门户服务需要的授权面（窄接口，任务174 契约）。
//
// 只需要两件事：这个库能不能写（发布/下线）、这个库能不能读（门户浏览时的
// 可选登录态校验）。刻意不收 interfaces.KnowledgeBaseService 全量方法集。
type PortalScopeAuthorizer interface {
	CheckWritableForKB(ctx context.Context, kbID string, kbTenantID uint64) (bool, error)
	GetKnowledgeBaseByIDForCaller(ctx context.Context, id string) (*types.KnowledgeBase, error)
}

// PortalKBReader 是按 ID 读库的最小面（租户无关，供门控取库归属）。
type PortalKBReader interface {
	GetKnowledgeBaseByIDs(ctx context.Context, ids []string) ([]*types.KnowledgeBase, error)
}

// PortalTenantReader 是门控需要的租户面：根租户判定 + 单租户状态。
type PortalTenantReader interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// PortalPageReader 是门户渲染需要的 wiki 读取面。
type PortalPageReader interface {
	GetBySlug(ctx context.Context, kbID string, slug string) (*types.WikiPage, error)
	List(ctx context.Context, req *types.WikiPageListRequest) ([]*types.WikiPage, int64, error)
	ListAllSlugs(ctx context.Context, kbID string) ([]string, error)
}

// WikiPortalService 实现门户的发布、下线、令牌管理与三档访问门控。
type WikiPortalService struct {
	repo    repository.WikiPortalRepository
	pages   PortalPageReader
	kbRead  PortalKBReader
	tenants PortalTenantReader
	audit   entityAliasAuditSink
	// scope 是层级写门（发布/下线用）。nil = fail-closed。
	scope PortalScopeAuthorizer
	// docACL 是文档级细粒度 ACL 校验器（任务222/P0-04 门户侧收口）：
	// 存量文档被收紧为 restricted 后，按 WikiPage.SourceRefs 动态过滤目录、单页、反链与门户搜索。
	docACL DocumentACLChecker
}

// NewWikiPortalServiceForContainer 用容器可解析的具体类型构造服务。
//
// 参数刻意是具体接口而非未导出窄接口：容器按签名解析依赖，未导出接口没有
// 对应 Provider 会直接 panic（任务176 踩过）。装配期再适配成窄接口。
func NewWikiPortalServiceForContainer(
	repo repository.WikiPortalRepository,
	pages interfaces.WikiPageRepository,
	kbs interfaces.KnowledgeBaseRepository,
	tenants interfaces.TenantRepository,
	audit interfaces.AuditLogService,
) *WikiPortalService {
	var sink entityAliasAuditSink
	if audit != nil {
		sink = audit
	}
	return &WikiPortalService{
		repo:    repo,
		pages:   pages,
		kbRead:  kbs,
		tenants: tenantReaderAdapter{repo: tenants},
		audit:   sink,
	}
}

// tenantReaderAdapter 把 interfaces.TenantRepository 适配成 PortalTenantReader。
type tenantReaderAdapter struct {
	repo interfaces.TenantRepository
}

func (a tenantReaderAdapter) GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error) {
	if a.repo == nil {
		return nil, nil
	}
	return a.repo.GetCompanyRootTenant(ctx)
}

func (a tenantReaderAdapter) GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error) {
	if a.repo == nil {
		return nil, nil
	}
	return a.repo.GetTenantByID(ctx, id)
}

// WithPortalScopeAuthorizer 装配层级写门（由 wiring 从 *knowledgeBaseService 传入）。
func (s *WikiPortalService) WithPortalScopeAuthorizer(a PortalScopeAuthorizer) {
	if s == nil {
		return
	}
	s.scope = a
}

// WithDocumentACLChecker 装配文档级细粒度 ACL 校验器（任务222/P0-04 门户侧收口）。
func (s *WikiPortalService) WithDocumentACLChecker(checker DocumentACLChecker) {
	if s == nil {
		return
	}
	s.docACL = checker
}

func (s *WikiPortalService) portalDeniedKnowledgeSet(
	ctx context.Context, portalCtx *types.PortalContext,
) (map[string]struct{}, error) {
	if s == nil || s.docACL == nil || portalCtx == nil || portalCtx.Portal == nil {
		return nil, nil
	}
	kbID := strings.TrimSpace(portalCtx.Portal.KBID)
	if kbID == "" {
		return nil, nil
	}
	// scoped_token 公开令牌门户代表无员工身份的分享链接视图：任何 restricted 受限文档一律禁止出网。
	if portalCtx.Portal.AccessMode == types.PortalAccessScopedToken {
		if tr, ok := s.docACL.(DocumentACLRuleTransfer); ok && tr != nil {
			return tr.RestrictedKnowledgeIDsInKBs(ctx, []string{kbID})
		}
		denied, err := s.docACL.DeniedKnowledgeIDsForCaller(context.Background(), []string{kbID})
		if err != nil {
			return nil, err
		}
		return sliceToKnowledgeSet(denied), nil
	}
	denied, err := s.docACL.DeniedKnowledgeIDsForCaller(ctx, []string{kbID})
	if err != nil {
		return nil, err
	}
	return sliceToKnowledgeSet(denied), nil
}

func sliceToKnowledgeSet(ids []string) map[string]struct{} {
	if len(ids) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			set[trimmed] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func filterPortalPagesWithDeniedSet(pages []*types.WikiPage, deniedSet map[string]struct{}) []*types.WikiPage {
	if len(pages) == 0 || len(deniedSet) == 0 {
		return pages
	}
	filtered := make([]*types.WikiPage, 0, len(pages))
	for _, p := range pages {
		if p == nil {
			continue
		}
		if wikiPageReferencesDeniedKnowledge(p, deniedSet) {
			continue
		}
		filtered = append(filtered, p)
	}
	return filtered
}

// PublishPortal 发布门户；已有门户时按更新语义处理（kb_id 唯一）。
func (s *WikiPortalService) PublishPortal(
	ctx context.Context, in types.PortalPublishInput,
) (*types.WikiPortal, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	kb, err := s.authorizePublish(ctx, in.KBID)
	if err != nil {
		return nil, err
	}
	access := types.NormalizePortalAccessMode(in.AccessMode)

	existing, err := s.repo.GetByKBID(ctx, kb.ID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if existing != nil {
		// 任务179/A90 返工 P1-2：slug 是门户的对外地址，**一旦发布就不可变**。
		// 原实现把随机生成的 slug 赋给 existing.Slug，而仓储 Update 不写 slug 列
		// （避免已散发的链接失效），结果：响应返回新 slug、DB 仍是旧值，
		// 前端拿新链接去访问就是 404，审计里也记了个假 slug。
		// 现在：调用方没传 → 保持原 slug；传了且与现值不同 → 显式拒绝，
		// 绝不出现「内存改了 DB 没改」。
		requested := strings.TrimSpace(in.Slug)
		if requested != "" && requested != existing.Slug {
			return nil, types.ErrPortalInvalid
		}
		before := portalAuditSnapshot(existing)
		existing.Title = strings.TrimSpace(in.Title)
		existing.Description = strings.TrimSpace(in.Description)
		existing.AccessMode = access
		existing.ExpiresAt = in.ExpiresAt
		existing.Status = types.PortalStatusPublished
		existing.UpdatedAt = now
		if err := s.repo.Update(ctx, existing); err != nil {
			return nil, err
		}
		s.emitAudit(ctx, PortalAuditUpdated, existing, before)
		return existing, nil
	}

	// 仅在首次创建时才生成 slug。
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = defaultPortalSlug(kb)
	}
	if !isValidPortalSlug(slug) {
		return nil, types.ErrPortalInvalid
	}

	portal := &types.WikiPortal{
		ID:          uuid.NewString(),
		KBID:        kb.ID,
		TenantID:    kb.TenantID,
		Slug:        slug,
		Title:       strings.TrimSpace(in.Title),
		Description: strings.TrimSpace(in.Description),
		AccessMode:  access,
		ExpiresAt:   in.ExpiresAt,
		Status:      types.PortalStatusPublished,
		PublishedBy: types.CallerFromContext(ctx).UserID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.Create(ctx, portal); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, PortalAuditPublished, portal, nil)
	return portal, nil
}

// authorizePublish 是发布前的两道门：个人库禁令 + 层级写门。
//
// 顺序有意为之：先拒个人库（这是产品红线，不该被权限判定的细节掩盖），
// 再用 CheckWritableForKB 判跨部门/跨租户。
func (s *WikiPortalService) authorizePublish(
	ctx context.Context, kbID string,
) (*types.KnowledgeBase, error) {
	kbID = strings.TrimSpace(kbID)
	if kbID == "" {
		return nil, types.ErrPortalInvalid
	}
	kb, err := s.loadKB(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if kb == nil {
		return nil, types.ErrPortalNotFound
	}
	// 红线①：个人知识库严禁发布门户。
	if kb.Hierarchy == types.KBHierarchyPersonal {
		logger.Warnf(ctx, "wiki portal: personal knowledge base publish rejected kb=%s", kb.ID)
		return nil, types.ErrPortalForbidden
	}
	if s.scope == nil {
		// 未装配写门时 fail-closed：宁可拒绝，也不静默放行跨部门发布。
		return nil, types.ErrPortalForbidden
	}
	allowed, gateErr := s.scope.CheckWritableForKB(ctx, kb.ID, kb.TenantID)
	if gateErr != nil {
		return nil, gateErr
	}
	if !allowed {
		// 红线②：跨部门管理员拿不到他部门库写权限，自然在这里被拒。
		return nil, types.ErrPortalForbidden
	}
	return kb, nil
}

// UnpublishPortal 删除门户（含令牌）。
func (s *WikiPortalService) UnpublishPortal(ctx context.Context, kbID string) error {
	if s == nil || s.repo == nil {
		return werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	portal, err := s.repo.GetByKBID(ctx, kbID)
	if err != nil {
		return err
	}
	if portal == nil {
		return types.ErrPortalNotFound
	}
	if _, err := s.authorizePublish(ctx, kbID); err != nil {
		return err
	}
	before := portalAuditSnapshot(portal)
	if err := s.repo.DeleteByKBID(ctx, kbID); err != nil {
		return err
	}
	s.emitAudit(ctx, PortalAuditUnpublished, portal, before)
	return nil
}

// RevokePortal 把门户置为下线状态（保留配置与令牌哈希，便于事后追溯）。
func (s *WikiPortalService) RevokePortal(ctx context.Context, kbID string) (*types.WikiPortal, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	portal, err := s.repo.GetByKBID(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if portal == nil {
		return nil, types.ErrPortalNotFound
	}
	if _, err := s.authorizePublish(ctx, kbID); err != nil {
		return nil, err
	}
	before := portalAuditSnapshot(portal)
	portal.Status = types.PortalStatusRevoked
	portal.UpdatedAt = time.Now()
	if err := s.repo.Update(ctx, portal); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, PortalAuditRevoked, portal, before)
	return portal, nil
}

// RotateToken 签发（或轮换）scoped_token，返回明文令牌。
//
// 明文只在这一次响应里出现：库里只有 SHA-256 哈希，服务端之后无法回显。
// 轮换会覆盖旧哈希，旧令牌立即失效——这是「撤销」的实际手段。
func (s *WikiPortalService) RotateToken(
	ctx context.Context, kbID string, expiresAt *time.Time,
) (*types.PortalTokenIssue, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	portal, err := s.repo.GetByKBID(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if portal == nil {
		return nil, types.ErrPortalNotFound
	}
	if _, err := s.authorizePublish(ctx, kbID); err != nil {
		return nil, err
	}
	token, hash, genErr := generatePortalToken()
	if genErr != nil {
		return nil, genErr
	}
	before := portalAuditSnapshot(portal)
	portal.TokenHash = hash
	portal.AccessMode = types.PortalAccessScopedToken
	portal.ExpiresAt = expiresAt
	portal.UpdatedAt = time.Now()
	if err := s.repo.Update(ctx, portal); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, PortalAuditTokenReset, portal, before)
	return &types.PortalTokenIssue{Portal: portal, Token: token}, nil
}

// RevokeToken 撤销令牌（清空哈希），门户降回部门档。
func (s *WikiPortalService) RevokeToken(ctx context.Context, kbID string) (*types.WikiPortal, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	portal, err := s.repo.GetByKBID(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if portal == nil {
		return nil, types.ErrPortalNotFound
	}
	if _, err := s.authorizePublish(ctx, kbID); err != nil {
		return nil, err
	}
	before := portalAuditSnapshot(portal)
	portal.TokenHash = ""
	portal.ExpiresAt = nil
	if portal.AccessMode == types.PortalAccessScopedToken {
		portal.AccessMode = types.PortalAccessDepartment
	}
	portal.UpdatedAt = time.Now()
	if err := s.repo.Update(ctx, portal); err != nil {
		return nil, err
	}
	s.emitAudit(ctx, PortalAuditTokenRevoked, portal, before)
	return portal, nil
}

// GetPortalForManagement 返回管理面看到的门户（带写权限校验）。
//
// 「尚未发布」返回 `(nil, nil)` 而不是 `ErrPortalNotFound`（任务190/A101
// 8-DEF-2 定性修复）：
//
// 关键在于**写门必须照样先过**。原来的实现把"没发布"和"没权限"都表达成
// 404/403，管理员在设置页看到的是"无权/不存在"——而真实原因往往只是
// 还没点过发布。两者对外语义完全不同：
//   - 写门不过（个人库、跨部门） → 仍是 403（红线不变）；
//   - 写门过了但门户未发布 → 200 + `published:false`，前端显示「未发布」。
//
// 调用点（handler）据此返回 200 信封；**绝不能**把这一分支做成
// "没有门户就跳过鉴权"，否则会把个人库/跨部门库的存在性泄露给无权者。
func (s *WikiPortalService) GetPortalForManagement(
	ctx context.Context, kbID string,
) (*types.WikiPortal, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	if _, err := s.authorizePublish(ctx, kbID); err != nil {
		return nil, err
	}
	portal, err := s.repo.GetByKBID(ctx, kbID)
	if err != nil {
		return nil, err
	}
	if portal == nil {
		// 写门已通过：这是"有权管理但还没发布"，不是错误。
		return nil, nil
	}
	return portal, nil
}

// ListPortalsForManagement 列出租户内的门户（管理面）。
func (s *WikiPortalService) ListPortalsForManagement(
	ctx context.Context, tenantID uint64,
) ([]*types.WikiPortal, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	if tenantID == 0 {
		return nil, types.ErrPortalInvalid
	}
	rows, err := s.repo.ListByTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	// 逐条过写门：管理面只列出调用者确实有权管的门户，避免越权看到别人的配置。
	out := make([]*types.WikiPortal, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, gateErr := s.authorizePublish(ctx, row.KBID); gateErr != nil {
			continue
		}
		out = append(out, row)
	}
	return out, nil
}

// ResolvePortalAccess 是三档门控的唯一入口（design D4）。
//
// 判定顺序刻意固定，且**冻结优先于一切**：
//  1. 门户存在且未下线；
//  2. 门户所属租户/部门未停用（组织级冻结，与门户 status 无关）；
//  3. 按 access_mode 判定调用者身份。
//
// token 为空表示本次请求没有携带令牌（登录态访问）；scoped_token 档下必须
// 携带且匹配，否则 ErrPortalTokenInvalid。
func (s *WikiPortalService) ResolvePortalAccess(
	ctx context.Context, slug, token string,
) (*types.PortalContext, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("wiki portal service is not configured")
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, types.ErrPortalInvalid
	}
	portal, err := s.repo.GetBySlug(ctx, slug)
	if err != nil {
		return nil, err
	}
	if portal == nil {
		return nil, types.ErrPortalNotFound
	}
	portal.EnsureDefaults()
	// ① 门户自身下线 → 拒绝（不区分原因，避免探测）。
	if portal.Status != types.PortalStatusPublished {
		return nil, types.ErrPortalForbidden
	}
	kb, err := s.loadKB(ctx, portal.KBID)
	if err != nil {
		return nil, err
	}
	if kb == nil {
		return nil, types.ErrPortalNotFound
	}
	// ② 红线③：所属部门停用即冻结。这里查租户状态而不是门户 status，
	// 因为停用是组织动作，不该要求运营记得手动下线每个门户。
	if frozen, fErr := s.tenantFrozen(ctx, portal.TenantID); fErr != nil {
		return nil, fErr
	} else if frozen {
		return nil, types.ErrPortalFrozen
	}

	caller := types.CallerFromContext(ctx)
	// ③ 按档位判定。
	switch portal.AccessMode {
	case types.PortalAccessScopedToken:
		if !s.tokenMatches(portal, token) {
			return nil, types.ErrPortalTokenInvalid
		}
		if portal.IsTokenExpired(time.Now()) {
			return nil, types.ErrPortalTokenInvalid
		}
		return &types.PortalContext{Portal: portal, KB: kb, ViaToken: true}, nil
	case types.PortalAccessCompany:
		if kb.Hierarchy == types.KBHierarchyPersonal {
			return nil, types.ErrPortalForbidden
		}
		if caller.UserID == "" {
			return nil, types.ErrPortalUnauthorized
		}
		root, rootErr := s.companyRoot(ctx)
		if rootErr != nil {
			return nil, rootErr
		}
		if root == nil || !s.belongsToCompany(ctx, caller.TenantID, root.ID) {
			return nil, types.ErrPortalForbidden
		}
		return &types.PortalContext{Portal: portal, KB: kb, CallerTenantID: caller.TenantID}, nil
	default: // department_auth
		// 任务179/A90 返工 P1-3(b)：原实现只认「同租户」，公司管理员切到某部门
		// 空间访问该部门门户会 403；持未过期借调的跨部门成员同样被拒。现在按
		// design D4 的三条合法路径放开：本部门活跃成员 / 公司根管理员 /
		// 经读门验证持有有效授权的借调者。
		// 防御性：个人库不该有门户；万一数据层被写入，这里直接拒。
		if kb.Hierarchy == types.KBHierarchyPersonal {
			return nil, types.ErrPortalForbidden
		}
		if caller.UserID == "" {
			return nil, types.ErrPortalUnauthorized
		}
		if caller.TenantID == portal.TenantID {
			return &types.PortalContext{Portal: portal, KB: kb, CallerTenantID: caller.TenantID}, nil
		}
		// 公司根管理员：公司管理员要能审阅任一部门的门户。
		// 任务179/A90 返工 P1-A：必须**同时**校验角色——原实现只看
		// `caller.TenantID == root.ID`，导致根租户的普通员工（viewer/contributor）
		// 也能读遍各部门的 department_auth 门户。
		if root, rootErr := s.companyRoot(ctx); rootErr == nil && root != nil &&
			caller.TenantID == root.ID &&
			(caller.Role == types.TenantRoleOwner || caller.Role == types.TenantRoleAdmin) {
			return &types.PortalContext{Portal: portal, KB: kb, CallerTenantID: caller.TenantID}, nil
		}
		// 借调者：复用读门（它内部已按 kb_access_grants / 分层门判定读权限，
		// 且会校验授权是否过期）。这里只借它的结论，不重复实现授权规则。
		if s.scope != nil {
			if _, gateErr := s.scope.GetKnowledgeBaseByIDForCaller(ctx, portal.KBID); gateErr == nil {
				return &types.PortalContext{Portal: portal, KB: kb, CallerTenantID: caller.TenantID}, nil
			}
		}
		return nil, types.ErrPortalForbidden
	}
}

// tokenMatches 常量时间比对令牌哈希。
//
// 用 subtle.ConstantTimeCompare 而不是 ==：字符串比较会在第一个不同字节处
// 提前返回，攻击者可以按耗时逐字节猜出哈希。
func (s *WikiPortalService) tokenMatches(portal *types.WikiPortal, token string) bool {
	if portal == nil || !portal.HasScopedToken() || token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(portal.TokenHash)) == 1
}

// tenantFrozen 报告门户所属租户是否已停用。
//
// 任务179/A90 返工 P1-3(d)：**fail-closed**。原实现在租户查不到（已软删部门）
// 或查询失败时返回「不冻结」，等于把「查不到」当成「健康」——复核实测已删部门
// 的门户仍可访问。现在：查不到或报错一律视为冻结，宁可多拒一次，也不让已删
// 部门的门户继续对外。
func (s *WikiPortalService) tenantFrozen(ctx context.Context, tenantID uint64) (bool, error) {
	if tenantID == 0 {
		// 没有归属租户本身就不可信。
		return true, nil
	}
	if s.tenants == nil {
		// 未装配租户读取能力时无法证明「未停用」，按冻结处理。
		return true, nil
	}
	tenant, err := s.tenants.GetTenantByID(ctx, tenantID)
	if err != nil {
		logger.Warnf(ctx, "wiki portal: tenant lookup failed for %d: %v", tenantID, err)
		return true, nil
	}
	if tenant == nil {
		logger.Warnf(ctx, "wiki portal: tenant %d not found (soft-deleted?), freezing its portals", tenantID)
		return true, nil
	}
	return strings.EqualFold(tenant.Status, "disabled"), nil
}

func (s *WikiPortalService) companyRoot(ctx context.Context) (*types.Tenant, error) {
	if s.tenants == nil {
		return nil, nil
	}
	return s.tenants.GetCompanyRootTenant(ctx)
}

// belongsToCompany 判断 callerTenant 是否为本公司**有效**成员租户。
//
// 任务179/A90 返工 P1-3(a)：原实现只看 parent_id 指向根租户，不校验 status。
// 复核实测：停用 tenant 11 后，lisi@t11 访问公司级 company_auth 门户仍 200。
// 现在：调用者所属租户必须存在且未停用。
func (s *WikiPortalService) belongsToCompany(
	ctx context.Context, callerTenant, rootID uint64,
) bool {
	if callerTenant == 0 || rootID == 0 || s.tenants == nil {
		return false
	}
	tenant, err := s.tenants.GetTenantByID(ctx, callerTenant)
	if err != nil || tenant == nil {
		return false
	}
	// 停用的部门不是有效成员——这正是 P1-3(a) 漏掉的那一步。
	if strings.EqualFold(tenant.Status, "disabled") {
		return false
	}
	if callerTenant == rootID {
		return true
	}
	return tenant.ParentID != nil && *tenant.ParentID == rootID
}

// loadKB 按 ID 读库（租户无关）。
func (s *WikiPortalService) loadKB(ctx context.Context, kbID string) (*types.KnowledgeBase, error) {
	if s.kbRead == nil || kbID == "" {
		return nil, nil
	}
	kbs, err := s.kbRead.GetKnowledgeBaseByIDs(ctx, []string{kbID})
	if err != nil {
		return nil, err
	}
	if len(kbs) == 0 || kbs[0] == nil {
		return nil, nil
	}
	return kbs[0], nil
}

// PortalCatalog 返回门户目录树（已通过门控）。
func (s *WikiPortalService) PortalCatalog(
	ctx context.Context, portalCtx *types.PortalContext,
) ([]*types.PortalCatalogNode, error) {
	if portalCtx == nil || portalCtx.Portal == nil {
		return nil, types.ErrPortalInvalid
	}
	if s.pages == nil {
		return nil, werrors.NewServiceUnavailableError("wiki pages are not configured")
	}
	pages, _, err := s.pages.List(ctx, &types.WikiPageListRequest{
		KnowledgeBaseID: portalCtx.Portal.KBID,
		PageSize:        500,
		SortBy:          "title",
		SortOrder:       "asc",
	})
	if err != nil {
		return nil, err
	}
	deniedSet, aclErr := s.portalDeniedKnowledgeSet(ctx, portalCtx)
	if aclErr != nil {
		return nil, aclErr
	}
	pages = filterPortalPagesWithDeniedSet(pages, deniedSet)
	nodes := make(map[string]*types.PortalCatalogNode, len(pages))
	roots := make([]*types.PortalCatalogNode, 0)
	// 先建节点，再挂父子：页面顺序不保证父节点排在子节点之前。
	for _, page := range pages {
		if page == nil || page.Slug == "" {
			continue
		}
		nodes[page.Slug] = &types.PortalCatalogNode{
			Slug:      page.Slug,
			Title:     page.Title,
			PageType:  page.PageType,
			Depth:     page.Depth,
			SortOrder: page.SortOrder,
			Category:  strings.Join(page.CategoryPath, " / "),
		}
	}
	for _, page := range pages {
		if page == nil || page.Slug == "" {
			continue
		}
		node := nodes[page.Slug]
		if page.ParentSlug != "" {
			if parent, ok := nodes[page.ParentSlug]; ok && parent != node {
				parent.Children = append(parent.Children, node)
				continue
			}
		}
		roots = append(roots, node)
	}
	sortPortalNodes(roots)
	return roots, nil
}

// PortalPage 返回门户单页（含反链），已通过门控。
func (s *WikiPortalService) PortalPage(
	ctx context.Context, portalCtx *types.PortalContext, slug string,
) (*types.PortalPageView, error) {
	if portalCtx == nil || portalCtx.Portal == nil {
		return nil, types.ErrPortalInvalid
	}
	if s.pages == nil {
		return nil, werrors.NewServiceUnavailableError("wiki pages are not configured")
	}
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, types.ErrPortalInvalid
	}
	page, err := s.pages.GetBySlug(ctx, portalCtx.Portal.KBID, slug)
	if err != nil {
		// 任务179/A90 返工 P1-B：仓储对「页面不存在」返回 ErrWikiPageNotFound，
		// 不映射就会一路冒成 500。门户语义上这就是 404，且不该把仓储错误
		// 细节透给公开访问者。
		if errors.Is(err, repository.ErrWikiPageNotFound) {
			return nil, types.ErrPortalNotFound
		}
		return nil, err
	}
	if page == nil {
		return nil, types.ErrPortalNotFound
	}
	deniedSet, aclErr := s.portalDeniedKnowledgeSet(ctx, portalCtx)
	if aclErr != nil {
		return nil, aclErr
	}
	if wikiPageReferencesDeniedKnowledge(page, deniedSet) {
		return nil, types.ErrPortalNotFound
	}
	inLinks := []string(page.InLinks)
	outLinks := []string(page.OutLinks)
	var backlinks []*types.PortalPageRef
	// 反链与出入链：拉取同库可见页面映射，既补齐反链标题，也剔除指向受限被拒页面的 slug 防止元数据侧漏。
	if len(inLinks) > 0 || (len(deniedSet) > 0 && len(outLinks) > 0) {
		views, _, listErr := s.pages.List(ctx, &types.WikiPageListRequest{
			KnowledgeBaseID: portalCtx.Portal.KBID,
			PageSize:        500,
		})
		if listErr != nil && len(deniedSet) > 0 {
			return nil, listErr
		}
		if listErr == nil {
			deniedSlugs := make(map[string]struct{})
			titles := make(map[string]string, len(views))
			for _, p := range views {
				if p == nil {
					continue
				}
				if wikiPageReferencesDeniedKnowledge(p, deniedSet) {
					deniedSlugs[p.Slug] = struct{}{}
					continue
				}
				titles[p.Slug] = p.Title
			}
			if len(deniedSlugs) > 0 {
				filteredIn := make([]string, 0, len(inLinks))
				for _, sSlug := range inLinks {
					if _, blocked := deniedSlugs[sSlug]; !blocked {
						filteredIn = append(filteredIn, sSlug)
					}
				}
				inLinks = filteredIn
				filteredOut := make([]string, 0, len(outLinks))
				for _, sSlug := range outLinks {
					if _, blocked := deniedSlugs[sSlug]; !blocked {
						filteredOut = append(filteredOut, sSlug)
					}
				}
				outLinks = filteredOut
			}
			for _, src := range inLinks {
				backlinks = append(backlinks, &types.PortalPageRef{
					Slug:  src,
					Title: titles[src],
				})
			}
		}
	}
	cleanSummary := stripWikiInlineChunkCitations(page.Summary)
	cleanContent := stripWikiInlineChunkCitations(page.Content)
	view := &types.PortalPageView{
		KBID:      portalCtx.Portal.KBID,
		Slug:      page.Slug,
		Title:     page.Title,
		Summary:   cleanSummary,
		Content:   cleanContent,
		PageType:  page.PageType,
		Category:  strings.Join(page.CategoryPath, " / "),
		UpdatedAt: page.UpdatedAt.Format(time.RFC3339),
		InLinks:   inLinks,
		OutLinks:  outLinks,
		Backlinks: backlinks,
	}
	return view, nil
}

// AuthorizePortalFile 校验公开门户的图片/文件代理请求：
//  1. 先走 ResolvePortalAccess 三档门控（未登录 company_auth/department_auth → 401，停用/无权/令牌失效 → 403）；
//  2. 归一化引用路径，拒绝空路径、路径穿越 ".." 及跨 KB 的 /knowledge-bases/:id/files 引用；
//  3. 按 portalDeniedKnowledgeSet 过滤受限（Document ACL denied / scoped_token restricted）页面后，
//     要求目标引用必须真实出现在当前门户可见 WikiPage 的正文中，杜绝借门户句柄探测任意文件或受限文档附件。
func (s *WikiPortalService) AuthorizePortalFile(
	ctx context.Context, slug, token, rawReference string,
) (*types.PortalContext, string, error) {
	portalCtx, err := s.ResolvePortalAccess(ctx, slug, token)
	if err != nil {
		return nil, "", err
	}
	normalized, normErr := normalizePortalFileReference(rawReference, portalCtx.Portal.KBID)
	if normErr != nil {
		return nil, "", normErr
	}
	if s.pages == nil {
		return nil, "", werrors.NewServiceUnavailableError("wiki pages are not configured")
	}
	pages, _, err := s.pages.List(ctx, &types.WikiPageListRequest{
		KnowledgeBaseID: portalCtx.Portal.KBID,
		PageSize:        500,
	})
	if err != nil {
		return nil, "", err
	}
	deniedSet, aclErr := s.portalDeniedKnowledgeSet(ctx, portalCtx)
	if aclErr != nil {
		return nil, "", aclErr
	}
	visiblePages := filterPortalPagesWithDeniedSet(pages, deniedSet)
	if !portalPagesReferenceFile(visiblePages, portalCtx.Portal.KBID, normalized) {
		return nil, "", types.ErrPortalForbidden
	}
	return portalCtx, normalized, nil
}

func normalizePortalFileReference(rawReference, expectedKBID string) (string, error) {
	ref := strings.TrimSpace(rawReference)
	if ref == "" {
		return "", types.ErrPortalInvalid
	}
	if strings.HasPrefix(ref, "/files?") || strings.HasPrefix(ref, "files?") ||
		strings.HasPrefix(ref, "/api/v1/knowledge-bases/") || strings.HasPrefix(ref, "api/v1/knowledge-bases/") {
		cleanURL := ref
		if !strings.HasPrefix(cleanURL, "/") {
			cleanURL = "/" + cleanURL
		}
		parsed, err := url.Parse(cleanURL)
		if err != nil {
			return "", types.ErrPortalInvalid
		}
		if strings.HasPrefix(parsed.Path, "/api/v1/knowledge-bases/") {
			rest := strings.TrimPrefix(parsed.Path, "/api/v1/knowledge-bases/")
			parts := strings.SplitN(rest, "/", 2)
			if len(parts) != 2 || parts[1] != "files" {
				return "", types.ErrPortalInvalid
			}
			if expectedKBID != "" && parts[0] != expectedKBID {
				return "", types.ErrPortalForbidden
			}
		}
		qRef := strings.TrimSpace(parsed.Query().Get("file_path"))
		if qRef == "" {
			qRef = strings.TrimSpace(parsed.Query().Get("path"))
		}
		ref = qRef
	} else if !strings.Contains(ref, "://") {
		trimmed := strings.TrimPrefix(ref, "/")
		for _, scheme := range []string{"resource", "storage", "local", "minio", "s3", "cos", "tos", "oss", "obs", "ks3"} {
			if strings.HasPrefix(trimmed, scheme+":/") && !strings.HasPrefix(trimmed, scheme+"://") {
				ref = scheme + "://" + strings.TrimPrefix(trimmed, scheme+":/")
				break
			}
			if strings.HasPrefix(trimmed, scheme+"/") {
				ref = scheme + "://" + strings.TrimPrefix(trimmed, scheme+"/")
				break
			}
		}
	}
	if strings.HasPrefix(ref, "storage://") {
		rest := strings.TrimPrefix(ref, "storage://")
		if idx := strings.IndexByte(rest, '/'); idx > 0 {
			backendID := rest[:idx]
			providerPart := rest[idx+1:]
			if !strings.Contains(providerPart, "://") {
				for _, scheme := range []string{"local", "minio", "s3", "cos", "tos", "oss", "obs", "ks3"} {
					if strings.HasPrefix(providerPart, scheme+":/") {
						ref = "storage://" + backendID + "/" + scheme + "://" + strings.TrimPrefix(providerPart, scheme+":/")
						break
					}
					if strings.HasPrefix(providerPart, scheme+"/") {
						ref = "storage://" + backendID + "/" + scheme + "://" + strings.TrimPrefix(providerPart, scheme+"/")
						break
					}
				}
			}
		}
	}
	ref = strings.TrimSpace(ref)
	if ref == "" || strings.Contains(ref, "..") {
		return "", types.ErrPortalInvalid
	}
	return ref, nil
}

func portalPagesReferenceFile(pages []*types.WikiPage, kbID, normalizedRef string) bool {
	if normalizedRef == "" {
		return false
	}
	for _, p := range pages {
		if p == nil || p.Content == "" {
			continue
		}
		if types.ContainsStorageReference(p.Content, normalizedRef) {
			return true
		}
		if contentContainsProxiedFileRef(p.Content, kbID, normalizedRef) {
			return true
		}
	}
	return false
}

func contentContainsProxiedFileRef(content, kbID, normalizedRef string) bool {
	for _, prefix := range []string{"/files?", "/api/v1/knowledge-bases/"} {
		search := content
		for {
			idx := strings.Index(search, prefix)
			if idx < 0 {
				break
			}
			sub := search[idx:]
			end := len(sub)
			for i, r := range sub {
				if r == ')' || r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '"' || r == '\'' || r == '>' {
					end = i
					break
				}
			}
			candidate := sub[:end]
			if norm, err := normalizePortalFileReference(candidate, kbID); err == nil && norm == normalizedRef {
				return true
			}
			search = sub[end:]
		}
	}
	return false
}

// PortalSearch 在门户内做只读检索（标题/摘要/正文子串匹配）。
//
// 刻意不用向量检索：门户是「已发布知识」的只读视图，且访问者可能只有令牌
// 没有租户上下文，走向量库会把权限模型拖进来。子串匹配足够门户场景。
func (s *WikiPortalService) PortalSearch(
	ctx context.Context, portalCtx *types.PortalContext, query string, limit int,
) ([]*types.PortalSearchHit, error) {
	if portalCtx == nil || portalCtx.Portal == nil {
		return nil, types.ErrPortalInvalid
	}
	if s.pages == nil {
		return nil, werrors.NewServiceUnavailableError("wiki pages are not configured")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, types.ErrPortalInvalid
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	needle := strings.ToLower(query)
	pages, _, err := s.pages.List(ctx, &types.WikiPageListRequest{
		KnowledgeBaseID: portalCtx.Portal.KBID,
		PageSize:        500,
	})
	if err != nil {
		return nil, err
	}
	deniedSet, aclErr := s.portalDeniedKnowledgeSet(ctx, portalCtx)
	if aclErr != nil {
		return nil, aclErr
	}
	pages = filterPortalPagesWithDeniedSet(pages, deniedSet)
	hits := make([]*types.PortalSearchHit, 0, limit)
	for _, page := range pages {
		if page == nil || page.Slug == "" {
			continue
		}
		haystack := strings.ToLower(page.Title + "\n" + page.Summary + "\n" + page.Content)
		if !strings.Contains(haystack, needle) {
			continue
		}
		hits = append(hits, &types.PortalSearchHit{
			Slug:     page.Slug,
			Title:    page.Title,
			PageType: page.PageType,
			Snippet:  portalSnippet(page, query),
		})
		if len(hits) >= limit {
			break
		}
	}
	return hits, nil
}

// portalSnippet 截取命中位置附近的纯文本片段。
//
// 任务179/A90 返工 P1-4：原实现用**字节**偏移（strings.Index 的结果）去切
// rune 数组或反过来切字节串，中文长正文命中后几乎必切碎多字节 UTF-8 字符，
// 输出 \ufffd 替换符。现在全程按 []rune 计算位置与窗口，任何窗口边界都落在
// 完整字符上。
func portalSnippet(page *types.WikiPage, query string) string {
	source := stripWikiInlineChunkCitations(page.Summary)
	if strings.TrimSpace(source) == "" {
		source = stripWikiInlineChunkCitations(page.Content)
	}
	flat := strings.Join(strings.Fields(source), " ")
	runes := []rune(flat)
	if len(runes) == 0 {
		return ""
	}

	// 在 rune 维度上找命中位置：先把查询与正文都转成 rune 再做子串匹配，
	// 避免「字节下标」与「rune 下标」混用。
	needle := []rune(strings.ToLower(query))
	haystackLower := []rune(strings.ToLower(flat))
	hitAt := runeIndex(haystackLower, needle)

	const windowBefore, windowAfter, maxLen = 40, 80, 120
	if hitAt < 0 {
		if len(runes) <= maxLen {
			return flat
		}
		return string(runes[:maxLen]) + "…"
	}
	start := hitAt - windowBefore
	if start < 0 {
		start = 0
	}
	end := hitAt + len(needle) + windowAfter
	if end > len(runes) {
		end = len(runes)
	}
	snippet := string(runes[start:end])
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(runes) {
		snippet += "…"
	}
	return snippet
}

// runeIndex 在 rune 切片里找子串，返回 rune 下标（找不到 -1）。
func runeIndex(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// sortPortalNodes 递归按 sort_order、再按标题排序目录树。
func sortPortalNodes(nodes []*types.PortalCatalogNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].SortOrder != nodes[j].SortOrder {
			return nodes[i].SortOrder < nodes[j].SortOrder
		}
		return nodes[i].Title < nodes[j].Title
	})
	for _, node := range nodes {
		if len(node.Children) > 0 {
			sortPortalNodes(node.Children)
		}
	}
}

// isValidPortalSlug 校验 slug 形状：小写字母/数字/连字符，3–128 字符。
//
// 拒绝大写与特殊字符是为了让 URL 可预测、不可注入；长度下限 3 避免
// 「a」这种可穷举的对外地址。
func isValidPortalSlug(slug string) bool {
	if len(slug) < 3 || len(slug) > 128 {
		return false
	}
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-':
		default:
			return false
		}
	}
	return strings.Trim(slug, "-") == slug
}

// defaultPortalSlug 用知识库 ID 派生一个不可猜的默认 slug。
func defaultPortalSlug(kb *types.KnowledgeBase) string {
	seed := uuid.NewString()
	if kb != nil && kb.ID != "" {
		seed = kb.ID
	}
	sum := sha256.Sum256([]byte(seed + uuid.NewString()))
	return "kb-" + hex.EncodeToString(sum[:])[:16]
}

// generatePortalToken 生成 32 字节随机令牌与其 SHA-256 哈希。
//
// 令牌用 crypto/rand 而不是 uuid：uuid v4 只有 122 位随机性且格式固定，
// 这里的令牌是会出现在 URL/请求头里的长期凭据，必须足量熵。
func generatePortalToken() (string, string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token := hex.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	return token, hex.EncodeToString(sum[:]), nil
}

// portalAuditSnapshot 是审计用的「变更前」快照。不含 token_hash。
func portalAuditSnapshot(p *types.WikiPortal) map[string]interface{} {
	if p == nil {
		return nil
	}
	return map[string]interface{}{
		"slug":        p.Slug,
		"title":       p.Title,
		"access_mode": string(p.AccessMode),
		"status":      string(p.Status),
		"has_token":   p.HasScopedToken(),
	}
}

// emitAudit 写一条门户变更审计。审计失败只记日志：变更本身已落库。
func (s *WikiPortalService) emitAudit(
	ctx context.Context, action PortalAuditAction, portal *types.WikiPortal,
	before map[string]interface{},
) {
	if s.audit == nil || portal == nil {
		return
	}
	detailBytes, marshalErr := json.Marshal(map[string]interface{}{
		"portal_id":   portal.ID,
		"kb_id":       portal.KBID,
		"slug":        portal.Slug,
		"access_mode": string(portal.AccessMode),
		"status":      string(portal.Status),
		"has_token":   portal.HasScopedToken(),
		"expires_at":  portal.ExpiresAt,
		"before":      before,
	})
	if marshalErr != nil {
		logger.Warnf(ctx, "wiki portal audit detail marshal failed: portal=%s err=%v", portal.ID, marshalErr)
		return
	}
	caller := types.CallerFromContext(ctx)
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    portal.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(action),
		TargetType:  "wiki_portal",
		TargetID:    portal.ID,
		Details:     types.JSON(detailBytes),
		Outcome:     types.AuditOutcomeSuccess,
	}); err != nil {
		logger.Warnf(ctx, "wiki portal audit write failed: portal=%s action=%s err=%v",
			portal.ID, action, err)
	}
}

// errPortalWiring 仅用于诊断：装配缺失时的统一错误（保留 sentinel 语义）。
var errPortalWiring = errors.New("wiki portal service is not wired")
