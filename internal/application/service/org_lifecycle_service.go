package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/authrevocation"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	lifecycleReasonMaxRunes = 512
	archivedAssetSuffix     = " [已归档只读]"
)

type orgLifecycleService struct {
	db              *gorm.DB
	tenantRepo      interfaces.TenantRepository
	memberSvc       interfaces.TenantMemberService
	audit           interfaces.AuditLogService
	revocationStore *authrevocation.Store
	notifier        OfficeOrgChangeNotifier
}

// NewOrgLifecycleService 构造人员离职冻结与跨部门调岗事务服务（任务157/A83）。
func NewOrgLifecycleService(
	db *gorm.DB,
	tenantRepo interfaces.TenantRepository,
	memberSvc interfaces.TenantMemberService,
	audit interfaces.AuditLogService,
	revocationStore *authrevocation.Store,
) interfaces.OrgLifecycleService {
	return &orgLifecycleService{
		db:              db,
		tenantRepo:      tenantRepo,
		memberSvc:       memberSvc,
		audit:           audit,
		revocationStore: revocationStore,
	}
}

func (s *orgLifecycleService) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.notifier = notifier
}

func (s *orgLifecycleService) requireCompanyRootAdmin(
	ctx context.Context, caller types.Caller,
) (*types.Tenant, []*types.Tenant, *types.TenantMember, error) {
	if caller.UserID == "" {
		return nil, nil, nil, werrors.NewUnauthorizedError("未登录")
	}
	if s.tenantRepo == nil || s.memberSvc == nil || s.db == nil {
		return nil, nil, nil, werrors.NewInternalServerError("组织生命周期服务未初始化")
	}
	root, err := s.tenantRepo.GetCompanyRootTenant(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if root == nil {
		return nil, nil, nil, werrors.NewForbiddenError("公司根租户不存在，仅公司管理员可执行此操作")
	}
	membership, err := s.memberSvc.GetMembership(ctx, caller.UserID, root.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	if membership == nil || membership.Status != types.TenantMemberStatusActive ||
		(membership.Role != types.TenantRoleOwner && membership.Role != types.TenantRoleAdmin) {
		if !types.IsSystemAdminFromContext(ctx) {
			return nil, nil, nil, werrors.NewForbiddenError("仅公司管理员可执行此操作")
		}
		membership = &types.TenantMember{
			UserID:   caller.UserID,
			TenantID: root.ID,
			Role:     types.TenantRoleOwner,
			Status:   types.TenantMemberStatusActive,
		}
	}
	children, err := s.tenantRepo.ListChildTenants(ctx, root.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	return root, children, membership, nil
}

func companyTenantIDSet(root *types.Tenant, children []*types.Tenant) ([]uint64, []uint64, map[uint64]*types.Tenant) {
	deptIDs := make([]uint64, 0, len(children))
	allIDs := make([]uint64, 0, len(children)+1)
	byID := make(map[uint64]*types.Tenant, len(children)+1)
	if root != nil {
		allIDs = append(allIDs, root.ID)
		byID[root.ID] = root
	}
	for _, c := range children {
		if c == nil {
			continue
		}
		deptIDs = append(deptIDs, c.ID)
		allIDs = append(allIDs, c.ID)
		byID[c.ID] = c
	}
	return allIDs, deptIDs, byID
}

func (s *orgLifecycleService) validateCompanyScopeUser(
	tx *gorm.DB, userID string, companyTenantIDs []uint64,
) ([]*types.TenantMember, error) {
	var allMemberships []*types.TenantMember
	if err := tx.Where("user_id = ? AND status = ?", userID, types.TenantMemberStatusActive).
		Find(&allMemberships).Error; err != nil {
		return nil, err
	}
	if len(allMemberships) == 0 {
		return nil, nil
	}
	companyMemberships := make([]*types.TenantMember, 0, len(allMemberships))
	for _, m := range allMemberships {
		if m != nil && slices.Contains(companyTenantIDs, m.TenantID) {
			companyMemberships = append(companyMemberships, m)
		}
	}
	if len(companyMemberships) == 0 {
		return nil, werrors.NewForbiddenError("目标用户不属于本公司")
	}
	return companyMemberships, nil
}

func (s *orgLifecycleService) resolveRecipientTenantID(
	tx *gorm.DB, root *types.Tenant, companyTenantIDs, deptIDs []uint64, targetUserID string,
) (uint64, *types.User, error) {
	var recipient types.User
	if err := lockRowsIfSupported(tx).Where("id = ?", targetUserID).First(&recipient).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil, werrors.NewValidationError("资产接收人不存在")
		}
		return 0, nil, err
	}
	if !recipient.IsActive {
		return 0, nil, werrors.NewValidationError("资产接收人必须是活跃在职员工")
	}
	memberships, err := s.validateCompanyScopeUser(tx, recipient.ID, companyTenantIDs)
	if err != nil {
		return 0, nil, werrors.NewValidationError("资产接收人必须是本公司活跃员工")
	}
	if len(memberships) == 0 {
		return 0, nil, werrors.NewValidationError("资产接收人尚未加入公司任何部门或根租户")
	}
	for _, m := range memberships {
		if slices.Contains(deptIDs, m.TenantID) {
			return m.TenantID, &recipient, nil
		}
	}
	return root.ID, &recipient, nil
}

func lockRowsIfSupported(tx *gorm.DB) *gorm.DB {
	switch tx.Name() {
	case "postgres", "mysql":
		return tx.Clauses(clause.Locking{Strength: "UPDATE"})
	default:
		return tx
	}
}

func formatArchivedAssetName(name string) string {
	trimmed := strings.TrimSpace(name)
	if strings.HasSuffix(trimmed, archivedAssetSuffix) {
		return trimmed
	}
	if trimmed == "" {
		return strings.TrimSpace(archivedAssetSuffix)
	}
	return trimmed + archivedAssetSuffix
}

func relocateKBChildTenants(tx *gorm.DB, kbID string, targetTenantID uint64, now time.Time) error {
	if err := tx.Model(&types.Knowledge{}).
		Where("knowledge_base_id = ? AND deleted_at IS NULL", kbID).
		Updates(map[string]any{"tenant_id": targetTenantID, "updated_at": now}).Error; err != nil {
		return err
	}
	if err := tx.Model(&types.Chunk{}).
		Where("knowledge_base_id = ? AND deleted_at IS NULL", kbID).
		Updates(map[string]any{"tenant_id": targetTenantID, "updated_at": now}).Error; err != nil {
		return err
	}
	for _, tbl := range []string{
		"knowledge_tags",
		"wiki_pages",
		"wiki_folders",
		"wiki_page_revisions",
		"chunk_images",
		"chunk_image_assets",
		"cloud_knowledge_connectors",
		"kb_document_acl_rules",
	} {
		if !tx.Migrator().HasTable(tbl) {
			continue
		}
		q := tx.Table(tbl).Where("knowledge_base_id = ?", kbID)
		if tx.Migrator().HasColumn(tbl, "deleted_at") {
			q = q.Where("deleted_at IS NULL")
		}
		updates := map[string]any{"tenant_id": targetTenantID}
		if tx.Migrator().HasColumn(tbl, "updated_at") {
			updates["updated_at"] = now
		}
		if err := q.Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

func relocateAgentChildTenants(tx *gorm.DB, agentID string, targetTenantID uint64, now time.Time) error {
	if agentID == "" || targetTenantID == 0 {
		return nil
	}
	for _, tbl := range []string{"agent_prompt_versions", "eval_prompt_candidates"} {
		if !tx.Migrator().HasTable(tbl) {
			continue
		}
		q := tx.Table(tbl).Where("agent_id = ?", agentID)
		if tx.Migrator().HasColumn(tbl, "deleted_at") {
			q = q.Where("deleted_at IS NULL")
		}
		updates := map[string]any{"tenant_id": targetTenantID}
		if tx.Migrator().HasColumn(tbl, "updated_at") {
			updates["updated_at"] = now
		}
		if err := q.Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

// isSharedOrPublicAgent 判断自定义智能体是否已被共享给部门/组织，或本身即部门公共资产。
// 调岗与离职不得把存在有效 agent_shares 记录的智能体拖走改租户或设为只读归档，避免误伤部门存量业务。
//
// 任务171/A67 扩展：visibility == "department" 的智能体同样是部门公共资产——它按设计就是给
// 全部门用的， creator 离职不该把它变成某个人的私产或拖去接收方租户，否则部门日常要用的
// 智能体凭空消失。私人私密智能体（private）不在此列，按个人资产移交/归档。
func isSharedOrPublicAgent(tx *gorm.DB, ag *types.CustomAgent) (bool, error) {
	if ag == nil {
		return false, nil
	}
	// 内置智能体恒为工作区资产；部门共享智能体按部门公共资产保留。
	if ag.IsBuiltin || ag.Visibility == types.AgentVisibilityDepartment {
		return true, nil
	}
	if tx.Migrator().HasTable("agent_shares") {
		var shareCount int64
		q := tx.Table("agent_shares").Where("agent_id = ? AND source_tenant_id = ?", ag.ID, ag.TenantID)
		if tx.Migrator().HasColumn("agent_shares", "deleted_at") {
			q = q.Where("deleted_at IS NULL")
		}
		if err := q.Count(&shareCount).Error; err != nil {
			return false, err
		}
		if shareCount > 0 {
			return true, nil
		}
	}
	return false, nil
}

// purgeSoftDeletedAgentShares 在修改 custom_agents.tenant_id 之前清理已软删的历史 agent_shares 行，
// 避免数据库外键约束（无 ON UPDATE CASCADE 时）因历史软删记录引用旧 source_tenant_id 报错。
func purgeSoftDeletedAgentShares(tx *gorm.DB, agentID string, sourceTenantID uint64) error {
	if !tx.Migrator().HasTable("agent_shares") || !tx.Migrator().HasColumn("agent_shares", "deleted_at") {
		return nil
	}
	return tx.Unscoped().
		Table("agent_shares").
		Where("agent_id = ? AND source_tenant_id = ? AND deleted_at IS NOT NULL", agentID, sourceTenantID).
		Delete(nil).Error
}

// OffboardMember 离职冻结与资产交接：置非活跃、写入令牌吊销水位、撤销令牌与
// kb_access_grants、按策略移交/只读归档个人库和自定义智能体、提交后刷入吊销缓存并记审计。
func (s *orgLifecycleService) OffboardMember(
	ctx context.Context, caller types.Caller, targetUserID string, req *types.OffboardMemberRequest,
) (*types.OffboardMemberResult, error) {
	root, children, callerMembership, err := s.requireCompanyRootAdmin(ctx, caller)
	if err != nil {
		return nil, err
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return nil, werrors.NewValidationError("目标用户 ID 不能为空")
	}
	if targetUserID == caller.UserID {
		return nil, werrors.NewValidationError("不能对自己执行离职冻结")
	}
	if req == nil {
		return nil, werrors.NewValidationError("请求参数不能为空")
	}
	strategy := strings.TrimSpace(req.AssetStrategy)
	if strategy != types.OffboardAssetStrategyTransfer && strategy != types.OffboardAssetStrategyArchive {
		return nil, werrors.NewValidationError("asset_strategy 只能为 transfer 或 archive")
	}
	recipientID := strings.TrimSpace(req.TargetUserID)
	if strategy == types.OffboardAssetStrategyTransfer {
		if recipientID == "" {
			return nil, werrors.NewValidationError("选择移交策略时必须指定资产接收人")
		}
		if recipientID == targetUserID {
			return nil, werrors.NewValidationError("资产接收人不能是被离职员工本人")
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if utf8.RuneCountInString(reason) > lifecycleReasonMaxRunes {
		return nil, werrors.NewValidationError("操作备注最长 512 个字符")
	}

	companyTenantIDs, deptIDs, _ := companyTenantIDSet(root, children)
	now := time.Now().UTC()
	result := &types.OffboardMemberResult{
		UserID:              targetUserID,
		AssetStrategy:       strategy,
		RevokedAt:           now,
		TransferredKBIDs:    []string{},
		ArchivedKBIDs:       []string{},
		TransferredAgentIDs: []string{},
		ArchivedAgentIDs:    []string{},
		PreservedAgentIDs:   []string{},
		RemovedTenantIDs:    []uint64{},
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 锁住所有活跃系统管理员与根租户 owner，防止并发停用最后一个兜底账号。
		var rootOwners []*types.TenantMember
		if err := lockRowsIfSupported(tx).
			Where("tenant_id = ? AND role = ? AND status = ?", root.ID, types.TenantRoleOwner, types.TenantMemberStatusActive).
			Order("id ASC").
			Find(&rootOwners).Error; err != nil {
			return err
		}
		admins, err := lockActiveSystemAdminsInTx(tx)
		if err != nil {
			return err
		}

		var target types.User
		if err := lockRowsIfSupported(tx).Where("id = ?", targetUserID).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return werrors.NewNotFoundError("目标员工不存在")
			}
			return err
		}
		result.Username = target.Username
		result.Email = target.Email

		memberships, err := s.validateCompanyScopeUser(tx, target.ID, companyTenantIDs)
		if err != nil {
			return err
		}
		// 离职会清空 tenant_id 并软删成员关系，重试时须用历史成员关系确认归属。
		// 先确认公司范围，再暴露停用状态，避免对跨公司或无归属用户泄露账号状态。
		if len(memberships) == 0 && !slices.Contains(companyTenantIDs, target.TenantID) {
			if target.TenantID != 0 {
				return werrors.NewForbiddenError("目标用户不属于本公司")
			}
			var historicalMemberships int64
			if err := tx.Unscoped().Model(&types.TenantMember{}).
				Where("user_id = ? AND tenant_id IN ?", target.ID, companyTenantIDs).
				Count(&historicalMemberships).Error; err != nil {
				return err
			}
			if historicalMemberships == 0 {
				return werrors.NewForbiddenError("目标用户不属于本公司")
			}
		}
		if !target.IsActive {
			return werrors.NewConflictError("该员工已处于离职或停用状态")
		}

		// 防停用最后一个活跃公司根租户 Owner。
		isTargetRootOwner := false
		activeOtherRootOwners := 0
		for _, ro := range rootOwners {
			if ro.UserID == target.ID {
				isTargetRootOwner = true
				continue
			}
			var u types.User
			if uErr := tx.Select("id, is_active").Where("id = ?", ro.UserID).First(&u).Error; uErr == nil && u.IsActive {
				activeOtherRootOwners++
			}
		}
		if isTargetRootOwner && activeOtherRootOwners == 0 {
			return werrors.NewConflictError("不能停用最后一个公司根租户所有者")
		}
		if target.IsSystemAdmin && countActiveSystemAdminsExclude(admins, target.ID) == 0 {
			return werrors.NewConflictError("不能停用最后一个系统管理员")
		}
		// 垂直越权防线（P1）：普通根 Admin 不得离职冻结根 Owner；非 SystemAdmin 不得离职冻结 SystemAdmin。
		if isTargetRootOwner && (callerMembership == nil || callerMembership.Role != types.TenantRoleOwner) &&
			!types.IsSystemAdminFromContext(ctx) {
			return werrors.NewForbiddenError("仅公司根租户所有者可执行根租户所有者的离职冻结")
		}
		var callerUser types.User
		if cErr := tx.Select("id, is_system_admin").Where("id = ?", caller.UserID).First(&callerUser).Error; cErr != nil {
			return cErr
		}
		if target.IsSystemAdmin && !callerUser.IsSystemAdmin {
			return werrors.NewForbiddenError("仅系统管理员可执行系统管理员账号的离职冻结")
		}

		// 解析接收人（移交策略）。
		var destTenantID uint64
		var recipient *types.User
		if strategy == types.OffboardAssetStrategyTransfer {
			destTenantID, recipient, err = s.resolveRecipientTenantID(tx, root, companyTenantIDs, deptIDs, recipientID)
			if err != nil {
				return err
			}
			result.TargetUserID = recipient.ID
			result.TargetUsername = recipient.Username
		}

		// 2. 置非活跃状态 + 写入 tokens_revoked_after 水位 + 清空租户指针。
		prefs := target.Preferences
		prefs.LastActiveTenantID = nil
		if err := tx.Model(&types.User{}).Where("id = ?", target.ID).Updates(map[string]any{
			"is_active":            false,
			"tokens_revoked_after": now,
			"tenant_id":            nil,
			"preferences":          prefs,
			"updated_at":           now,
		}).Error; err != nil {
			return err
		}

		// 3. 吊销数据库中的全部访问/刷新令牌。
		if err := tx.Model(&types.AuthToken{}).
			Where("user_id = ? AND is_revoked = ?", target.ID, false).
			Updates(map[string]any{"is_revoked": true, "updated_at": now}).Error; err != nil {
			return err
		}

		// 4. 移出本公司全部成员关系。
		for _, m := range memberships {
			result.RemovedTenantIDs = append(result.RemovedTenantIDs, m.TenantID)
		}
		if len(companyTenantIDs) > 0 {
			if err := tx.Where("user_id = ? AND tenant_id IN ?", target.ID, companyTenantIDs).
				Delete(&types.TenantMember{}).Error; err != nil {
				return err
			}
		}

		// 5. 即时清空其全部有效 kb_access_grants（含借调/分享/再分配；含其个人库对外发出的 share 授权）。
		grantRes := tx.Model(&types.KBBorrowGrant{}).
			Where("status = ? AND (grantee_user_id = ? OR (granted_by = ? AND grant_kind = ?))",
				types.KBGrantStatusActive, target.ID, target.ID, types.KBGrantKindShare).
			Updates(map[string]any{
				"status":     types.KBGrantStatusRevoked,
				"revoked_at": &now,
			})
		if grantRes.Error != nil {
			return grantRes.Error
		}
		result.RevokedGrantsCount = grantRes.RowsAffected

		// 清理待审批入部/借调申请，防离职后残留在审批队列。
		if err := tx.Model(&types.KBBorrowRequest{}).
			Where("requester_user_id = ? AND status = ?", target.ID, types.KBBorrowStatusPending).
			Updates(map[string]any{
				"status":         types.KBBorrowStatusRejected,
				"reviewed_by":    caller.UserID,
				"reviewed_at":    &now,
				"review_comment": "员工离职冻结自动关闭",
			}).Error; err != nil {
			return err
		}
		if err := tx.Model(&types.DepartmentJoinRequest{}).
			Where("user_id = ? AND status = ?", target.ID, types.DepartmentJoinStatusPending).
			Updates(map[string]any{
				"status":      types.DepartmentJoinStatusRejected,
				"reviewed_by": caller.UserID,
				"reviewed_at": &now,
			}).Error; err != nil {
			return err
		}

		// 6. 处置名下个人知识库。
		var personalKBs []*types.KnowledgeBase
		if err := tx.Where("tenant_id IN ? AND hierarchy = ? AND creator_id = ? AND deleted_at IS NULL",
			companyTenantIDs, types.KBHierarchyPersonal, target.ID).
			Find(&personalKBs).Error; err != nil {
			return err
		}
		for _, kb := range personalKBs {
			if strategy == types.OffboardAssetStrategyTransfer {
				if err := tx.Model(&types.KnowledgeBase{}).
					Where("id = ?", kb.ID).
					Updates(map[string]any{
						"creator_id": recipient.ID,
						"tenant_id":  destTenantID,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				if kb.TenantID != destTenantID {
					if err := relocateKBChildTenants(tx, kb.ID, destTenantID, now); err != nil {
						return err
					}
				}
				result.TransferredKBIDs = append(result.TransferredKBIDs, kb.ID)
			} else {
				if err := tx.Model(&types.KnowledgeBase{}).
					Where("id = ?", kb.ID).
					Updates(map[string]any{
						"creator_id": "",
						"tenant_id":  root.ID,
						"name":       formatArchivedAssetName(kb.Name),
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				if kb.TenantID != root.ID {
					if err := relocateKBChildTenants(tx, kb.ID, root.ID, now); err != nil {
						return err
					}
				}
				result.ArchivedKBIDs = append(result.ArchivedKBIDs, kb.ID)
			}
		}

		// 6.5 任务172/A67：处置名下个人技能。
		//
		// 个人技能与个人库、私密智能体同属个人资产：离职后人没了，留着既无人
		// 使用也没人能看见（服务层按 user_id 限定，别人的上下文里根本查不到），
		// 只会变成永远读不到的残留行。两种策略一律软删——不存在"把个人技能
		// 交接给接收人"这回事，那是某个人的工作笔记，不是部门资产。
		if err := tx.Where("tenant_id IN ? AND user_id = ? AND deleted_at IS NULL",
			companyTenantIDs, target.ID).
			Delete(&types.PersonalSkill{}).Error; err != nil {
			return err
		}

		// 7. 处置名下自定义智能体（共享/公共智能体保留在原部门且不破坏 agent_shares）。
		var agents []*types.CustomAgent
		if err := tx.Where("tenant_id IN ? AND is_builtin = ? AND created_by = ? AND deleted_at IS NULL",
			companyTenantIDs, false, target.ID).
			Find(&agents).Error; err != nil {
			return err
		}
		for _, ag := range agents {
			shared, sErr := isSharedOrPublicAgent(tx, ag)
			if sErr != nil {
				return sErr
			}
			if shared {
				newCreator := ""
				if strategy == types.OffboardAssetStrategyTransfer && recipient != nil {
					var cnt int64
					if mErr := tx.Model(&types.TenantMember{}).
						Where("user_id = ? AND tenant_id = ? AND status = ?", recipient.ID, ag.TenantID, types.TenantMemberStatusActive).
						Count(&cnt).Error; mErr != nil {
						return mErr
					}
					if cnt > 0 {
						newCreator = recipient.ID
					}
				}
				if err := tx.Model(&types.CustomAgent{}).
					Where("id = ? AND tenant_id = ?", ag.ID, ag.TenantID).
					Updates(map[string]any{
						"created_by": newCreator,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				result.PreservedAgentIDs = append(result.PreservedAgentIDs, ag.ID)
				continue
			}

			if strategy == types.OffboardAssetStrategyTransfer {
				if destTenantID != ag.TenantID {
					if pErr := purgeSoftDeletedAgentShares(tx, ag.ID, ag.TenantID); pErr != nil {
						return pErr
					}
				}
				if err := tx.Model(&types.CustomAgent{}).
					Where("id = ? AND tenant_id = ?", ag.ID, ag.TenantID).
					Updates(map[string]any{
						"created_by": recipient.ID,
						"tenant_id":  destTenantID,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				if err := relocateAgentChildTenants(tx, ag.ID, destTenantID, now); err != nil {
					return err
				}
				result.TransferredAgentIDs = append(result.TransferredAgentIDs, ag.ID)
			} else {
				if root.ID != ag.TenantID {
					if pErr := purgeSoftDeletedAgentShares(tx, ag.ID, ag.TenantID); pErr != nil {
						return pErr
					}
				}
				ag.Config.ArchivedReadOnly = true
				if err := tx.Model(&types.CustomAgent{}).
					Where("id = ? AND tenant_id = ?", ag.ID, ag.TenantID).
					Updates(map[string]any{
						"created_by": "",
						"tenant_id":  root.ID,
						"name":       formatArchivedAssetName(ag.Name),
						"config":     ag.Config,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
				if err := relocateAgentChildTenants(tx, ag.ID, root.ID, now); err != nil {
					return err
				}
				result.ArchivedAgentIDs = append(result.ArchivedAgentIDs, ag.ID)
			}
		}

		// S1/S3 离职级联回收（P0-4）：下线该员工创建或发布的自动工作流、取消其在途运行、吊销其创建的 API Key。
		if err := revokeWorkflowsAndAPIKeysOnLifecycle(tx, companyTenantIDs, target.ID, now, "member offboarded"); err != nil {
			return err
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	notifyOrgChanged(s.notifier, root.ID, "member.offboarded")

	// 事务提交后立刻写入 Redis + 本地失效水位，确保旧 JWT 在 1 秒内全接口 401。
	if s.revocationStore != nil {
		if rErr := s.revocationStore.MarkRevoked(ctx, targetUserID, now); rErr != nil {
			logger.Warnf(ctx, "offboard MarkRevoked redis sync failed: user=%s err=%v", targetUserID, rErr)
		}
	}

	s.emitLifecycleAudit(ctx, root.ID, caller, types.AuditActionMemberOffboarded, targetUserID, map[string]any{
		"operator_user_id":          caller.UserID,
		"target_user_id":            result.UserID,
		"target_username":           result.Username,
		"target_email":              result.Email,
		"asset_strategy":            result.AssetStrategy,
		"target_recipient_user_id":  result.TargetUserID,
		"target_recipient_username": result.TargetUsername,
		"revoked_grants_count":      result.RevokedGrantsCount,
		"transferred_kb_ids":        result.TransferredKBIDs,
		"archived_kb_ids":           result.ArchivedKBIDs,
		"transferred_agent_ids":     result.TransferredAgentIDs,
		"archived_agent_ids":        result.ArchivedAgentIDs,
		"preserved_agent_ids":       result.PreservedAgentIDs,
		"removed_tenant_ids":        result.RemovedTenantIDs,
		"revoked_at":                now.Format(time.RFC3339Nano),
		"reason":                    reason,
	})

	logger.Infof(ctx, "Member offboarded: user=%s strategy=%s grants_revoked=%d kbs=%d/%d agents=%d/%d by=%s",
		targetUserID, strategy, result.RevokedGrantsCount,
		len(result.TransferredKBIDs), len(result.ArchivedKBIDs),
		len(result.TransferredAgentIDs), len(result.ArchivedAgentIDs), caller.UserID)
	return result, nil
}

// TransferDepartment 跨部门调岗：校验同公司目标启用部门，迁入目标部门成员表并
// 同步用户归属租户与个人资产租户，按开关保留或默认清空原部门专属再分配授权，全量落审计。
func (s *orgLifecycleService) TransferDepartment(
	ctx context.Context, caller types.Caller, targetUserID string, req *types.TransferDepartmentRequest,
) (*types.TransferDepartmentResult, error) {
	root, children, _, err := s.requireCompanyRootAdmin(ctx, caller)
	if err != nil {
		return nil, err
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return nil, werrors.NewValidationError("目标用户 ID 不能为空")
	}
	if req == nil || req.TargetDepartmentID == 0 {
		return nil, werrors.NewValidationError("目标部门 ID 不能为空")
	}
	reason := strings.TrimSpace(req.Reason)
	if utf8.RuneCountInString(reason) > lifecycleReasonMaxRunes {
		return nil, werrors.NewValidationError("调岗原因最长 512 个字符")
	}

	targetRole := types.TenantRole(strings.TrimSpace(req.Role))
	if targetRole == "" {
		targetRole = types.TenantRoleContributor
	}
	if targetRole != types.TenantRoleViewer && targetRole != types.TenantRoleContributor && targetRole != types.TenantRoleAdmin {
		return nil, werrors.NewValidationError("调岗目标角色只能为 viewer、contributor 或 admin")
	}

	companyTenantIDs, deptIDs, tenantByID := companyTenantIDSet(root, children)
	targetDept, ok := tenantByID[req.TargetDepartmentID]
	if !ok || targetDept == nil || targetDept.ParentID == nil || *targetDept.ParentID != root.ID {
		return nil, werrors.NewValidationError("目标部门不存在或不属于本公司")
	}
	if targetDept.Status != types.DepartmentStatusActive {
		return nil, werrors.NewConflictError("目标部门已停用，无法调入")
	}

	now := time.Now().UTC()
	result := &types.TransferDepartmentResult{
		UserID:                  targetUserID,
		FromDepartmentIDs:       []uint64{},
		TargetDepartmentID:      targetDept.ID,
		TargetDepartmentName:    targetDept.Name,
		Role:                    string(targetRole),
		KeepOldDepartmentGrants: req.KeepOldDepartmentGrants,
		MovedPersonalKBIDs:      []string{},
		MovedCustomAgentIDs:     []string{},
		PreservedAgentIDs:       []string{},
	}

	transferredOut := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var target types.User
		if err := lockRowsIfSupported(tx).Where("id = ?", targetUserID).First(&target).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return werrors.NewNotFoundError("目标员工不存在")
			}
			return err
		}
		if !target.IsActive {
			return werrors.NewConflictError("目标员工已停用，无法跨部门调岗")
		}
		result.Username = target.Username
		result.Email = target.Email

		memberships, err := s.validateCompanyScopeUser(tx, target.ID, companyTenantIDs)
		if err != nil {
			return err
		}
		if len(memberships) == 0 && target.TenantID != 0 && !slices.Contains(companyTenantIDs, target.TenantID) {
			return werrors.NewForbiddenError("目标用户不属于本公司")
		}

		alreadyInTarget := false
		fromDeptIDs := make([]uint64, 0, len(memberships))
		for _, m := range memberships {
			if !slices.Contains(deptIDs, m.TenantID) {
				continue
			}
			if m.TenantID == targetDept.ID {
				alreadyInTarget = true
				continue
			}
			fromDeptIDs = append(fromDeptIDs, m.TenantID)
		}
		if alreadyInTarget && len(fromDeptIDs) == 0 {
			return werrors.NewConflictError("该员工已在目标部门中")
		}
		result.FromDepartmentIDs = fromDeptIDs

		if len(fromDeptIDs) > 0 {
			transferredOut = true
			if err := tx.Where("user_id = ? AND tenant_id IN ?", target.ID, fromDeptIDs).
				Delete(&types.TenantMember{}).Error; err != nil {
				return err
			}
		}

		if alreadyInTarget {
			if err := tx.Model(&types.TenantMember{}).
				Where("user_id = ? AND tenant_id = ?", target.ID, targetDept.ID).
				Updates(map[string]any{"role": targetRole, "updated_at": now}).Error; err != nil {
				return err
			}
		} else {
			invitedBy := caller.UserID
			var existing types.TenantMember
			findErr := tx.Unscoped().
				Where("user_id = ? AND tenant_id = ?", target.ID, targetDept.ID).
				Order("CASE WHEN deleted_at IS NULL THEN 0 ELSE 1 END, id DESC").
				First(&existing).Error
			switch {
			case findErr == nil:
				if err := tx.Unscoped().Model(&types.TenantMember{}).
					Where("id = ?", existing.ID).
					Updates(map[string]any{
						"deleted_at": nil,
						"status":     types.TenantMemberStatusActive,
						"role":       targetRole,
						"invited_by": &invitedBy,
						"joined_at":  now,
						"updated_at": now,
					}).Error; err != nil {
					return err
				}
			case errors.Is(findErr, gorm.ErrRecordNotFound):
				member := &types.TenantMember{
					UserID:    target.ID,
					TenantID:  targetDept.ID,
					Role:      targetRole,
					Status:    types.TenantMemberStatusActive,
					InvitedBy: &invitedBy,
					JoinedAt:  now,
				}
				if err := tx.Create(member).Error; err != nil {
					return err
				}
			default:
				return findErr
			}
		}

		// 同步用户归属部门租户与 last_active_tenant_id；若移除原部门成员关系，推进吊销水位使旧 JWT 返回 401。
		userUpdates := map[string]any{"updated_at": now}
		if transferredOut {
			userUpdates["tokens_revoked_after"] = now
			if err := tx.Model(&types.AuthToken{}).
				Where("user_id = ? AND is_revoked = ?", target.ID, false).
				Updates(map[string]any{"is_revoked": true, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		if target.TenantID == 0 || slices.Contains(fromDeptIDs, target.TenantID) {
			userUpdates["tenant_id"] = targetDept.ID
		}
		if target.Preferences.LastActiveTenantID != nil && slices.Contains(fromDeptIDs, *target.Preferences.LastActiveTenantID) {
			prefs := target.Preferences
			newPref := targetDept.ID
			prefs.LastActiveTenantID = &newPref
			userUpdates["preferences"] = prefs
		}
		if err := tx.Model(&types.User{}).Where("id = ?", target.ID).Updates(userUpdates).Error; err != nil {
			return err
		}

		// 将员工在原部门的个人库与非共享私有自定义智能体同步迁移到目标部门租户。
		if len(fromDeptIDs) > 0 {
			var personalKBs []*types.KnowledgeBase
			if err := tx.Where("tenant_id IN ? AND hierarchy = ? AND creator_id = ? AND deleted_at IS NULL",
				fromDeptIDs, types.KBHierarchyPersonal, target.ID).
				Find(&personalKBs).Error; err != nil {
				return err
			}
			for _, kb := range personalKBs {
				if err := tx.Model(&types.KnowledgeBase{}).
					Where("id = ?", kb.ID).
					Updates(map[string]any{"tenant_id": targetDept.ID, "updated_at": now}).Error; err != nil {
					return err
				}
				if err := relocateKBChildTenants(tx, kb.ID, targetDept.ID, now); err != nil {
					return err
				}
				result.MovedPersonalKBIDs = append(result.MovedPersonalKBIDs, kb.ID)
			}

			// 任务172/A67：个人技能随人迁到目标部门租户。它与个人库、私密智能体
			// 一样按 (tenant_id, user_id) 归属，tenant_id 变了技能必须跟着变，
			// 否则新部门的上下文里查不到、旧部门的残留行又永远读不到。
			if err := tx.Model(&types.PersonalSkill{}).
				Where("tenant_id IN ? AND user_id = ? AND deleted_at IS NULL", fromDeptIDs, target.ID).
				Updates(map[string]any{"tenant_id": targetDept.ID, "updated_at": now}).Error; err != nil {
				return err
			}

			var agents []*types.CustomAgent
			if err := tx.Where("tenant_id IN ? AND is_builtin = ? AND created_by = ? AND deleted_at IS NULL",
				fromDeptIDs, false, target.ID).
				Find(&agents).Error; err != nil {
				return err
			}
			for _, ag := range agents {
				shared, sErr := isSharedOrPublicAgent(tx, ag)
				if sErr != nil {
					return sErr
				}
				if shared {
					result.PreservedAgentIDs = append(result.PreservedAgentIDs, ag.ID)
					continue
				}
				if targetDept.ID != ag.TenantID {
					if pErr := purgeSoftDeletedAgentShares(tx, ag.ID, ag.TenantID); pErr != nil {
						return pErr
					}
				}
				if err := tx.Model(&types.CustomAgent{}).
					Where("id = ? AND tenant_id = ?", ag.ID, ag.TenantID).
					Updates(map[string]any{"tenant_id": targetDept.ID, "updated_at": now}).Error; err != nil {
					return err
				}
				if err := relocateAgentChildTenants(tx, ag.ID, targetDept.ID, now); err != nil {
					return err
				}
				result.MovedCustomAgentIDs = append(result.MovedCustomAgentIDs, ag.ID)
			}
		}

		// 默认收回原部门专属再分配授权（grant_kind = 'assign'）。
		if !req.KeepOldDepartmentGrants && len(fromDeptIDs) > 0 {
			var parentGrantIDs []string
			if err := tx.Model(&types.KBBorrowGrant{}).
				Where("grantee_tenant_id IN ?", fromDeptIDs).
				Pluck("id", &parentGrantIDs).Error; err != nil {
				return err
			}
			grantQuery := tx.Model(&types.KBBorrowGrant{}).
				Where("grantee_user_id = ? AND status = ? AND grant_kind = ?",
					target.ID, types.KBGrantStatusActive, types.KBGrantKindAssign)
			if len(parentGrantIDs) > 0 {
				grantQuery = grantQuery.Where("parent_grant_id IN ? OR parent_grant_id IS NULL", parentGrantIDs)
			} else {
				grantQuery = grantQuery.Where("parent_grant_id IS NULL")
			}
			res := grantQuery.Updates(map[string]any{
				"status":     types.KBGrantStatusRevoked,
				"revoked_at": &now,
			})
			if res.Error != nil {
				return res.Error
			}
			result.RevokedGrantsCount = res.RowsAffected
		}

		// S1/S3 调岗级联回收（P0-4）：员工离开原部门后，下线其在原部门发布的自动工作流、取消原部门在途运行、吊销其在原部门创建的 API Key。
		if len(fromDeptIDs) > 0 {
			if err := revokeWorkflowsAndAPIKeysOnLifecycle(tx, fromDeptIDs, target.ID, now, "member transferred out of department"); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}
	notifyOrgChanged(s.notifier, root.ID, "member.department_transferred")

	if transferredOut && s.revocationStore != nil {
		if rErr := s.revocationStore.MarkRevoked(ctx, targetUserID, now); rErr != nil {
			logger.Warnf(ctx, "transfer MarkRevoked redis sync failed: user=%s err=%v", targetUserID, rErr)
		}
	}

	s.emitLifecycleAudit(ctx, root.ID, caller, types.AuditActionMemberDepartmentTransferred, targetUserID, map[string]any{
		"operator_user_id":           caller.UserID,
		"target_user_id":             result.UserID,
		"target_username":            result.Username,
		"target_email":               result.Email,
		"from_department_ids":        result.FromDepartmentIDs,
		"target_department_id":       result.TargetDepartmentID,
		"target_department_name":     result.TargetDepartmentName,
		"role":                       result.Role,
		"keep_old_department_grants": result.KeepOldDepartmentGrants,
		"revoked_grants_count":       result.RevokedGrantsCount,
		"moved_personal_kb_ids":      result.MovedPersonalKBIDs,
		"moved_custom_agent_ids":     result.MovedCustomAgentIDs,
		"preserved_agent_ids":        result.PreservedAgentIDs,
		"reason":                     reason,
	})

	logger.Infof(ctx, "Member transferred department: user=%s from=%v to=%d(%s) keep_grants=%v revoked=%d by=%s",
		targetUserID, result.FromDepartmentIDs, targetDept.ID, targetDept.Name,
		req.KeepOldDepartmentGrants, result.RevokedGrantsCount, caller.UserID)
	return result, nil
}

func (s *orgLifecycleService) emitLifecycleAudit(
	ctx context.Context, rootTenantID uint64, caller types.Caller,
	action types.AuditAction, targetUserID string, details map[string]any,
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
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:     rootTenantID,
		ActorUserID:  caller.UserID,
		ActorRole:    auditActorRole(ctx),
		Action:       action,
		TargetType:   "user",
		TargetID:     targetUserID,
		TargetUserID: targetUserID,
		Outcome:      types.AuditOutcomeSuccess,
		Details:      detailJSON,
	}); err != nil {
		logger.Warnf(ctx, "org lifecycle audit failed: action=%s target=%s err=%v", action, targetUserID, err)
	}
}

func lockActiveSystemAdminsInTx(tx *gorm.DB) ([]types.User, error) {
	if tx.Name() == "sqlite" {
		if err := tx.Model(&types.User{}).Where("is_system_admin = ?", true).
			UpdateColumn("is_system_admin", true).Error; err != nil {
			return nil, err
		}
	}
	var admins []types.User
	err := lockRowsIfSupported(tx).Where("is_system_admin = ?", true).Order("id ASC").Find(&admins).Error
	return admins, err
}

func countActiveSystemAdminsExclude(admins []types.User, excludeID string) int {
	n := 0
	for _, a := range admins {
		if a.ID != excludeID && a.IsActive {
			n++
		}
	}
	return n
}

// revokeWorkflowsAndAPIKeysOnLifecycle cascades member offboarding/transfer onto S1 workflows and S3 API keys.
// Guarded by Migrator().HasTable / HasColumn so partial-schema unit tests remain unaffected.
func revokeWorkflowsAndAPIKeysOnLifecycle(
	tx *gorm.DB, tenantIDs []uint64, targetUserID string, now time.Time, reason string,
) error {
	if len(tenantIDs) == 0 || targetUserID == "" {
		return nil
	}
	if tx.Migrator().HasTable("workflow_definitions") {
		updates := map[string]any{
			"is_published": false,
			"updated_at":   now,
		}
		hasPubCol := tx.Migrator().HasColumn(&types.WorkflowDefinition{}, "published_by")
		if hasPubCol {
			updates["published_by"] = ""
			if err := tx.Table("workflow_definitions").
				Where("tenant_id IN ? AND (created_by = ? OR published_by = ?) AND deleted_at IS NULL",
					tenantIDs, targetUserID, targetUserID).
				Updates(updates).Error; err != nil {
				return err
			}
		} else {
			if err := tx.Table("workflow_definitions").
				Where("tenant_id IN ? AND created_by = ? AND deleted_at IS NULL", tenantIDs, targetUserID).
				Updates(updates).Error; err != nil {
				return err
			}
		}
	}
	if tx.Migrator().HasTable("workflow_runs") {
		if err := tx.Table("workflow_runs").
			Where("tenant_id IN ? AND created_by = ? AND status IN ?", tenantIDs, targetUserID, []string{
				types.WorkflowRunPending,
				types.WorkflowRunRunning,
				types.WorkflowRunWaitingApproval,
			}).
			Updates(map[string]any{
				"status":        types.WorkflowRunCancelled,
				"error_message": reason,
				"completed_at":  &now,
				"updated_at":    now,
			}).Error; err != nil {
			return err
		}
	}
	if tx.Migrator().HasTable("tenant_api_keys") && tx.Migrator().HasColumn("tenant_api_keys", "created_by") {
		if err := tx.Table("tenant_api_keys").
			Where("(tenant_id IN ? OR tenant_id IS NULL OR tenant_id = 0) AND created_by = ? AND revoked_at IS NULL",
				tenantIDs, targetUserID).
			Updates(map[string]any{
				"revoked_at": &now,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
	}
	if err := closeActiveDirectivesOnLifecycle(tx, tenantIDs, targetUserID, now, reason); err != nil {
		return err
	}
	// PROD-P1-06: Cascade member offboarding/transfer onto scheduled automations & in-flight runs.
	if tx.Migrator().HasTable("automations") {
		if err := tx.Table("automations").
			Where("tenant_id IN ? AND owner_user_id = ? AND deleted_at IS NULL AND enabled = ?",
				tenantIDs, targetUserID, true).
			Updates(map[string]any{
				"enabled":    false,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
	}
	if tx.Migrator().HasTable("automation_runs") && tx.Migrator().HasTable("automations") {
		var ownedAutoIDs []string
		if err := tx.Table("automations").
			Where("tenant_id IN ? AND owner_user_id = ?", tenantIDs, targetUserID).
			Pluck("id", &ownedAutoIDs).Error; err != nil {
			return err
		}
		if len(ownedAutoIDs) > 0 {
			if err := tx.Table("automation_runs").
				Where("tenant_id IN ? AND automation_id IN ? AND status IN ?", tenantIDs, ownedAutoIDs, []string{
					string(types.AutomationRunQueued),
					string(types.AutomationRunRunning),
					string(types.AutomationRunAwaitingApproval),
				}).
				Updates(map[string]any{
					"status":      string(types.AutomationRunCancelled),
					"error":       reason,
					"finished_at": &now,
					"updated_at":  now,
				}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// closeActiveDirectivesOnLifecycle advances in-flight AI directives initiated by targetUserID to failed,
// and in-flight human directives targeting targetUserID in left departments to completed (preserving immutable content/title).
func closeActiveDirectivesOnLifecycle(
	tx *gorm.DB, tenantIDs []uint64, targetUserID string, now time.Time, reason string,
) error {
	if !tx.Migrator().HasTable("supervisor_directives") {
		return nil
	}
	hasEvents := tx.Migrator().HasTable("directive_events")
	hasTargetKind := tx.Migrator().HasColumn("supervisor_directives", "target_kind")

	if hasTargetKind {
		var aiRows []struct {
			ID string `gorm:"column:id"`
		}
		if err := tx.Table("supervisor_directives").
			Select("id").
			Where("target_dept_tenant_id IN ? AND sender_user_id = ? AND target_kind IN ? AND status IN ?",
				tenantIDs, targetUserID,
				[]string{string(types.DirectiveTargetAIAgent), string(types.DirectiveTargetAIAutomation)},
				[]string{string(types.DirectiveStatusPendingConfirmation), string(types.DirectiveStatusExecuting)},
			).
			Find(&aiRows).Error; err != nil {
			return err
		}
		if len(aiRows) > 0 {
			ids := make([]string, 0, len(aiRows))
			for _, r := range aiRows {
				ids = append(ids, r.ID)
			}
			if err := tx.Table("supervisor_directives").
				Where("id IN ?", ids).
				Updates(map[string]any{
					"status":     string(types.DirectiveStatusFailed),
					"updated_at": now,
				}).Error; err != nil {
				return err
			}
			if hasEvents {
				for _, id := range ids {
					if err := tx.Create(&types.DirectiveEvent{
						ID:          uuid.NewString(),
						DirectiveID: id,
						ActorUserID: targetUserID,
						EventType:   string(types.DirectiveStatusFailed),
						Channel:     types.DirectiveChannelWebSSE,
						Note:        "ai_cancelled_on_lifecycle",
						CreatedAt:   now,
					}).Error; err != nil {
						return err
					}
				}
			}
		}
	}

	humanQuery := tx.Table("supervisor_directives").
		Select("id, reply_summary").
		Where("target_dept_tenant_id IN ? AND target_user_id = ? AND status IN ?",
			tenantIDs, targetUserID,
			[]string{
				string(types.DirectiveStatusSent),
				string(types.DirectiveStatusDelivered),
				string(types.DirectiveStatusRead),
				string(types.DirectiveStatusReplied),
			})
	if hasTargetKind {
		humanQuery = humanQuery.Where("target_kind = ? OR target_kind = ''", string(types.DirectiveTargetHuman))
	}
	var humanRows []struct {
		ID           string `gorm:"column:id"`
		ReplySummary string `gorm:"column:reply_summary"`
	}
	if err := humanQuery.Find(&humanRows).Error; err != nil {
		return err
	}
	autoSummary := "[系统自动结案：" + reason + "]"
	for _, r := range humanRows {
		patch := map[string]any{
			"status":       string(types.DirectiveStatusCompleted),
			"completed_at": &now,
			"updated_at":   now,
		}
		if strings.TrimSpace(r.ReplySummary) == "" {
			patch["reply_summary"] = autoSummary
		}
		if err := tx.Table("supervisor_directives").Where("id = ?", r.ID).Updates(patch).Error; err != nil {
			return err
		}
		if hasEvents {
			if err := tx.Create(&types.DirectiveEvent{
				ID:          uuid.NewString(),
				DirectiveID: r.ID,
				ActorUserID: targetUserID,
				EventType:   string(types.DirectiveStatusCompleted),
				Channel:     types.DirectiveChannelWebSSE,
				Note:        reason,
				CreatedAt:   now,
			}).Error; err != nil {
				return err
			}
		}
	}
	return nil
}
