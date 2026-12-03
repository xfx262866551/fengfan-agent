package service

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// CitationRef 是一条引用的库来源（前端引用卡片的溯源字段）。
type CitationRef struct {
	ChunkID           string `json:"chunk_id"`
	KnowledgeBaseID   string `json:"knowledge_base_id"`
	KnowledgeBaseName string `json:"knowledge_base_name,omitempty"`
	// Content 引用片段正文（黄金集关键词判定用；前端不渲染）。
	Content string `json:"-"`
	// KnowledgeBaseTenantID 该库所属租户（溯源判定用；前端不渲染）。
	KnowledgeBaseTenantID uint64 `json:"-"`
}

// CitationTraceReport 是黄金集跑批对「可溯源 100%」的判定结果（A8）。
type CitationTraceReport struct {
	Total       int      `json:"total"`
	Traceable   int      `json:"traceable"`
	Untraceable []string `json:"untraceable"` // 不可溯源的引用（chunk_id 或 kb_id 缺失/无权）
	Rate        float64  `json:"rate"`        // traceable / total
}

// CitationTraceChecker 判定一条引用是否可溯源：
//  1. 结构完整（chunk_id 与 knowledge_base_id 非空）；
//  2. 该库对发起问答的调用者可读（复用分层门，先鉴权后溯源——
//     无权库的引用即使结构完整也算不可溯源，泄露即失败）。
type CitationTraceChecker struct {
	gates      access.EnterpriseGates
	metaLookup access.KBMetaLookup
	// grantLookup 判定「调用者是否持有对某库的已批准借调授权」（A3）。
	// 为 nil 时跳过该判定（保持既有行为）。与检索层同口径必需：
	// 检索范围含生效借调授权，溯源若不认 grants，借调用户的引用全红。
	grantLookup func(ctx context.Context, userID string, kbID string) (bool, error)
	// rootTenantID 是公司根租户 ID（A65① 公司库可见性判定用）。0 = 未知。
	rootTenantID uint64
	// companyMemberCheck 判定「调用者租户是否属于本公司」（任务100/A72，
	// 方案 A）：caller 租户 == 根租户，或其 parent_id == 根租户且状态 active。
	// A65① 的公司库放行必须先过这道闸——否则任何外部租户引用公司库都会被
	// 判可溯源。nil 时跳过该判定（保持既有行为，仅供既有单测使用）。
	companyMemberCheck func(ctx context.Context, callerTenantID uint64) bool
	// superviseCheck 判定「调用者是否对本库行使公司管理者督导权」（任务130/A72）：
	// 调用者是根租户 owner/admin、库属于 parent_id 指向该根租户的活跃部门、
	// 且库层级是 department。nil 时跳过（保持既有行为）。
	//
	// 这是 A60 定案「仅公司管理者对下属部门库仍有督导权限」在溯源上的落地：
	// 评测中台只有总公司管理员能进，跑 @kb-dept 题会真的检索到部门库，
	// 溯源若不认这条权限，那些引用会全部被判不可溯源（fail-closed 全红）。
	superviseCheck func(ctx context.Context, kbID string, kbTenantID uint64) bool
}

// NewCitationTraceChecker constructs the checker.
func NewCitationTraceChecker(gates access.EnterpriseGates, metaLookup access.KBMetaLookup) *CitationTraceChecker {
	return &CitationTraceChecker{gates: gates, metaLookup: metaLookup}
}

// CheckTraceability 对一批引用做溯源判定（黄金集 A8：可溯源比例必须 100%）。
func (c *CitationTraceChecker) CheckTraceability(
	ctx context.Context, citations []CitationRef,
) CitationTraceReport {
	report := CitationTraceReport{Total: len(citations)}
	for _, ref := range citations {
		if ref.ChunkID == "" || ref.KnowledgeBaseID == "" {
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		meta, ok, err := c.metaLookup.GetKBTierMeta(ctx, ref.KnowledgeBaseID)
		if err != nil || !ok {
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		// 无权库的引用 = 泄露，判不可溯源（fail-closed）
		gates := c.gates
		gates.Meta = staticMetaLookup{meta: meta}
		// 任务98：A65① 公司库可见性与检索列表聚合同口径——根租户的
		// enterprise 库对全公司可见（检索层分支①直接广播），跨租户引用
		// 不因此判不可溯源。
		// 任务100/A72（方案 A）：这条捷径只对「本公司」的调用者成立。
		// 检索层的公司库广播以调用者已在该公司租户树内为前提；溯源判定
		// 不能比检索层更宽——外部租户的调用者引用公司库必须落回
		// CheckReadableForKB 常规判定（拒绝并记 Untraceable）。
		if c.rootTenantID != 0 && meta.TenantID == c.rootTenantID &&
			meta.Hierarchy == types.KBHierarchyEnterprise && c.callerIsCompanyMember(ctx) {
			report.Traceable++
			continue
		}
		allowed, gateErr := gates.CheckReadableForKB(ctx, ref.KnowledgeBaseID,
			meta.TenantID, types.OrgRoleViewer)
		if gateErr != nil || !allowed {
			// 任务130/A72：公司管理者对下属部门库的督导读取（A60）。
			// 与 kb_tier_gate 的督导分支同口径——两条路径必须给同一个
			// 答案，否则检索到了、溯源判红，评测分数会凭空下降。
			if c.superviseCheck != nil && c.superviseCheck(ctx, ref.KnowledgeBaseID, meta.TenantID) {
				report.Traceable++
				continue
			}
			// 任务98：A3 借调授权与检索层同口径——共享判定不通过时，
			// 持有已批准借调授权（approved 且未过期）的调用者仍可溯源。
			if c.grantLookup != nil {
				caller := types.CallerFromContext(ctx)
				if caller != (types.Caller{}) && caller.UserID != "" {
					if granted, gErr := c.grantLookup(ctx, caller.UserID, ref.KnowledgeBaseID); gErr == nil && granted {
						report.Traceable++
						continue
					}
				}
			}
			report.Untraceable = append(report.Untraceable, ref.ChunkID)
			continue
		}
		report.Traceable++
	}
	if report.Total > 0 {
		report.Rate = float64(report.Traceable) / float64(report.Total)
	}
	return report
}

// callerIsCompanyMember 判定当前调用者是否属于本公司租户树（任务100/A72）。
// 没有 caller（跨会话批量判定等场景）或校验回调未注入时按 fail-closed 处理：
// 不走 A65① 捷径，落入常规 CheckReadableForKB 判定。
func (c *CitationTraceChecker) callerIsCompanyMember(ctx context.Context) bool {
	if c.companyMemberCheck == nil {
		return false
	}
	caller := types.CallerFromContext(ctx)
	if caller == (types.Caller{}) || caller.TenantID == 0 {
		return false
	}
	return c.companyMemberCheck(ctx, caller.TenantID)
}

// staticMetaLookup 单条元数据的桩（避免一次批量查询）。
type staticMetaLookup struct{ meta access.KBMeta }

func (s staticMetaLookup) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	if s.meta.ID != kbID {
		return access.KBMeta{}, false, nil
	}
	return s.meta, true, nil
}

// NewDBCitationTraceChecker 装配生产判定核：db 元数据查询 + 协议开关 +
// 共享判定（与 WireEnterpriseTierGate 同一语义），供黄金集跑批 CLI 使用。
//
// 返回的 checker 带两个与检索层对齐的口径（任务98 实测发现的分裂）：
//   - A65① 公司库可见性：根租户的 enterprise 库对全公司可见（检索列表聚合
//     分支①直接广播它）。溯源不认这条口径时，部门成员对公司库的引用全部
//     判不可溯源（fail-closed 全红）。
//   - A3 借调授权：检索层的可读范围含「生效的跨租户借调授权」。溯源不认时，
//     借调用户的引用同样全红。
func NewDBCitationTraceChecker(
	db *gorm.DB, kbShareService interfaces.KBShareService,
) *CitationTraceChecker {
	repo := repository.NewEnterpriseTierMetaRepository(db)
	meta := &tierMetaLookupAdapter{repo: repo}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			caller := types.CallerFromContext(ctx)
			if caller.TenantID == kbTenantID {
				return true, nil
			}
			if err := access.AuthorizeKBAccess(ctx, kbShareService,
				[]*types.KnowledgeBase{{ID: kbID, TenantID: kbTenantID}}); err != nil {
				return false, nil
			}
			return true, nil
		},
		Agreement: &tierAgreementGateAdapter{repo: repo},
	}
	checker := NewCitationTraceChecker(gates, meta)
	// A65①：预查公司根租户 ID（构造时限时查询一次，避免无界 context.Background() 阻塞，#25）。
	var rootTenantID uint64
	var root types.Tenant
	initCtx, initCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer initCancel()
	if err := db.WithContext(initCtx).
		Where("parent_id IS NULL AND deleted_at IS NULL").
		First(&root).Error; err == nil {
		rootTenantID = root.ID
	}
	checker.rootTenantID = rootTenantID
	// 任务100/A72（方案 A）：A65① 放行前校验调用者属于本公司——
	// caller 租户是根租户本身，或其 parent_id 指向根租户且状态 active。
	// 查询在构造时装配（判定循环外），回调每次只做内存比对。
	rootID := rootTenantID
	checker.companyMemberCheck = func(ctx context.Context, callerTenantID uint64) bool {
		if callerTenantID == rootID {
			return true
		}
		var dept types.Tenant
		if err := db.WithContext(ctx).
			Where("id = ? AND parent_id = ? AND status = 'active' AND deleted_at IS NULL",
				callerTenantID, rootID).
			First(&dept).Error; err != nil {
			return false
		}
		return true
	}
	// A3 借调授权只读查询：审批仓储的 HasApprovedGrant（approved 且未过期）。
	grantRepo := repository.NewKBAccessRequestRepository(db)
	checker.WithApprovedGrants(grantRepo.HasApprovedGrant)
	// 任务130/A72：公司管理者对下属部门库的督导溯源（A60）。
	// 与 kb_tier_gate 的督导分支同口径：只认本次跑批上下文里显式放行的
	// 部门库（types.IsEvalSupervised），且要求根租户 owner/admin + 库所属
	// 部门 active。两条路径给同一个答案，否则「检索到了但溯源判红」。
	checker.superviseCheck = func(ctx context.Context, kbID string, kbTenantID uint64) bool {
		if !types.IsEvalSupervised(ctx, kbID) {
			return false
		}
		caller := types.CallerFromContext(ctx)
		if caller == (types.Caller{}) || caller.TenantID == 0 {
			return false
		}
		if caller.Role != types.TenantRoleAdmin && caller.Role != types.TenantRoleOwner {
			return false
		}
		var callerTenant types.Tenant
		if err := db.WithContext(ctx).
			Where("id = ? AND parent_id IS NULL AND deleted_at IS NULL", caller.TenantID).
			First(&callerTenant).Error; err != nil {
			return false
		}
		var kbTenant types.Tenant
		if err := db.WithContext(ctx).
			Where("id = ? AND parent_id = ? AND status = ? AND deleted_at IS NULL",
				kbTenantID, callerTenant.ID, types.DepartmentStatusActive).
			First(&kbTenant).Error; err != nil {
			return false
		}
		meta, ok, err := meta.GetKBTierMeta(ctx, kbID)
		if err != nil || !ok {
			return false
		}
		return meta.Hierarchy == types.KBHierarchyDepartment
	}
	// 任务115/A67⑤：评测与真实检索的授权源 100% 同源——除兼容旧表外，
	// 接入 1d 的 kb_access_grants 生效授权（直接借调/部门分配/个人库分享，
	// 检索层的可读范围就含它们）。溯源不认 grants 时，借调用户的引用会全红。
	legacyLookup := checker.grantLookup
	grants := repository.NewKBAccessGrantRepository(db)
	checker.grantLookup = func(ctx context.Context, userID string, kbID string) (bool, error) {
		if granted, err := legacyLookup(ctx, userID, kbID); err == nil && granted {
			return true, nil
		}
		// 用户级授权（borrow-self / share / assign）
		if ok, err := grants.HasActiveGrantForUser(ctx, userID, kbID); err == nil && ok {
			return true, nil
		}
		// 部门级授权（borrow-department）：按调用者租户查
		caller := types.CallerFromContext(ctx)
		if caller != (types.Caller{}) && caller.TenantID != 0 {
			if ok, err := grants.HasActiveGrantForTenant(ctx, caller.TenantID, kbID); err == nil && ok {
				return true, nil
			}
		}
		return false, nil
	}
	return checker
}

// WithApprovedGrants 注入 A3 借调授权判定（approved 的 kb_access_requests）。
// nil 时跳过该判定，保持既有行为。
func (c *CitationTraceChecker) WithApprovedGrants(
	lookup func(ctx context.Context, userID string, kbID string) (bool, error),
) *CitationTraceChecker {
	c.grantLookup = lookup
	return c
}
