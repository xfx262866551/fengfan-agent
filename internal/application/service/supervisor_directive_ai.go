package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// 任务194/A105：真人对 AI 数字员工工位下发指令与在线本人确认执行。
//
// 本文件扩展 SupervisorDirectiveService，新增 AI 目标指令的：
//   - 发令（CreateAIDirective：支持普通员工对本部门共享 AI 发令，公司管理员跨本公司部门发令）
//   - 在线本人确认执行（ConfirmAIDirective：仅发起人本人 + 在线 + CAS 原子抢占）
//   - 执行回调收口（CompleteAIDirective）
//   - 白名单可见性过滤（SanitizeDirectiveForNonSender）
//
// 三条不可妥协性质与真人指令完全一致（正文不可改、事件只追加、状态只向前），
// 且增加两条 AI 铁律：
//   - 仅发起人本人在线才能确认执行（他人/离线一律拒绝）
//   - 并发双确认只有一次成功（CAS 原子抢占）

// DirectiveOnlineChecker 判断发起人是否在线（强类型窄接口，由 TeamPresenceAggregator 实现）。
type DirectiveOnlineChecker interface {
	IsUserOnline(tenantID uint64, userID string, now time.Time) bool
}

// DirectivePresenceNotifier 唤醒办公室 SSE 订阅者刷新白名单态势（由 TeamPresenceAggregator 实现）。
type DirectivePresenceNotifier interface {
	NotifyChanged()
}

// DirectiveAICompleteFunc 是 AI 执行器异步结束时的回调函数签名。
// note 仅允许写入白名单短标签，绝不含 prompt/正文/路径。
type DirectiveAICompleteFunc func(
	ctx context.Context,
	directiveID string,
	finalStatus types.DirectiveStatus,
	sessionID string,
	note string,
)

// DirectiveAIExecutor 以发起人身份触发真实 AI 执行（强类型窄接口）。
//
// 实现创建 Agent 会话（ai_agent）或触发单次自动化运行（ai_automation），
// 返回执行会话 ID 供回写；执行终态经 onComplete 异步回调。
type DirectiveAIExecutor interface {
	ExecuteAIDirective(
		ctx context.Context,
		directive *types.SupervisorDirective,
		callerUserID string,
		onComplete DirectiveAICompleteFunc,
	) (sessionID string, err error)
}

// DirectiveAITargetValidator 校验 AI 目标是否为发起人有权调用的部门共享 AI 工位。
type DirectiveAITargetValidator interface {
	ValidateAITarget(
		ctx context.Context,
		targetKind types.DirectiveTargetKind,
		entityID string,
		caller types.Caller,
		companyRootID uint64,
	) (deptTenantID uint64, err error)
}

// WithDirectiveOnlineChecker 装配在线校验面（由 TeamPresenceAggregator 实现）。
func (s *SupervisorDirectiveService) WithDirectiveOnlineChecker(checker DirectiveOnlineChecker) {
	if s == nil {
		return
	}
	s.onlineChecker = checker
}

// WithDirectivePresenceNotifier 装配办公室 SSE 态势刷新面（由 TeamPresenceAggregator 实现）。
func (s *SupervisorDirectiveService) WithDirectivePresenceNotifier(notifier DirectivePresenceNotifier) {
	if s == nil {
		return
	}
	s.presence = notifier
}

// WithDirectiveAIExecutor 装配 AI 执行面。
func (s *SupervisorDirectiveService) WithDirectiveAIExecutor(executor DirectiveAIExecutor) {
	if s == nil {
		return
	}
	s.aiExecutor = executor
}

// WithDirectiveAITargetValidator 装配 AI 目标校验面。
func (s *SupervisorDirectiveService) WithDirectiveAITargetValidator(v DirectiveAITargetValidator) {
	if s == nil {
		return
	}
	s.aiTargetValidator = v
}

// CreateAIDirective 向部门共享 AI 工位发令。
//
// 权限口径（任务194/A105，业务方拍板）：
//   - 本部门活跃成员（含普通员工 viewer/contributor 及管理员）均可向本部门共享 AI 工位发令；
//   - 公司根管理员可向本公司任一活跃部门的共享 AI 工位发令；
//   - 跨部门 AI、private 个人智能体、未启用工位一律返回 403 并落 rbac.access_denied 审计；
//   - AI 指令初始状态为 pending_confirmation（非 sent），需发起人本人在线确认后才执行。
func (s *SupervisorDirectiveService) CreateAIDirective(
	ctx context.Context, in types.DirectiveCreateInput,
) (*types.SupervisorDirective, error) {
	if s == nil || s.repo == nil {
		return nil, werrors.NewServiceUnavailableError("supervisor directive service is not configured")
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" || caller.TenantID == 0 {
		return nil, werrors.NewUnauthorizedError("missing caller identity")
	}
	// ① 限流（复用既有策略）。
	if s.limiter != nil {
		key := "directive:" + strconvUint(caller.TenantID) + ":" + caller.UserID
		if !s.limiter.Allow(ctx, key, DirectiveRateLimitPerMinute) {
			return nil, werrors.NewTooManyRequestsError("too many directives sent, please retry later")
		}
	}
	// ② 入参校验（directive_type 省略时默认 instruct）。
	if !in.TargetKind.IsAITarget() {
		return nil, types.ErrDirectiveInvalid
	}
	dtype := in.DirectiveType
	if dtype == "" {
		dtype = types.DirectiveTypeInstruct
	}
	if !types.IsValidDirectiveType(dtype) {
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
	entityID := strings.TrimSpace(in.TargetEntityID)
	if entityID == "" {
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

	// ③ AI 目标校验：仅允许向发起人有权调用且 office_seat_enabled == true 的部门共享 AI 发令。
	if s.aiTargetValidator == nil {
		return nil, werrors.NewServiceUnavailableError("AI target validation is not configured")
	}
	deptTenantID, err := s.aiTargetValidator.ValidateAITarget(ctx, in.TargetKind, entityID, caller, companyTenantID)
	if err != nil {
		s.denyDirectiveAccess(ctx, caller, caller.TenantID, "ai_target_invalid")
		return nil, err
	}

	now := s.now()
	row := &types.SupervisorDirective{
		ID:                 uuid.NewString(),
		CompanyTenantID:    companyTenantID,
		SenderUserID:       caller.UserID,
		SenderRole:         string(caller.Role),
		TargetUserID:       "", // AI 目标没有 user_id
		TargetDeptTenantID: deptTenantID,
		DirectiveType:      dtype,
		Title:              title,
		Content:            content,
		RelatedEntityType:  strings.TrimSpace(in.RelatedEntityType),
		RelatedEntityID:    strings.TrimSpace(in.RelatedEntityID),
		Status:             types.DirectiveStatusPendingConfirmation,
		TargetKind:         in.TargetKind,
		TargetEntityID:     entityID,
		SentAt:             now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.repo.CreateDirective(ctx, row); err != nil {
		return nil, err
	}
	s.appendEvent(ctx, row.ID, caller.UserID, string(types.DirectiveStatusPendingConfirmation),
		types.DirectiveChannelWebSSE, "ai_directive_pending_confirmation")
	s.emitAIAudit(ctx, types.DirectiveAuditPendingConfirmation, row, "")
	// 推达 SSE（通知发起人自己：你有一条 AI 指令待确认）。
	if s.notify != nil {
		if notifyErr := s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE); notifyErr != nil {
			logger.Warnf(ctx, "AI directive SSE notify failed id=%s: %v", row.ID, notifyErr)
		}
	}
	return row, nil
}

// ConfirmAIDirective 发起人在线确认执行 AI 指令（任务194/A105）。
//
// 铁律：
//  1. caller.UserID == directive.SenderUserID（他人/管理员代确认 → 403 + 审计）；
//  2. 发起人当前在线（离线 → 拒绝且保持 pending_confirmation，绝不静默执行）；
//  3. CAS 原子抢占（并发双确认仅一次成功进入 executing，不重复创建会话）；
//  4. 确认后以发起人本人身份触发真实执行，态势按白名单回写办公室。
func (s *SupervisorDirectiveService) ConfirmAIDirective(
	ctx context.Context, directiveID string,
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

	// ① 必须是 AI 指令。
	if !row.TargetKind.IsAITarget() {
		return nil, types.ErrDirectiveStateConflict
	}

	// ② 仅发起人本人可确认（他人包括管理员一律 403）。
	if caller.UserID != row.SenderUserID {
		s.denyDirectiveAccess(ctx, caller, row.TargetDeptTenantID, "ai_confirm_not_sender")
		return nil, types.ErrDirectiveConfirmForbidden
	}

	// ③ 状态必须是 pending_confirmation。
	if row.Status != types.DirectiveStatusPendingConfirmation {
		return nil, types.ErrDirectiveStateConflict
	}

	// ④ 发起人必须以真实交互式 Web 身份在线确认（离线或 API Key / 自动化代理主体一律 409 挂起，绝不静默执行）。
	principal, hasPrincipal := types.PrincipalFromContext(ctx)
	if !hasPrincipal || principal.Type != types.PrincipalWebUser || principal.ActingVia != "" {
		s.appendEvent(ctx, row.ID, caller.UserID, "confirm_rejected_offline",
			types.DirectiveChannelWebSSE, "sender_offline")
		return nil, types.ErrDirectiveSenderOffline
	}
	if s.onlineChecker == nil {
		return nil, werrors.NewServiceUnavailableError("online presence checker is not configured")
	}
	if !s.onlineChecker.IsUserOnline(caller.TenantID, caller.UserID, s.now()) {
		s.appendEvent(ctx, row.ID, caller.UserID, "confirm_rejected_offline",
			types.DirectiveChannelWebSSE, "sender_offline")
		return nil, types.ErrDirectiveSenderOffline
	}

	// ⑤ CAS 原子抢占：pending_confirmation → executing。
	now := s.now()
	affected, err := s.repo.CASAdvanceStatus(ctx, row.ID,
		types.DirectiveStatusPendingConfirmation, types.DirectiveStatusExecuting, now)
	if err != nil {
		return nil, err
	}
	if affected == 0 {
		// 已被并发请求抢走：返回 409 而非重复执行。
		return nil, types.ErrDirectiveStateConflict
	}
	row.Status = types.DirectiveStatusExecuting
	row.UpdatedAt = now
	s.appendEvent(ctx, row.ID, caller.UserID, string(types.DirectiveStatusExecuting),
		types.DirectiveChannelWebSSE, "ai_execution_started")
	s.emitAIAudit(ctx, types.DirectiveAuditConfirmed, row, string(types.DirectiveStatusPendingConfirmation))
	s.emitAIAudit(ctx, types.DirectiveAuditExecuting, row, "")
	if s.presence != nil {
		s.presence.NotifyChanged()
	}
	// 推达 SSE（态势回写：AI 工位执行中）。
	if s.notify != nil {
		if notifyErr := s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE); notifyErr != nil {
			logger.Warnf(ctx, "AI directive SSE notify after confirm failed id=%s: %v", row.ID, notifyErr)
		}
	}

	// ⑥ 以发起人本人身份触发真实 AI 执行，并注册终态回调。
	if s.aiExecutor != nil {
		onComplete := func(cbCtx context.Context, id string, finalStatus types.DirectiveStatus, sessionID, note string) {
			if sessionID != "" {
				_ = s.repo.SetExecutionSessionID(cbCtx, id, sessionID, s.now())
			}
			_ = s.CompleteAIDirective(cbCtx, id, finalStatus, note)
		}
		sessionID, execErr := s.aiExecutor.ExecuteAIDirective(ctx, row, caller.UserID, onComplete)
		if execErr != nil {
			logger.Warnf(ctx, "AI directive execution launch failed id=%s: %v", row.ID, execErr)
			s.completeAIDirective(ctx, row, types.DirectiveStatusFailed, "ai_execution_launch_failed")
			row.Status = types.DirectiveStatusFailed
			return row, nil
		}
		if sessionID != "" {
			row.ExecutionSessionID = sessionID
			if writeErr := s.repo.SetExecutionSessionID(ctx, row.ID, sessionID, s.now()); writeErr != nil {
				logger.Warnf(ctx, "failed to write execution_session_id id=%s: %v", row.ID, writeErr)
			}
		}
	}
	return row, nil
}

// CompleteAIDirective 标记 AI 指令执行完成或失败（由执行回调调用）。
func (s *SupervisorDirectiveService) CompleteAIDirective(
	ctx context.Context, directiveID string, finalStatus types.DirectiveStatus, note string,
) error {
	if finalStatus != types.DirectiveStatusCompleted && finalStatus != types.DirectiveStatusFailed {
		return types.ErrDirectiveInvalid
	}
	row, err := s.repo.GetDirective(ctx, directiveID)
	if err != nil {
		return err
	}
	if row == nil {
		return types.ErrDirectiveNotFound
	}
	if row.Status != types.DirectiveStatusExecuting {
		return types.ErrDirectiveStateConflict
	}
	s.completeAIDirective(ctx, row, finalStatus, note)
	return nil
}

// completeAIDirective 内部推进 AI 指令至终态并白名单回写办公室。
func (s *SupervisorDirectiveService) completeAIDirective(
	ctx context.Context, row *types.SupervisorDirective, finalStatus types.DirectiveStatus, note string,
) {
	now := s.now()
	prev := row.Status
	affected, err := s.repo.CASAdvanceStatus(ctx, row.ID, prev, finalStatus, now)
	if err != nil || affected == 0 {
		logger.Warnf(ctx, "AI directive final state CAS failed id=%s target=%s: err=%v affected=%d",
			row.ID, finalStatus, err, affected)
		return
	}
	row.Status = finalStatus
	row.UpdatedAt = now
	if finalStatus == types.DirectiveStatusCompleted {
		row.CompletedAt = &now
	}
	s.appendEvent(ctx, row.ID, row.SenderUserID, string(finalStatus),
		types.DirectiveChannelWebSSE, sanitizeAIEventNote(note, finalStatus))
	auditAction := types.DirectiveAuditCompleted
	if finalStatus == types.DirectiveStatusFailed {
		auditAction = types.DirectiveAuditFailed
	}
	s.emitAIAudit(ctx, auditAction, row, string(prev))
	if s.presence != nil {
		s.presence.NotifyChanged()
	}
	// 推达 SSE（态势回写：AI 执行终态）。
	if s.notify != nil {
		if notifyErr := s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE); notifyErr != nil {
			logger.Warnf(ctx, "AI directive SSE notify final state failed id=%s: %v", row.ID, notifyErr)
		}
	}
}

const (
	// DefaultAIDirectiveConfirmTTL 待确认 AI 指令默认超时上限（超时未确认自动转 failed 释放挂起态）。
	DefaultAIDirectiveConfirmTTL = 24 * time.Hour
	// DefaultAIDirectiveExecutingTTL 执行中 AI 指令默认兜底超时上限（防止回调丢失导致永久卡在 executing）。
	DefaultAIDirectiveExecutingTTL = 30 * time.Minute
)

// ReapExpiredAIDirectives 扫描并回收超时的待确认/执行中 AI 指令（使用默认 TTL）。
func (s *SupervisorDirectiveService) ReapExpiredAIDirectives(ctx context.Context, now time.Time) int {
	return s.ReapExpiredAIDirectivesWithTTL(ctx, now, DefaultAIDirectiveConfirmTTL, DefaultAIDirectiveExecutingTTL)
}

// ReapExpiredAIDirectivesWithTTL 按指定 TTL 回收超时 AI 指令，全程走 CAS 抢占保证多副本幂等。
func (s *SupervisorDirectiveService) ReapExpiredAIDirectivesWithTTL(
	ctx context.Context, now time.Time, confirmTTL, executingTTL time.Duration,
) int {
	if s == nil || s.repo == nil {
		return 0
	}
	if confirmTTL <= 0 {
		confirmTTL = DefaultAIDirectiveConfirmTTL
	}
	if executingTTL <= 0 {
		executingTTL = DefaultAIDirectiveExecutingTTL
	}
	expired, err := s.repo.ListExpiredAIDirectives(ctx, now.Add(-confirmTTL), now.Add(-executingTTL), 100)
	if err != nil {
		logger.Warnf(ctx, "list expired AI directives failed: %v", err)
		return 0
	}
	reaped := 0
	for _, row := range expired {
		if row == nil {
			continue
		}
		note := "ai_execution_timeout"
		if row.Status == types.DirectiveStatusPendingConfirmation {
			note = "ai_confirmation_timeout"
		}
		prev := row.Status
		affected, casErr := s.repo.CASAdvanceStatus(ctx, row.ID, prev, types.DirectiveStatusFailed, now)
		if casErr != nil || affected == 0 {
			continue
		}
		row.Status = types.DirectiveStatusFailed
		row.UpdatedAt = now
		s.appendEvent(ctx, row.ID, row.SenderUserID, string(types.DirectiveStatusFailed),
			types.DirectiveChannelWebSSE, note)
		s.emitAIAudit(ctx, types.DirectiveAuditFailed, row, note)
		if s.notify != nil {
			_ = s.notify.NotifyDirective(ctx, row, types.DirectiveChannelWebSSE)
		}
		reaped++
	}
	if reaped > 0 && s.presence != nil {
		s.presence.NotifyChanged()
	}
	return reaped
}

// sanitizeAIEventNote 保证事件备注只含白名单短标识，绝不把原文/错误栈写入事件流。
func sanitizeAIEventNote(note string, status types.DirectiveStatus) string {
	switch strings.TrimSpace(note) {
	case "agent_execution_completed", "agent_execution_failed",
		"automation_execution_completed", "automation_execution_failed",
		"automation_execution_timeout", "ai_execution_launch_failed",
		"ai_confirmation_timeout", "ai_execution_timeout", "ai_cancelled_on_lifecycle":
		return strings.TrimSpace(note)
	default:
		return "ai_" + string(status)
	}
}

// SanitizeDirectiveForNonSender 白名单过滤：非发起人看不到 AI 指令的 content/reply_summary/execution_session_id。
//
// 管理员查台账/导出时，只能看到状态元数据（「待确认/执行中/已完成/失败」），
// 不得向非发起人暴露私密正文或他人会话 ID。
func SanitizeDirectiveForNonSender(row *types.SupervisorDirective, callerUserID string) {
	if row == nil || callerUserID == row.SenderUserID {
		return
	}
	if row.TargetKind.IsAITarget() {
		row.Content = ""
		row.ReplySummary = ""
		row.ExecutionSessionID = ""
	}
}

// emitAIAudit 写 AI 指令审计（严格白名单：不含正文、会话 ID 与文件路径）。
func (s *SupervisorDirectiveService) emitAIAudit(
	ctx context.Context, action types.DirectiveAuditAction,
	row *types.SupervisorDirective, note string,
) {
	if s.audit == nil || row == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	actorID := caller.UserID
	actorRole := string(caller.Role)
	if actorID == "" {
		actorID = row.SenderUserID
		actorRole = row.SenderRole
	}
	payload, marshalErr := json.Marshal(map[string]interface{}{
		"directive_id":   row.ID,
		"target_kind":    string(row.TargetKind),
		"target_entity":  row.TargetEntityID,
		"status":         string(row.Status),
		"dept_tenant_id": row.TargetDeptTenantID,
		"note":           note,
	})
	if marshalErr != nil {
		return
	}
	if err := s.audit.Log(ctx, &types.AuditLog{
		TenantID:    row.CompanyTenantID,
		ActorUserID: actorID,
		ActorRole:   actorRole,
		Action:      types.AuditAction(action),
		TargetType:  "supervisor_directive",
		TargetID:    row.ID,
		Details:     types.JSON(payload),
		Outcome:     types.AuditOutcomeSuccess,
	}); err != nil {
		logger.Warnf(ctx, "AI directive audit write failed id=%s action=%s: %v", row.ID, action, err)
	}
}
