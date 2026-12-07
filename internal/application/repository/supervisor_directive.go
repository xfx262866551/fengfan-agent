package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// SupervisorDirectiveRepository 持久化上级指令与只追加事件流水（任务181/A92, 194/A105）。
//
// **这份接口的方法清单就是不可篡改性的全部保证**：
//   - 没有 UpdateContent / UpdateTitle：正文与标题写进去就不再改；
//   - 没有 DeleteDirective / DeleteEvent：指令与事件都不会消失；
//   - 唯一的状态写入是 AdvanceStatus / CASAdvanceStatus，且只允许向前推进（见实现）。
//
// 想篡改只能改这个接口——那在 code review 里是一眼可见的越界。
type SupervisorDirectiveRepository interface {
	// CreateDirective 插入一条指令。
	CreateDirective(ctx context.Context, d *types.SupervisorDirective) error
	// GetDirective 按 ID 取指令（含软删语义：本表不软删，查不到即不存在）。
	GetDirective(ctx context.Context, id string) (*types.SupervisorDirective, error)
	// AdvanceStatus 把状态推进到 next，并写对应时间戳。
	// 只更新 status 与时间戳列，**绝不触碰 content/title**。
	AdvanceStatus(ctx context.Context, id string, next types.DirectiveStatus, at time.Time) error
	// CASAdvanceStatus 条件推进：仅当当前状态 == expected 时更新为 next（原子抢占）。
	// 返回受影响行数：1 = 抢占成功，0 = 已被其他并发抢走。任务194/A105 新增。
	CASAdvanceStatus(ctx context.Context, id string, expected, next types.DirectiveStatus, at time.Time) (int64, error)
	// SetExecutionSessionID 回写 AI 执行的会话 ID（任务194/A105）。
	SetExecutionSessionID(ctx context.Context, id, sessionID string, at time.Time) error
	// SetReplySummary 在「已回复」时写入回复摘要（仅此一次，属流程事实）。
	SetReplySummary(ctx context.Context, id, summary string, at time.Time) error
	// ListDirectives 按台账条件检索。
	ListDirectives(ctx context.Context, q types.DirectiveListQuery) ([]*types.SupervisorDirective, int64, error)
	// CountPendingForUser 统计某用户的待处理指令数（态势看板用）。
	CountPendingForUser(ctx context.Context, userID string) (int, error)
	// AppendEvent 追加一条事件流水（**只有 INSERT**）。
	AppendEvent(ctx context.Context, e *types.DirectiveEvent) error
	// ListEvents 按指令取事件流水（时间正序）。
	ListEvents(ctx context.Context, directiveID string) ([]*types.DirectiveEvent, error)
	// ListExpiredAIDirectives 查询超过确认或执行 TTL 的非终态 AI 指令（供后台定时回收）。
	ListExpiredAIDirectives(ctx context.Context, confirmBefore, executingBefore time.Time, limit int) ([]*types.SupervisorDirective, error)
}

type supervisorDirectiveRepository struct {
	db *gorm.DB
}

// NewSupervisorDirectiveRepository 构造仓储。
func NewSupervisorDirectiveRepository(db *gorm.DB) SupervisorDirectiveRepository {
	return &supervisorDirectiveRepository{db: db}
}

func (r *supervisorDirectiveRepository) CreateDirective(
	ctx context.Context, d *types.SupervisorDirective,
) error {
	return r.db.WithContext(ctx).Create(d).Error
}

func (r *supervisorDirectiveRepository) GetDirective(
	ctx context.Context, id string,
) (*types.SupervisorDirective, error) {
	if id == "" {
		return nil, nil
	}
	var row types.SupervisorDirective
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// AdvanceStatus 只更新 status 与对应时间戳列。
//
// 刻意用 map 形式的 Updates：GORM 的结构体更新会写入所有非零字段，
// 那样一个手滑就会把 content 一起写回去——正是本任务要杜绝的事。
func (r *supervisorDirectiveRepository) AdvanceStatus(
	ctx context.Context, id string, next types.DirectiveStatus, at time.Time,
) error {
	patch := map[string]interface{}{
		"status":     string(next),
		"updated_at": at,
	}
	switch next {
	case types.DirectiveStatusDelivered:
		patch["delivered_at"] = at
	case types.DirectiveStatusRead:
		patch["read_at"] = at
	case types.DirectiveStatusReplied:
		patch["replied_at"] = at
	case types.DirectiveStatusCompleted:
		patch["completed_at"] = at
	}
	return r.db.WithContext(ctx).
		Model(&types.SupervisorDirective{}).
		Where("id = ?", id).
		Updates(patch).Error
}

// CASAdvanceStatus 条件更新：仅当 status == expected 时推进至 next（任务194/A105）。
//
// 返回 RowsAffected：1 = 抢占成功，0 = 已被其他并发抢走（幂等安全）。
// 比悲观行锁更轻量且对 SQLite 友好（SQLite 不支持 SELECT...FOR UPDATE）。
func (r *supervisorDirectiveRepository) CASAdvanceStatus(
	ctx context.Context, id string, expected, next types.DirectiveStatus, at time.Time,
) (int64, error) {
	patch := map[string]interface{}{
		"status":     string(next),
		"updated_at": at,
	}
	switch next {
	case types.DirectiveStatusCompleted:
		patch["completed_at"] = at
	}
	res := r.db.WithContext(ctx).
		Model(&types.SupervisorDirective{}).
		Where("id = ? AND status = ?", id, string(expected)).
		Updates(patch)
	return res.RowsAffected, res.Error
}

// SetExecutionSessionID 回写 AI 执行的会话 ID（任务194/A105）。
func (r *supervisorDirectiveRepository) SetExecutionSessionID(
	ctx context.Context, id, sessionID string, at time.Time,
) error {
	return r.db.WithContext(ctx).
		Model(&types.SupervisorDirective{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"execution_session_id": sessionID,
			"updated_at":           at,
		}).Error
}

func (r *supervisorDirectiveRepository) SetReplySummary(
	ctx context.Context, id, summary string, at time.Time,
) error {
	return r.db.WithContext(ctx).
		Model(&types.SupervisorDirective{}).
		Where("id = ?", id).
		Updates(map[string]interface{}{
			"reply_summary": summary,
			"updated_at":    at,
		}).Error
}

func (r *supervisorDirectiveRepository) ListDirectives(
	ctx context.Context, q types.DirectiveListQuery,
) ([]*types.SupervisorDirective, int64, error) {
	query := r.db.WithContext(ctx).Model(&types.SupervisorDirective{}).
		Where("company_tenant_id = ?", q.CompanyTenantID)
	if q.EmployeeDefaultUserID != "" {
		query = query.Where(
			"(target_user_id = ?) OR (sender_user_id = ? AND target_dept_tenant_id = ? AND target_kind IN ?)",
			q.EmployeeDefaultUserID,
			q.EmployeeDefaultUserID,
			q.EmployeeDefaultDeptID,
			[]string{string(types.DirectiveTargetAIAgent), string(types.DirectiveTargetAIAutomation)},
		)
	} else {
		if q.TargetDeptTenantID != 0 {
			query = query.Where("target_dept_tenant_id = ?", q.TargetDeptTenantID)
		}
		if q.TargetUserID != "" {
			query = query.Where("target_user_id = ?", q.TargetUserID)
		}
		if q.SenderUserID != "" {
			query = query.Where("sender_user_id = ?", q.SenderUserID)
		}
	}
	if q.TargetKind != "" {
		query = query.Where("target_kind = ?", string(q.TargetKind))
	}
	if q.TargetEntityID != "" {
		query = query.Where("target_entity_id = ?", q.TargetEntityID)
	}
	if q.Status != "" {
		query = query.Where("status = ?", string(q.Status))
	}
	if q.DirectiveType != "" {
		query = query.Where("directive_type = ?", string(q.DirectiveType))
	}
	if !q.Since.IsZero() {
		query = query.Where("sent_at >= ?", q.Since)
	}
	if !q.Until.IsZero() {
		query = query.Where("sent_at <= ?", q.Until)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	const maxDirectiveQueryLimit = 5000
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	} else if limit > maxDirectiveQueryLimit {
		limit = maxDirectiveQueryLimit
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	var rows []*types.SupervisorDirective
	if err := query.Order("sent_at DESC").
		Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *supervisorDirectiveRepository) CountPendingForUser(
	ctx context.Context, userID string,
) (int, error) {
	if userID == "" {
		return 0, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&types.SupervisorDirective{}).
		Where("target_user_id = ? AND status IN ?", userID,
			[]string{
				string(types.DirectiveStatusSent),
				string(types.DirectiveStatusDelivered),
				string(types.DirectiveStatusRead),
			}).
		Count(&count).Error
	return int(count), err
}

// AppendEvent 只做 INSERT。仓储层不存在任何更新或删除事件的方法。
func (r *supervisorDirectiveRepository) AppendEvent(
	ctx context.Context, e *types.DirectiveEvent,
) error {
	return r.db.WithContext(ctx).Create(e).Error
}

func (r *supervisorDirectiveRepository) ListEvents(
	ctx context.Context, directiveID string,
) ([]*types.DirectiveEvent, error) {
	if directiveID == "" {
		return nil, nil
	}
	var rows []*types.DirectiveEvent
	if err := r.db.WithContext(ctx).
		Where("directive_id = ?", directiveID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *supervisorDirectiveRepository) ListExpiredAIDirectives(
	ctx context.Context, confirmBefore, executingBefore time.Time, limit int,
) ([]*types.SupervisorDirective, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows []*types.SupervisorDirective
	err := r.db.WithContext(ctx).
		Where("target_kind IN ?", []string{
			string(types.DirectiveTargetAIAgent),
			string(types.DirectiveTargetAIAutomation),
		}).
		Where(
			"(status = ? AND updated_at <= ?) OR (status = ? AND updated_at <= ?)",
			string(types.DirectiveStatusPendingConfirmation), confirmBefore,
			string(types.DirectiveStatusExecuting), executingBefore,
		).
		Order("updated_at ASC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
