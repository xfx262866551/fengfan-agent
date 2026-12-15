package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 文档工作流服务（阶段2）：起草 → 人审 → 下发。
//
// 「未审不得下发」的强制点在 Publish/Export 两个入口：它们只认
// 最新版本 status=approved，改出新的草稿会立刻让旧的审批失效。
// 审批人与作者必须不同（职责分离），管理员也不能自批。

var (
	// ErrDocNotFound 文档不存在（或不属于本租户）。
	ErrDocNotFound = errors.New("document workflow: not found")
	// ErrDocInvalid 入参/状态不合法。
	ErrDocInvalid = errors.New("document workflow: invalid state")
	// ErrDocForbidden 当前用户无权执行该操作。
	ErrDocForbidden = errors.New("document workflow: forbidden")
	// ErrDocNotApproved 最新版本未通过审批，拒绝下发。
	ErrDocNotApproved = errors.New("document workflow: the current version is not approved")
)

// DocumentWorkflowService manages the draft → review → publish lifecycle.
type DocumentWorkflowService interface {
	Create(ctx context.Context, in types.DocumentWorkflowDraftInput) (*types.DocumentWorkflowDetail, error)
	List(ctx context.Context, limit int) ([]*types.DocumentWorkflow, error)
	// ListForScope 按「审批视角」列文档（任务127 返工）：targetTenantID>0 且
	// 不是调用者本租户时，必须落在 reviewScopes 内，否则 ErrDocForbidden；
	// scopeAll=true（总公司管理员）聚合总公司 + 全部下属部门的文档。
	ListForScope(
		ctx context.Context, targetTenantID uint64, scopeAll bool, limit int,
	) ([]*types.DocumentWorkflow, error)
	Get(ctx context.Context, id string) (*types.DocumentWorkflowDetail, error)
	// SaveDraft appends a manually written version.
	SaveDraft(ctx context.Context, id string, in types.DocumentWorkflowDraftInput) (*types.DocumentWorkflowDetail, error)
	// Generate appends an AI-drafted version using the selected/tenant model.
	Generate(ctx context.Context, id string, in types.DocumentWorkflowDraftInput) (*types.DocumentWorkflowDetail, error)
	Submit(ctx context.Context, id string) (*types.DocumentWorkflowDetail, error)
	// Review approves or rejects the latest in-review version. Four eyes:
	// the reviewer must not be the version's author.
	Review(ctx context.Context, id string, approve bool, comment string) (*types.DocumentWorkflowDetail, error)
	Publish(ctx context.Context, id string) (*types.DocumentWorkflowDetail, error)
	// Export returns the approved content only; it never returns a draft.
	Export(ctx context.Context, id string) (*types.DocumentWorkflowVersion, error)
}

// NewDocumentWorkflowService constructs the service.
func NewDocumentWorkflowService(
	repo repository.DocumentWorkflowRepository,
	models interfaces.ModelService,
	audit interfaces.AuditLogService,
	tenants interfaces.TenantService,
) DocumentWorkflowService {
	return newDocumentWorkflowService(repo, models, audit, tenants)
}

func newDocumentWorkflowService(
	repo repository.DocumentWorkflowRepository,
	models interfaces.ModelService,
	audit interfaces.AuditLogService,
	tenants interfaces.TenantService,
) *documentWorkflowService {
	return &documentWorkflowService{repo: repo, models: models, audit: audit, tenants: tenants}
}

type documentWorkflowService struct {
	repo               repository.DocumentWorkflowRepository
	models             interfaces.ModelService
	audit              interfaces.AuditLogService
	tenants            interfaces.TenantService
	settings           interfaces.SystemSettingService
	userRepo           interfaces.UserRepository
	approvalDispatcher IMApprovalCardDispatcher
	// presence 是任务180/A91 的态势上报（nil = 未接线）。只上报动作类型，
	// 公文标题/正文不进态势系统。
	presence OfficePresenceReporter
}

// SetSystemSettings 注入系统设置以启用阶段 1c 输入/输出安全护栏（任务222/P1-19）。
func (s *documentWorkflowService) SetSystemSettings(settings interfaces.SystemSettingService) {
	if s != nil {
		s.settings = settings
	}
}

// WithOfficePresence 装配态势上报（任务180/A91）。
func (s *documentWorkflowService) WithOfficePresence(r OfficePresenceReporter) {
	if s == nil {
		return
	}
	s.presence = r
}

// reportPresence 是 nil 安全的上报辅助。
func (s *documentWorkflowService) reportPresence(
	ctx context.Context, kind types.OfficePresenceEventKind, outcome string,
) {
	if s == nil || s.presence == nil {
		return
	}
	caller, err := docCaller(ctx)
	if err != nil {
		return
	}
	s.presence.Report(ctx, types.OfficePresenceReport{
		UserID: caller.UserID, TenantID: caller.TenantID,
		Kind: kind, Outcome: outcome,
	})
}

// SetUserRepository 注入用户仓储以解析申请人真实姓名（任务159/A85）。
func (s *documentWorkflowService) SetUserRepository(r interfaces.UserRepository) {
	s.userRepo = r
}

// SetApprovalCardDispatcher 注入交互式审批卡片分发器（任务159/A85，best-effort）。
func (s *documentWorkflowService) SetApprovalCardDispatcher(d IMApprovalCardDispatcher) {
	s.approvalDispatcher = d
}

// companyRootTenantID 返回公司根租户 ID（任务116/A67②）；无根租户回退 0。
func (s *documentWorkflowService) companyRootTenantID(ctx context.Context) uint64 {
	if s.tenants == nil {
		return 0
	}
	if root, err := s.tenants.GetCompanyRootTenant(ctx); err == nil && root != nil {
		return root.ID
	}
	return 0
}

// reviewScopes 返回审批人可用的租户范围（任务116/A67②）：公司根租户的
// Admin/Owner 可以跨本公司下属部门子租户读取与审批（部门唯一管理者写的稿
// 由公司管理员批，解开「自己不能批自己」的死锁）；其他调用者只能在本租户内。
// 系统管理员同样放行（与模型配置/外部数据源的公司级写路径同口径）。
func (s *documentWorkflowService) reviewScopes(
	ctx context.Context, caller types.Caller,
) []uint64 {
	scopes := []uint64{caller.TenantID}
	if !docIsAdmin(caller.Role) && !types.IsSystemAdminFromContext(ctx) {
		return scopes
	}
	if s.tenants == nil {
		return scopes
	}
	tenants, err := s.tenants.ListTenants(ctx)
	if err != nil {
		return scopes
	}
	for _, t := range tenants {
		if t == nil || t.ParentID == nil || *t.ParentID != caller.TenantID {
			continue
		}
		// P1-B：停用部门不纳入跨部门审查范围，避免公司管理员无意间看到/操作冻结部门的公文。
		if t.Status == types.DepartmentStatusDisabled {
			continue
		}
		scopes = append(scopes, t.ID)
	}
	return scopes
}

func docCaller(ctx context.Context) (types.Caller, error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" {
		return caller, ErrDocForbidden
	}
	return caller, nil
}

func docIsAdmin(role types.TenantRole) bool {
	return role.HasPermission(types.TenantRoleAdmin)
}

func (s *documentWorkflowService) Create(
	ctx context.Context, in types.DocumentWorkflowDraftInput,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	if !caller.Role.HasPermission(types.TenantRoleContributor) {
		return nil, ErrDocForbidden
	}
	if err := in.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrDocInvalid, err.Error())
	}
	// 任务180/A91：起草开始/结束上报（只报动作，标题正文不进态势）。
	s.reportPresence(ctx, types.PresenceEventDraftStart, "")
	now := time.Now()
	w := &types.DocumentWorkflow{
		// ID 必须在构造版本前定下来：版本的 workflow_id 要指向它，
		// 而 GORM 的 BeforeCreate 只会在 Create 时才补 ID。
		ID:       uuid.NewString(),
		TenantID: caller.TenantID, OwnerUserID: caller.UserID,
		Title: strings.TrimSpace(in.Title), DocType: in.DocType,
		Requirements: in.Requirements, ModelID: strings.TrimSpace(in.ModelID),
		Status: types.DocWorkflowDraft, CurrentVersion: 1,
		CreatedAt: now, UpdatedAt: now,
	}
	v := &types.DocumentWorkflowVersion{
		WorkflowID: w.ID, TenantID: w.TenantID, Version: 1,
		Content: in.Content, Note: "initial", Status: types.DocVersionDraft,
		AuthorUserID: caller.UserID, CreatedAt: now,
	}
	if err := s.repo.Create(ctx, w, v); err != nil {
		s.reportPresence(ctx, types.PresenceEventDraftEnd, "failed")
		return nil, err
	}
	s.logAudit(ctx, w, types.AuditActionDocWorkflowCreated, map[string]any{
		"doc_type": w.DocType, "version": v.Version,
	})
	s.reportPresence(ctx, types.PresenceEventDraftEnd, "success")
	return &types.DocumentWorkflowDetail{Workflow: w, Versions: []*types.DocumentWorkflowVersion{v}}, nil
}

func (s *documentWorkflowService) List(
	ctx context.Context, limit int,
) ([]*types.DocumentWorkflow, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	owner := caller.UserID
	if docIsAdmin(caller.Role) {
		// 管理员要看全租户的待审文档，否则人审节点会卡在「找不到」。
		owner = ""
	}
	return s.repo.List(ctx, caller.TenantID, owner, limit)
}

// ListForScope 是「审批部门视角」的列表入口（任务127 返工 P0-1）。
//
// 三种形态：
//  1. scopeAll=true（前端 ?scope=all）：总公司管理员聚合总公司 + 全部下属
//     部门；非管理员退化为「只看自己租户」——他们本来就没有下属部门。
//  2. targetTenantID>0：指定某个租户视角。跨租户时必须在 reviewScopes 内
//     （总公司 Admin/Owner 可看下属部门），否则 ErrDocForbidden（403），
//     防止部门 A 的管理员拿 /tenants/B 偷看部门 B 的公文。
//  3. 其余（targetTenantID==0 或等于本租户）：等价于 List。
func (s *documentWorkflowService) ListForScope(
	ctx context.Context, targetTenantID uint64, scopeAll bool, limit int,
) ([]*types.DocumentWorkflow, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	owner := caller.UserID
	if docIsAdmin(caller.Role) {
		owner = ""
	}
	scopes := s.reviewScopes(ctx, caller)

	if scopeAll {
		// 聚合视图只对公司管理员有意义：非管理员 scopes 只有自身。
		merged := make([]*types.DocumentWorkflow, 0, 32)
		for _, tenantID := range scopes {
			rows, listErr := s.repo.List(ctx, tenantID, owner, limit)
			if listErr != nil {
				return nil, listErr
			}
			merged = append(merged, rows...)
		}
		sortWorkflowsByUpdatedDesc(merged)
		if limit > 0 && len(merged) > limit {
			merged = merged[:limit]
		}
		return merged, nil
	}

	if targetTenantID != 0 && targetTenantID != caller.TenantID {
		if !uint64InSlice(scopes, targetTenantID) {
			return nil, ErrDocForbidden
		}
		// P1-B：指定跨部门查看时也检查目标部门是否停用。
		if s.tenants != nil {
			if t, err := s.tenants.GetTenantByID(ctx, targetTenantID); err == nil &&
				t != nil && t.ParentID != nil && t.Status == types.DepartmentStatusDisabled {
				return nil, ErrDocForbidden
			}
		}
		return s.repo.List(ctx, targetTenantID, owner, limit)
	}
	return s.repo.List(ctx, caller.TenantID, owner, limit)
}

// sortWorkflowsByUpdatedDesc 按 updated_at 倒序（聚合多租户后统一排序）。
func sortWorkflowsByUpdatedDesc(rows []*types.DocumentWorkflow) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i] == nil || rows[j] == nil {
			return false
		}
		return rows[i].UpdatedAt.After(rows[j].UpdatedAt)
	})
}

// uint64InSlice 判断 v 是否在 list 中。
func uint64InSlice(list []uint64, v uint64) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func (s *documentWorkflowService) Get(
	ctx context.Context, id string,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	// 任务116/A67②：公司管理员按 reviewScopes 读（审批前要看下属部门的稿）。
	w, latest, err := s.loadLatestInScopes(ctx, s.reviewScopes(ctx, caller), id)
	if err != nil {
		return nil, err
	}
	_ = latest
	if w.OwnerUserID != caller.UserID && !docIsAdmin(caller.Role) {
		// 不区分「不存在」与「不属于你」，避免枚举他人文档。
		return nil, ErrDocNotFound
	}
	versions, err := s.repo.ListVersions(ctx, w.TenantID, id)
	if err != nil {
		return nil, err
	}
	return &types.DocumentWorkflowDetail{Workflow: w, Versions: versions}, nil
}

func (s *documentWorkflowService) SaveDraft(
	ctx context.Context, id string, in types.DocumentWorkflowDraftInput,
) (*types.DocumentWorkflowDetail, error) {
	return s.writeVersion(ctx, id, in, false)
}

func (s *documentWorkflowService) Generate(
	ctx context.Context, id string, in types.DocumentWorkflowDraftInput,
) (*types.DocumentWorkflowDetail, error) {
	return s.writeVersion(ctx, id, in, true)
}

func (s *documentWorkflowService) writeVersion(
	ctx context.Context, id string, in types.DocumentWorkflowDraftInput, generate bool,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	// 任务127 返工：与审批/发布同口径——公司管理员可在 reviewScopes 内改下属
	// 部门草稿（作者锁与「审核中锁定」两条铁律仍然生效）。
	w, _, err := s.loadLatestInScopes(ctx, s.reviewScopes(ctx, caller), id)
	if err != nil {
		return nil, err
	}
	if w.OwnerUserID != caller.UserID && !docIsAdmin(caller.Role) {
		return nil, ErrDocNotFound
	}
	// 审核中锁定内容：否则作者可以在审批人读稿时换掉正文。
	if w.Status == types.DocWorkflowInReview {
		return nil, fmt.Errorf("%w: the document is under review", ErrDocInvalid)
	}
	content := in.Content
	note := strings.TrimSpace(in.Note)
	if generate {
		modelID := strings.TrimSpace(in.ModelID)
		if modelID == "" {
			modelID = w.ModelID
		}
		draftW := *w
		if strings.TrimSpace(in.Requirements) != "" {
			draftW.Requirements = in.Requirements
		}
		generated, usedModel, err := s.generateDraft(ctx, &draftW, modelID)
		if err != nil {
			return nil, err
		}
		w.Requirements = draftW.Requirements
		content = generated
		if modelID == "" {
			w.ModelID = usedModel
		}
		if note == "" {
			note = "ai draft"
		}
	} else if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("%w: content is required", ErrDocInvalid)
	} else if note == "" {
		note = "manual edit"
	}
	now := time.Now()
	v := &types.DocumentWorkflowVersion{
		WorkflowID: w.ID, TenantID: w.TenantID, Version: w.CurrentVersion + 1,
		Content: content, Note: note, Status: types.DocVersionDraft,
		AuthorUserID: caller.UserID, CreatedAt: now,
	}
	if err := s.repo.WriteVersion(ctx, w, v); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: the document changed or is under review", ErrDocInvalid)
		}
		return nil, err
	}
	if generate {
		s.logAudit(ctx, w, types.AuditActionDocDraftGenerated, map[string]any{
			"version": v.Version, "model_id": w.ModelID, "chars": len([]rune(v.Content)),
		})
	}
	versions, err := s.repo.ListVersions(ctx, w.TenantID, w.ID)
	if err != nil {
		return nil, err
	}
	return &types.DocumentWorkflowDetail{Workflow: w, Versions: versions}, nil
}

func (s *documentWorkflowService) Submit(
	ctx context.Context, id string,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	w, latest, err := s.loadLatestInScopes(ctx, s.reviewScopes(ctx, caller), id)
	if err != nil {
		return nil, err
	}
	if w.OwnerUserID != caller.UserID && !docIsAdmin(caller.Role) {
		return nil, ErrDocNotFound
	}
	if latest.Status != types.DocVersionDraft {
		return nil, fmt.Errorf("%w: only a draft can be submitted", ErrDocInvalid)
	}
	if strings.TrimSpace(latest.Content) == "" {
		return nil, fmt.Errorf("%w: the draft is empty", ErrDocInvalid)
	}
	latest.Status = types.DocVersionInReview
	ok, err := s.repo.SubmitVersion(ctx, w.TenantID, latest.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: the version changed meanwhile", ErrDocInvalid)
	}
	// SubmitVersion atomically transitions both document_workflow_versions and document_workflows
	// inside a single CAS-guarded transaction; do NOT issue a second non-transactional repo.Update.
	w.Status = types.DocWorkflowInReview
	w.UpdatedAt = time.Now().UTC()
	s.logAudit(ctx, w, types.AuditActionDocSubmitted, map[string]any{
		"version": latest.Version, "author": latest.AuthorUserID,
	})
	// 任务180/A91：提交审批 = 等待审批态（看板显示「待验收」）。
	s.reportPresence(ctx, types.PresenceEventApprovalStart, "pending")
	if s.approvalDispatcher != nil {
		applicantName := resolveApprovalApplicantName(ctx, latest.AuthorUserID, s.userRepo)
		summary := fmt.Sprintf("公文《%s》v%d 已送审，请审批", w.Title, latest.Version)
		if dErr := s.approvalDispatcher.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
			ApprovalType:  types.IMApprovalTypeDocumentWorkflow,
			BusinessID:    w.ID,
			TenantID:      w.TenantID,
			Title:         "公文审批提醒",
			Summary:       summary,
			ApplicantName: applicantName,
		}); dErr != nil {
			logger.Warnf(ctx, "Document workflow card dispatch failed (non-blocking): id=%s err=%v", w.ID, dErr)
		}
	}
	return s.detail(ctx, caller, w)
}

func (s *documentWorkflowService) Review(
	ctx context.Context, id string, approve bool, comment string,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	if !docIsAdmin(caller.Role) {
		return nil, ErrDocForbidden
	}
	// 任务116/A67②：公司根租户 Admin/Owner 可跨本公司下属部门子租户审批
	// （部门唯一管理者写的稿由公司管理员批）；普通部门 Admin 仍只限本部门。
	scopes := s.reviewScopes(ctx, caller)
	w, latest, err := s.loadLatestInScopes(ctx, scopes, id)
	if err != nil {
		return nil, err
	}
	if latest.Status != types.DocVersionInReview {
		return nil, fmt.Errorf("%w: the latest version is not under review", ErrDocInvalid)
	}
	// 职责分离：作者不能批准自己的稿子（即使他是管理员/所有者）。
	if latest.AuthorUserID == caller.UserID {
		return nil, fmt.Errorf("%w: the author cannot review their own document", ErrDocForbidden)
	}
	status := types.DocVersionRejected
	action := types.AuditActionDocRejected
	w.Status = types.DocWorkflowRejected
	if approve {
		status = types.DocVersionApproved
		action = types.AuditActionDocApproved
		w.Status = types.DocWorkflowApproved
	}
	now := time.Now().UTC()
	ok, err := s.repo.ReviewVersion(ctx, w.TenantID, latest.ID, status,
		caller.UserID, strings.TrimSpace(comment), now)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%w: the version changed meanwhile", ErrDocInvalid)
	}
	// ReviewVersion atomically transitions both document_workflow_versions and document_workflows
	// inside a single CAS-guarded transaction; do NOT issue a second non-transactional repo.Update.
	w.UpdatedAt = now
	s.logAudit(ctx, w, action, map[string]any{
		"version": latest.Version, "reviewer": caller.UserID,
		"comment": clipRunes(strings.TrimSpace(comment), 300),
	})
	return s.detail(ctx, caller, w)
}

func (s *documentWorkflowService) Publish(
	ctx context.Context, id string,
) (*types.DocumentWorkflowDetail, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	// 任务127 返工：总公司管理员批准了下属部门的稿子后要能在这里下发。
	// 仅按单租户查询会让跨部门发布直接 404，必须同审批口径走 reviewScopes。
	w, latest, err := s.loadLatestInScopes(ctx, s.reviewScopes(ctx, caller), id)
	if err != nil {
		return nil, err
	}
	if w.OwnerUserID != caller.UserID && !docIsAdmin(caller.Role) {
		return nil, ErrDocNotFound
	}
	if latest.Status != types.DocVersionApproved {
		return nil, ErrDocNotApproved
	}
	w.Status = types.DocWorkflowPublished
	if err := s.repo.Update(ctx, w); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrDocNotApproved
		}
		return nil, err
	}
	s.logAudit(ctx, w, types.AuditActionDocPublished, map[string]any{
		"version": latest.Version, "reviewer": latest.ReviewerUserID,
	})
	return s.detail(ctx, caller, w)
}

func (s *documentWorkflowService) Export(
	ctx context.Context, id string,
) (*types.DocumentWorkflowVersion, error) {
	caller, err := docCaller(ctx)
	if err != nil {
		return nil, err
	}
	// 任务127 返工：与 Publish 同口径——跨部门批完的稿子要能导出，否则
	// 总公司管理员的「批准 → 下发 → 导出」闭环在最后一步 404。
	w, latest, err := s.loadLatestInScopes(ctx, s.reviewScopes(ctx, caller), id)
	if err != nil {
		return nil, err
	}
	if w.OwnerUserID != caller.UserID && !docIsAdmin(caller.Role) {
		return nil, ErrDocNotFound
	}
	// 下发门禁：只有已审批的最新版本可以导出；草稿/驳回/审核中一律拒绝。
	if latest.Status != types.DocVersionApproved {
		return nil, ErrDocNotApproved
	}
	// 任务127：导出必须留痕（谁导出了哪一版），否则审批链最后一环无证据。
	s.logAudit(ctx, w, types.AuditActionDocExported, map[string]any{
		"version": latest.Version, "exporter": caller.UserID,
	})
	// The canvas saves Content directly. Keep the visible line and JSON metadata
	// identical, without changing the reviewed snapshot or masking an empty body.
	if SecurityWatermarkEnabled(ctx, s.settings) && strings.TrimSpace(latest.Content) != "" {
		export := *latest
		export.Watermark = documentExportWatermark(ctx, caller.UserID)
		export.Content = export.Watermark + "\n\n" + latest.Content
		return &export, nil
	}
	return latest, nil
}

func documentExportWatermark(ctx context.Context, userID string) string {
	identity := userID
	if user, _ := ctx.Value(types.UserContextKey).(*types.User); user != nil && user.ID == userID {
		if name := strings.TrimSpace(user.Username); name != "" {
			identity = name
		} else if email := strings.TrimSpace(user.Email); email != "" {
			identity = email
		}
	}
	// A display name must not introduce Markdown links, HTML or extra lines.
	identity = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune("@._-+", r) {
			return r
		}
		return ' '
	}, identity)
	identity = strings.Join(strings.Fields(identity), " ")
	if identity == "" {
		identity = userID
	}
	return fmt.Sprintf("【安全水印 · %s · %s】", identity, time.Now().UTC().Format(time.RFC3339))
}

// loadLatestInScopes 按 scopes 依次找（任务116/A67②）：普通调用者只有本
// 租户一个 scope；公司管理员追加下属部门子租户。租户外的 id 一律
// ErrDocNotFound——跨租户枚举仍然不可能。
func (s *documentWorkflowService) loadLatestInScopes(
	ctx context.Context, scopes []uint64, id string,
) (*types.DocumentWorkflow, *types.DocumentWorkflowVersion, error) {
	for _, tenantID := range scopes {
		w, err := s.repo.Get(ctx, tenantID, id)
		if err != nil || w == nil {
			continue
		}
		versions, err := s.repo.ListVersions(ctx, tenantID, id)
		if err != nil || len(versions) == 0 {
			continue
		}
		return w, versions[0], nil
	}
	return nil, nil, ErrDocNotFound
}

func (s *documentWorkflowService) detail(
	ctx context.Context, _ types.Caller, w *types.DocumentWorkflow,
) (*types.DocumentWorkflowDetail, error) {
	// 任务127 返工：按文档自身租户读版本历史。总公司管理员跨部门操作时
	// caller.TenantID 是根租户，用它查会把下属部门的版本全查成空列表。
	versions, err := s.repo.ListVersions(ctx, w.TenantID, w.ID)
	if err != nil {
		return nil, err
	}
	return &types.DocumentWorkflowDetail{Workflow: w, Versions: versions}, nil
}

// generateDraft calls the chat model with a doc-type-specific brief.
func (s *documentWorkflowService) generateDraft(
	ctx context.Context, w *types.DocumentWorkflow, modelID string,
) (string, string, error) {
	if s.models == nil {
		return "", "", fmt.Errorf("%w: the model service is unavailable", ErrDocInvalid)
	}
	if modelID == "" {
		// 没指定模型时取本租户第一个可用的对话模型；多租户下没有全局默认。
		modelID = s.firstChatModelID(ctx)
	}
	if modelID == "" {
		return "", "", fmt.Errorf(
			"%w: no chat model is available; configure one or pass model_id", ErrDocInvalid)
	}
	// 任务149/A75：公文起草记 doc_workflow，并让模型层代记用量。
	ctx = types.WithUsageScene(ctx, types.SceneDocWorkflow)
	ctx = types.WithChatMetering(ctx)
	brief := docDraftBrief(w)
	if gErr := CheckAgentInputGuardrail(ctx, s.settings, s.audit, brief, "doc_workflow", w.ID); gErr != nil {
		return "", "", gErr
	}
	model, err := s.models.GetChatModel(ctx, modelID)
	if err != nil || model == nil {
		return "", "", fmt.Errorf("%w: cannot load chat model %q", ErrDocInvalid, modelID)
	}
	resp, err := model.Chat(ctx, []chat.Message{
		{Role: "system", Content: docDraftSystemPrompt(w.DocType)},
		{Role: "user", Content: brief},
	}, &chat.ChatOptions{Temperature: 0.3})
	if err != nil {
		return "", "", fmt.Errorf("%w: draft generation failed: %s", ErrDocInvalid, err.Error())
	}
	content := strings.TrimSpace(resp.Content)
	if content == "" {
		return "", "", fmt.Errorf("%w: the model returned an empty draft", ErrDocInvalid)
	}
	content, _ = ApplyAgentOutputGuardrail(ctx, s.settings, s.audit, content, w.ID, "")
	return content, modelID, nil
}

func (s *documentWorkflowService) firstChatModelID(ctx context.Context) string {
	models, err := s.models.ListModels(ctx)
	if err != nil {
		return ""
	}
	for _, m := range models {
		if m == nil || m.DeletedAt.Valid || m.Status != types.ModelStatusActive {
			continue
		}
		if m.Type == types.ModelTypeKnowledgeQA {
			return m.ID
		}
	}
	return ""
}

func docDraftSystemPrompt(docType string) string {
	base := "你是企业文档写作助手。直接输出完整正文，不要解释写作过程，不要使用 Markdown 代码块包裹全文。"
	switch docType {
	case "gongwen":
		return base + "按中国党政机关公文格式（GB/T 9704 风格）组织：标题、主送机关、正文、落款与日期；语言庄重、条理清晰。"
	case "weekly":
		return base + "按周报组织：本周完成、问题与风险、下周计划；条目化，尽量给出可核对的数字。"
	case "report":
		return base + "按报告组织：背景/目标、现状与数据、分析、结论与建议；结论先行。"
	case "contract":
		return base + "按合同/协议组织：当事人、标的与范围、权利义务、价款与支付、违约与争议解决、签署栏；条款编号清晰。"
	}
	return base + "结构完整、层次清楚，适合企业内部分发。"
}

func docDraftBrief(w *types.DocumentWorkflow) string {
	var b strings.Builder
	fmt.Fprintf(&b, "标题：%s\n", w.Title)
	if strings.TrimSpace(w.Requirements) != "" {
		fmt.Fprintf(&b, "写作要求：\n%s\n", w.Requirements)
	}
	b.WriteString("请据此写出可直接进入审核的完整草稿。")
	return b.String()
}

func (s *documentWorkflowService) logAudit(
	ctx context.Context, w *types.DocumentWorkflow, action types.AuditAction, details map[string]any,
) {
	if s.audit == nil {
		return
	}
	var payload []byte
	if details != nil {
		payload, _ = json.Marshal(details)
	}
	// 任务127 返工：审计必须能追到人。此前 actor 一直空着，实库核对
	// audit_logs 时 doc.approved / doc.exported 的 actor_user_id 全是 NULL，
	// 「谁批的、谁导出的」只能从 details 里二次翻找。这里统一从上下文取。
	caller := types.CallerFromContext(ctx)
	entry := &types.AuditLog{
		TenantID: w.TenantID, ActorUserID: caller.UserID, ActorRole: string(caller.Role),
		Action: action, ScopeType: "document_workflow", ScopeID: w.ID,
		Outcome: types.AuditOutcomeSuccess, Details: types.JSON(payload),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "document workflow audit failed: action=%s err=%v", action, err)
	}
}
