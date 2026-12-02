package service

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	werrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// 任务187/A98：AI 数字员工工位的只读脱敏运行摘要。
//
// 设计要点：
//  1. **只在已有 AI 工位范围内**回答：user_id 形如 `ai:ai_agent:<id>` /
//     `ai:ai_automation:<id>`，实体必须属于当前作用域可见部门且已上架 AI 工位，
//     否则一律 403（不区分「不存在」与「无权」，避免枚举实体 ID）；
//  2. **绝不读正文**：agent 侧只取 agent_trajectories 的 id/created_at（不取内容列），
//     automation 侧只取 automation_runs 的 id/status/时间/耗时（不取 answer/error/metrics）；
//  3. **错误只映射成白名单枚举**：failed 的原始 error 可能含内部路径或 SQL，
//     这里统一映射成 failed / timeout / cancelled / unknown；
//  4. **中文文案键**由本层生成（前端按 key 本地化），不从运行数据截取任何文本。

// OfficeAIRunSummaryReader 是 AI 工位摘要需要的最小数据面。
type OfficeAIRunSummaryReader interface {
	// ListAgentRunEvents 返回指定智能体近 window 内的轨迹事件（只含 id 与时间）。
	ListAgentRunEvents(ctx context.Context, tenantID uint64, agentID string, since time.Time, limit int) (
		[]*OfficeAIRunEvent, error)
	// ListAutomationRunEvents 返回指定自动化近 window 内的运行记录（只含元数据）。
	ListAutomationRunEvents(ctx context.Context, tenantID uint64, automationID string, since time.Time, limit int) (
		[]*OfficeAIRunEvent, error)
}

// OfficeAIRunEvent 是脱敏后的单条运行元数据（内部结构，不出网）。
//
// 刻意**没有** error / answer / prompt / metrics 字段：数据面在 SQL 层就不查这些列，
// 因此上游即便误传也拿不到。
type OfficeAIRunEvent struct {
	ID         string
	Status     string
	At         time.Time
	DurationMS int64
	Running    bool
}

// OfficeAIRunSummaryDB 复用既有 agent_trajectories / automation_runs 表。
type OfficeAIRunSummaryDB struct {
	db *gorm.DB
}

// NewOfficeAIRunSummaryReaderForContainer 提供强类型具体实现（容器零匿名断言）。
func NewOfficeAIRunSummaryReaderForContainer(db *gorm.DB) *OfficeAIRunSummaryDB {
	return &OfficeAIRunSummaryDB{db: db}
}

// ListAgentRunEvents 只查 id 与 created_at：**不 select content**。
//
// 共享智能体的"一次执行"在数据上表现为若干条轨迹；这里按轨迹条数作为
// 活动数，成功与否以「是否有轨迹产生」判定（智能体轨迹不记录成功/失败语义，
// 强行推断会造假数据，故统一呈现为 success/运行中）。
func (r *OfficeAIRunSummaryDB) ListAgentRunEvents(
	ctx context.Context, tenantID uint64, agentID string, since time.Time, limit int,
) ([]*OfficeAIRunEvent, error) {
	if r == nil || r.db == nil || agentID == "" {
		return nil, nil
	}
	type row struct {
		ID        string
		CreatedAt time.Time
	}
	rows := make([]row, 0, limit)
	// 只取两列：id、created_at。轨迹正文列一个都不出现。
	if err := r.db.WithContext(ctx).
		Model(&types.AgentTrajectory{}).
		Select("id, created_at").
		Where("tenant_id = ? AND agent_id = ? AND created_at >= ?", tenantID, agentID, since).
		Order("created_at DESC").
		Limit(limit).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*OfficeAIRunEvent, 0, len(rows))
	now := time.Now()
	for _, entry := range rows {
		if entry.ID == "" {
			continue
		}
		// 5 分钟内的最后一条视为「仍在推进」（与 presence 的活跃窗口一致）。
		running := now.Sub(entry.CreatedAt) <= 5*time.Minute
		status := "succeeded"
		if running {
			status = "running"
		}
		out = append(out, &OfficeAIRunEvent{
			ID:         entry.ID,
			Status:     status,
			At:         entry.CreatedAt,
			Running:    running,
			DurationMS: 0,
		})
	}
	return out, nil
}

// ListAutomationRunEvents 只查 id/status/时间/耗时：**不 select answer/error/metrics**。
func (r *OfficeAIRunSummaryDB) ListAutomationRunEvents(
	ctx context.Context, tenantID uint64, automationID string, since time.Time, limit int,
) ([]*OfficeAIRunEvent, error) {
	if r == nil || r.db == nil || automationID == "" {
		return nil, nil
	}
	type row struct {
		ID                  string
		Status              string
		CreatedAt           time.Time
		ExecutionDurationMS int64
	}
	rows := make([]row, 0, limit)
	// 关键：Select 白名单。answer / error / metrics / session_id 等一律不查。
	if err := r.db.WithContext(ctx).
		Model(&types.AutomationRun{}).
		Select("id, status, created_at, execution_duration_ms").
		Where("tenant_id = ? AND automation_id = ? AND created_at >= ?", tenantID, automationID, since).
		Order("created_at DESC").
		Limit(limit).
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*OfficeAIRunEvent, 0, len(rows))
	for _, entry := range rows {
		if entry.ID == "" {
			continue
		}
		out = append(out, &OfficeAIRunEvent{
			ID:         entry.ID,
			Status:     entry.Status,
			At:         entry.CreatedAt,
			DurationMS: entry.ExecutionDurationMS,
			Running: entry.Status == types.AutomationRunRunning ||
				entry.Status == types.AutomationRunQueued ||
				entry.Status == types.AutomationRunAwaitingApproval,
		})
	}
	return out, nil
}

// OfficeAIRunSummaryWindowDays 是摘要窗口（固定近 7 日）。
const OfficeAIRunSummaryWindowDays = 7

// OfficeAIRunSummaryMaxActivities 是摘要里最多返回的活动条数。
const OfficeAIRunSummaryMaxActivities = 20

// AISeatActivity 返回 AI 工位的只读脱敏摘要。
//
// 权限：调用者必须能看到该 AI 工位所属部门（公司视图 / 本部门 / 本人视图规则
// 由调用方先用 ResolveScope 处理，这里再校验一次实体归属，双保险）。
func (s *OfficeCollaborationService) AISeatActivity(
	ctx context.Context, scope *OfficeScope, userID string,
) (*types.OfficeAIRunSummary, error) {
	if s == nil || s.aiSeats == nil || scope == nil {
		return nil, werrors.NewForbiddenError("AI 数字员工工位不可用")
	}
	seatKind, entityID, ok := parseAISeatUserID(userID)
	if !ok {
		return nil, werrors.NewNotFoundError("AI 数字员工工位不存在")
	}
	// 只在当前作用域可见的部门里找：找不到即 403，不泄露实体是否存在。
	//
	// 任务186/187 复核返工 P1-1：员工视图（SelfOnly）这里必须返回空集合。
	// 旧实现把 [CallerTenantID] 塞进来，导致普通员工能读到本部门 AI 工位的
	// 运行摘要（:18081 实测 200）——与 visibleAISeats 对 SelfOnly 返回 nil 的口径矛盾。
	tenantIDs := s.scopeTenantIDs(ctx, scope)
	if len(tenantIDs) == 0 {
		s.denyAISeatAccess(ctx, scope, userID, "employee_ai_seat_activity")
		return nil, ErrOfficeForbidden
	}
	seats, err := s.aiSeats.ListOfficeAISeats(ctx, tenantIDs)
	if err != nil {
		return nil, err
	}
	var matched *OfficeAISeatProjection
	for _, seat := range seats {
		if seat == nil {
			continue
		}
		if seat.EntityID == entityID && seat.SeatKind == seatKind {
			matched = seat
			break
		}
	}
	if matched == nil {
		// 与 timeline 的拒绝同口径：越权一律写一条 rbac.access_denied，
		// 且用 ErrOfficeForbidden（handler 映射 403），不要只回一个裸 403 错误。
		s.denyAISeatAccess(ctx, scope, userID, "ai_seat_not_in_scope")
		return nil, ErrOfficeForbidden
	}

	now := time.Now()
	summary := &types.OfficeAIRunSummary{
		UserID:       userID,
		EntityID:     matched.EntityID,
		SeatKind:     matched.SeatKind,
		Name:         matched.Name,
		DeptTenantID: matched.TenantID,
		DeptName:     s.tenantName(ctx, matched.TenantID),
		Status:       matched.Status,
		ScreenBadge:  matched.ScreenBadge,
		TopicLabel:   matched.TopicLabel,
		WindowDays:   OfficeAIRunSummaryWindowDays,
		Activities:   make([]*types.OfficeAIActivity, 0, OfficeAIRunSummaryMaxActivities),
		GeneratedAt:  now.Format(time.RFC3339),
	}

	if s.aiRuns == nil {
		return summary, nil
	}
	since := now.AddDate(0, 0, -OfficeAIRunSummaryWindowDays)
	var events []*OfficeAIRunEvent
	switch matched.SeatKind {
	case types.OfficeSeatKindAIAgent:
		events, err = s.aiRuns.ListAgentRunEvents(ctx, matched.TenantID, matched.EntityID,
			since, OfficeAIRunSummaryMaxActivities)
	case types.OfficeSeatKindAIAutomation:
		events, err = s.aiRuns.ListAutomationRunEvents(ctx, matched.TenantID, matched.EntityID,
			since, OfficeAIRunSummaryMaxActivities)
	}
	if err != nil {
		return nil, err
	}
	for _, event := range events {
		if event == nil {
			continue
		}
		activity := &types.OfficeAIActivity{
			ID:         event.ID,
			Kind:       types.OfficeAIActivityKind(activityKindFor(matched.SeatKind, event)),
			Outcome:    aiOutcomeFor(event),
			Label:      activityLabelKey(matched.SeatKind, event),
			At:         event.At.Format(time.RFC3339),
			DurationMS: event.DurationMS,
		}
		summary.Activities = append(summary.Activities, activity)
		switch activity.Outcome {
		case types.OfficeAIOutcomeSuccess:
			summary.SuccessCount++
		case types.OfficeAIOutcomeFailed:
			summary.FailedCount++
		case types.OfficeAIOutcomeRunning:
			summary.RunningCount++
		}
	}
	return summary, nil
}

// parseAISeatUserID 解析 `ai:<seat_kind>:<entity_id>`。
func parseAISeatUserID(userID string) (types.OfficeSeatKind, string, bool) {
	trimmed := strings.TrimSpace(userID)
	if !strings.HasPrefix(trimmed, "ai:") {
		return "", "", false
	}
	rest := strings.TrimPrefix(trimmed, "ai:")
	kind, entityID, found := strings.Cut(rest, ":")
	if !found || entityID == "" {
		return "", "", false
	}
	switch types.OfficeSeatKind(kind) {
	case types.OfficeSeatKindAIAgent, types.OfficeSeatKindAIAutomation:
		return types.OfficeSeatKind(kind), entityID, true
	default:
		return "", "", false
	}
}

// activityKindFor 决定活动类型：执行中单独一类，便于前端区分。
func activityKindFor(seatKind types.OfficeSeatKind, event *OfficeAIRunEvent) string {
	if seatKind == types.OfficeSeatKindAIAutomation {
		return string(types.OfficeAIActivityAutomationRun)
	}
	if event != nil && event.Running {
		return string(types.OfficeAIActivityAgentRunning)
	}
	return string(types.OfficeAIActivityAgentChat)
}

// activityLabelKey 返回前端 i18n 文案键（**不是**运行数据里的任何文本）。
func activityLabelKey(seatKind types.OfficeSeatKind, event *OfficeAIRunEvent) string {
	kind := activityKindFor(seatKind, event)
	switch kind {
	case string(types.OfficeAIActivityAutomationRun):
		return "officeCollaboration.aiOffice.activity.automationRun"
	case string(types.OfficeAIActivityAgentRunning):
		return "officeCollaboration.aiOffice.activity.agentRunning"
	default:
		return "officeCollaboration.aiOffice.activity.agentChat"
	}
}

// aiOutcomeFor 把内部状态映射成白名单枚举。
//
// **绝不回传原始 error 字符串**：失败运行的 error 里可能有内部路径、SQL
// 片段或凭据线索，出网前一律折叠为 failed/timeout/cancelled/unknown。
func aiOutcomeFor(event *OfficeAIRunEvent) types.OfficeAIOutcome {
	if event == nil {
		return types.OfficeAIOutcomeUnknown
	}
	if event.Running {
		return types.OfficeAIOutcomeRunning
	}
	switch event.Status {
	case "succeeded":
		return types.OfficeAIOutcomeSuccess
	case "failed":
		return types.OfficeAIOutcomeFailed
	case "cancelled":
		return types.OfficeAIOutcomeCancelled
	case "timeout":
		return types.OfficeAIOutcomeTimeout
	case "queued", "awaiting_approval":
		return types.OfficeAIOutcomePending
	case "running":
		return types.OfficeAIOutcomeRunning
	default:
		return types.OfficeAIOutcomeUnknown
	}
}

// denyAISeatAccess 写一条 AI 工位的 rbac.access_denied 审计（失败不阻断拒绝）。
//
// 任务186/187 复核返工 P1-1：旧实现完全不写审计，导致「普通员工读部门 AI 工位
// 运行摘要」这类越权在审计台账里无声无息。这里与 denyAndAudit 同构，但把
// target_type 标成 office_ai_seat，便于在台账里与态势越权区分检索。
func (s *OfficeCollaborationService) denyAISeatAccess(
	ctx context.Context, scope *OfficeScope, userID, reason string,
) {
	if s == nil || s.audit == nil || scope == nil {
		return
	}
	caller := types.CallerFromContext(ctx)
	if caller.UserID == "" {
		caller.UserID = scope.CallerUserID
	}
	if caller.TenantID == 0 {
		caller.TenantID = scope.CallerTenantID
	}
	detail, err := json.Marshal(map[string]any{
		"reason":    reason,
		"user_id":   userID,
		"scope":     scope.Kind,
		"dept_id":   scope.DeptTenantID,
		"caller_id": scope.CallerUserID,
	})
	if err != nil {
		detail = []byte(`{"reason":"` + reason + `"}`)
	}
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    caller.TenantID,
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      types.AuditActionAccessDenied,
		TargetType:  "office_ai_seat",
		TargetID:    userID,
		Details:     types.JSON(detail),
		Outcome:     types.AuditOutcomeDenied,
	})
}

// scopeTenantIDs 返回当前作用域可见的部门租户（与 Presence 的 AI 工位投影口径一致）。
//
// 任务186/187 复核返工 P1-1：
//   - SelfOnly（普通员工）返回 **nil** —— 员工没有部门 AI 工位视图，
//     返回 [CallerTenantID] 会让 AI 摘要端点对本部门 AI 工位放行（实测越权 200）；
//   - 子部门枚举用请求 ctx 而不是 context.Background()，否则取消/超时信号丢失。
func (s *OfficeCollaborationService) scopeTenantIDs(ctx context.Context, scope *OfficeScope) []uint64 {
	if s == nil || s.tenants == nil || scope == nil {
		return nil
	}
	if scope.SelfOnly {
		// 员工仅本人：没有可见的部门 AI 工位（与 visibleAISeats 的 nil 口径一致）。
		return nil
	}
	tenantIDs := make([]uint64, 0, 8)
	if scope.DeptTenantID != 0 {
		tenantIDs = append(tenantIDs, scope.DeptTenantID)
		return tenantIDs
	}
	if scope.CompanyTenantID != 0 {
		tenantIDs = append(tenantIDs, scope.CompanyTenantID)
	}
	children, err := s.tenants.ListChildTenants(ctx, scope.CompanyTenantID)
	if err == nil {
		for _, child := range children {
			if child != nil && isOfficeTenantActive(child.Status) {
				tenantIDs = append(tenantIDs, child.ID)
			}
		}
	}
	return tenantIDs
}
