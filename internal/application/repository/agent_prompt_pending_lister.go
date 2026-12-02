package repository

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// 任务190/A101（R1.3）：待办聚合专用的「按用户查 pending Agent prompt」读面。
//
// 为什么单独一个类型而不是给 `AgentPromptRepository` 加方法：
// 后者是 `interfaces.AgentPromptRepository`（hitl.Store 的别名）的实现，
// 扩那个接口会牵动 broker / reaper / 以及所有测试替身——为一个"首页读一列
// 待办"的需求改核心 HITL 契约，代价与风险都不成比例。
//
// 这里提供一个**只读、按用户收窄**的具体类型；容器把它作为命名窄接口
// （`service.PendingPromptLister`）注入待办聚合器，保持零匿名断言。

// AgentPromptPendingLister 只读查询某个用户在某租户下的待确认 prompt。
type AgentPromptPendingLister struct {
	db *gorm.DB
}

// NewAgentPromptPendingLister 构造只读读面。
func NewAgentPromptPendingLister(db *gorm.DB) *AgentPromptPendingLister {
	return &AgentPromptPendingLister{db: db}
}

// ListPendingForUser 返回指定租户 + 指定用户 + 指定状态集合的 prompt 行。
//
// 参数全部由调用方（待办聚合器）从**调用者上下文**取值固定，不接受任何
// HTTP 请求体输入——这是"我的待办"能安全暴露的前提。
func (r *AgentPromptPendingLister) ListPendingForUser(
	ctx context.Context, tenantID uint64, userID string, statuses []string, limit int,
) ([]*types.AgentPrompt, error) {
	if r == nil || r.db == nil || tenantID == 0 ||
		strings.TrimSpace(userID) == "" || len(statuses) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows []*types.AgentPrompt
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND user_id = ? AND status IN ?", tenantID, userID, statuses).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}
