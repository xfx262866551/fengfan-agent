package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// 任务181/A92：上级交互指令服务（design D6）。
//
// 三条不可妥协的性质：
//  1. **正文不可改**：本服务没有 UpdateContent / DeleteDirective 方法。
//     状态推进只写 status 与时间戳列，从 GORM 的 map 更新保证不碰内容列。
//  2. **事件只追加**：AppendEvent 只 INSERT，没有任何修改或删除入口。
//  3. **状态只能向前**：directiveStatusRank 严格递增，回退一律
//     ErrDirectiveStateConflict（409）——否则「已读」可以被改回「未读」，
//     追溯就失去意义。

// DirectiveSenderGate 是发令权限所需的窄接口（跨部门判定）。
type DirectiveSenderGate interface {
	// GetMembership 取用户在指定租户的成员行。
	GetMembership(ctx context.Context, userID string, tenantID uint64) (*types.TenantMember, error)
	// ListByTenant 取某租户全部活跃成员（群发用）。
	ListByTenant(ctx context.Context, tenantID uint64) ([]*types.TenantMember, error)
}

// DirectiveUserLookup 是收件人可用性判定所需的最小用户面。
type DirectiveUserLookup interface {
	GetUserByID(ctx context.Context, id string) (*types.User, error)
}

// DirectiveTenantLookup 是公司根租户判定。
type DirectiveTenantLookup interface {
	GetCompanyRootTenant(ctx context.Context) (*types.Tenant, error)
	GetTenantByID(ctx context.Context, id uint64) (*types.Tenant, error)
}

// DirectiveRateLimiter 是发令限流面（复用既有 ratelimit 滑窗）。
type DirectiveRateLimiter interface {
	Allow(ctx context.Context, key string, max int) bool
}

// DirectiveNotifier 是站内/IM 触达面（可空）。
type DirectiveNotifier interface {
	// NotifyDirective 推达一条指令。channel 为 web_sse 时走站内 SSE；
	// 其他渠道由实现决定（可复用 im_approval_card_service）。
	NotifyDirective(ctx context.Context, directive *types.SupervisorDirective, channel types.DirectiveChannel) error
}

// DirectiveAuditSink 是审计面。
type DirectiveAuditSink interface {
	Log(ctx context.Context, entry *types.AuditLog) error
}

// DirectiveRateLimitPerMinute 是单用户每分钟发令上限。
//
// 取 20：正常管理动作远低于此；连续误操作（如脚本循环）会立刻撞上 429。
const DirectiveRateLimitPerMinute = 20

// SupervisorDirectiveService 实现发令、状态流转、台账与导出。
type SupervisorDirectiveService struct {
	repo    repository.SupervisorDirectiveRepository
	gate    DirectiveSenderGate
	users   DirectiveUserLookup
	tenants DirectiveTenantLookup
	limiter DirectiveRateLimiter
	notify  DirectiveNotifier
	audit   DirectiveAuditSink
	now     func() time.Time
}

// NewSupervisorDirectiveServiceForContainer 用容器可解析的具体接口构造服务。
func NewSupervisorDirectiveServiceForContainer(
	repo repository.SupervisorDirectiveRepository,
	members interfaces.TenantMemberService,
	users interfaces.UserService,
	tenants interfaces.TenantRepository,
	audit interfaces.AuditLogService,
) *SupervisorDirectiveService {
	var sink DirectiveAuditSink
	if audit != nil {
		sink = audit
	}
	return &SupervisorDirectiveService{
		repo:    repo,
		gate:    members,
		users:   users,
		tenants: tenants,
		audit:   sink,
		now:     time.Now,
	}
}

// WithDirectiveNotifier 装配触达能力（站内 SSE / IM 卡片）。nil = 仅落库。
func (s *SupervisorDirectiveService) WithDirectiveNotifier(n DirectiveNotifier) {
	if s == nil {
		return
	}
	s.notify = n
}

// WithDirectiveRateLimiter 装配限流（复用既有 ratelimit.Limiter）。
func (s *SupervisorDirectiveService) WithDirectiveRateLimiter(l DirectiveRateLimiter) {
	if s == nil {
		return
	}
	s.limiter = l
}

// CreateDirective 发令（单发或本部门群发）。
//
// 权限口径（tasks 181）：
//   - 普通员工 403（只有 Owner/Admin 能发令）；
//   - 部门管理员只能向**本部门**员工发令，跨部门 403；
//   - 收件人必须存在、启用、且有活跃成员资格（离职/停用/无部门拒绝）。
func (s *SupervisorDirectiveService) CreateDirective(
	ctx context.Context, in types.DirectiveCreateInput,
) ([]*types.SupervisorDirective, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("supervisor directive service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.TenantID == 0 {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	// ① 角色：只有 Owner/Admin 能发令。普通员工直接 403。
	if !isOfficeAdmin(caller.Role) {
		return nil, types.ErrDirectiveForbidden
	}
	// ② 限流：防脚本刷屏（429 由 handler 映射）。
	if s.limiter != nil {
		key := "directive:" + strconvUint(caller.TenantID) + ":" + caller.UserID
		if !s.limiter.Allow(ctx, key, DirectiveRateLimitPerMinute) {
			return nil, werrors.NewTooManyRequestsError("too many directives sent, please retry later")
		}
	}
	// ③ 入参校验。
	if !types.IsValidDirectiveType(in.DirectiveType) {
		return nil, types.ErrDirectiveInvalid
	}
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" || content == "" {
		return nil, types.ErrDirectiveInvalid
	}
	if len([]rune(title)) > types.DirectiveTitleMaxRunes ||
		len([]rune(content)) > types.DirectiveContentMaxRunes {
		return nil, types.ErrDirectiveInvalid
	}

	root, err := s.companyRoot(ctx)
	if err != nil {
		return nil, err
	}
	companyTenantID := caller.TenantID
	if root != nil {
		companyTenantID = root.ID
	}
	// 部门管理员只能在本部门范围内发令。
	callerIsRootAdmin := root != nil && caller.TenantID == root.ID
	if !callerIsRootAdmin && in.TargetDeptTenantID != 0 && in.TargetDeptTenantID != caller.TenantID {
		return nil, types.ErrDirectiveForbidden
	}

	targets, err := s.resolveTargets(ctx, in, caller, root)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, types.ErrDirectiveTargetInvalid
	}

	batchID := ""
	if in.Broadcast || len(targets) > 1 {
		batchID = uuid.NewString()
	}
	now := s.now()
	out := make([]*types.SupervisorDirective, 0, len(targets))
	for _, target := range targets {
		row := &types.SupervisorDirective{
			ID:                 uuid.NewString(),
			CompanyTenantID:    companyTenantID,
			SenderUserID:       caller.UserID,
			SenderRole:         string(caller.Role),
			TargetUserID:       target.UserID,
			TargetDeptTenantID: target.TenantID,
			DirectiveType:      in.DirectiveType,
			Title:              title,
			Content:            content,
			RelatedEntityType:  strings.TrimSpace(in.RelatedEntityType),
			RelatedEntityID:    strings.TrimSpace(in.RelatedEntityID),
			BatchID:            batchID,
			Status:             types.DirectiveStatusSent,
			SentAt:             now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := s.repo.CreateDirective(ctx, row); err != nil {
			return out, err
		}
		// 只追加事件 + 双写审计。
		s.appendEvent(ctx, row.ID, caller.UserID, "sent", types.DirectiveChannelWebSSE, "")
		s.emitAudit(ctx, types.DirectiveAuditSent, row, "")
		// 触达：站内 SSE（同步）+ IM 卡片（由实现决定是否异步）。
		if s.notify != nil {
			if notifyErr := s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE); notifyErr != nil {
				// 触达失败不回滚落库：指令已经存在，员工下次拉取仍能看到。
				logger.Warnf(ctx, "directive notify failed id=%s: %v", row.ID, notifyErr)
			} else {
				// 站内推达成功即视为 delivered。
				s.advance(ctx, row, types.DirectiveStatusDelivered, caller.UserID,
					types.DirectiveChannelWebSSE, "delivered via web sse")
			}
		}
		out = append(out, row)
	}
	return out, nil
}

// resolveTargets 解析收件人并校验可用性。
func (s *SupervisorDirectiveService) resolveTargets(
	ctx context.Context, in types.DirectiveCreateInput,
	caller types.Caller, root *types.Tenant,
) ([]*types.TenantMember, error) {
	if s.gate == nil {
		return nil, werrors.NewServiceUnavailableError("tenant member service is not configured")
	}
	// 群发：枚举目标部门的活跃成员。
	if in.Broadcast {
		deptID := in.TargetDeptTenantID
		if deptID == 0 {
			deptID = caller.TenantID
		}
		// 部门管理员只能群发本部门。
		if root != nil && caller.TenantID != root.ID && deptID != caller.TenantID {
			return nil, types.ErrDirectiveForbidden
		}
		rows, err := s.gate.ListByTenant(ctx, deptID)
		if err != nil {
			return nil, err
		}
		out := make([]*types.TenantMember, 0, len(rows))
		for _, m := range rows {
			if m == nil || m.Status != types.TenantMemberStatusActive {
				continue
			}
			// 群发不发给发令人自己（自我批示没有意义，也会污染台账）。
			if m.UserID == caller.UserID {
				continue
			}
			out = append(out, m)
		}
		return out, nil
	}

	// 单发：先确认收件人存在且启用。
	targetUserID := strings.TrimSpace(in.TargetUserID)
	if targetUserID == "" {
		return nil, types.ErrDirectiveInvalid
	}
	if s.users != nil {
		user, err := s.users.GetUserByID(ctx, targetUserID)
		// 用户查询报错（含 not-found）语义上都是「这个收件人不可用」，
		// 归到 ErrDirectiveTargetInvalid（400）而不是冒成 500：
		// 发令者传错 ID 是请求问题，不是服务故障。
		if err != nil || user == nil || !user.IsActive {
			return nil, types.ErrDirectiveTargetInvalid
		}
	}
	// 找收件人的活跃成员行：优先用调用方指定的部门，否则按用户主租户找。
	deptID := in.TargetDeptTenantID
	if deptID == 0 {
		if s.users != nil {
			if user, _ := s.users.GetUserByID(ctx, targetUserID); user != nil {
				deptID = user.TenantID
			}
		}
	}
	if deptID == 0 {
		// 无部门：拒绝（tasks 181 明确要求）。
		return nil, types.ErrDirectiveTargetInvalid
	}
	member, err := s.gate.GetMembership(ctx, targetUserID, deptID)
	if err != nil {
		return nil, err
	}
	if member == nil || member.Status != types.TenantMemberStatusActive {
		return nil, types.ErrDirectiveTargetInvalid
	}
	// 部门管理员不能向其他部门员工发令。
	if root != nil && caller.TenantID != root.ID && member.TenantID != caller.TenantID {
		return nil, types.ErrDirectiveForbidden
	}
	return []*types.TenantMember{member}, nil
}

// MarkRead 收件人标记已读。
func (s *SupervisorDirectiveService) MarkRead(
	ctx context.Context, directiveID string,
) (*types.SupervisorDirective, error) {
	return s.advanceByAction(ctx, directiveID, types.DirectiveStatusRead, types.DirectiveChannelWebSSE, "")
}

// Reply 收件人回复（写入回复摘要并推进到 replied）。
func (s *SupervisorDirectiveService) Reply(
	ctx context.Context, directiveID, summary string,
) (*types.SupervisorDirective, error) {
	summary = strings.TrimSpace(summary)
	if summary == "" || len([]rune(summary)) > types.DirectiveContentMaxRunes {
		return nil, types.ErrDirectiveInvalid
	}
	row, err := s.advanceByAction(ctx, directiveID, types.DirectiveStatusReplied,
		types.DirectiveChannelWebSSE, summary)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetReplySummary(ctx, row.ID, summary, s.now()); err != nil {
		return nil, err
	}
	row.ReplySummary = summary
	return row, nil
}

// Complete 上级确认完结。
func (s *SupervisorDirectiveService) Complete(
	ctx context.Context, directiveID string,
) (*types.SupervisorDirective, error) {
	return s.advanceByAction(ctx, directiveID, types.DirectiveStatusCompleted,
		types.DirectiveChannelWebSSE, "")
}

// advanceByAction 是状态流转的统一入口：校验身份（收件人 / 发令人）与状态方向。
func (s *SupervisorDirectiveService) advanceByAction(
	ctx context.Context, directiveID string, next types.DirectiveStatus,
	channel types.DirectiveChannel, note string,
) (*types.SupervisorDirective, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("supervisor directive service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	row, err := s.repo.GetDirective(ctx, directiveID)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, types.ErrDirectiveNotFound
	}
	// 身份：read/reply 只能由收件人；complete 只能由发令人。
	switch next {
	case types.DirectiveStatusRead, types.DirectiveStatusReplied, types.DirectiveStatusDelivered:
		if row.TargetUserID != caller.UserID {
			return nil, types.ErrDirectiveForbidden
		}
	case types.DirectiveStatusCompleted:
		if row.SenderUserID != caller.UserID {
			return nil, types.ErrDirectiveForbidden
		}
	}
	if err := s.advance(ctx, row, next, caller.UserID, channel, note); err != nil {
		return nil, err
	}
	return row, nil
}

// advance 推进状态并写事件 + 审计。状态只允许向前。
func (s *SupervisorDirectiveService) advance(
	ctx context.Context, row *types.SupervisorDirective, next types.DirectiveStatus,
	actor string, channel types.DirectiveChannel, note string,
) error {
	if row == nil {
		return types.ErrDirectiveNotFound
	}
	// 已完成是终态：任何后续推进都拒（含重复完成）。
	if row.Status == types.DirectiveStatusCompleted {
		if next == types.DirectiveStatusCompleted {
			return nil // 幂等：重复完成不报错
		}
		return types.ErrDirectiveStateConflict
	}
	// 只允许向前。delivered→read→replied→completed，也允许跳步
	//（IM 卡片可能一次性回执「已回复」，中间态不必逐条落）。
	if directiveStatusRankOf(next) <= directiveStatusRankOf(row.Status) {
		return types.ErrDirectiveStateConflict
	}
	now := s.now()
	if err := s.repo.AdvanceStatus(ctx, row.ID, next, now); err != nil {
		return err
	}
	previous := row.Status
	row.Status = next
	row.UpdatedAt = now
	switch next {
	case types.DirectiveStatusDelivered:
		row.DeliveredAt = &now
	case types.DirectiveStatusRead:
		row.ReadAt = &now
	case types.DirectiveStatusReplied:
		row.RepliedAt = &now
	case types.DirectiveStatusCompleted:
		row.CompletedAt = &now
	}
	s.appendEvent(ctx, row.ID, actor, string(next), channel, note)
	s.emitAudit(ctx, directiveAuditFor(next), row, string(previous))
	return nil
}

// directiveStatusRankOf 是本服务内的状态序（与 types 包同名函数呼应）。
func directiveStatusRankOf(s types.DirectiveStatus) int {
	switch s {
	case types.DirectiveStatusSent:
		return 1
	case types.DirectiveStatusDelivered:
		return 2
	case types.DirectiveStatusRead:
		return 3
	case types.DirectiveStatusReplied:
		return 4
	case types.DirectiveStatusCompleted:
		return 5
	}
	return 0
}

func directiveAuditFor(status types.DirectiveStatus) types.DirectiveAuditAction {
	switch status {
	case types.DirectiveStatusDelivered:
		return types.DirectiveAuditDelivered
	case types.DirectiveStatusRead:
		return types.DirectiveAuditRead
	case types.DirectiveStatusReplied:
		return types.DirectiveAuditReplied
	case types.DirectiveStatusCompleted:
		return types.DirectiveAuditCompleted
	default:
		return types.DirectiveAuditSent
	}
}

// appendEvent 追加事件流水（只 INSERT）。
func (s *SupervisorDirectiveService) appendEvent(
	ctx context.Context, directiveID, actor, eventType string,
	channel types.DirectiveChannel, note string,
) {
	if s.repo == nil {
		return
	}
	if !types.IsValidDirectiveChannel(channel) {
		channel = types.DirectiveChannelWebSSE
	}
	err := s.repo.AppendEvent(ctx, &types.DirectiveEvent{
		ID:          uuid.NewString(),
		DirectiveID: directiveID,
		ActorUserID: actor,
		EventType:   eventType,
		Channel:     channel,
		Note:        note,
		CreatedAt:   s.now(),
	})
	if err != nil {
		logger.Warnf(ctx, "directive event append failed id=%s: %v", directiveID, err)
	}
}

// emitAudit 双写审计（指令流转的每一步都记）。
func (s *SupervisorDirectiveService) emitAudit(
	ctx context.Context, action types.DirectiveAuditAction,
	row *types.SupervisorDirective, note string,
) {
	if s.audit == nil || row == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	details := types.JSON([]byte(`{"directive_id":"` + row.ID +
		`","target_user_id":"` + row.TargetUserID +
		`","status":"` + string(row.Status) +
		`","directive_type":"` + string(row.DirectiveType) +
		`","note":"` + note + `"}`))
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    row.CompanyTenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(action),
		TargetType:  "supervisor_directive",
		TargetID:    row.ID,
		Details:     details,
		Outcome:     types.AuditOutcomeSuccess,
	}); err != nil {
		logger.Warnf(ctx, "directive audit write failed id=%s action=%s: %v", row.ID, action, err)
	}
}

// companyRoot 读公司根租户。
func (s *SupervisorDirectiveService) companyRoot(ctx context.Context) (*types.Tenant, error) {
	if s.tenants == nil {
		return nil, nil
	}
	return s.tenants.GetCompanyRootTenant(ctx)
}

// ListDirectives 台账检索（范围按调用者身份收窄）。
func (s *SupervisorDirectiveService) ListDirectives(
	ctx context.Context, q types.DirectiveListQuery,
) ([]*types.SupervisorDirective, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, werrors.NewServiceUnavailableError("supervisor directive service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return nil, 0, werrors.NewUnauthorizedError("missing caller identity")
	}
	root, err := s.companyRoot(ctx)
	if err != nil {
		return nil, 0, err
	}
	q.CompanyTenantID = caller.TenantID
	if root != nil {
		q.CompanyTenantID = root.ID
	}
	switch {
	case root != nil && caller.TenantID == root.ID && isOfficeAdmin(caller.Role):
		// 公司管理员：全公司（可用 TargetDeptTenantID 下钻）。
	case isOfficeAdmin(caller.Role):
		// 部门管理员：强制本部门，不接受外部指定。
		q.TargetDeptTenantID = caller.TenantID
	default:
		// 普通员工：只看发给自己的。
		q.TargetUserID = caller.UserID
	}
	return s.repo.ListDirectives(ctx, q)
}

// Inbox 返回某员工的待办指令（发送/已送达/已读）。
func (s *SupervisorDirectiveService) Inbox(
	ctx context.Context, limit int,
) ([]*types.SupervisorDirective, error) {
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	rows, _, err := s.ListDirectives(ctx, types.DirectiveListQuery{
		TargetUserID: caller.UserID, Limit: limit,
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// PendingCount 统计当前调用者的待处理指令数（态势看板用）。
func (s *SupervisorDirectiveService) PendingCount(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	caller := types.CallerFromContext(ctx)
	return s.repo.CountPendingForUser(ctx, caller.UserID)
}

// DirectiveExportRow 是导出用的一行（CSV/JSONL 共用）。
type DirectiveExportRow struct {
	ID         string
	SentAt     string
	Sender     string
	Target     string
	DeptTenant uint64
	Type       string
	Status     string
	Title      string
	Content    string
	Reply      string
}

// ExportDirectives 按台账条件导出（含 CSV 公式注入中和）。
//
// CSV 走 utils.SanitizeCSVCell：`=CMD()` / `+1` / `@SUM` 这类前缀会被加单引号，
// 防止在 Excel/Sheets 打开时被当作公式执行。这个动作必然落 directive.exported 审计。
func (s *SupervisorDirectiveService) ExportDirectives(
	ctx context.Context, q types.DirectiveListQuery,
) ([]*DirectiveExportRow, error) {
	rows, _, err := s.ListDirectives(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]*DirectiveExportRow, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		out = append(out, &DirectiveExportRow{
			ID:         row.ID,
			SentAt:     row.SentAt.Format(time.RFC3339),
			Sender:     row.SenderUserID,
			Target:     row.TargetUserID,
			DeptTenant: row.TargetDeptTenantID,
			Type:       string(row.DirectiveType),
			Status:     string(row.Status),
			Title:      row.Title,
			Content:    row.Content,
			Reply:      row.ReplySummary,
		})
	}
	// 导出审计（无论导出多少行都记一条，含行数）。
	s.emitExportAudit(ctx, len(out))
	return out, nil
}

func (s *SupervisorDirectiveService) emitExportAudit(ctx context.Context, count int) {
	if s.audit == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	details := types.JSON([]byte(`{"row_count":` + strconvUint(uint64(count)) + `}`))
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditAction(types.DirectiveAuditExported),
		TargetType:  "supervisor_directive",
		Outcome:     types.AuditOutcomeSuccess,
		Details:     details,
	}); err != nil {
		logger.Warnf(ctx, "directive export audit failed: %v", err)
	}
}

// errorsIsStateConflict 供 handler 判 409（保持单一 sentinel 出口）。
func errorsIsStateConflict(err error) bool {
	return errors.Is(err, types.ErrDirectiveStateConflict)
}
