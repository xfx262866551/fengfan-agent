package service

import (
	"context"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// OfficeAISeatProjection 是 AI 工位进入 Presence 白名单前的内部投影。
// 只包含展示元数据，不包含智能体提示词、自动化指令或运行回答。
type OfficeAISeatProjection struct {
	EntityID    string
	TenantID    uint64
	SeatKind    types.OfficeSeatKind
	Name        string
	Status      types.OfficePresenceStatus
	ScreenBadge string
	TopicLabel  string
	SeatIndex   int
}

// OfficeAISeatReader 是态势服务看到的 AI 工位窄接口。
type OfficeAISeatReader interface {
	ListOfficeAISeats(ctx context.Context, tenantIDs []uint64) ([]*OfficeAISeatProjection, error)
}

// OfficeAISeatReaderDB 复用现有 custom_agents / automations / automation_runs /
// agent_trajectories 表，不另建 AI 工位表（任务184/A95）。
type OfficeAISeatReaderDB struct {
	db *gorm.DB
}

// NewOfficeAISeatReaderForContainer 提供可注入的强类型具体实现。
func NewOfficeAISeatReaderForContainer(db *gorm.DB) *OfficeAISeatReaderDB {
	return &OfficeAISeatReaderDB{db: db}
}

// ListOfficeAISeats 只读取可见部门内显式启用的共享智能体与自动化。
func (r *OfficeAISeatReaderDB) ListOfficeAISeats(
	ctx context.Context, tenantIDs []uint64,
) ([]*OfficeAISeatProjection, error) {
	if r == nil || r.db == nil || len(tenantIDs) == 0 {
		return nil, nil
	}
	out := make([]*OfficeAISeatProjection, 0, 8)
	var agents []*types.CustomAgent
	if err := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND office_seat_enabled = ? AND visibility = ?", tenantIDs, true, "department").
		Order("tenant_id, id").Find(&agents).Error; err != nil {
		return nil, err
	}
	agentIDs := make([]string, 0, len(agents))
	for _, agent := range agents {
		if agent == nil || agent.IsBuiltin {
			continue
		}
		agentIDs = append(agentIDs, agent.ID)
		out = append(out, &OfficeAISeatProjection{
			EntityID: agent.ID, TenantID: agent.TenantID, SeatKind: types.OfficeSeatKindAIAgent,
			Name: agent.Name, Status: types.OfficeStatusIdle,
			ScreenBadge: "AI 待命", TopicLabel: "部门共享智能体",
		})
	}
	if len(agentIDs) > 0 {
		recent := time.Now().Add(-5 * time.Minute)
		var activeIDs []string
		if err := r.db.WithContext(ctx).Model(&types.AgentTrajectory{}).
			Distinct("agent_id").
			Where("tenant_id IN ? AND agent_id IN ? AND created_at >= ?", tenantIDs, agentIDs, recent).
			Pluck("agent_id", &activeIDs).Error; err != nil {
			return nil, err
		}
		active := make(map[string]struct{}, len(activeIDs))
		for _, id := range activeIDs {
			active[id] = struct{}{}
		}
		for _, seat := range out {
			if _, ok := active[seat.EntityID]; ok {
				seat.Status = types.OfficeStatusDrafting
				seat.ScreenBadge = "AI 执行中"
				seat.TopicLabel = "共享智能体正在推进任务"
			}
		}
	}

	var automations []*types.Automation
	if err := r.db.WithContext(ctx).
		Where("tenant_id IN ? AND office_seat_enabled = ? AND enabled = ?", tenantIDs, true, true).
		Order("tenant_id, id").Find(&automations).Error; err != nil {
		return nil, err
	}
	automationIDs := make([]string, 0, len(automations))
	for _, automation := range automations {
		if automation == nil {
			continue
		}
		automationIDs = append(automationIDs, automation.ID)
		out = append(out, &OfficeAISeatProjection{
			EntityID: automation.ID, TenantID: automation.TenantID, SeatKind: types.OfficeSeatKindAIAutomation,
			Name: automation.Name, Status: types.OfficeStatusIdle,
			ScreenBadge: "自动化待命", TopicLabel: "部门定时自动化",
		})
	}
	if len(automationIDs) > 0 {
		var runs []*types.AutomationRun
		if err := r.db.WithContext(ctx).
			Where("automation_id IN ?", automationIDs).
			Order("created_at DESC").Limit(500).Find(&runs).Error; err != nil {
			return nil, err
		}
		latest := make(map[string]*types.AutomationRun, len(runs))
		active := make(map[string]string)
		for _, run := range runs {
			if run == nil {
				continue
			}
			if _, ok := latest[run.AutomationID]; !ok {
				latest[run.AutomationID] = run
			}
			if run.Status == types.AutomationRunQueued || run.Status == types.AutomationRunRunning ||
				run.Status == types.AutomationRunAwaitingApproval {
				active[run.AutomationID] = run.Status
			}
		}
		for _, seat := range out {
			if seat.SeatKind != types.OfficeSeatKindAIAutomation {
				continue
			}
			if _, ok := active[seat.EntityID]; ok {
				seat.Status = types.OfficeStatusDrafting
				seat.ScreenBadge = "自动化执行中"
				seat.TopicLabel = "定时任务正在执行"
				continue
			}
			if run := latest[seat.EntityID]; run != nil && run.Status == types.AutomationRunFailed {
				seat.Status = types.OfficeStatusError
				seat.ScreenBadge = "自动化异常"
				seat.TopicLabel = "最近一次执行失败"
			}
		}
	}

	// 任务194/A105：正在执行确认中 AI 指令的工位即时回写白名单工作态（零正文/零路径）。
	if len(out) > 0 {
		var execRows []struct {
			TargetKind     string `gorm:"column:target_kind"`
			TargetEntityID string `gorm:"column:target_entity_id"`
		}
		if err := r.db.WithContext(ctx).
			Table("supervisor_directives").
			Select("target_kind, target_entity_id").
			Where("target_dept_tenant_id IN ? AND target_kind IN ? AND status = ?",
				tenantIDs,
				[]string{string(types.DirectiveTargetAIAgent), string(types.DirectiveTargetAIAutomation)},
				string(types.DirectiveStatusExecuting)).
			Find(&execRows).Error; err == nil && len(execRows) > 0 {
			execSet := make(map[string]struct{}, len(execRows))
			for _, er := range execRows {
				execSet[er.TargetKind+":"+er.TargetEntityID] = struct{}{}
			}
			for _, seat := range out {
				if _, ok := execSet[string(seat.SeatKind)+":"+seat.EntityID]; ok {
					seat.Status = types.OfficeStatusDrafting
					if seat.SeatKind == types.OfficeSeatKindAIAutomation {
						seat.ScreenBadge = "自动化执行中"
					} else {
						seat.ScreenBadge = "AI 执行中"
					}
					seat.TopicLabel = "正在执行确认指令"
				}
			}
		}
	}

	// AI 工位稳定排在人类工位之后；同部门按实体 ID 排序分配序号。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TenantID != out[j].TenantID {
			return out[i].TenantID < out[j].TenantID
		}
		return out[i].EntityID < out[j].EntityID
	})
	perTenant := make(map[uint64]int)
	for _, seat := range out {
		perTenant[seat.TenantID]++
		seat.SeatIndex = 1000 + perTenant[seat.TenantID]
	}
	return out, nil
}
