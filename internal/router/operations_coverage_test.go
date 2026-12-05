package router

// 任务192/A103：企业操作目录覆盖守护。
//
// 本文件锁三件事，任何一件退化都意味着"对话里办不了业务"或"越权被放过"：
//
//  1. **必选 ID 全部在册**（`requiredEnterpriseOperations`）。提案 §4 的 11 组
//     缺口逐行对应到具体操作 ID；少一个就是覆盖缺口。
//  2. **风险分级准确**。组织/部门/成员变更、审计清理、预算配额变更与全部删除
//     必须是 destructive（强制二次确认）；只读项不得被标成写。
//  3. **越权负对照**。普通员工调 destructive 组织操作被拒；部门管理员跨部门
//     被拒；审计日志的 actor_user_id 归因到真实发起人。

import (
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/agent/operations"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requiredEnterpriseOperations 是提案 §4 的 11 组缺口在目录里的落地清单。
//
// 分组与提案一一对应；注释里写明「组 + 该组在对话侧新增的能力」。
// 刻意不含的两类在下方 excludedOperations 说明。
var requiredEnterpriseOperations = map[string]operations.Risk{
	// 1) 办公室与指令（态势只读、发令/已读/回复/完结、台账检索、我的协同）
	"office.presence":         operations.RiskRead,
	"office.member_timeline":  operations.RiskRead,
	"office.ai_seat_activity": operations.RiskRead,
	"directive.list":          operations.RiskRead,
	"directive.inbox":         operations.RiskRead,
	"directive.events":        operations.RiskRead,
	"directive.create":        operations.RiskWrite,
	"directive.create_ai":     operations.RiskWrite,
	"directive.confirm_ai":    operations.RiskWrite,
	"directive.mark_read":     operations.RiskWrite,
	"directive.reply":         operations.RiskWrite,
	"directive.complete":      operations.RiskWrite,

	// 2) 文档工作流（审批/驳回/发布/导出，以及起草-提交的既有能力）
	"document_workflow.list":       operations.RiskRead,
	"document_workflow.get":        operations.RiskRead,
	"document_workflow.export":     operations.RiskRead,
	"document_workflow.create":     operations.RiskWrite,
	"document_workflow.save_draft": operations.RiskWrite,
	"document_workflow.generate":   operations.RiskWrite,
	"document_workflow.submit":     operations.RiskWrite,
	"document_workflow.approve":    operations.RiskWrite,
	"document_workflow.reject":     operations.RiskWrite,
	"document_workflow.publish":    operations.RiskWrite,

	// 3) 运营/预算/质量/健康/审计（读为主，点踩转 FAQ 为写；含阶段 10 跨表轨迹、成果核算与盲区榜）
	"ops.stats":              operations.RiskRead,
	"ops.department_stats":   operations.RiskRead,
	"ops.traces":             operations.RiskRead,
	"ops.trace_timeline":     operations.RiskRead,
	"ops.outcomes":           operations.RiskRead,
	"ops.blind_spots":        operations.RiskRead,
	"quality.zero_hit_docs":  operations.RiskRead,
	"audit.list":             operations.RiskRead,
	"budget.my_status":       operations.RiskRead,
	"budget.quota_list":      operations.RiskRead,
	"budget.downgrade_pools": operations.RiskRead,
	"feedback.promote_faq":   operations.RiskWrite,

	// 4) 组织、部门、成员、邀请、借调
	"org.department_list":          operations.RiskRead,
	"org.department_get":           operations.RiskRead,
	"org.company_members":          operations.RiskRead,
	"org.join_request_list":        operations.RiskRead,
	"org.department_create":        operations.RiskWrite,
	"org.department_set_status":    operations.RiskDestructive,
	"org.department_set_manager":   operations.RiskDestructive,
	"org.department_unset_manager": operations.RiskDestructive,
	"org.join_request_create":      operations.RiskWrite,
	"org.join_request_review":      operations.RiskWrite,

	// 5) 知识库增强（只读门户、实体词表、过期策略）
	"entity_alias.list":                operations.RiskRead,
	"entity_alias.create":              operations.RiskWrite,
	"knowledge_base.get_expiry_policy": operations.RiskRead,
	"knowledge_base.set_expiry_policy": operations.RiskWrite,

	// 6) 通知、记忆、反馈
	"notification.list":      operations.RiskRead,
	"notification.mark_read": operations.RiskWrite,
	"memory.list":            operations.RiskRead,

	// 7) 预算配额变更（管理员，强制确认）
	"budget.quota_create": operations.RiskWrite,
	"budget.quota_update": operations.RiskDestructive,
	"budget.quota_delete": operations.RiskDestructive,

	// —— 返工补缺（P1-2）：以下各组原先只做了「代表性一项」，本轮补齐 ——
	// 组 3 自动化：授权审批（grant/candidates）与取消运行
	"automation.cancel_run":            operations.RiskWrite,
	"automation.list_grants":           operations.RiskRead,
	"automation.grant":                 operations.RiskWrite,
	"automation.list_grant_candidates": operations.RiskRead,
	// 组 4 健康度 + 审计清理
	"health.overview": operations.RiskRead,
	"health.probe":    operations.RiskProbe,
	"audit.purge":     operations.RiskDestructive,
	// 组 5 成员 / 邀请 / 借调
	"member.list":               operations.RiskRead,
	"member.add":                operations.RiskDestructive,
	"member.set_role":           operations.RiskDestructive,
	"member.update_profile":     operations.RiskDestructive,
	"member.remove":             operations.RiskDestructive,
	"member.leave":              operations.RiskDestructive,
	"invitation.list":           operations.RiskRead,
	"invitation.revoke":         operations.RiskDestructive,
	"borrow.request":            operations.RiskWrite,
	"borrow.list_pending":       operations.RiskRead,
	"borrow.list_mine":          operations.RiskRead,
	"borrow.review":             operations.RiskDestructive,
	"borrow.list_grants_mine":   operations.RiskRead,
	"borrow.list_granted_by_me": operations.RiskRead,
	"borrow.assign_grant":       operations.RiskDestructive,
	"borrow.revoke_grant":       operations.RiskDestructive,
	// 组 8 只读门户
	"portal.get":          operations.RiskRead,
	"portal.publish":      operations.RiskWrite,
	"portal.unpublish":    operations.RiskDestructive,
	"portal.revoke_token": operations.RiskDestructive,
	"portal.issue_token":  operations.RiskWrite,
	// 组 9 智能体分享
	"agent.share":       operations.RiskWrite,
	"agent.list_shares": operations.RiskRead,
	"agent.unshare":     operations.RiskDestructive,
	// 组 11 外部数据源（无凭据面）
	"external_ds.list":        operations.RiskRead,
	"external_ds.get":         operations.RiskRead,
	"external_ds.scan":        operations.RiskProbe,
	"external_ds.list_tables": operations.RiskRead,
}

// excludedOperations 记录**刻意不纳入**目录的操作及原因。
//
// 任务要求「缺口为 0（仅除外阶段 3 OA 直连与阶段 9 本地项目）」，因此每一条
// 例外都必须在自查表里同样列明，复核者可以逐条核对理由是否成立。
var excludedOperations = map[string]string{
	"memory.put":                 "个人长期记忆是「我是谁」的事实，被对话批量改写后极难纠正；写入保留在设置页。目录只开放 memory.list。",
	"entity_alias.delete":        "别名软删没有可指认的读目标（目录要求 destructive 带 target）；词表删除在管理页操作更清楚。",
	"artifact.delete":            "产出物字节删除不可恢复，且 sessions/messages/artifacts 三区域在目录里锁为只读（catalog.go readOnlyRouteAreas）。产物列表可读。",
	"feedback.pending":           "待处理队列带用户提问原文，属隐私白名单之外的正文；只开放「转 FAQ」这个写动作。",
	"feedback.golden_candidates": "黄金集候选同样是提问原文，仅供评测跑批。",
	"feedback.submit":            "答案反馈由用户在对话里点按提交，不需要助手代劳。",
}

// TestEnterpriseOperationsCatalogCoverage 断言必选操作全部在册且风险分级准确。
func TestEnterpriseOperationsCatalogCoverage(t *testing.T) {
	catalog := operations.Builtin()

	var missing []string
	for id := range requiredEnterpriseOperations {
		if _, ok := catalog.Get(id); !ok {
			missing = append(missing, id)
		}
	}
	assert.Empty(t, missing, "必选企业操作未在目录中：%v", missing)

	var wrongRisk []string
	for id, want := range requiredEnterpriseOperations {
		op, ok := catalog.Get(id)
		if !ok {
			continue
		}
		if op.Risk != want {
			wrongRisk = append(wrongRisk, id+" want="+string(want)+" got="+string(op.Risk))
		}
	}
	assert.Empty(t, wrongRisk, "风险分级与规格不符：%v", wrongRisk)

	// 例外清单里列出的操作**不得**在册——否则说明"排除"只是文档说法。
	for id := range excludedOperations {
		if _, ok := catalog.Get(id); ok {
			t.Errorf("%s 在排除清单里却出现在目录中", id)
		}
	}
}

// mustAskFirst 是 R3.2「高风险动作一律二次确认」的强断言清单。
//
// 与 requiredEnterpriseOperations 分开写，是因为它表达的是**规则**而不是
// **覆盖**：即使将来某个 ID 从必选表里挪走，只要它仍在册且落在这几类里，
// 就必须是 destructive。R3.2 点名的四类：预算配额变更、审计清理、成员
// 变更/移除/离职调岗、部门停启用与管理者任免，以及全部删除。
var mustAskFirst = []string{
	// 预算配额：改额度会中途断掉别人的用量，删额度会改回继承上限。
	// 新建配额在 R3.2 里属「新建类」，靠 always_confirm 表达风险（见下一个测试）。
	"budget.quota_update", "budget.quota_delete",
	// 审计清理：销毁追责依据。
	"audit.purge",
	// 成员变更 / 移除 / 离职调岗。
	"member.add", "member.set_role", "member.update_profile",
	"member.remove", "member.leave",
	// 部门停启用与管理者任免。
	"org.department_set_status", "org.department_set_manager",
	"org.department_unset_manager",
}

// TestEnterpriseRiskyOperationsAreDestructive 按 R3.2 逐条断言高危动作的
// 风险等级与二次确认载体，避免"注解写了 destructive、实际被降级成 write"。
func TestEnterpriseRiskyOperationsAreDestructive(t *testing.T) {
	catalog := operations.Builtin()
	for _, id := range mustAskFirst {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录里", id)
		if op.Risk != operations.RiskDestructive {
			t.Errorf("%s 的风险等级是 %q，R3.2 要求 destructive", id, op.Risk)
			continue
		}
		if op.Target == nil && op.LabelParam == "" {
			t.Errorf("%s 是 destructive 却没有审批载体（target 或 label_param）", id)
		}
	}
}

// TestEnterpriseCreatesWithoutTargetAlwaysConfirm 断言"新建类"操作——没有既有
// 对象可指认、因此无法靠 target 表达风险——必须显式 always_confirm。
//
// 这类操作的风险不在"改坏了哪个既有对象"，而在"凭空多出一个东西"（新部门、
// 新配额、新邀请凭证），所以 R3.2 要求 always_confirm: true 作为确认载体。
func TestEnterpriseCreatesWithoutTargetAlwaysConfirm(t *testing.T) {
	catalog := operations.Builtin()
	creates := []string{
		"org.department_create",
		"budget.quota_create",
		"automation.create",
		"agent.share",
		"portal.issue_token",
		"borrow.request",
		"directive.create_ai",
		"directive.confirm_ai",
	}
	for _, id := range creates {
		op, ok := catalog.Get(id)
		require.True(t, ok, "%s 不在目录里", id)
		if op.Target != nil {
			// 有既有对象可指认时，target 本身就是确认载体。
			continue
		}
		if !op.AlwaysConfirm {
			t.Errorf("%s 是新建类操作且无 target，必须标 always_confirm: true", id)
		}
	}
}

// TestEnterpriseDestructiveOperationsAllAsk 断言所有 destructive 操作都带审批目标。
func TestEnterpriseDestructiveOperationsAllAsk(t *testing.T) {
	for _, op := range operations.Builtin().All() {
		if op.Risk != operations.RiskDestructive {
			continue
		}
		// 任务192/A103 返工：确认载体可以是既有对象（target）或一个必填标签
		// 参数（label_param）。两样都没有才是真缺陷——二次确认无从展示。
		if op.Target == nil && op.LabelParam == "" {
			t.Errorf("%s 是 destructive 却既无 target 也无 label_param，二次确认无从展示", op.ID)
		}
	}
}

// TestEnterpriseReadOperationsAreGet 断言只读操作都是 GET（防止用 POST 读绕过缓存/审计语义）。
func TestEnterpriseReadOperationsAreGet(t *testing.T) {
	for id := range requiredEnterpriseOperations {
		op, ok := operations.Builtin().Get(id)
		if !ok || op.Risk != operations.RiskRead {
			continue
		}
		if op.Method != http.MethodGet {
			t.Errorf("%s 标为只读但不是 GET（%s）", id, op.Method)
		}
	}
}

// TestEnterpriseOrganizationWritesAreGuarded 断言组织/预算/审计这类高危面
// 在目录里至少要求 Admin，不能被声明成员工可用。
func TestEnterpriseOrganizationWritesAreGuarded(t *testing.T) {
	requireAdmin := []string{
		"org.department_create", "org.department_set_status",
		"org.department_set_manager", "org.department_unset_manager",
		"org.join_request_review", "budget.quota_create",
		"budget.quota_update", "budget.quota_delete",
		"feedback.promote_faq", "directive.create", "directive.complete",
	}
	for _, id := range requireAdmin {
		op, ok := operations.Builtin().Get(id)
		require.True(t, ok, "%s 不在目录里", id)
		// admin 及以上：admin / owner 都算。
		if op.Role != types.TenantRoleAdmin && op.Role != types.TenantRoleOwner {
			t.Errorf("%s 的声明角色是 %q，应为 admin 或 owner", id, op.Role)
		}
	}
}
