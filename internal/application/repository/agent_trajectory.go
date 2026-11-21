// Package repository — Agent 执行轨迹的持久化（任务130/A72②，PRD 7.2-44）。
//
// 只做数据访问：写入一条回合轨迹、按租户取最近 N 条。判定/采集在
// service 层（agent_trajectory_recorder.go）。
package repository

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// AgentTrajectoryRepository 是 agent_trajectories 的数据访问层。
type AgentTrajectoryRepository struct {
	db *gorm.DB
}

// NewAgentTrajectoryRepository 构造仓库。
func NewAgentTrajectoryRepository(db *gorm.DB) *AgentTrajectoryRepository {
	return &AgentTrajectoryRepository{db: db}
}

// Create 写入一条轨迹。空 tenant 视为无效（不落库），避免跨租户脏行。
func (r *AgentTrajectoryRepository) Create(
	ctx context.Context, row *types.AgentTrajectory,
) error {
	if r == nil || r.db == nil || row == nil || row.TenantID == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Create(row).Error
}

// ListRecent 取某租户最近 limit 条轨迹（时间倒序）。
// limit 夹在 1..200，避免调用方传 0 或超大值。
func (r *AgentTrajectoryRepository) ListRecent(
	ctx context.Context, tenantID uint64, limit int,
) ([]*types.AgentTrajectory, error) {
	if r == nil || r.db == nil || tenantID == 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var rows []*types.AgentTrajectory
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
