package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/i18n"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// OfficeAISeatProjection 是 AI 工位进入 Presence 白名单前的内部投影。
// 只包含展示元数据，不包含智能体提示词、自动化指令或运行回答。
type OfficeAISeatProjection struct {
	EntityID            string
	TenantID            uint64
	SeatKind            types.OfficeSeatKind
	Name                string
	Status              types.OfficePresenceStatus
	ScreenBadge         string
	TopicLabel          string
	SeatIndex           int
	ProgressPct         int
	LatestOutputSummary string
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

func summarizeTrajectoryStep(totalSteps int, toolSequence string) string {
	var steps []types.ToolStep
	if strings.TrimSpace(toolSequence) != "" {
		_ = json.Unmarshal([]byte(toolSequence), &steps)
	}
	stepNum := totalSteps
	if stepNum <= 0 && len(steps) > 0 {
		stepNum = len(steps)
	}
	if len(steps) == 0 {
		if stepNum > 0 {
			return fmt.Sprintf("已完成第 %d 步推理执行", stepNum)
		}
		return "正在推进共享智能体任务"
	}
	last := steps[len(steps)-1]
	label := aiToolDisplayName(last.Tool)
	if stepNum <= 0 {
		stepNum = last.Step
	}
	if stepNum > 0 {
		return fmt.Sprintf("第 %d 步：%s", stepNum, label)
	}
	return label
}

func aiToolDisplayName(toolName string) string {
	switch strings.TrimSpace(toolName) {
	case "search_knowledge", "knowledge_search":
		return "已完成知识库检索"
	case "web_search", "web_fetch":
		return "已完成联网资料查证"
	case "data_analysis", "data_schema":
		return "已完成结构化数据分析"
	case "read_document", "list_documents":
		return "已完成文档段落核对"
	case "wiki_read_page", "wiki_list_pages":
		return "已完成知识门户查阅"
	case "thinking":
		return "已完成多步推理规划"
	default:
		return "已完成工具协同步骤"
	}
}

func computeAgentStepProgress(totalSteps, maxIterations int) int {
	if totalSteps <= 0 {
		return 20
	}
	denom := maxIterations
	if denom <= 0 || denom > 12 {
		denom = 6
	}
	pct := 15 + (totalSteps*75)/denom
	if pct < 15 {
		pct = 15
	}
	if pct > 90 {
		pct = 90
	}
	return pct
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
	maxIterByAgent := make(map[string]int, len(agents))
	for _, agent := range agents {
		if agent == nil || agent.IsBuiltin {
			continue
		}
		agentIDs = append(agentIDs, agent.ID)
		maxIterByAgent[agent.ID] = agent.Config.MaxIterations
		out = append(out, &OfficeAISeatProjection{
			EntityID: agent.ID, TenantID: agent.TenantID, SeatKind: types.OfficeSeatKindAIAgent,
			Name: agent.Name, Status: types.OfficeStatusIdle,
			ScreenBadge: i18n.LocalizeDefault(ctx, "AI 待命"), TopicLabel: i18n.LocalizeDefault(ctx, "部门共享智能体"),
		})
	}
	if len(agentIDs) > 0 {
		recent := time.Now().Add(-5 * time.Minute)
		type trajRow struct {
			AgentID      string    `gorm:"column:agent_id"`
			TotalSteps   int       `gorm:"column:total_steps"`
			ToolSequence string    `gorm:"column:tool_sequence"`
			Outcome      string    `gorm:"column:outcome"`
			CreatedAt    time.Time `gorm:"column:created_at"`
		}
		var trajRows []trajRow
		if err := r.db.WithContext(ctx).Model(&types.AgentTrajectory{}).
			Select("agent_id, total_steps, tool_sequence, outcome, created_at").
			Where("tenant_id IN ? AND agent_id IN ? AND created_at >= ?", tenantIDs, agentIDs, recent).
			Order("created_at DESC").
			Find(&trajRows).Error; err != nil {
			return nil, err
		}
		latestTraj := make(map[string]trajRow, len(trajRows))
		for _, tr := range trajRows {
			if _, seen := latestTraj[tr.AgentID]; !seen {
				latestTraj[tr.AgentID] = tr
			}
		}
		for _, seat := range out {
			if tr, ok := latestTraj[seat.EntityID]; ok {
				seat.Status = types.OfficeStatusDrafting
				seat.ScreenBadge = i18n.LocalizeDefault(ctx, "AI 执行中")
				seat.TopicLabel = i18n.LocalizeDefault(ctx, "共享智能体正在推进任务")
				seat.ProgressPct = computeAgentStepProgress(tr.TotalSteps, maxIterByAgent[seat.EntityID])
				seat.LatestOutputSummary = SanitizeAIOutputSummary(
					ctx, nil, summarizeTrajectoryStep(tr.TotalSteps, tr.ToolSequence),
				)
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
			ScreenBadge: i18n.LocalizeDefault(ctx, "自动化待命"), TopicLabel: i18n.LocalizeDefault(ctx, "部门定时自动化"),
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
		active := make(map[string]*types.AutomationRun)
		for _, run := range runs {
			if run == nil {
				continue
			}
			if _, ok := latest[run.AutomationID]; !ok {
				latest[run.AutomationID] = run
			}
			if _, ok := active[run.AutomationID]; !ok &&
				(run.Status == types.AutomationRunQueued ||
					run.Status == types.AutomationRunRunning ||
					run.Status == types.AutomationRunAwaitingApproval) {
				active[run.AutomationID] = run
			}
		}
		for _, seat := range out {
			if seat.SeatKind != types.OfficeSeatKindAIAutomation {
				continue
			}
			if run, ok := active[seat.EntityID]; ok && run != nil {
				switch run.Status {
				case types.AutomationRunQueued:
					seat.Status = types.OfficeStatusDrafting
					seat.ScreenBadge = i18n.LocalizeDefault(ctx, "自动化排队")
					seat.TopicLabel = i18n.LocalizeDefault(ctx, "定时任务已排队等待执行")
					seat.ProgressPct = 15
					seat.LatestOutputSummary = i18n.LocalizeDefault(ctx, "定时任务已入队等待执行")
				case types.AutomationRunAwaitingApproval:
					seat.Status = types.OfficeStatusWaitingApproval
					seat.ScreenBadge = i18n.LocalizeDefault(ctx, "待审批")
					seat.TopicLabel = i18n.LocalizeDefault(ctx, "定时任务等待人工确认")
					seat.ProgressPct = 75
					seat.LatestOutputSummary = i18n.LocalizeDefault(ctx, "已生成阶段结果，等待人工审批确认")
				default:
					seat.Status = types.OfficeStatusDrafting
					seat.ScreenBadge = i18n.LocalizeDefault(ctx, "自动化执行中")
					seat.TopicLabel = i18n.LocalizeDefault(ctx, "定时任务正在执行")
					pct := 45
					if run.ExecutionDurationMS > 0 {
						pct = min(85, 30+int(run.ExecutionDurationMS/2000)*10)
					}
					seat.ProgressPct = pct
					summary := SanitizeAIOutputSummary(ctx, nil, run.Answer)
					if summary == "" {
						summary = i18n.LocalizeDefault(ctx, "正在执行部门定时自动化任务")
					}
					seat.LatestOutputSummary = summary
				}
				continue
			}
			if run := latest[seat.EntityID]; run != nil && run.Status == types.AutomationRunFailed {
				seat.Status = types.OfficeStatusError
				seat.ScreenBadge = i18n.LocalizeDefault(ctx, "自动化异常")
				seat.TopicLabel = i18n.LocalizeDefault(ctx, "最近一次执行失败")
				seat.ProgressPct = 0
				seat.LatestOutputSummary = i18n.LocalizeDefault(ctx, "最近一次定时任务执行未成功")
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
						seat.ScreenBadge = i18n.LocalizeDefault(ctx, "自动化执行中")
					} else {
						seat.ScreenBadge = i18n.LocalizeDefault(ctx, "AI 执行中")
					}
					seat.TopicLabel = i18n.LocalizeDefault(ctx, "正在执行确认指令")
					if seat.ProgressPct == 0 {
						seat.ProgressPct = 35
					}
					if seat.LatestOutputSummary == "" {
						seat.LatestOutputSummary = i18n.LocalizeDefault(ctx, "正在执行已确认的协作指令")
					}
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
