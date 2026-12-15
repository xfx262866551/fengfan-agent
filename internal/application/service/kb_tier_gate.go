package service

import (
	"context"
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// tierMetaLookupAdapter 适配 repository 元数据查询到 access.KBMetaLookup。
type tierMetaLookupAdapter struct {
	repo repository.EnterpriseTierMetaRepository
}

func (a *tierMetaLookupAdapter) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	kb, ok, err := a.repo.GetKBTierMeta(ctx, kbID)
	if err != nil || !ok {
		return access.KBMeta{}, ok, err
	}
	return access.KBMeta{
		ID: kb.ID, Hierarchy: types.KBHierarchy(kb.Hierarchy),
		DataLevel: types.DataLevel(kb.DataLevel), CreatorID: kb.CreatorID,
		Name: kb.Name, TenantID: kb.TenantID,
	}, true, nil
}

// tierAgreementGateAdapter 适配 repository 协议开关查询到 access 端口。
type tierAgreementGateAdapter struct {
	repo repository.EnterpriseTierMetaRepository
}

func (a *tierAgreementGateAdapter) EnterpriseAgreementSigned() bool {
	signed, _ := a.repo.AgreementSigned(context.Background())
	return signed
}

// KBAccessGrantChecker 判断调用者是否持有这些 KB 的有效审批授权（A3 放行面）。
// 由 kb_access_requests 的 HasApprovedGrant 实现（含过期判定）。
type KBAccessGrantChecker interface {
	AllGranted(ctx context.Context, userID string, kbIDs []string) (bool, error)
}

// SetKBAccessGrantChecker 注入审批放行判定（nil = 审批不放行，仅保留共享语义）。
func (s *knowledgeBaseService) SetKBAccessGrantChecker(checker KBAccessGrantChecker) {
	s.kbAccessGrants = checker
}

// GrantReadAuditor 在「审批放行」真正生效时被调用（任务20/A10）。
// 参数：ctx、读取者、KB id、KB 所属租户。
type GrantReadAuditor func(ctx context.Context, userID, kbID string, kbTenantID uint64)

// SetGrantReadAuditor 注入授权读取审计回调（nil = 不记录）。
func (s *knowledgeBaseService) SetGrantReadAuditor(auditor GrantReadAuditor) {
	s.grantReadAuditor = auditor
}

// SetEnterpriseTierGate 注入企业分层门（nil = 未启用，向后兼容：
// 上游既有测试与部署不设门即完全跳过层级判定）。
// 由容器装配时调用（container.go / 见 design.md D1 修订三）。
func (s *knowledgeBaseService) SetEnterpriseTierGate(gate access.KBTierGate) {
	s.enterpriseTierGate = gate
}

// kbAccessGrantAdapter 适配 repository.HasApprovedGrant 到放行端口。
type kbAccessGrantAdapter struct {
	repo interfaces.KBAccessRequestRepository
}

func (a *kbAccessGrantAdapter) AllGranted(
	ctx context.Context, userID string, kbIDs []string,
) (bool, error) {
	if a == nil || a.repo == nil || userID == "" || len(kbIDs) == 0 {
		return false, nil
	}
	for _, kbID := range kbIDs {
		granted, err := a.repo.HasApprovedGrant(ctx, userID, kbID)
		if err != nil {
			return false, err
		}
		if !granted {
			return false, nil
		}
	}
	return true, nil
}

// orgFreezeGate 阶段 1d（任务59/A52⑤⑥、A60）：停用部门的知识库冻结。
//
// 判定完全键在数据上——「子租户且 status=disabled」只会在组织架构开启后出现，
// 所以不需要再读 enterprise.org_structure 开关：开关关闭时不存在部门，
// 冻结自然不触发；组织开启过又关闭的部署里，已停用的部门维持冻结
// （业务状态不因开关翻转而变化）。
//
// 例外（A60③）：公司管理者（根租户 owner/admin）仍可读冻结库，用于确认与恢复。
type orgFreezeGate struct {
	tenantRepo interfaces.TenantRepository
	memberSvc  interfaces.TenantMemberService
}

func newOrgFreezeGate(db *gorm.DB, memberSvc interfaces.TenantMemberService) *orgFreezeGate {
	if db == nil {
		return nil
	}
	return &orgFreezeGate{tenantRepo: repository.NewTenantRepository(db), memberSvc: memberSvc}
}

// frozen reports whether the KB's owning tenant is a disabled department.
// Lookup failures do NOT freeze (keep legacy behaviour on transient errors).
func (g *orgFreezeGate) frozen(ctx context.Context, kbTenantID uint64) bool {
	if g == nil || kbTenantID == 0 {
		return false
	}
	tenant, err := g.tenantRepo.GetTenantByID(ctx, kbTenantID)
	if err != nil || tenant == nil {
		return false
	}
	return tenant.ParentID != nil && tenant.Status == types.DepartmentStatusDisabled
}

// bypass reports whether the user holds an owner/admin membership in a root
// tenant (company admin). Same判定口径 as OrgStructureService.IsCompanyAdmin.
func (g *orgFreezeGate) bypass(ctx context.Context, userID string, kbTenantID uint64) bool {
	if g == nil {
		return false
	}
	department, err := g.tenantRepo.GetTenantByID(ctx, kbTenantID)
	if err != nil || department == nil || department.ParentID == nil {
		return false
	}
	return g.companyAdmin(ctx, userID, *department.ParentID)
}

// companyAdmin verifies a live membership in the target company's root, never
// an unrelated company or a department that happens to have an admin role.
func (g *orgFreezeGate) companyAdmin(ctx context.Context, userID string, rootID uint64) bool {
	if g == nil || g.memberSvc == nil || userID == "" {
		return false
	}
	memberships, err := g.memberSvc.ListByUser(ctx, userID)
	if err != nil {
		return false
	}
	adminTenantIDs := make([]uint64, 0, len(memberships))
	for _, m := range memberships {
		if m != nil && m.UserID == userID && m.TenantID == rootID &&
			m.Status == types.TenantMemberStatusActive &&
			(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
			adminTenantIDs = append(adminTenantIDs, m.TenantID)
		}
	}
	if len(adminTenantIDs) == 0 {
		return false
	}
	tenants, err := g.tenantRepo.GetTenantsByIDs(ctx, adminTenantIDs)
	if err != nil {
		return false
	}
	for _, t := range tenants {
		if t != nil && t.ID == rootID && t.ParentID == nil && t.Status != types.DepartmentStatusDisabled {
			return true
		}
	}
	return false
}

// GetKBTierMeta implements access.KBMetaLookup on the knowledge base service
// so middleware/handler 的 KBRequest.TierLookup 断言可以直接取到层级元数据
// （design D3：同租户捷径对个人库不生效）。未接线时返回 not-ok，调用方保持旧行为。
func (s *knowledgeBaseService) GetKBTierMeta(
	ctx context.Context, kbID string,
) (access.KBMeta, bool, error) {
	if s == nil || s.tierMetaLookup == nil {
		return access.KBMeta{}, false, nil
	}
	return s.tierMetaLookup.GetKBTierMeta(ctx, kbID)
}

// RecordKBWriteDenied records a resource level write denial before the handler
// returns 403. No request body or knowledge content enters the audit details.
func (s *knowledgeBaseService) RecordKBWriteDenied(ctx context.Context, kbID string, kbTenantID uint64) {
	if s == nil || s.audit == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	details, _ := json.Marshal(map[string]interface{}{
		"kb_id": kbID, "kb_tenant_id": kbTenantID, "reason": "kb_write_permission_denied",
	})
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID: caller.TenantID, ActorUserID: caller.UserID,
		Action: types.AuditActionAccessDenied, Outcome: types.AuditOutcomeDenied,
		ScopeType: "knowledge_base", ScopeID: kbID, Details: types.JSON(details),
	}); err != nil {
		logger.Warnf(ctx, "KB write denial audit failed: kb=%s err=%v", kbID, err)
	}
}

// CheckOrgReadable implements access.KBOrgReadLookup：把分层门（冻结/借调/
// 分享/再分配/公司库可见性）暴露给 ResolveKB 的跨租户路径（任务68 联调
// 发现 detail/content API 与 agent 检索必须共用同一套组织读取门）。
// 门未接线时返回 false（调用方落回旧共享路径）。
func (s *knowledgeBaseService) CheckOrgReadable(
	ctx context.Context, kbID string, kbTenantID uint64,
) (bool, error) {
	if s == nil || s.enterpriseTierGate == nil {
		return false, nil
	}
	// Tier privacy is a hard veto even when a share/agent fallback exists.
	if s.enterpriseGates.Meta != nil {
		tierOnly := s.enterpriseGates
		tierOnly.ShareReadable = func(context.Context, string, uint64, types.OrgMemberRole) (bool, error) {
			return true, nil
		}
		allowed, _, err := tierOnly.CheckReadable(ctx, kbID, kbTenantID, types.OrgRoleViewer)
		if err != nil {
			return false, err
		}
		if !allowed {
			return false, access.ErrForbidden
		}
	}
	return s.enterpriseTierGate.CheckReadableForKB(ctx, kbID, kbTenantID, types.OrgRoleViewer)
}

// WireEnterpriseTierGate 是容器装配入口：构造真实分层门（db 元数据查询 +
// 协议开关 + 共享判定）并注入 knowledgeBaseService；同时注入审批放行判定
// （A3：批准后的跨租户读取在检索入口生效）。由 container.Invoke 调用。
// kbShareService 为 nil 时门不生效（向后兼容）。
func WireEnterpriseTierGate(
	svc interfaces.KnowledgeBaseService,
	db *gorm.DB,
	kbShareService interfaces.KBShareService,
	audit interfaces.AuditLogService,
	memberService interfaces.TenantMemberService,
) {
	if kbShareService == nil {
		return
	}
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	metaRepo := repository.NewEnterpriseTierMetaRepository(db)
	if audit != nil {
		kbs.audit = audit
	}
	requestsRepo := repository.NewKBAccessRequestRepository(db)
	kbs.SetKBAccessGrantChecker(&kbAccessGrantAdapter{repo: requestsRepo})
	// 任务35/A35：agent all 模式需要枚举调用者已批准的授权库。
	kbs.SetKBAccessRequestRepository(requestsRepo)
	// 任务20/A10：跨部门/跨层级授权读取要留痕。
	// 记录在「审批放行」这一分支而不是请求创建处，因为真正值得审计的是
	// **实际发生的越权读取**，而不是"某人提交了申请"（后者已有通知与申请表）。
	kbs.SetGrantReadAuditor(func(ctx context.Context, userID, kbID string, kbTenantID uint64) {
		if audit == nil {
			return
		}
		caller := types.CallerFromContext(ctx)
		details, err := json.Marshal(map[string]interface{}{
			"kb_id":        kbID,
			"kb_tenant_id": kbTenantID,
			"via":          "approved_access_request",
		})
		if err != nil {
			return
		}
		if err := audit.Log(ctx, &types.AuditLog{
			TenantID:     caller.TenantID,
			ActorUserID:  userID,
			TargetUserID: userID,
			Action:       types.AuditActionKBAccessGranted,
			ScopeType:    "knowledge_base",
			ScopeID:      kbID,
			Outcome:      types.AuditOutcomeSuccess,
			Details:      types.JSON(details),
		}); err != nil {
			logger.Warnf(ctx, "kb grant read audit failed: kb=%s err=%v", kbID, err)
		}
	})
	freeze := newOrgFreezeGate(db, memberService)
	// 阶段 1d（任务63/64/A56/A58）：借调/分享/再分配授权的统一读取门。
	grantsRepo := repository.NewKBAccessGrantRepository(db)
	// 任务73/A65：知识库列表也要按授权聚合（借调/分享的库出现在列表里）。
	kbs.kbGrantRepo = grantsRepo
	// 阶段 1d（任务65/A59②）：公司库可见性判定用。
	companyTenantRepo := repository.NewTenantRepository(db)
	kbs.tenantRepo = companyTenantRepo
	metaLookup := &tierMetaLookupAdapter{repo: metaRepo}
	gates := access.EnterpriseGates{
		Meta: metaLookup,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			caller := types.CallerFromContext(ctx)
			meta, found, err := metaLookup.GetKBTierMeta(ctx, kbID)
			if err != nil || !found || meta.TenantID != kbTenantID {
				return false, err
			}
			// Preserve R26's evaluation allowlist: eval scene always checks the
			// explicit KB list before any daily company-supervisor branch.
			evalContext := types.SceneFromContext(ctx) == types.SceneEval ||
				ctx.Value(types.EvalSuperviseKBsContextKey) != nil
			if types.SceneFromContext(ctx) == types.SceneEval && meta.Hierarchy == types.KBHierarchyDepartment &&
				caller.TenantID != kbTenantID &&
				(!types.IsEvalSupervised(ctx, kbID) || !evalContext) {
				return false, access.ErrForbidden
			}
			if evalContext && meta.Hierarchy == types.KBHierarchyDepartment &&
				caller.TenantID != kbTenantID {
				if required == types.OrgRoleViewer && types.IsEvalSupervised(ctx, kbID) &&
					(caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner) {
					root, rootErr := companyTenantRepo.GetTenantByID(ctx, caller.TenantID)
					department, deptErr := companyTenantRepo.GetTenantByID(ctx, kbTenantID)
					if rootErr == nil && deptErr == nil && root != nil && department != nil && root.ParentID == nil &&
						department.ParentID != nil && *department.ParentID == root.ID &&
						department.Status == types.DepartmentStatusActive && !freeze.frozen(ctx, kbTenantID) &&
						freeze.companyAdmin(ctx, caller.UserID, root.ID) {
						return true, nil
					}
				}
				return false, access.ErrForbidden
			}
			// 阶段 1d（任务59/A52⑤⑦）：停用部门的知识库对任何人冻结——
			// 先于同租户捷径判定，否则原部门成员借 caller.TenantID==kbTenantID
			// 直通。公司管理者例外（A60③，用于确认与恢复）。
			if freeze.frozen(ctx, kbTenantID) {
				if required == types.OrgRoleViewer && meta.Hierarchy == types.KBHierarchyDepartment &&
					freeze.bypass(ctx, caller.UserID, kbTenantID) {
					return true, nil
				}
				return false, access.ErrForbidden
			}
			// 同租户 → 放行（ResolveKB 的 Admin 捷径语义）
			if caller.TenantID == kbTenantID {
				return true, nil
			}
			// 阶段 1d（任务63/64）：借调/分享/再分配授权放行——
			//   ① 授给个人的授权（borrow-self / share / assign）；
			//   ② 借到本部门的授权（grantee_tenant_id=借入部门）：在再分配
			//      给成员之前，由该部门管理者（caller.Role 为 admin/owner）管理。
			// 到期与撤销在仓库层的 active 过滤里（A56⑨/A58④：立即/到期失效）。
			if caller.UserID != "" {
				if ok, gErr := grantsRepo.HasActiveGrantForUser(ctx, caller.UserID, kbID); gErr == nil && ok {
					return true, nil
				}
			}
			if caller.TenantID != 0 &&
				(caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner) {
				if ok, gErr := grantsRepo.HasActiveGrantForTenant(ctx, caller.TenantID, kbID); gErr == nil && ok {
					return true, nil
				}
			}
			// 阶段 1d（任务65/A59②）：公司库全公司可见——根租户的 enterprise
			// 层级库对所有部门成员开放（跨租户读）。不受冻结影响（公司库
			// 不属于任何部门）。
			if meta, ok, mErr := metaLookup.GetKBTierMeta(ctx, kbID); mErr == nil && ok &&
				meta.Hierarchy == types.KBHierarchyEnterprise {
				if kbTenant, tErr := companyTenantRepo.GetTenantByID(ctx, kbTenantID); tErr == nil &&
					kbTenant != nil && kbTenant.ParentID == nil {
					return true, nil
				}
			}
			// R27 / D-1 A: daily supervision is read-only and belongs to this
			// company's active root owner/admin. Evaluation was narrowed above.
			if required == types.OrgRoleViewer && meta.Hierarchy == types.KBHierarchyDepartment &&
				(caller.Role == types.TenantRoleAdmin || caller.Role == types.TenantRoleOwner) {
				department, err := companyTenantRepo.GetTenantByID(ctx, kbTenantID)
				root, rootErr := companyTenantRepo.GetTenantByID(ctx, caller.TenantID)
				if err == nil && rootErr == nil && root != nil && root.ParentID == nil &&
					department != nil && department.ParentID != nil &&
					*department.ParentID == caller.TenantID && department.Status == types.DepartmentStatusActive &&
					freeze.companyAdmin(ctx, caller.UserID, root.ID) {
					return true, nil
				}
			}
			// 跨租户 → 走 kb_shares 组织共享判定（NotFound = 无权限）
			if err := access.AuthorizeKBAccess(ctx, kbShareService,
				[]*types.KnowledgeBase{{ID: kbID, TenantID: kbTenantID}}); err == nil {
				return true, nil
			}
			// A3：已批准的跨租户读取授权（含过期判定）同样放行
			if caller.UserID != "" {
				if granted, gErr := requestsRepo.HasApprovedGrant(ctx, caller.UserID, kbID); gErr == nil && granted {
					return true, nil
				}
			}
			return false, nil
		},
		Agreement: &tierAgreementGateAdapter{repo: metaRepo},
		// 阶段 1d（任务64/A58③）：个人库层级规则的授权豁免——被分享人可读。
		UserGrantReadable: func(ctx context.Context, userID, kbID string) (bool, error) {
			return grantsRepo.HasActiveGrantForUser(ctx, userID, kbID)
		},
	}
	kbs.SetEnterpriseTierGate(gates)
	// 阶段 1d（design D3）：给 ResolveKB 的同租户捷径提供层级元数据，
	// 拦住"部门内其他人的个人库"直接授 Admin。
	kbs.tierMetaLookup = metaLookup
	// 任务33/A32：写判定复用同一套读门（写 ⊆ 读）。
	kbs.enterpriseGates = gates
}

// ListSupervisedDepartmentKBs enumerates only direct children of the caller's
// root. Every candidate passes the content gate, including agreement and eval
// checks. It neither creates grants in the database nor includes personal KBs.
func (s *knowledgeBaseService) ListSupervisedDepartmentKBs(ctx context.Context) ([]*types.KnowledgeBase, error) {
	caller := types.CallerFromContext(ctx)
	if s.tenantRepo == nil || s.enterpriseTierGate == nil || caller.UserID == "" ||
		(caller.Role != types.TenantRoleOwner && caller.Role != types.TenantRoleAdmin) {
		return nil, nil
	}
	root, err := s.tenantRepo.GetTenantByID(ctx, caller.TenantID)
	if err != nil || root == nil || root.ParentID != nil {
		return nil, err
	}
	departments, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, err
	}
	var visible []*types.KnowledgeBase
	for _, department := range departments {
		if department == nil || department.ParentID == nil || *department.ParentID != root.ID ||
			department.Status != types.DepartmentStatusActive {
			continue
		}
		kbs, err := s.repo.ListKnowledgeBasesByTenantID(ctx, department.ID)
		if err != nil {
			return nil, err
		}
		for _, kb := range kbs {
			if kb == nil || kb.Hierarchy != types.KBHierarchyDepartment || kb.IsTemporary {
				continue
			}
			allowed, err := s.CheckOrgReadable(ctx, kb.ID, kb.TenantID)
			if err != nil || !allowed {
				continue
			}
			visible = append(visible, kb)
		}
	}
	return visible, nil
}

// WireEnterpriseKBHierarchyGate 阶段 1d（任务60/A53）：把建库层级白名单门
// 接进 knowledgeBaseService。由 container.Invoke 调用；settings/memberService
// 缺省时门不生效（保持历史默认 department）。
func WireEnterpriseKBHierarchyGate(
	svc interfaces.KnowledgeBaseService,
	db *gorm.DB,
	settings interfaces.SystemSettingService,
	memberService interfaces.TenantMemberService,
) {
	kbs, ok := svc.(*knowledgeBaseService)
	if !ok {
		return
	}
	kbs.orgIdentityGate = newOrgIdentityGate(db, memberService, settings)
	if shares, ok := kbs.kbShareService.(*kbShareService); ok {
		shares.companyGate = kbs.orgIdentityGate
	}
}

// authorizeKBAccessWithTiers = authorizeKBAccess + 企业审批放行 + 分层判定。
// 上游共享/组织授权失败时，若调用者持有全部目标库的有效审批授权（A3，
// HasApprovedGrant 含过期判定）则放行到分层判定；随后再过层级与敏感库门。
// 被拦的库返回 NotFound，沿用 AuthorizeKBAccess 的防枚举语义（不泄露库的
// 存在性）——A2/A4 红线。出错（元数据查询失败等）按内部错误处理，
// 绝不放行（fail-closed）。
//
// 任务86/A71③⑤：组织共享判定（AuthorizeKBAccess）只认 shares/授权，不认
// 「根租户 enterprise 层级库全公司可见」（A59②/A65 的分支在分层门里）。
// 部门成员问公司库时，组织授权先失败、分层门才是唯一认识这条分支的门——
// 所以组织授权失败后必须继续落到分层门（它自身 fail-closed：无授权且非
// 公司库照样拒绝），而不是先被 allKBsGranted 短路。分层门未接线时保持
// 旧行为（组织授权说了算）。
func (s *knowledgeBaseService) authorizeKBAccessWithTiers(
	ctx context.Context,
	kbs []*types.KnowledgeBase,
) error {
	orgErr := s.authorizeKBAccess(ctx, kbs)
	if orgErr == nil {
		// 组织授权通过（同租户/共享/授权）：照旧过分层门（冻结/敏感库）。
		return s.checkTierGate(ctx, kbs)
	}
	if s.allKBsGranted(ctx, kbs) {
		// A3：调用者持有全部目标库的有效审批授权 → 放行到分层门。
		return s.checkTierGate(ctx, kbs)
	}
	if s.enterpriseTierGate == nil {
		// 门未接线（上游既有测试/部署）：保持旧行为，组织授权说了算。
		return orgErr
	}
	// 组织授权失败但门已接线：落到分层门做最终判定（fail-closed）。
	return s.checkTierGate(ctx, kbs)
}

// checkTierGate 对每个目标库过企业分层门（冻结/借调/分享/公司库可见性）。
// 任意一门拒绝 → NotFound（防枚举语义）；查询出错 → 内部错误，绝不放行。
func (s *knowledgeBaseService) checkTierGate(
	ctx context.Context,
	kbs []*types.KnowledgeBase,
) error {
	if s.enterpriseTierGate == nil {
		return nil
	}
	for _, kb := range kbs {
		allowed, gateErr := s.enterpriseTierGate.CheckReadableForKB(
			ctx, kb.ID, kb.TenantID, types.OrgRoleViewer)
		if gateErr != nil {
			return apperrors.NewInternalServerError("failed to verify knowledge base tier access")
		}
		if !allowed {
			return apperrors.NewNotFoundError("knowledge base not found")
		}
	}
	return nil
}

// allKBsGranted 检查调用者是否对全部目标库持有有效审批授权（A3 放行）。
// 无 checker、无调用者身份或查询出错时一律 false（fail-closed）。
func (s *knowledgeBaseService) allKBsGranted(
	ctx context.Context, kbs []*types.KnowledgeBase,
) bool {
	if s.kbAccessGrants == nil {
		return false
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return false
	}
	ids := make([]string, 0, len(kbs))
	for _, kb := range kbs {
		ids = append(ids, kb.ID)
	}
	granted, err := s.kbAccessGrants.AllGranted(ctx, caller.UserID, ids)
	if err != nil {
		return false
	}
	if granted && s.grantReadAuditor != nil {
		// 只有云「全部放行」时才算一次授权读取；这里逐库记便于按库审计。
		for _, kb := range kbs {
			s.grantReadAuditor(ctx, caller.UserID, kb.ID, kb.TenantID)
		}
	}
	return granted
}

// AuthorizeCallerKBRead checks whether the caller on `ctx` has read permission on `kbID`
// across own-tenant, organization shares, approved borrow grants, and enterprise tier rules (Task 220 / A126).
func (s *knowledgeBaseService) AuthorizeCallerKBRead(ctx context.Context, kbID string) error {
	if s == nil || kbID == "" {
		return apperrors.NewForbiddenError("knowledge base access denied")
	}
	kbs, err := s.repo.GetKnowledgeBaseByIDs(ctx, []string{kbID})
	if err != nil || len(kbs) == 0 || kbs[0] == nil {
		return apperrors.NewForbiddenError("knowledge base not found")
	}
	kb := kbs[0]
	// Personal KB strict isolation when tierMetaLookup / enterpriseTierGate is not wired in unit tests:
	if kb.Hierarchy == types.KBHierarchyPersonal {
		caller := types.CallerFromContext(ctx)
		if caller.UserID == "" || (kb.CreatorID != "" && kb.CreatorID != caller.UserID) {
			if !s.allKBsGranted(ctx, kbs) && (s.enterpriseTierGate == nil) {
				return apperrors.NewForbiddenError("personal knowledge base access denied")
			}
		}
	}
	return s.authorizeKBAccessWithTiers(ctx, kbs)
}

// ResolveOfficeKBReadAuthorizer adapts KnowledgeBaseService to OfficeKBReadAuthorizer without anonymous assertions.
func ResolveOfficeKBReadAuthorizer(svc interfaces.KnowledgeBaseService) OfficeKBReadAuthorizer {
	if a, ok := svc.(OfficeKBReadAuthorizer); ok {
		return a
	}
	return nil
}
