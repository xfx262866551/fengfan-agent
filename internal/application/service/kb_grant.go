package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/outbox"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 借调/分享参数约束（A56①/A58②：最小 1 天，最大永久）。
const (
	kbGrantReasonMaxRunes = 512
	kbBorrowMaxBatch      = 50
)

// kbBorrowService implements interfaces.KBBorrowService.
type kbBorrowService struct {
	db                 *gorm.DB
	grants             *repository.KBAccessGrantRepository
	requests           *repository.KBBorrowRequestRepository
	tenantRepo         interfaces.TenantRepository
	memberSvc          interfaces.TenantMemberService
	settings           interfaces.SystemSettingService
	audit              interfaces.AuditLogService
	userSvc            interfaces.UserService
	approvalDispatcher IMApprovalCardDispatcher
	// outboxEnabled routes approval audit/notification through the
	// transactional outbox (P3-03); see kb_borrow_outbox.go.
	outboxEnabled bool
}

// SetApprovalCardDispatcher 注入交互式审批卡片分发器（任务159/A85，best-effort）。
func (s *kbBorrowService) SetApprovalCardDispatcher(d IMApprovalCardDispatcher) {
	s.approvalDispatcher = d
}

// NewKBBorrowService wires the borrow/share service.
func NewKBBorrowService(
	db *gorm.DB,
	settings interfaces.SystemSettingService,
	memberSvc interfaces.TenantMemberService,
	tenantRepo interfaces.TenantRepository,
	audit interfaces.AuditLogService,
	userSvc interfaces.UserService,
) interfaces.KBBorrowService {
	return newKBBorrowService(db, settings, memberSvc, tenantRepo, audit, userSvc)
}

func newKBBorrowService(
	db *gorm.DB,
	settings interfaces.SystemSettingService,
	memberSvc interfaces.TenantMemberService,
	tenantRepo interfaces.TenantRepository,
	audit interfaces.AuditLogService,
	userSvc interfaces.UserService,
) *kbBorrowService {
	return &kbBorrowService{
		db:         db,
		grants:     repository.NewKBAccessGrantRepository(db),
		requests:   repository.NewKBBorrowRequestRepository(db),
		tenantRepo: tenantRepo,
		memberSvc:  memberSvc,
		settings:   settings,
		audit:      audit,
		userSvc:    userSvc,
	}
}

func (s *kbBorrowService) orgEnabled(ctx context.Context) bool {
	return OrgStructureEnabled(ctx, s.settings)
}

// requireBorrowableKB 校验目标库可被借调：存在、department 层级、所属部门
// 是启用中的子租户（A56①；个人库不可借调，A58① 个人库只能本人分享）。
// 本部门（执行租户即库所属部门）的库成员本就可读，借调无意义 → 拒绝。
func (s *kbBorrowService) requireBorrowableKB(
	ctx context.Context, company kbCompany, caller types.Caller, kbID string,
) (*types.KnowledgeBase, error) {
	var kb types.KnowledgeBase
	if err := s.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", kbID).
		First(&kb).Error; err != nil {
		return nil, werrors.NewNotFoundError("知识库不存在")
	}
	if kb.Hierarchy != types.KBHierarchyDepartment {
		return nil, werrors.NewValidationError("只能借调部门知识库")
	}
	tenant, err := s.tenantRepo.GetTenantByID(ctx, kb.TenantID)
	if err != nil || tenant == nil {
		return nil, werrors.NewNotFoundError("知识库不存在")
	}
	if tenant.ParentID == nil {
		return nil, werrors.NewValidationError("公司知识库不开放借调")
	}
	if *tenant.ParentID != company.root {
		return nil, werrors.NewForbiddenError("只能借调本公司部门知识库")
	}
	if tenant.Status != types.DepartmentStatusActive {
		return nil, werrors.NewValidationError("该部门已停用，库已冻结")
	}
	if caller.TenantID != 0 && caller.TenantID == kb.TenantID {
		return nil, werrors.NewValidationError("本部门的库无需借调")
	}
	return &kb, nil
}

// normalizeDays 校验借调天数：nil = 永久；否则必须 ≥ 1（A56①）。
func normalizeDays(days *int) (int, error) {
	if days == nil {
		return 0, nil
	}
	if *days < 1 {
		return 0, werrors.NewValidationError("借调天数最小 1 天（0 留空表示永久）")
	}
	return *days, nil
}

// grantExpiry 把天数换算成到期时间；0 = 永久（NULL）。
func grantExpiry(days int) *time.Time {
	if days <= 0 {
		return nil
	}
	at := time.Now().AddDate(0, 0, days)
	return &at
}

// CreateBorrowRequest submits a batch borrow request（A56①②）。
func (s *kbBorrowService) CreateBorrowRequest(
	ctx context.Context, caller types.Caller, kbIDs []string, days *int, reason string,
) ([]*types.KBBorrowRequest, error) {
	return s.CreateBorrowRequestWithTarget(ctx, caller, kbIDs, days, reason, types.KBBorrowTargetSelf)
}

// CreateBorrowRequestWithTarget submits a batch borrow request with an optional requested target
// (`self` or `department`). Only department managers (or company admins) may request `department` (PROD-P1-10).
func (s *kbBorrowService) CreateBorrowRequestWithTarget(
	ctx context.Context, caller types.Caller, kbIDs []string, days *int, reason, target string,
) ([]*types.KBBorrowRequest, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	if _, err := normalizeDays(days); err != nil {
		return nil, err
	}
	company, err := s.grantCompany(ctx, caller)
	if err != nil {
		return nil, err
	}
	normTarget := strings.TrimSpace(target)
	if normTarget == "" {
		normTarget = types.KBBorrowTargetSelf
	}
	if normTarget != types.KBBorrowTargetSelf && normTarget != types.KBBorrowTargetDepartment {
		return nil, werrors.NewValidationError("target 只能为 self 或 department")
	}
	if normTarget == types.KBBorrowTargetDepartment {
		borrowerDept := caller.TenantID
		isDeptMgr := false
		if borrowerDept > 0 {
			if ok, mErr := s.isDepartmentManager(ctx, caller.UserID, borrowerDept); mErr == nil && ok {
				isDeptMgr = true
			}
		}
		if !isDeptMgr && !s.isCompanyRootAdmin(ctx, caller.UserID) {
			return nil, werrors.NewForbiddenError("仅部门管理者可发起「借到本部门」申请")
		}
	}
	kbIDs = uniqueNonEmptyStrings(kbIDs)
	if len(kbIDs) == 0 {
		return nil, werrors.NewValidationError("请选择要借调的知识库")
	}
	if len(kbIDs) > kbBorrowMaxBatch {
		return nil, werrors.NewValidationError("单次最多借调 50 个知识库")
	}
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > kbGrantReasonMaxRunes {
		return nil, werrors.NewValidationError("申请理由最长 512 个字符")
	}

	requests := make([]*types.KBBorrowRequest, 0, len(kbIDs))
	seen := make(map[string]bool, len(kbIDs))
	for _, kbID := range kbIDs {
		kb, err := s.requireBorrowableKB(ctx, company, caller, kbID)
		if err != nil {
			return nil, err
		}
		if seen[kb.ID] {
			continue
		}
		seen[kb.ID] = true
		// 同库同人 pending 去重（唯一部分索引兜底，这里给友好报错）。
		pending, pErr := s.requests.HasPending(ctx, kb.ID, caller.UserID)
		if pErr != nil {
			return nil, pErr
		}
		if pending {
			return nil, werrors.NewConflictError("该知识库已有待审批的借调申请")
		}
		tCopy := normTarget
		requests = append(requests, &types.KBBorrowRequest{
			KBID:            kb.ID,
			RequesterUserID: caller.UserID,
			OwnerTenantID:   kb.TenantID,
			Days:            days,
			Reason:          reason,
			Target:          &tCopy,
		})
	}
	if err := s.submitBorrowBatch(ctx, requests); err != nil {
		return nil, err
	}
	for _, req := range requests {
		s.emitGrantAudit(ctx, caller, types.AuditActionKBBorrowRequested, req.KBID, req.ID, map[string]any{
			"target": normTarget, "days": days, "batch_id": req.BatchID,
		})
	}
	logger.Infof(ctx, "Borrow requests created: user=%s batch=%s count=%d",
		caller.UserID, requests[0].BatchID, len(requests))
	if s.approvalDispatcher != nil {
		applicantName := caller.UserID
		if s.userSvc != nil {
			if u, uErr := s.userSvc.GetUserByID(ctx, caller.UserID); uErr == nil && u != nil && u.Username != "" {
				applicantName = u.Username
			}
		}
		if applicantName == caller.UserID {
			applicantName = resolveApprovalApplicantName(ctx, caller.UserID, nil)
		}
		for _, r := range requests {
			if r == nil {
				continue
			}
			summary := r.Reason
			if summary == "" {
				summary = fmt.Sprintf("申请借调知识库 %s", r.KBID)
			}
			if dErr := s.approvalDispatcher.DispatchApprovalCard(ctx, DispatchApprovalCardRequest{
				ApprovalType:  types.IMApprovalTypeBorrowRequest,
				BusinessID:    r.ID,
				TenantID:      r.OwnerTenantID,
				Title:         "知识库跨部门借调审批",
				Summary:       summary,
				ApplicantName: applicantName,
			}); dErr != nil {
				logger.Warnf(ctx, "Borrow request card dispatch failed (non-blocking): id=%s err=%v", r.ID, dErr)
			}
		}
	}
	return requests, nil
}

func (s *kbBorrowService) submitBorrowBatch(ctx context.Context, requests []*types.KBBorrowRequest) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := repository.NewKBBorrowRequestRepository(tx)
		if err := repo.CreateBatch(ctx, requests); err != nil {
			return err
		}
		recipients := make(map[uint64][]string)
		var rows []types.Notification
		for _, req := range requests {
			id := req.OwnerTenantID
			if _, ok := recipients[id]; !ok {
				ids, err := repo.BorrowManagers(ctx, id)
				if err != nil {
					return err
				}
				recipients[id] = ids
				if len(ids) == 0 {
					logger.Warnf(ctx, "No active department approver for borrow request: tenant=%d", id)
				}
			}
			for _, uid := range recipients[id] {
				rows = append(rows, types.Notification{
					TenantID: id, UserID: uid, Kind: "kb_borrow", Title: "知识库借调待审批",
					Body: "有新的跨部门知识库借调申请，请前往部门管理审批。", Link: "/settings?section=departments",
					SourceType: "kb_borrow_request", SourceID: req.ID,
				})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.CreateInBatches(rows, 100).Error
	})
}

// ListPendingBorrowRequests returns the pending queue across the departments
// the caller manages（A56③）。
func (s *kbBorrowService) ListPendingBorrowRequests(
	ctx context.Context, caller types.Caller,
) ([]*types.KBBorrowRequest, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	// 部门管理者看自己管理的部门队列；公司管理者看全公司。
	memberships, err := s.memberSvc.ListByUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	ownerIDs := make([]uint64, 0, len(memberships))
	// 公司管理员兼任部门管理者时（同一租户出现在两个来源），去重防止
	// 同一条待审批申请在队列里重复出现。
	seenOwners := make(map[uint64]bool, len(memberships))
	isCompanyAdmin := false
	for _, m := range memberships {
		if m.Role != types.TenantRoleOwner && m.Role != types.TenantRoleAdmin {
			continue
		}
		tenant, tErr := s.tenantRepo.GetTenantByID(ctx, m.TenantID)
		if tErr != nil || tenant == nil {
			continue
		}
		if tenant.ParentID == nil {
			isCompanyAdmin = true
		} else if !seenOwners[m.TenantID] {
			ownerIDs = append(ownerIDs, m.TenantID)
			seenOwners[m.TenantID] = true
		}
	}
	if isCompanyAdmin {
		root, rootErr := s.tenantRepo.GetCompanyRootTenant(ctx)
		if rootErr != nil {
			return nil, rootErr
		}
		if root != nil {
			children, cErr := s.tenantRepo.ListChildTenants(ctx, root.ID)
			if cErr != nil {
				return nil, cErr
			}
			for _, c := range children {
				if !seenOwners[c.ID] {
					ownerIDs = append(ownerIDs, c.ID)
					seenOwners[c.ID] = true
				}
			}
		}
	}
	all := make([]*types.KBBorrowRequest, 0, len(ownerIDs))
	for _, ownerID := range ownerIDs {
		rows, rErr := s.requests.ListPendingByOwner(ctx, ownerID)
		if rErr != nil {
			return nil, rErr
		}
		all = append(all, rows...)
	}
	s.fillRequesterProfiles(ctx, all)
	return all, nil
}

// fillRequesterProfiles 给待审批队列补申请人姓名与邮箱（任务175/P2）。
//
// 审批人原先只看到一个 36 位 UUID，根本判断不出是谁在申请。这里批量查
// users 表填充非持久化字段 Username/Email（与任务158 入部审批同一口径），
// requester_user_id 原样保留以向后兼容。
func (s *kbBorrowService) fillRequesterProfiles(
	ctx context.Context, rows []*types.KBBorrowRequest,
) {
	if s == nil || s.userSvc == nil || len(rows) == 0 {
		return
	}
	missing := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		if row == nil || row.RequesterUserID == "" {
			continue
		}
		if row.Username != "" && row.Email != "" {
			continue
		}
		if _, ok := seen[row.RequesterUserID]; ok {
			continue
		}
		seen[row.RequesterUserID] = struct{}{}
		missing = append(missing, row.RequesterUserID)
	}
	if len(missing) == 0 {
		return
	}
	users, err := s.userSvc.GetUsersByIDs(ctx, missing)
	if err != nil {
		// best-effort：查不到就保留 UUID，审批队列照常可用。
		logger.Warnf(ctx, "borrow pending queue: requester profile lookup failed: %v", err)
		return
	}
	for _, row := range rows {
		if row == nil {
			continue
		}
		u := users[row.RequesterUserID]
		if u == nil {
			continue
		}
		if row.Username == "" {
			row.Username = u.Username
		}
		if row.Email == "" {
			row.Email = u.Email
		}
	}
}

// ListMyBorrowRequests returns the caller's own borrow requests with the
// A34 self-check fields filled in: KB name, grant expiry and reviewer name.
func (s *kbBorrowService) ListMyBorrowRequests(
	ctx context.Context, userID string,
) ([]*types.KBBorrowRequestView, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	rows, err := s.requests.ListByRequester(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]*types.KBBorrowRequestView, 0, len(rows))
	for _, req := range rows {
		if req == nil {
			continue
		}
		view := &types.KBBorrowRequestView{KBBorrowRequest: req}
		// 库名：批量申请的库可能已被删除（FK CASCADE 会连带删申请行，
		// 这里再兜一层 best-effort，删库瞬间仍可能查不到）。
		var kb types.KnowledgeBase
		if err := s.db.WithContext(ctx).
			Where("id = ? AND deleted_at IS NULL", req.KBID).
			First(&kb).Error; err == nil {
			view.KBName = kb.Name
		} else {
			view.KBName = req.KBID
		}
		// 授权有效期：批准行才有 GrantID。
		if req.GrantID != nil && *req.GrantID != "" {
			if grant, gErr := s.grants.GetByID(ctx, *req.GrantID); gErr == nil && grant != nil {
				view.GrantExpiresAt = grant.ExpiresAt
			}
		}
		// 审批人展示名（best-effort，悬空账号回退 ID）。
		if req.ReviewedBy != nil && *req.ReviewedBy != "" && s.userSvc != nil {
			if reviewer, uErr := s.userSvc.GetUserByID(ctx, *req.ReviewedBy); uErr == nil && reviewer != nil {
				view.ReviewedByName = reviewer.Username
			}
		}
		if view.ReviewedByName == "" && req.ReviewedBy != nil {
			view.ReviewedByName = *req.ReviewedBy
		}
		views = append(views, view)
	}
	return views, nil
}

// emitGrantAudit 任务61/A54 延伸：借调/分享授权动作落审计。
func (s *kbBorrowService) emitGrantAudit(
	ctx context.Context, caller types.Caller, action types.AuditAction,
	kbID, grantID string, details map[string]interface{},
) {
	if s == nil || s.audit == nil {
		return
	}
	var detailJSON types.JSON
	if len(details) > 0 {
		if b, err := json.Marshal(details); err == nil {
			detailJSON = types.JSON(b)
		}
	}
	targetType := "kb_access_grant"
	if action == types.AuditActionKBBorrowRequested || action == types.AuditActionKBBorrowRejected {
		targetType = "kb_borrow_request"
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   auditActorRole(ctx),
		Action:      action,
		ScopeType:   "knowledge_base",
		ScopeID:     kbID,
		TargetType:  targetType,
		TargetID:    grantID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "grant audit failed: action=%s grant=%s err=%v", action, grantID, err)
	}
}

// notifyGrant 给目标用户发一条站内通知（A56⑦/A58⑦ 的通知通道；best-effort）。
func (s *kbBorrowService) notifyGrant(
	ctx context.Context, tenantID uint64, userID, kind, title, body, link, sourceID string,
) {
	if s.db == nil || userID == "" {
		return
	}
	notification := &types.Notification{
		ID: uuid.NewString(), TenantID: tenantID, UserID: userID,
		Kind: kind, Title: title, Body: body, Link: link,
		SourceType: "kb_access_grant", SourceID: sourceID,
	}
	if err := s.db.WithContext(ctx).Create(notification).Error; err != nil {
		logger.Warnf(ctx, "grant notification failed: user=%s err=%v", userID, err)
	}
}

// reviewAndNotify commits the synchronous outcome and its inbox entry together.
// Outbox approvals keep their existing relay and idempotency key.
func (s *kbBorrowService) reviewAndNotify(
	ctx context.Context, req *types.KBBorrowRequest, tenantID uint64, reviewer, target, comment string,
	grant *types.KBBorrowGrant,
) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := repository.NewKBBorrowRequestRepository(tx)
		notice := types.Notification{
			TenantID: tenantID, UserID: req.RequesterUserID, Kind: "kb_borrow",
			SourceType: "kb_access_grant", SourceID: req.ID, Link: "/knowledge",
		}
		if grant == nil {
			err := repo.SetReviewed(ctx, req.ID, types.KBBorrowStatusRejected, "", reviewer, "", comment)
			if err != nil {
				return err
			}
			notice.Title, notice.Body = "借调申请被拒绝", "你申请借调的知识库被部门管理者拒绝。"
		} else {
			if err := repo.ApproveWithGrant(ctx, req.ID, target, reviewer, comment, grant); err != nil {
				return err
			}
			notice.Title, notice.Body = "借调申请已批准", "你申请借调的知识库已获批准。"
		}
		return tx.Create(&notice).Error
	})
	if errors.Is(err, repository.ErrKBBorrowGrantNotFound) {
		return werrors.NewConflictError("该借调申请已被处理")
	}
	return err
}

// ReviewBorrowRequest approves/rejects one request row（A56③④⑤⑥）。
// 只有库所属部门的管理者可审批；批准时确定去向：
//
//	target=self       → grant(grantee_user_id=申请人)
//	target=department → grant(grantee_tenant_id=库所属部门)，再经 assign 分配成员
func (s *kbBorrowService) ReviewBorrowRequest(
	ctx context.Context, caller types.Caller, requestID string, approve bool, target string, days *int, comment string,
) (*types.KBBorrowRequest, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	req, err := s.requests.GetByID(ctx, requestID)
	if err != nil {
		return nil, werrors.NewNotFoundError("借调申请不存在")
	}
	if req.Status != types.KBBorrowStatusPending {
		return nil, werrors.NewConflictError("该申请已处理过")
	}
	// A56⑤⑥ + PROD-P1-08：审批允许库所属部门管理者或公司总管（与 ListPendingBorrowRequests 列表口径一致）。
	isManager, err := s.isDepartmentManager(ctx, caller.UserID, req.OwnerTenantID)
	if err != nil {
		return nil, err
	}
	if !isManager && !s.isCompanyRootAdmin(ctx, caller.UserID) {
		return nil, werrors.NewForbiddenError("仅库所属部门的管理者或公司管理员可审批借调申请")
	}

	// Membership and KB ownership can change while the request is pending.
	company, err := s.grantCompany(ctx, caller)
	if err != nil {
		return nil, err
	}
	recipientTenant, err := company.recipient(ctx, req.RequesterUserID)
	if err != nil {
		return nil, err
	}
	kb, err := s.requireBorrowableKB(ctx, company, types.Caller{TenantID: recipientTenant}, req.KBID)
	if err != nil {
		return nil, err
	}
	if kb.TenantID != req.OwnerTenantID {
		return nil, werrors.NewForbiddenError("知识库所属部门已变更，请重新申请")
	}
	if !approve {
		if err := s.reviewAndNotify(ctx, req, recipientTenant, caller.UserID, "", comment, nil); err != nil {
			return nil, err
		}
		s.emitGrantAudit(ctx, caller, types.AuditActionKBBorrowRejected, req.KBID, req.ID, map[string]interface{}{
			"requester": req.RequesterUserID,
			"comment":   comment,
		})
		return s.requests.GetByID(ctx, req.ID)
	}

	if target == "" {
		if req.Target != nil && (*req.Target == types.KBBorrowTargetSelf || *req.Target == types.KBBorrowTargetDepartment) {
			target = *req.Target
		} else {
			target = types.KBBorrowTargetSelf
		}
	}
	if target != types.KBBorrowTargetSelf && target != types.KBBorrowTargetDepartment {
		return nil, werrors.NewValidationError("target 只能为 self 或 department")
	}
	// 批准时可调整天数；缺省沿用申请值；申请值为 NULL（永久）且未传 → 永久。
	effectiveDays := req.Days
	if days != nil {
		effectiveDays = days
	}
	d, err := normalizeDays(effectiveDays)
	if err != nil {
		return nil, err
	}

	approvedBy := caller.UserID
	grant := &types.KBBorrowGrant{
		KBID:       req.KBID,
		GrantKind:  types.KBGrantKindBorrow,
		GrantedBy:  caller.UserID,
		ApprovedBy: &approvedBy,
		ExpiresAt:  grantExpiry(d),
	}
	switch target {
	case types.KBBorrowTargetSelf:
		uid := req.RequesterUserID
		grant.GranteeUserID = &uid
	case types.KBBorrowTargetDepartment:
		// 「借到本部门」落到【申请人的部门】名下（A56④(b) / R15-P1-06）：
		// 申请侧仅部门管理者可主动请求 department（见 CreateBorrowRequestWithTarget）；
		// 审批侧由库所属部门管理者或公司总管最终裁决是否扩大授给申请人所在部门。
		borrowerDept := recipientTenant
		if borrowerDept == company.root {
			return nil, werrors.NewConflictError("申请人尚未加入任何部门，无法借到部门")
		}
		grant.GranteeTenantID = &borrowerDept
	}
	if s.outboxEnabled {
		if grant.ID == "" {
			grant.ID = uuid.NewString()
		}
		evt, evtErr := s.newBorrowApprovedEvent(kbBorrowApprovedPayload{
			TenantID: caller.TenantID, ActorUserID: caller.UserID, ActorRole: auditActorRole(ctx),
			KBID: req.KBID, GrantID: grant.ID, RequestID: req.ID, Target: target,
			RequesterUserID: req.RequesterUserID, Days: d, RecipientTenantID: recipientTenant,
			ApprovedAt: time.Now().UTC(),
		})
		if evtErr != nil {
			return nil, evtErr
		}
		err := s.requests.ApproveWithGrantAndEvents(
			ctx, req.ID, target, caller.UserID, comment, grant, []*outbox.Event{evt},
		)
		if err != nil {
			if errors.Is(err, repository.ErrKBBorrowGrantNotFound) {
				return nil, werrors.NewConflictError("该借调申请已被处理")
			}
			return nil, err
		}
		logger.Infof(ctx, "Borrow request approved (outbox): id=%s target=%s grant=%s by=%s event=%s",
			req.ID, target, grant.ID, caller.UserID, evt.ID)
		return s.requests.GetByID(ctx, req.ID)
	}
	if err := s.reviewAndNotify(ctx, req, recipientTenant, caller.UserID, target, comment, grant); err != nil {
		return nil, err
	}
	s.emitGrantAudit(ctx, caller, types.AuditActionKBBorrowApproved, req.KBID, grant.ID, map[string]interface{}{
		"target": target, "requester": req.RequesterUserID, "days": d,
	})
	logger.Infof(ctx, "Borrow request approved: id=%s target=%s grant=%s by=%s",
		req.ID, target, grant.ID, caller.UserID)
	return s.requests.GetByID(ctx, req.ID)
}

// isDepartmentManager 判定用户是否为指定部门的 owner/admin
// （与 OrgStructureService.IsDepartmentManager 同口径）。
func (s *kbBorrowService) isDepartmentManager(ctx context.Context, userID string, deptID uint64) (bool, error) {
	if userID == "" || deptID == 0 || s.memberSvc == nil || s.tenantRepo == nil {
		return false, nil
	}
	membership, err := s.memberSvc.GetMembership(ctx, userID, deptID)
	if err != nil {
		return false, err
	}
	if membership == nil {
		return false, nil
	}
	dept, err := s.tenantRepo.GetTenantByID(ctx, deptID)
	if err != nil {
		return false, err
	}
	return dept != nil && dept.ParentID != nil && dept.Status == types.DepartmentStatusActive &&
		membership.Status == types.TenantMemberStatusActive &&
		(membership.Role == types.TenantRoleOwner || membership.Role == types.TenantRoleAdmin), nil
}

// AssignDepartmentGrant distributes a borrow-to-department grant to members
// （A57①②）。每个成员一条 assign 授权（parent_grant_id 指向部门授权），
// 转授禁令由操作者身份保证：只有该部门的管理者能调本接口（A57③④⑤）。
func (s *kbBorrowService) AssignDepartmentGrant(
	ctx context.Context, caller types.Caller, grantID string, userIDs []string,
) ([]*types.KBBorrowGrant, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	grant, err := s.grants.GetByID(ctx, grantID)
	if err != nil {
		return nil, werrors.NewNotFoundError("授权不存在")
	}
	if grant.Status != types.KBGrantStatusActive ||
		(grant.ExpiresAt != nil && !grant.ExpiresAt.After(time.Now().UTC())) {
		return nil, werrors.NewConflictError("该授权已失效")
	}
	if grant.GrantKind != types.KBGrantKindBorrow || grant.GranteeTenantID == nil {
		return nil, werrors.NewValidationError("只有「借到本部门」的授权可以再分配")
	}
	deptID := *grant.GranteeTenantID
	company, err := s.grantCompany(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !company.contains(ctx, deptID) || grant.ParentGrantID != nil {
		return nil, werrors.NewForbiddenError("只能分配本公司的部门借调授权")
	}
	if _, err := s.requireBorrowableKB(ctx, company, types.Caller{TenantID: deptID}, grant.KBID); err != nil {
		return nil, err
	}
	isManager, err := s.isDepartmentManager(ctx, caller.UserID, deptID)
	if err != nil {
		return nil, err
	}
	if !isManager {
		// A57③④：被指定成员 / 被借调人不能转授——非管理者直接 403。
		return nil, werrors.NewForbiddenError("仅本部门管理者可分配授权")
	}
	userIDs = uniqueNonEmptyStrings(userIDs)
	if len(userIDs) == 0 {
		return nil, werrors.NewValidationError("请选择要分配的成员")
	}
	// Validate the entire batch before creating the first grant or notification.
	for i, uid := range userIDs {
		uid = strings.TrimSpace(uid)
		userIDs[i] = uid
		// 成员必须是本部门成员（A57①：在本部门成员中指定）。
		membership, mErr := s.memberSvc.GetMembership(ctx, uid, deptID)
		if mErr != nil || membership == nil || membership.Status != types.TenantMemberStatusActive {
			if s.userSvc != nil {
				if u, uErr := s.userSvc.GetUserByID(ctx, uid); uErr != nil || u == nil {
					return nil, werrors.NewValidationError("成员不存在: " + uid)
				}
			}
			return nil, werrors.NewValidationError("目标用户不是本部门成员: " + uid)
		}
	}
	created := make([]*types.KBBorrowGrant, 0, len(userIDs))
	for _, uid := range userIDs {
		// 幂等：已有同库同受授人的 active assign 授权则跳过。
		has, hErr := s.grants.HasActiveGrantForUser(ctx, uid, grant.KBID)
		if hErr == nil && has {
			continue
		}
		parent := grant.ID
		assigned := &types.KBBorrowGrant{
			KBID:          grant.KBID,
			GrantKind:     types.KBGrantKindAssign,
			GranteeUserID: &uid,
			ExpiresAt:     grant.ExpiresAt,
			ParentGrantID: &parent,
			GrantedBy:     caller.UserID,
		}
		if err := s.grants.Create(ctx, assigned); err != nil {
			return nil, err
		}
		created = append(created, assigned)
		s.emitGrantAudit(ctx, caller, types.AuditActionKBGrantAssigned, grant.KBID, assigned.ID, map[string]interface{}{
			"assignee": uid, "parent_grant_id": grant.ID,
		})
		s.notifyGrant(ctx, deptID, uid, "kb_grant",
			"获得知识库访问授权", "部门管理者向你分配了知识库访问权限。", "/knowledge", assigned.ID)
	}
	logger.Infof(ctx, "Department grant assigned: grant=%s dept=%d count=%d by=%s",
		grantID, deptID, len(created), caller.UserID)
	return created, nil
}

// SettleExpiredGrants 结算所有到期授权并发站内通知，返回本轮翻转为 expired 的条数
// （A56⑦/A58⑦；任务165/A56 起由 EnterpriseRetentionRunner 每日主动调用）。
//
// 幂等性由 ExpireDue 的 active → expired 状态翻转保证：同一授权第二轮返回 0 条、
// 不再发第二条通知。这正是「被动触发」升级为「主动结算」所依赖的性质。
func (s *kbBorrowService) SettleExpiredGrants(ctx context.Context) (int, error) {
	due, err := s.grants.ExpireDue(ctx, s.expiryNotices(ctx))
	settled := 0
	if len(due) > 0 {
		settled = s.auditSettledGrants(ctx, due)
	}
	return settled, err
}

// settleExpiredGrantsForUser 仅结算当前调用者本人的到期授权（A56⑦/A58⑦），
// 避免 GET /kb-grants/mine 触发全表跨租户全局写（GO-BIZ-9）。
func (s *kbBorrowService) settleExpiredGrantsForUser(ctx context.Context, userID string) {
	due, err := s.grants.ExpireDueForUser(ctx, userID, s.expiryNotices(ctx))
	if err != nil {
		logger.Warnf(ctx, "Borrow expiry settlement failed: %v", err)
	}
	if len(due) == 0 {
		return
	}
	_ = s.auditSettledGrants(ctx, due)
}

func (s *kbBorrowService) auditSettledGrants(ctx context.Context, due []*types.KBBorrowGrant) int {
	settled := 0
	for _, g := range due {
		settled++
		if s.audit != nil {
			var kb types.KnowledgeBase
			if err := s.db.WithContext(ctx).Unscoped().Select("tenant_id").Where("id = ?", g.KBID).First(&kb).Error; err != nil {
				logger.Warnf(ctx, "Expired grant source unavailable: grant=%s err=%v", g.ID, err)
			}
			actor := types.Caller{TenantID: kb.TenantID, UserID: "system"}
			s.emitGrantAudit(ctx, actor, types.AuditActionKBGrantExpired, g.KBID, g.ID, map[string]any{
				"kind": g.GrantKind, "expires_at": g.ExpiresAt, "user_id": g.GranteeUserID, "department_id": g.GranteeTenantID,
			})
		}
	}
	return settled
}

func (s *kbBorrowService) expiryNotices(ctx context.Context) repository.ExpiryNotices {
	return func(g *types.KBBorrowGrant) ([]types.Notification, error) {
		var tenant uint64
		var ids []string
		if g.GranteeUserID != nil {
			ids = []string{*g.GranteeUserID}
		}
		if s.orgEnabled(ctx) {
			company, err := loadKBCompany(ctx, s.tenantRepo, s.memberSvc)
			if err != nil {
				return nil, err
			}
			switch {
			case g.GranteeUserID != nil:
				tenant, err = company.recipient(ctx, *g.GranteeUserID)
				var denied *werrors.AppError
				if errors.As(err, &denied) && denied.HTTPCode == 403 {
					return nil, nil // Former employee. Settle without disclosing the KB.
				}
			case g.GranteeTenantID != nil && company.contains(ctx, *g.GranteeTenantID):
				tenant = *g.GranteeTenantID
				ids, err = s.requests.BorrowManagers(ctx, tenant)
			}
			if err != nil {
				return nil, err
			}
		}
		body := fmt.Sprintf("对「%s」的访问授权已到期，如需继续使用请重新申请。", s.kbName(ctx, g.KBID))
		rows := make([]types.Notification, 0, len(ids))
		for _, uid := range ids {
			rows = append(rows, types.Notification{
				TenantID: tenant, UserID: uid, Kind: "kb_grant", Title: "知识库授权已到期",
				Body: body, Link: "/knowledge", SourceType: "kb_access_grant", SourceID: g.ID,
			})
		}
		return rows, nil
	}
}

// kbName 查库名（元数据展示用；best-effort）。
func (s *kbBorrowService) kbName(ctx context.Context, kbID string) string {
	var kb types.KnowledgeBase
	if err := s.db.WithContext(ctx).
		Select("name").
		Where("id = ?", kbID).
		First(&kb).Error; err != nil {
		return kbID
	}
	return kb.Name
}

// ListMyGrants returns the caller's active grants with KB names.
func (s *kbBorrowService) ListMyGrants(ctx context.Context, userID string) ([]*types.KBGrantView, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	s.settleExpiredGrantsForUser(ctx, userID)
	rows, err := s.grants.ListActiveForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	views := make([]*types.KBGrantView, 0, len(rows))
	for _, g := range rows {
		views = append(views, &types.KBGrantView{KBBorrowGrant: g, KBName: s.kbName(ctx, g.KBID)})
	}
	return views, nil
}

// ListGrantedByMe returns grants the caller handed out（取消入口的数据源）。
func (s *kbBorrowService) ListGrantedByMe(ctx context.Context, userID string) ([]*types.KBGrantView, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	var rows []*types.KBBorrowGrant
	if err := s.db.WithContext(ctx).
		Where("(granted_by = ? OR approved_by = ?) AND status = ?", userID, userID, types.KBGrantStatusActive).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]*types.KBGrantView, 0, len(rows))
	for _, g := range rows {
		views = append(views, &types.KBGrantView{KBBorrowGrant: g, KBName: s.kbName(ctx, g.KBID)})
	}
	return views, nil
}

// ListDepartmentBorrowGrants returns active borrow-to-department grants for
// all active child departments managed by caller（A57① / R15-P1-06）。
// 仅返回 caller 实际担任 owner/admin 的子部门（与 AssignDepartmentGrant 的
// isDepartmentManager 判定 100% 同源，不论借调申请由普通员工还是主管发起均可见，
// 已撤销或已过期的授权自动排除，根空间仅具 CompanyAdmin 而非子部门成员时不误露不可点项）。
func (s *kbBorrowService) ListDepartmentBorrowGrants(
	ctx context.Context, caller types.Caller,
) ([]*types.KBGrantView, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	if caller.UserID == "" {
		return []*types.KBGrantView{}, nil
	}
	memberships, err := s.memberSvc.ListByUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	candidateDepts := make([]uint64, 0, len(memberships))
	for _, m := range memberships {
		if m != nil && (m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin) {
			candidateDepts = append(candidateDepts, m.TenantID)
		}
	}
	if len(candidateDepts) == 0 {
		return []*types.KBGrantView{}, nil
	}
	tenants, err := s.tenantRepo.GetTenantsByIDs(ctx, candidateDepts)
	if err != nil {
		return nil, err
	}
	managedDeptIDs := make([]uint64, 0, len(tenants))
	for _, t := range tenants {
		if t != nil && t.ParentID != nil && t.Status == types.DepartmentStatusActive {
			managedDeptIDs = append(managedDeptIDs, t.ID)
		}
	}
	if len(managedDeptIDs) == 0 {
		return []*types.KBGrantView{}, nil
	}
	var rows []*types.KBBorrowGrant
	now := time.Now().UTC()
	if err := s.db.WithContext(ctx).
		Where(
			"grant_kind = ? AND grantee_tenant_id IN ? AND status = ? AND (expires_at IS NULL OR expires_at > ?)",
			types.KBGrantKindBorrow, managedDeptIDs, types.KBGrantStatusActive, now,
		).
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	views := make([]*types.KBGrantView, 0, len(rows))
	for _, g := range rows {
		views = append(views, &types.KBGrantView{KBBorrowGrant: g, KBName: s.kbName(ctx, g.KBID)})
	}
	return views, nil
}

// RevokeGrant cancels an active grant immediately（A56⑧/A58④）。
// 授权方（granted_by）或公司管理者可取消；department grant 级联撤销 assign 子授权。
func (s *kbBorrowService) RevokeGrant(ctx context.Context, caller types.Caller, grantID string) error {
	if !s.orgEnabled(ctx) {
		return werrors.NewForbiddenError("组织架构未开启")
	}
	grant, err := s.grants.GetByID(ctx, grantID)
	if err != nil {
		return werrors.NewNotFoundError("授权不存在")
	}
	if grant.Status != types.KBGrantStatusActive {
		return werrors.NewConflictError("该授权已失效")
	}
	isSelfGrantee := grant.GranteeUserID != nil && *grant.GranteeUserID == caller.UserID
	allowed := !isSelfGrantee && grant.GrantedBy == caller.UserID
	if !allowed && grant.ApprovedBy != nil {
		// 借调的授权方是审批的管理者（approved_by）。
		allowed = *grant.ApprovedBy == caller.UserID
	}
	if !allowed && grant.GrantKind == types.KBGrantKindBorrow {
		// 知识库所属部门的现任管理者同样有权收回本部门对外借出的授权。
		var kb types.KnowledgeBase
		if kbErr := s.db.WithContext(ctx).Select("tenant_id").Where("id = ?", grant.KBID).First(&kb).Error; kbErr == nil && kb.TenantID > 0 {
			if deptMgr, mgrErr := s.isDepartmentManager(ctx, caller.UserID, kb.TenantID); mgrErr == nil && deptMgr {
				allowed = true
			}
		}
	}
	if !allowed {
		allowed = s.isCompanyRootAdmin(ctx, caller.UserID)
	}
	if !allowed {
		return werrors.NewForbiddenError("仅授权方或公司管理者可取消授权")
	}
	if err := s.grants.Revoke(ctx, grantID); err != nil {
		return err
	}
	action := types.AuditActionKBGrantRevoked
	if grant.GrantKind == types.KBGrantKindShare {
		// A58⑦：分享取消复用 share_removed 审计语义。
		action = types.AuditActionKBShareRemoved
	}
	s.emitGrantAudit(ctx, caller, action, grant.KBID, grant.ID, map[string]interface{}{
		"kind": grant.GrantKind,
	})
	logger.Infof(ctx, "Grant revoked: grant=%s kind=%s by=%s", grant.ID, grant.GrantKind, caller.UserID)
	return nil
}

// SharePersonalKB shares the caller's personal KB with a colleague（A58②⑥）。
// 转授禁令（A58⑤）：只有库创建者能分享——被分享人再调本接口时 creator 校验
// 直接 403；A57⑤（借调给自己后分享给 B）同理由 creator/管理者身份校验拦截。
func (s *kbBorrowService) SharePersonalKB(
	ctx context.Context, caller types.Caller, kbID, targetUserID string, days *int,
) (*types.KBBorrowGrant, error) {
	if !s.orgEnabled(ctx) {
		return nil, werrors.NewForbiddenError("组织架构未开启")
	}
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("未登录")
	}
	var kb types.KnowledgeBase
	if err := s.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", kbID).
		First(&kb).Error; err != nil {
		return nil, werrors.NewNotFoundError("知识库不存在")
	}
	if kb.Hierarchy != types.KBHierarchyPersonal {
		// 部门库的获取途径是借调/再分配（A56/A57），不存在"分享"入口——
		// 对部门库调分享 API 一律 403（A57⑤：借调给自己后分享给 B → 403）。
		return nil, werrors.NewForbiddenError("部门知识库通过借调获取，不支持分享")
	}
	if kb.CreatorID != caller.UserID {
		// A58⑤/A57⑤：非创建者（被分享人/被借调人）没有分享入口，API 直接 403。
		return nil, werrors.NewForbiddenError("仅知识库创建者可以分享")
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return nil, werrors.NewValidationError("请选择分享对象")
	}
	if targetUserID == caller.UserID {
		return nil, werrors.NewValidationError("不能分享给自己")
	}
	if s.userSvc != nil {
		target, uErr := s.userSvc.GetUserByID(ctx, targetUserID)
		// A58⑥：分享给不存在的外部用户 → 拒绝。
		if uErr != nil || target == nil {
			return nil, werrors.NewValidationError("分享对象不存在")
		}
	}
	company, err := s.grantCompany(ctx, caller)
	if err != nil {
		return nil, err
	}
	if !company.contains(ctx, kb.TenantID) {
		return nil, werrors.NewForbiddenError("只能分享本公司的个人知识库")
	}
	recipientTenant, err := company.recipient(ctx, targetUserID)
	if err != nil {
		return nil, err
	}
	if _, err := normalizeDays(days); err != nil {
		return nil, err
	}
	// 幂等：同库同受授人已有 active 分享则拒绝重复。
	has, hErr := s.grants.HasActiveGrantForUser(ctx, targetUserID, kbID)
	if hErr == nil && has {
		return nil, werrors.NewConflictError("该用户已拥有此知识库的访问授权")
	}
	grant := &types.KBBorrowGrant{
		KBID:          kb.ID,
		GrantKind:     types.KBGrantKindShare,
		GranteeUserID: &targetUserID,
		ExpiresAt:     grantExpiry(mustDays(days)),
		GrantedBy:     caller.UserID,
	}
	if err := s.grants.Create(ctx, grant); err != nil {
		return nil, err
	}
	s.emitGrantAudit(ctx, caller, types.AuditActionKBShareAdded, kb.ID, grant.ID, map[string]interface{}{
		"grantee": targetUserID,
	})

	s.notifyGrant(ctx, recipientTenant, targetUserID, "kb_share",
		"收到知识库分享", "同事向你分享了一个知识库。", "/knowledge", grant.ID)
	logger.Infof(ctx, "Personal KB shared: kb=%s to=%s grant=%s by=%s", kb.ID, targetUserID, grant.ID, caller.UserID)
	return grant, nil
}

func (s *kbBorrowService) isCompanyRootAdmin(ctx context.Context, userID string) bool {
	if userID == "" {
		return false
	}
	if caller := types.CallerFromContext(ctx); caller.UserID == userID && types.IsSystemAdminFromContext(ctx) {
		return true
	}
	if s.tenantRepo == nil || s.memberSvc == nil {
		return false
	}
	root, err := s.tenantRepo.GetCompanyRootTenant(ctx)
	if err != nil || root == nil || root.ID == 0 {
		return false
	}
	m, err := s.memberSvc.GetMembership(ctx, userID, root.ID)
	return err == nil && m != nil && m.Status == types.TenantMemberStatusActive &&
		(m.Role == types.TenantRoleOwner || m.Role == types.TenantRoleAdmin)
}

// mustDays 把可选天数转成 normalizeDays 的返回（nil 已在上游校验过）。
func mustDays(days *int) int {
	if days == nil {
		return 0
	}
	return *days
}
