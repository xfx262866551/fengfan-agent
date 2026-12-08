// Package repository — 评测跑批结果的持久化（任务92/A72②）。
//
// 只做数据访问：建/查/软删 run 与逐题结果。判定逻辑在 service 层，
// 对比逻辑在 service 层，这里不掺业务判断。
package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrEvalRunAlreadyRunning 表示已有一次跑批在进行中（design.md D5）。
var ErrEvalRunAlreadyRunning = errors.New("another eval run is already running")

// EvalRunRepository 是 eval_runs / eval_case_results 的数据访问层。
type EvalRunRepository struct {
	db *gorm.DB
}

// NewEvalRunRepository 构造仓库。
func NewEvalRunRepository(db *gorm.DB) *EvalRunRepository {
	return &EvalRunRepository{db: db}
}

// StartRun 在事务内检查「有没有 running 行」，没有就插入一条并返回。
//
// 并发控制（design.md D5 定案）：事务 + SELECT ... FOR UPDATE。
// 不引入生成列/部分唯一索引——跑批是低频运维动作，可读性优先。
//
// 注意 SQLite 不支持 SELECT ... FOR UPDATE；GORM 在 sqlite 方言下会忽略
// 这个子句。生产用 Postgres，Lite 版单进程串行，两种情况下语义都成立。
func (r *EvalRunRepository) StartRun(
	ctx context.Context, run *types.EvalRun,
) (*types.EvalRun, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		// 任务229 (PROD-P0-10)：启动新 Stage-1 跑批前先自动收敛同租户超 30 分钟的
		// 僵死 running 行，避免 Pod 崩溃后租户永久 409 锁死。
		stage1StaleCutoff := now.Add(-30 * time.Minute)
		if err := tx.Model(&types.EvalRun{}).
			Where("tenant_id = ? AND status = ? AND deleted_at IS NULL AND created_at < ?",
				run.TenantID, types.EvalRunRunning, stage1StaleCutoff).
			Updates(map[string]any{
				"status":        types.EvalRunFailed,
				"error_message": "timed out or interrupted",
				"finished_at":   &now,
			}).Error; err != nil {
			return err
		}

		var runningRows []types.EvalRun
		// 按租户隔离：A 租户在跑不该挡住 B 租户（多公司共用一套部署）。
		query := tx.Where("status = ? AND deleted_at IS NULL AND tenant_id = ?",
			types.EvalRunRunning, run.TenantID)
		// Postgres 用 FOR UPDATE 挡住并发插入；SQLite 等方言不支持行锁，
		// 退化为普通查（Lite 版单进程串行，语义仍成立）。
		if tx.Dialector.Name() == "postgres" {
			query = query.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := query.Find(&runningRows).Error; err != nil {
			return err
		}
		if len(runningRows) > 0 {
			return ErrEvalRunAlreadyRunning
		}
		// Sec 3: 双向共用评测运行锁——若 S2 eval_deep_runs 存在活跃任务（15m 内），同样返回 409。
		if tx.Migrator().HasTable("eval_deep_runs") {
			staleCutoff := now.Add(-15 * time.Minute)
			var s2Count int64
			if err := tx.Table("eval_deep_runs").
				Where("tenant_id = ? AND status = ? AND created_at >= ?", run.TenantID, types.EvalRunRunning, staleCutoff).
				Count(&s2Count).Error; err == nil && s2Count > 0 {
				return ErrEvalRunAlreadyRunning
			}
		}
		if run.StartedAt.IsZero() {
			run.StartedAt = now
		}
		if run.CreatedAt.IsZero() {
			run.CreatedAt = run.StartedAt
		}
		return tx.Create(run).Error
	})
	if err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "unique") || strings.Contains(lower, "duplicate") {
			return nil, ErrEvalRunAlreadyRunning
		}
		return nil, err
	}
	return run, nil
}

// FinishRun 写入结束状态与统计。failed 时 error_message 记录原因。
func (r *EvalRunRepository) FinishRun(
	ctx context.Context, runID int64, status types.EvalRunStatus,
	total, passed, failed int, durationMS int64, errorMsg string,
) error {
	now := time.Now().UTC()
	updates := map[string]interface{}{
		"status":       status,
		"finished_at":  &now,
		"total_cases":  total,
		"passed_cases": passed,
		"failed_cases": failed,
		"duration_ms":  durationMS,
	}
	if errorMsg != "" {
		updates["error_message"] = errorMsg
	}
	return r.db.WithContext(ctx).Model(&types.EvalRun{}).
		Where("id = ?", runID).Updates(updates).Error
}

// SaveCaseResults 批量写入逐题结果。
//
// 不落答案文本（R2.3）：调用方传进来的记录只有判定元数据。
func (r *EvalRunRepository) SaveCaseResults(
	ctx context.Context, rows []types.EvalCaseRecord,
) error {
	if len(rows) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(rows, 100).Error
}

// ListRuns 返回最近 limit 次跑批（未删除，按创建时间倒序）。
func (r *EvalRunRepository) ListRuns(
	ctx context.Context, tenantID uint64, limit int,
) ([]types.EvalRun, error) {
	if limit <= 0 {
		limit = 20
	}
	var runs []types.EvalRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND deleted_at IS NULL", tenantID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&runs).Error
	return runs, err
}

// GetRun 按 ID 取一次跑批（未删除）。
func (r *EvalRunRepository) GetRun(
	ctx context.Context, tenantID uint64, runID int64,
) (*types.EvalRun, error) {
	var run types.EvalRun
	err := r.db.WithContext(ctx).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", runID, tenantID).
		First(&run).Error
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// GetCaseResults 取一次跑批的全部逐题结果（按 case_index）。
func (r *EvalRunRepository) GetCaseResults(
	ctx context.Context, runID int64,
) ([]types.EvalCaseRecord, error) {
	var rows []types.EvalCaseRecord
	err := r.db.WithContext(ctx).
		Where("run_id = ?", runID).
		Order("case_index ASC").
		Find(&rows).Error
	return rows, err
}

// GetPreviousRun 取「比这次更早的、已完成的那次」跑批，用于对比（R3.1）。
// 返回 nil, nil 表示没有历史可对比（R3.3）。
func (r *EvalRunRepository) GetPreviousRun(
	ctx context.Context, tenantID uint64, current *types.EvalRun,
) (*types.EvalRun, error) {
	var prev types.EvalRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND deleted_at IS NULL AND status = ? AND (created_at < ? OR (created_at = ? AND id < ?))",
			tenantID, types.EvalRunCompleted, current.CreatedAt, current.CreatedAt, current.ID).
		Order("created_at DESC, id DESC").
		Limit(1).
		Find(&prev).Error
	if err != nil {
		return nil, err
	}
	if prev.ID == 0 {
		return nil, nil
	}
	return &prev, nil
}

// PruneRuns 软删超出最近 keep 次的旧跑批（design.md D6 / R2.4）。
//
// 每次成功完成后调用；返回被软删的行数。
func (r *EvalRunRepository) PruneRuns(
	ctx context.Context, tenantID uint64, keep int,
) (int64, error) {
	if keep <= 0 {
		keep = 50
	}
	var ids []int64
	err := r.db.WithContext(ctx).Model(&types.EvalRun{}).
		Where("tenant_id = ? AND deleted_at IS NULL AND status <> ?", tenantID, types.EvalRunRunning).
		Order("created_at DESC, id DESC").
		Offset(keep).
		Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).Model(&types.EvalRun{}).
		Where("id IN ?", ids).Update("deleted_at", &now)
	if res.Error != nil {
		return 0, fmt.Errorf("prune eval runs: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// HasRunning 报告当前是否有跑批在进行中（服务 GET /eval/status 用）。
func (r *EvalRunRepository) HasRunning(
	ctx context.Context, tenantID uint64,
) (bool, *types.EvalRun, error) {
	var run types.EvalRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND status = ? AND deleted_at IS NULL",
			tenantID, types.EvalRunRunning).
		Order("created_at DESC").Limit(1).Find(&run).Error
	if err != nil {
		return false, nil, err
	}
	if run.ID == 0 {
		return false, nil, nil
	}
	return true, &run, nil
}
