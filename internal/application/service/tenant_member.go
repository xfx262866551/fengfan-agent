package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	apprepo "github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// isDuplicateMembership recognises the unique-constraint violation that
// the tenant_members partial unique index throws when two concurrent
// AddMember / EnsureOwner calls race past the in-service Get() check.
// We map this to ErrMembershipAlreadyExists so handlers can return 409
// instead of an opaque 500; the underlying DB still rejects the second
// insert, so this is purely about error-translation, not weakening any
// invariant.
//
// gorm.ErrDuplicatedKey covers the dialect-translated case (gorm ≥1.25
// with TranslateError enabled). The string match on "duplicate" /
// "unique" is the fallback for raw drivers that don't surface the
// sentinel — Postgres "duplicate key value violates unique constraint",
// SQLite "UNIQUE constraint failed", MySQL "Duplicate entry" all
// contain at least one of those tokens.
func isDuplicateMembership(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint")
}

// Sentinel errors returned by tenantMemberService. Callers compare with
// errors.Is to render appropriate HTTP responses (404 / 409 / 403).
var (
	// ErrMembershipNotFound is returned when no active membership row
	// matches the (user, tenant) pair the caller requested.
	ErrMembershipNotFound = errors.New("tenant membership not found")

	// ErrMembershipAlreadyExists is returned by AddMember when the
	// (user, tenant) pair already has an active membership.
	ErrMembershipAlreadyExists = errors.New("tenant membership already exists")

	// ErrInvalidTenantRole is returned when the caller passes a role
	// value that is not one of the four defined TenantRole constants.
	ErrInvalidTenantRole = errors.New("invalid tenant role")

	// ErrAPIKeyCannotAssignOwner is returned when an API-key principal
	// attempts to persist the Owner role through member or invitation
	// management. manage_members deliberately excludes ownership transfer:
	// a machine principal may manage lower roles, but must never mint a
	// durable human Owner who could subsequently manage API keys or delete
	// the tenant.
	ErrAPIKeyCannotAssignOwner = errors.New("API keys cannot assign the owner role")

	// ErrLastOwner is returned when an operation would leave the tenant
	// without an active Owner. Demoting the last Owner or removing them
	// is forbidden; an explicit ownership transfer must happen first.
	ErrLastOwner = errors.New("cannot demote or remove the last active owner of the tenant")
)

const (
	listMembersDefaultPageSize = 20
	listMembersMaxPageSize     = 100
)

// tenantMemberService implements interfaces.TenantMemberService.
type tenantMemberService struct {
	repo      interfaces.TenantMemberRepository
	audit     interfaces.AuditLogService     // optional; nil ⇒ no audit, business ops still succeed
	userRepo  interfaces.UserRepository      // optional; used to clear stale home-tenant pointers
	tokenRepo interfaces.AuthTokenRepository // optional; used to revoke sessions after removal
	rootRepo  CompanyRootTenantResolver      // optional; resolves notification fanout scope
	notifier  OfficeOrgChangeNotifier        // optional; nil disables office broadcasts
	tenants   MemberProfileTenantReader      // optional; validates company/department scope
}

// NewTenantMemberService constructs the service. Wired up via the DI
// container alongside the other application services. The auditService
// is optional — passing nil disables durable audit but keeps the
// underlying mutations working, so a container reshuffle that
// constructs tenant_member before audit_log won't crash and tests
// don't need to stub the dependency unless they care about audit
// behaviour.
//
// userRepo / tokenRepo are also optional and only used by RemoveMember
// cleanup: after a membership is soft-deleted we best-effort clear a
// dangling users.tenant_id / LastActiveTenantID and revoke outstanding
// sessions so the removed user cannot keep a JWT scoped to a workspace
// they no longer belong to. Passing nil keeps unit tests that only
// exercise membership invariants free of extra stubs.
func NewTenantMemberService(
	repo interfaces.TenantMemberRepository,
	audit interfaces.AuditLogService,
	userRepo interfaces.UserRepository,
	tokenRepo interfaces.AuthTokenRepository,
) interfaces.TenantMemberService {
	return &tenantMemberService{
		repo:      repo,
		audit:     audit,
		userRepo:  userRepo,
		tokenRepo: tokenRepo,
	}
}

// SetOrgChangeNotifier wires office broadcasts without widening the member
// service's public interface.
func (s *tenantMemberService) SetOrgChangeNotifier(notifier OfficeOrgChangeNotifier) {
	s.notifier = notifier
}

// SetCompanyRootTenantResolver supplies the company scope for broadcasts.
func (s *tenantMemberService) SetCompanyRootTenantResolver(resolver CompanyRootTenantResolver) {
	s.rootRepo = resolver
}

// MemberProfileTenantReader 是岗位更新所需的租户层级读面。
type MemberProfileTenantReader interface {
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// SetProfileTenantReader 注入岗位更新的公司/部门范围校验面。
func (s *tenantMemberService) SetProfileTenantReader(reader MemberProfileTenantReader) {
	s.tenants = reader
}

// emitAudit is the per-mutation audit hook. Best-effort: a nil audit
// service or a write failure is logged inside the audit service itself
// and never bubbles up to the caller. RBAC mutations succeed even if
// audit is unavailable; the alternative (failing the business op when
// the audit table is down) is far worse.
func (s *tenantMemberService) emitAudit(ctx context.Context, entry *types.AuditLog) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Log(ctx, entry)
}

// auditActorRole picks up the caller's role at write-time. Empty if
// auth middleware didn't set it (e.g. service-internal flows like
// EnsureOwner during register, where there is no "caller").
func auditActorRole(ctx context.Context) string {
	return string(types.TenantRoleFromContext(ctx))
}

// auditActor returns the calling user id from context, "" when no
// authenticated caller is present (service-internal paths).
func auditActor(ctx context.Context) string {
	uid, _ := types.UserIDFromContext(ctx)
	return uid
}

// rejectAPIKeyOwnerAssignment is the service-layer boundary shared by
// direct membership writes and both invitation creation paths. Route RBAC
// intentionally defers API-key authorization to APIKeyGate, so checking the
// authenticated principal in the service is required to preserve the
// manage_members "no ownership transfer" contract across every caller.
func rejectAPIKeyOwnerAssignment(ctx context.Context, role types.TenantRole) error {
	if role != types.TenantRoleOwner {
		return nil
	}
	if _, ok := types.TenantAPIKeyScopeFromContext(ctx); ok {
		return ErrAPIKeyCannotAssignOwner
	}
	return nil
}

// AddMember inserts a new active membership row. Returns
// ErrMembershipAlreadyExists if the user is already an active member of
// the tenant, and ErrInvalidTenantRole for unknown roles.
func (s *tenantMemberService) AddMember(
	ctx context.Context,
	userID string,
	tenantID uint64,
	role types.TenantRole,
	invitedBy *string,
) (*types.TenantMember, error) {
	if !role.IsValid() {
		return nil, ErrInvalidTenantRole
	}
	if err := rejectAPIKeyOwnerAssignment(ctx, role); err != nil {
		return nil, err
	}
	existing, err := s.repo.Get(ctx, userID, tenantID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrMembershipAlreadyExists
	}
	if anyRow, anyErr := s.repo.GetAnyStatus(ctx, userID, tenantID); anyErr != nil {
		return nil, anyErr
	} else if anyRow != nil {
		revived, revErr := s.repo.Reactivate(ctx, userID, tenantID, role, invitedBy)
		if revErr != nil {
			return nil, revErr
		}
		if revived != nil {
			s.emitAudit(ctx, &types.AuditLog{
				TenantID:     tenantID,
				ActorUserID:  auditActor(ctx),
				ActorRole:    auditActorRole(ctx),
				Action:       types.AuditActionMemberAdded,
				TargetType:   "tenant_member",
				TargetUserID: userID,
				Outcome:      types.AuditOutcomeSuccess,
			})
			notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.added")
			return revived, nil
		}
	}
	member := &types.TenantMember{
		UserID:    userID,
		TenantID:  tenantID,
		Role:      role,
		Status:    types.TenantMemberStatusActive,
		InvitedBy: invitedBy,
		JoinedAt:  time.Now(),
	}
	if err := s.repo.Create(ctx, member); err != nil {
		if isDuplicateMembership(err) {
			if activeRow, gErr := s.repo.Get(ctx, userID, tenantID); gErr == nil && activeRow != nil {
				return nil, ErrMembershipAlreadyExists
			}
			if revived, revErr := s.repo.Reactivate(ctx, userID, tenantID, role, invitedBy); revErr == nil && revived != nil {
				s.emitAudit(ctx, &types.AuditLog{
					TenantID:     tenantID,
					ActorUserID:  auditActor(ctx),
					ActorRole:    auditActorRole(ctx),
					Action:       types.AuditActionMemberAdded,
					TargetType:   "tenant_member",
					TargetUserID: userID,
					Outcome:      types.AuditOutcomeSuccess,
				})
				notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.added")
				return revived, nil
			}
			return nil, ErrMembershipAlreadyExists
		}
		return nil, err
	}
	s.emitAudit(ctx, &types.AuditLog{
		TenantID:     tenantID,
		ActorUserID:  auditActor(ctx),
		ActorRole:    auditActorRole(ctx),
		Action:       types.AuditActionMemberAdded,
		TargetType:   "tenant_member",
		TargetUserID: userID,
		Outcome:      types.AuditOutcomeSuccess,
	})
	notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.added")
	return member, nil
}

// EnsureOwner is idempotent: if the user already has an active membership
// in the tenant it is returned unchanged; otherwise a new owner row is
// created. Used by Register/OIDC paths so re-running Register on an
// existing user (e.g. after a partial failure) does not double-insert.
func (s *tenantMemberService) EnsureOwner(
	ctx context.Context,
	userID string,
	tenantID uint64,
) (*types.TenantMember, error) {
	existing, err := s.repo.Get(ctx, userID, tenantID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	if anyRow, anyErr := s.repo.GetAnyStatus(ctx, userID, tenantID); anyErr != nil {
		return nil, anyErr
	} else if anyRow != nil {
		revived, revErr := s.repo.Reactivate(ctx, userID, tenantID, types.TenantRoleOwner, nil)
		if revErr != nil {
			return nil, revErr
		}
		if revived != nil {
			notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.owner_ensured")
			return revived, nil
		}
	}
	member := &types.TenantMember{
		UserID:   userID,
		TenantID: tenantID,
		Role:     types.TenantRoleOwner,
		Status:   types.TenantMemberStatusActive,
		JoinedAt: time.Now(),
	}
	if err := s.repo.Create(ctx, member); err != nil {
		if isDuplicateMembership(err) {
			if winner, getErr := s.repo.Get(ctx, userID, tenantID); getErr == nil && winner != nil {
				logger.Infof(ctx,
					"EnsureOwner lost race for user=%s tenant=%d, returning winning row (role=%s)",
					userID, tenantID, winner.Role)
				return winner, nil
			}
			if revived, revErr := s.repo.Reactivate(ctx, userID, tenantID, types.TenantRoleOwner, nil); revErr == nil && revived != nil {
				notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.owner_ensured")
				return revived, nil
			}
		}
		return nil, err
	}
	logger.Infof(ctx, "Bootstrapped owner membership for user=%s tenant=%d", userID, tenantID)
	notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.owner_ensured")
	return member, nil
}

// GetMembership returns the active membership or (nil, nil) when absent.
func (s *tenantMemberService) GetMembership(
	ctx context.Context,
	userID string,
	tenantID uint64,
) (*types.TenantMember, error) {
	return s.repo.Get(ctx, userID, tenantID)
}

// ListByUser proxies to the repository; included on the service so HTTP
// handlers depend only on the service interface.
func (s *tenantMemberService) ListByUser(ctx context.Context, userID string) ([]*types.TenantMember, error) {
	return s.repo.ListByUser(ctx, userID)
}

// ListByTenant proxies to the repository.
func (s *tenantMemberService) ListByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantMember, error) {
	return s.repo.ListByTenant(ctx, tenantID)
}

// ListMembersPage returns a slice plus total matching query (handlers parse
// page/page_size; defensive clamps here mirror list handler limits).
func (s *tenantMemberService) ListMembersPage(
	ctx context.Context,
	tenantID uint64,
	query string,
	page, pageSize int,
) ([]*types.TenantMember, int64, error) {
	query = strings.TrimSpace(query)
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = listMembersDefaultPageSize
	}
	if pageSize > listMembersMaxPageSize {
		pageSize = listMembersMaxPageSize
	}
	total, err := s.repo.CountFilteredByTenant(ctx, tenantID, query)
	if err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * pageSize
	members, err := s.repo.ListPagedByTenant(ctx, tenantID, query, offset, pageSize)
	if err != nil {
		return nil, 0, err
	}
	return members, total, nil
}

// HasAnyMembers proxies to the repository.
func (s *tenantMemberService) HasAnyMembers(ctx context.Context, tenantID uint64) (bool, error) {
	return s.repo.HasAnyMembers(ctx, tenantID)
}

// UpdateRole enforces the "cannot demote the last Owner" invariant before
// delegating to the repository. Re-promoting an existing Owner is a no-op
// from the invariant's perspective.
func (s *tenantMemberService) UpdateRole(
	ctx context.Context,
	userID string,
	tenantID uint64,
	newRole types.TenantRole,
) error {
	if !newRole.IsValid() {
		return ErrInvalidTenantRole
	}
	if err := rejectAPIKeyOwnerAssignment(ctx, newRole); err != nil {
		return err
	}
	current, err := s.repo.Get(ctx, userID, tenantID)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrMembershipNotFound
	}
	if current.Role == newRole {
		return nil
	}
	oldRole := current.Role
	// Owner demotion is the dangerous path: two concurrent demotions of
	// two different Owners with the old "Get → Count → Update" sequence
	// could each observe count=2 and both commit, leaving the tenant
	// ownerless. Route through the repo's atomic helper instead, which
	// takes a row-level UPDATE lock on every other active Owner before
	// committing the role change.
	if current.Role == types.TenantRoleOwner && newRole != types.TenantRoleOwner {
		err := s.repo.DemoteOwnerAtomically(ctx, userID, tenantID, newRole)
		switch {
		case errors.Is(err, apprepo.ErrLastOwner):
			return ErrLastOwner
		case err != nil:
			return err
		}
		s.emitRoleChangeAudit(ctx, tenantID, userID, oldRole, newRole)
		notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.role_changed")
		return nil
	}
	if err := s.repo.UpdateRole(ctx, userID, tenantID, newRole); err != nil {
		return err
	}
	s.emitRoleChangeAudit(ctx, tenantID, userID, oldRole, newRole)
	notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.role_changed")
	return nil
}

// emitRoleChangeAudit packs the old/new role into Details so the
// audit-log UI can render "promoted Alice from contributor to admin"
// without a separate column per role transition.
func (s *tenantMemberService) emitRoleChangeAudit(
	ctx context.Context,
	tenantID uint64,
	targetUserID string,
	oldRole, newRole types.TenantRole,
) {
	details, _ := json.Marshal(map[string]string{
		"old_role": string(oldRole),
		"new_role": string(newRole),
	})
	s.emitAudit(ctx, &types.AuditLog{
		TenantID:     tenantID,
		ActorUserID:  auditActor(ctx),
		ActorRole:    auditActorRole(ctx),
		Action:       types.AuditActionMemberRoleChanged,
		TargetType:   "tenant_member",
		TargetUserID: targetUserID,
		Outcome:      types.AuditOutcomeSuccess,
		Details:      types.JSON(details),
	})
}

// resolveCompanyMemberTenant 校验显式目标空间属于本公司，并返回目标用户在该
// 空间的活跃成员行；不符合条件时返回 403（而不是静默改别的一行）。
func (s *tenantMemberService) resolveCompanyMemberTenant(
	ctx context.Context, root *types.Tenant, userID string, targetTenantID uint64,
) (*types.TenantMember, error) {
	if root == nil || targetTenantID == 0 {
		return nil, werrors.NewValidationError("目标空间不合法")
	}
	tenant, err := s.tenants.GetTenantByID(ctx, targetTenantID)
	if err != nil || tenant == nil || !isOfficeTenantActive(tenant.Status) {
		// 统一 403：不区分「不存在」与「无权」，避免把目标空间变成探测面。
		return nil, werrors.NewForbiddenError("目标空间不存在或已停用")
	}
	if tenant.ID != root.ID && (tenant.ParentID == nil || *tenant.ParentID != root.ID) {
		return nil, werrors.NewForbiddenError("目标空间不属于本公司")
	}
	member, err := s.repo.Get(ctx, userID, targetTenantID)
	if err != nil {
		return nil, err
	}
	if member == nil || member.Status != types.TenantMemberStatusActive {
		return nil, ErrMembershipNotFound
	}
	return member, nil
}

// UpdateProfile 任务185/A96：公司管理员可修改全公司活跃成员，部门管理员
// 只能修改当前活跃部门内的活跃成员；普通员工与跨部门请求一律 403。
func (s *tenantMemberService) UpdateProfile(
	ctx context.Context, userID string, tenantID uint64, req types.MemberProfileUpdate,
) (*types.TenantMember, error) {
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.TenantID == 0 || userID == "" || tenantID == 0 {
		return nil, werrors.NewUnauthorizedError("missing caller or member identity")
	}
	if req.JobTitle == nil && req.JobCategory == nil && req.SeatIndex == nil && req.AvatarVariant == nil {
		return nil, werrors.NewValidationError("没有需要更新的成员岗位字段")
	}

	updates := make(map[string]any)
	auditDetails := make(map[string]any)
	var cleanAvatarVariant *string
	if req.AvatarVariant != nil {
		// 任务210/A116：个人 3D 角色形象严格仅限员工本人修改，禁止管理员或他人代改。
		if caller.UserID != userID {
			return nil, werrors.NewForbiddenError("个人 3D 形象仅限员工本人修改")
		}
		av := strings.TrimSpace(*req.AvatarVariant)
		if !types.IsValidOfficeAvatarVariant(av) {
			return nil, werrors.NewValidationError("3D 角色形象不在白名单内")
		}
		cleanAvatarVariant = &av
		auditDetails["avatar_variant"] = av
	}
	if req.JobTitle != nil {
		title := strings.TrimSpace(*req.JobTitle)
		if utf8.RuneCountInString(title) > 64 {
			return nil, werrors.NewValidationError("岗位称谓最长 64 个字符")
		}
		updates["job_title"] = title
		auditDetails["job_title"] = title
	}
	if req.JobCategory != nil {
		category := *req.JobCategory
		if !types.IsValidJobCategory(category) {
			return nil, werrors.NewValidationError("岗位大类不在白名单内")
		}
		updates["job_category"] = category
		auditDetails["job_category"] = string(category)
	}
	if req.SeatIndex != nil {
		seat := *req.SeatIndex
		if seat < 0 || seat > 999 {
			return nil, werrors.NewValidationError("工位号必须在 0..999 之间")
		}
		updates["seat_index"] = seat
		auditDetails["seat_index"] = seat
	}

	if s.rootRepo == nil || s.tenants == nil {
		return nil, werrors.NewForbiddenError("无法解析成员所属公司范围")
	}
	root, err := s.rootRepo.GetCompanyRootTenant(ctx)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, werrors.NewForbiddenError("公司根租户不存在")
	}
	targetTenant, err := s.tenants.GetTenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if targetTenant == nil || !isOfficeTenantActive(targetTenant.Status) {
		return nil, werrors.NewNotFoundError("成员所属空间不存在或已停用")
	}
	if targetTenant.ID != root.ID && (targetTenant.ParentID == nil || *targetTenant.ParentID != root.ID) {
		return nil, werrors.NewForbiddenError("仅可修改本公司成员")
	}

	memberships, err := s.repo.ListByUser(ctx, caller.UserID)
	if err != nil {
		return nil, err
	}
	companyAdmin := false
	for _, membership := range memberships {
		if membership != nil && membership.TenantID == root.ID &&
			membership.Status == types.TenantMemberStatusActive && isOfficeAdmin(membership.Role) {
			companyAdmin = true
			break
		}
	}
	if !companyAdmin {
		callerMembership, getErr := s.repo.Get(ctx, caller.UserID, tenantID)
		if getErr != nil {
			return nil, getErr
		}
		if targetTenant.ID == root.ID || tenantID != caller.TenantID || callerMembership == nil ||
			callerMembership.Status != types.TenantMemberStatusActive || !isOfficeAdmin(callerMembership.Role) {
			return nil, werrors.NewForbiddenError("仅公司管理员或本部门管理员可修改成员岗位")
		}
		// 部门管理员只能改自己部门那一行：显式指定的目标空间必须是本部门。
		if req.TargetTenantID != nil && *req.TargetTenantID != 0 && *req.TargetTenantID != tenantID {
			return nil, werrors.NewForbiddenError("部门管理员仅可修改本部门成员")
		}
	}

	membershipTenantID := tenantID
	target, err := s.repo.Get(ctx, userID, tenantID)
	if err != nil {
		return nil, err
	}

	// 任务184/185 复核返工 P1-3：公司管理员显式指定目标空间时，直接改那一行。
	// 跨部门兼任员工有多行成员资格，这一点必须精确，否则刷新后字段会回弹。
	if companyAdmin && req.TargetTenantID != nil && *req.TargetTenantID != 0 {
		requested, resolveErr := s.resolveCompanyMemberTenant(ctx, root, userID, *req.TargetTenantID)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if requested != nil {
			target = requested
			membershipTenantID = requested.TenantID
		}
	}

	// 公司管理员可能在公司根租户会话中直接编辑部门成员；请求路径只表达
	// 当前活跃空间，目标成员资格在其真实所属部门租户中更新。
	if companyAdmin && (target == nil || target.Status != types.TenantMemberStatusActive) {
		targetMemberships, listErr := s.repo.ListByUser(ctx, userID)
		if listErr != nil {
			return nil, listErr
		}
		// 确定性回退：按 tenant_id 升序取第一个活跃且属于本公司的成员行。
		// 原实现依赖仓储未排序的返回顺序，在 PostgreSQL 下可能与其他视图不一致。
		sort.SliceStable(targetMemberships, func(i, j int) bool {
			if targetMemberships[i] == nil || targetMemberships[j] == nil {
				return false
			}
			return targetMemberships[i].TenantID < targetMemberships[j].TenantID
		})
		for _, membership := range targetMemberships {
			if membership == nil || membership.Status != types.TenantMemberStatusActive {
				continue
			}
			memberTenant, tenantErr := s.tenants.GetTenantByID(ctx, membership.TenantID)
			if tenantErr != nil {
				return nil, tenantErr
			}
			if memberTenant == nil || !isOfficeTenantActive(memberTenant.Status) {
				continue
			}
			if memberTenant.ID != root.ID && (memberTenant.ParentID == nil || *memberTenant.ParentID != root.ID) {
				continue
			}
			target = membership
			membershipTenantID = membership.TenantID
			break
		}
	}
	if target == nil || target.Status != types.TenantMemberStatusActive {
		if !companyAdmin {
			// 部门管理员查不到本部门活跃成员 = 目标不在其可见范围，统一 403，
			// 不用 404 暴露「用户是否存在」。
			return nil, werrors.NewForbiddenError("仅可修改本部门活跃成员")
		}
		return nil, ErrMembershipNotFound
	}
	if len(updates) > 0 {
		updates["updated_at"] = time.Now()
		if err := s.repo.UpdateProfile(ctx, userID, membershipTenantID, updates); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrMembershipNotFound
			}
			return nil, err
		}
	}
	if cleanAvatarVariant != nil && s.userRepo != nil {
		if u, uErr := s.userRepo.GetUserByID(ctx, userID); uErr == nil && u != nil {
			u.AvatarVariant = *cleanAvatarVariant
			if saveErr := s.userRepo.UpdateUser(ctx, u); saveErr != nil {
				return nil, saveErr
			}
		}
	}
	updated, err := s.repo.Get(ctx, userID, membershipTenantID)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, ErrMembershipNotFound
	}
	details, _ := json.Marshal(auditDetails)
	s.emitAudit(ctx, &types.AuditLog{
		TenantID:     membershipTenantID,
		ActorUserID:  caller.UserID,
		ActorRole:    string(caller.Role),
		Action:       types.AuditActionMemberProfileUpdated,
		TargetType:   "tenant_member",
		TargetUserID: userID,
		Outcome:      types.AuditOutcomeSuccess,
		Details:      types.JSON(details),
	})
	notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.profile_updated")
	return updated, nil
}

// RemoveMember enforces the "cannot remove the last Owner" invariant
// before soft-deleting the membership. For Owner removals it routes
// through the repo's transactional helper so the count + delete commit
// atomically (no TOCTOU between checking owner count and deleting).
//
// The audit row distinguishes "voluntary leave" (caller == target,
// driven by POST /leave) from "kicked" (caller != target, driven by
// DELETE /tenants/:id/members/:user_id). Both go through this same
// service method but the recorded action differs so an audit reader
// can tell the two apart.
//
// After a successful soft-delete, best-effort cleanup clears any
// dangling users.tenant_id / LastActiveTenantID that still points at
// the removed workspace and revokes outstanding auth tokens. Without
// this, a tenantless→invited→removed user keeps a stale home pointer
// and the login path synthesises the removed workspace back into the
// space switcher (see issue #2586). Cleanup failures are logged but
// never fail the removal itself: the membership row is already gone
// and the login-path membership checks act as a second line of defence.
func (s *tenantMemberService) RemoveMember(ctx context.Context, userID string, tenantID uint64) error {
	current, err := s.repo.Get(ctx, userID, tenantID)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrMembershipNotFound
	}
	if current.Role == types.TenantRoleOwner {
		err := s.repo.RemoveOwnerAtomically(ctx, userID, tenantID)
		switch {
		case errors.Is(err, apprepo.ErrLastOwner):
			return ErrLastOwner
		case err != nil:
			return err
		}
		s.emitRemovalAudit(ctx, tenantID, userID)
		s.cleanupRemovedMemberState(ctx, userID, tenantID)
		notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.removed")
		return nil
	}
	if err := s.repo.SoftDelete(ctx, userID, tenantID); err != nil {
		return err
	}
	s.emitRemovalAudit(ctx, tenantID, userID)
	s.cleanupRemovedMemberState(ctx, userID, tenantID)
	notifyMemberOrgChanged(ctx, s.notifier, s.rootRepo, "member.removed")
	return nil
}

// cleanupRemovedMemberState drops stale home/preference pointers that
// reference the removed tenant and revokes the user's sessions so any
// JWT still scoped to that tenant cannot keep serving 403-only UI.
// All steps are best-effort and nil-safe for partial DI graphs in tests.
func (s *tenantMemberService) cleanupRemovedMemberState(ctx context.Context, userID string, tenantID uint64) {
	if s.userRepo != nil {
		user, err := s.userRepo.GetUserByID(ctx, userID)
		if err != nil {
			logger.Warnf(ctx,
				"RemoveMember cleanup: failed to load user %s after removing tenant %d: %v",
				userID, tenantID, err)
		} else if user != nil {
			changed := false
			if user.TenantID == tenantID {
				user.TenantID = 0
				changed = true
			}
			if user.Preferences.LastActiveTenantID != nil && *user.Preferences.LastActiveTenantID == tenantID {
				user.Preferences.LastActiveTenantID = nil
				changed = true
			}
			if changed {
				user.UpdatedAt = time.Now()
				if err := s.userRepo.UpdateUser(ctx, user); err != nil {
					logger.Warnf(ctx,
						"RemoveMember cleanup: failed to clear stale tenant pointers for user %s tenant %d: %v",
						userID, tenantID, err)
				}
			}
		}
	}

	if s.tokenRepo == nil {
		return
	}
	if err := s.tokenRepo.RevokeTokensByUserID(ctx, userID); err != nil {
		logger.Warnf(ctx,
			"RemoveMember cleanup: failed to revoke tokens for user %s after removing tenant %d: %v",
			userID, tenantID, err)
	}
}

// emitRemovalAudit picks AuditActionMemberLeft when the caller is
// removing themselves, AuditActionMemberRemoved otherwise. Caller
// detection uses the user-id from the request context — the same
// source the LeaveTenant handler uses to derive its `userID` arg.
func (s *tenantMemberService) emitRemovalAudit(
	ctx context.Context,
	tenantID uint64,
	targetUserID string,
) {
	action := types.AuditActionMemberRemoved
	if actor := auditActor(ctx); actor != "" && actor == targetUserID {
		action = types.AuditActionMemberLeft
	}
	s.emitAudit(ctx, &types.AuditLog{
		TenantID:     tenantID,
		ActorUserID:  auditActor(ctx),
		ActorRole:    auditActorRole(ctx),
		Action:       action,
		TargetType:   "tenant_member",
		TargetUserID: targetUserID,
		Outcome:      types.AuditOutcomeSuccess,
	})
}
