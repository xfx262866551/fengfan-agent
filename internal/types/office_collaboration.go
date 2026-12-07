package types

import (
	"time"
)

// 任务180/A91：团队实时工作态势与脱敏推进时间轴（design D5）。
//
// **隐私铁律在类型层面就落地**：本文件所有对外 DTO 都是**白名单**结构，
// 物理上不含 `prompt` / `answer` / `content` / `personal_kb_name` 这类字段——
// 不是「记得别填」，而是「根本没有这个字段可填」。任何试图透出原文的改动
// 都必须先改这里的结构体定义，会立刻被 code review 与单测发现。

// OfficePresenceStatus 是 7 种标准工作态（design D5）。
type OfficePresenceStatus string

const (
	// OfficeStatusIdle 空闲待命（TTL 到期或任务结束后自动回落）。
	OfficeStatusIdle OfficePresenceStatus = "idle"
	// OfficeStatusSearchingKB 检索知识库。
	OfficeStatusSearchingKB OfficePresenceStatus = "searching_kb"
	// OfficeStatusDrafting 起草公文/文档。
	OfficeStatusDrafting OfficePresenceStatus = "drafting"
	// OfficeStatusQueryingData 问数分析（OA/ERP 等外部数据源）。
	OfficeStatusQueryingData OfficePresenceStatus = "querying_data"
	// OfficeStatusGeneratingImage 生成图片。
	OfficeStatusGeneratingImage OfficePresenceStatus = "generating_image"
	// OfficeStatusWaitingApproval 等待审批（有人审门禁的流程）。
	OfficeStatusWaitingApproval OfficePresenceStatus = "waiting_approval"
	// OfficeStatusError 出错。
	OfficeStatusError OfficePresenceStatus = "error"
)

// IsValidOfficePresenceStatus 校验状态取值。
func IsValidOfficePresenceStatus(s OfficePresenceStatus) bool {
	switch s {
	case OfficeStatusIdle, OfficeStatusSearchingKB, OfficeStatusDrafting,
		OfficeStatusQueryingData, OfficeStatusGeneratingImage,
		OfficeStatusWaitingApproval, OfficeStatusError:
		return true
	}
	return false
}

// OfficePresenceTopicMaxRunes 是脱敏主题摘要的最大长度（design D5 要求 ≤48 字）。
const OfficePresenceTopicMaxRunes = 48

// OfficeAIOutputSummaryMaxRunes 是 AI 工位最新产出脱敏摘要的最大长度（≤80 rune）。
const OfficeAIOutputSummaryMaxRunes = 80

// OfficeScreenBadgeMaxRunes 是显示器看板短标题的最大长度。
const OfficeScreenBadgeMaxRunes = 12

// PresenceItem 是实时态势列表的一项（**白名单 DTO**）。
//
// 字段清单就是全部能出网的内容。特别注意：
//   - 没有 `prompt` / `answer` / `content`：员工原始提问与 AI 回复正文永不出网；
//   - 没有 `personal_kb_name`：个人库名不出网（只给脱敏后的 topic_label）；
//   - `topic_label` 由服务层截断并做敏感词替换后写入，长度上限 48 rune。
type PresenceItem struct {
	UserID string `json:"user_id" extensions:"x-agent"`
	// UserName 是展示名；服务层在跨部门视角下只用姓名，不带邮箱。
	UserName string `json:"user_name" extensions:"x-agent"`
	// DeptTenantID 是员工所属部门租户 ID；根租户员工为 0。
	DeptTenantID uint64 `json:"dept_tenant_id" extensions:"x-agent"`
	// DeptName 是部门展示名。
	DeptName string `json:"dept_name" extensions:"x-agent"`
	// Status 是 7 种标准态之一。
	Status OfficePresenceStatus `json:"status" extensions:"x-agent"`
	// ScreenBadge 是显示器看板短标题（如「起草公文中」），≤12 字。
	ScreenBadge string `json:"screen_badge" extensions:"x-agent"`
	// TopicLabel 是**脱敏**任务主题摘要，≤48 字。
	TopicLabel string `json:"topic_label" extensions:"x-agent"`
	// PendingDirectiveCount 是待确认批示数量。
	PendingDirectiveCount int `json:"pending_directive_count" extensions:"x-agent"`
	// AvatarVariant 是 3D 形象变体键（前端按 user_id 稳定映射，这里只透传偏好）。
	AvatarVariant string `json:"avatar_variant,omitempty"`
	// 任务184/A95：岗位、稳定工位、人机类型与真实在线态（白名单元数据）。
	JobTitle    string            `json:"job_title" extensions:"x-agent"`
	JobCategory JobCategory       `json:"job_category" extensions:"x-agent"`
	SeatIndex   int               `json:"seat_index" extensions:"x-agent"`
	SeatKind    OfficeSeatKind    `json:"seat_kind" extensions:"x-agent"`
	AIEntityID  string            `json:"ai_entity_id,omitempty"`
	OnlineState OfficeOnlineState `json:"online_state" extensions:"x-agent"`
	// Since 是本状态开始时间（RFC3339）。
	Since string `json:"since" extensions:"x-agent"`
	// UpdatedAt 是最后刷新时间（RFC3339）。
	UpdatedAt string `json:"updated_at" extensions:"x-agent"`
	// 任务224/P1-12：专注勿扰开关、AI 工位真实进度百分比（0..100）与严格脱敏的最新阶段摘要（≤80 rune）。
	FocusMode           bool   `json:"focus_mode,omitempty"`
	ProgressPct         int    `json:"progress_pct,omitempty"`
	LatestOutputSummary string `json:"latest_output_summary,omitempty"`
}

// OfficeFocusUpdateRequest 是 PUT /api/v1/office/focus（及 /tenants/:id/office/focus）请求体。
type OfficeFocusUpdateRequest struct {
	FocusMode *bool `json:"focus_mode"`
}

// OfficePresenceSnapshot 是 /presence 的响应体（白名单）。
type OfficePresenceSnapshot struct {
	// CompanyTenantID 是公司根租户 ID。
	CompanyTenantID uint64 `json:"company_tenant_id" extensions:"x-agent"`
	// ScopeTenantID 是本次裁剪生效的租户（部门视图时为该部门 ID，公司视图为根租户）。
	ScopeTenantID uint64 `json:"scope_tenant_id" extensions:"x-agent"`
	// Scope 说明本次视图范围：company / department / self。
	Scope string `json:"scope" extensions:"x-agent"`
	// GeneratedAt 是快照生成时间（RFC3339）。
	GeneratedAt string `json:"generated_at" extensions:"x-agent"`
	// EventSeq 是单调递增态势事件序号，解决同一秒内多次敲门/应答/专注变更丢通知问题（任务224/P1-12）。
	EventSeq uint64 `json:"event_seq" extensions:"x-agent"`
	// TotalMembers / WorkingMembers 是左上角 HUD 计数。
	TotalMembers   int `json:"total_members" extensions:"x-agent"`
	WorkingMembers int `json:"working_members" extensions:"x-agent"`
	// Items 是裁剪后的员工态势列表。
	Items []*PresenceItem `json:"items" extensions:"x-agent"`
	// 任务184/A95：组织版本、公司品牌与活跃分区（含 0 人空部门）。
	OrgVersion   uint64              `json:"org_version" extensions:"x-agent"`
	CompanyBrand *OfficeCompanyBrand `json:"company_brand"`
	Zones        []*OfficeZoneRef    `json:"zones" extensions:"x-agent"`
	// Departments 是公司视图下可下钻的部门列表（部门管理员/员工视图为空）。
	Departments []*OfficeDepartmentRef `json:"departments,omitempty" extensions:"x-agent"`
}

// OfficeDepartmentRef 是部门下钻选项（白名单：ID + 名称 + 计数）。
type OfficeDepartmentRef struct {
	TenantID     uint64 `json:"tenant_id" extensions:"x-agent"`
	Name         string `json:"name" extensions:"x-agent"`
	TotalMembers int    `json:"total_members" extensions:"x-agent"`
	WorkingCount int    `json:"working_count" extensions:"x-agent"`
}

// TimelineEvent 是推进时间轴的一条事件（**白名单 DTO**）。
//
// 同样物理上不含原文：只有「做了什么类型的动作」与脱敏主题。
type TimelineEvent struct {
	ID string `json:"id" extensions:"x-agent"`
	// Kind 是动作类型：search / draft / query / image / approval / directive。
	Kind string `json:"kind" extensions:"x-agent"`
	// Label 是脱敏后的动作描述（如「检索知识库」）。
	Label string `json:"label" extensions:"x-agent"`
	// TopicLabel 是脱敏主题摘要，≤48 字。
	TopicLabel string `json:"topic_label" extensions:"x-agent"`
	// Outcome 是结果：success / failed / pending（白名单枚举）。
	Outcome string `json:"outcome" extensions:"x-agent"`
	// At 是发生时间（RFC3339）。
	At string `json:"at" extensions:"x-agent"`
}

// OfficeTimelineCounters 是今日/近 7 日的产出计数（白名单）。
type OfficeTimelineCounters struct {
	TodayEvents    int `json:"today_events" extensions:"x-agent"`
	WeekEvents     int `json:"week_events" extensions:"x-agent"`
	TodaySearches  int `json:"today_searches" extensions:"x-agent"`
	TodayDrafts    int `json:"today_drafts" extensions:"x-agent"`
	TodayQueries   int `json:"today_queries" extensions:"x-agent"`
	TodayImages    int `json:"today_images" extensions:"x-agent"`
	TodayApprovals int `json:"today_approvals" extensions:"x-agent"`
	WeekSearches   int `json:"week_searches" extensions:"x-agent"`
	WeekDrafts     int `json:"week_drafts" extensions:"x-agent"`
	WeekQueries    int `json:"week_queries" extensions:"x-agent"`
	WeekImages     int `json:"week_images" extensions:"x-agent"`
	WeekApprovals  int `json:"week_approvals" extensions:"x-agent"`
}

// OfficeMemberTimeline 是 /timeline 的响应体（白名单）。
//
// 任务192/A103：顶层字段用 member_* 前缀。操作目录对**结果对象**要求键唯一，
// 而 Current 嵌入的 PresenceItem 已经投影了 user_id / dept_name；不改名会让
// 同一个结果里出现两个同名键。
type OfficeMemberTimeline struct {
	UserID       string `json:"user_id" extensions:"x-agent=member_user_id"`
	UserName     string `json:"user_name" extensions:"x-agent=member_name"`
	DeptTenantID uint64 `json:"dept_tenant_id" extensions:"x-agent=member_dept_tenant_id"`
	DeptName     string `json:"dept_name" extensions:"x-agent=member_dept_name"`
	// Current 是当前实时状态（与 /presence 同一结构，不含原文）。
	Current  *PresenceItem          `json:"current,omitempty" extensions:"x-agent"`
	Counters OfficeTimelineCounters `json:"counters" extensions:"x-agent"`
	// Events 是按时间倒序的脱敏时间轴（默认近 7 日）。
	Events      []*TimelineEvent `json:"events" extensions:"x-agent"`
	GeneratedAt string           `json:"generated_at" extensions:"x-agent"`
}

// OfficeSSEMessage 是 SSE 推送的帧载荷（白名单）。
//
// 任务184/A95：presence/org_changed 帧携带**当前作用域的完整快照**，
// 前端原子替换 items，避免离职/停用成员残留；仍然绝不推原文。
type OfficeSSEMessage struct {
	Type           string              `json:"type"`
	EventKind      string              `json:"event_kind"`
	Items          []*PresenceItem     `json:"items"`
	OrgVersion     uint64              `json:"org_version"`
	CompanyBrand   *OfficeCompanyBrand `json:"company_brand"`
	Zones          []*OfficeZoneRef    `json:"zones"`
	TotalMembers   int                 `json:"total_members"`
	WorkingMembers int                 `json:"working_members"`
	Scope          string              `json:"scope"`
	ScopeTenantID  uint64              `json:"scope_tenant_id"`
	GeneratedAt    string              `json:"generated_at"`
	EventSeq       uint64              `json:"event_seq"`
}

// OfficePresenceEventKind 是聚合器收到的事件种类（内部用，不出网）。
type OfficePresenceEventKind string

const (
	PresenceEventSearchStart   OfficePresenceEventKind = "search_start"
	PresenceEventSearchEnd     OfficePresenceEventKind = "search_end"
	PresenceEventDraftStart    OfficePresenceEventKind = "draft_start"
	PresenceEventDraftEnd      OfficePresenceEventKind = "draft_end"
	PresenceEventQueryStart    OfficePresenceEventKind = "query_start"
	PresenceEventQueryEnd      OfficePresenceEventKind = "query_end"
	PresenceEventImageStart    OfficePresenceEventKind = "image_start"
	PresenceEventImageEnd      OfficePresenceEventKind = "image_end"
	PresenceEventApprovalStart OfficePresenceEventKind = "approval_start"
	PresenceEventApprovalEnd   OfficePresenceEventKind = "approval_end"
	PresenceEventError         OfficePresenceEventKind = "error"
)

// OfficePresenceReport 是业务侧上报给聚合器的一次活动（内部结构）。
//
// 业务代码只上报「谁 + 什么类型 + 脱敏主题」，**不上报原文**：
// 类型定义里没有 content 字段，从源头堵住泄露。
type OfficePresenceReport struct {
	UserID string
	// TenantID 是员工当前执行上下文租户（部门租户或根租户）。
	TenantID uint64
	Kind     OfficePresenceEventKind
	// Topic 是**原始**主题（如公文标题/检索词）。聚合器负责脱敏后入库，
	// 原文不保留、不落盘、不出网。
	Topic string
	// Outcome 仅在结束类事件里使用（success/failed）。
	Outcome string
	// At 是发生时间；零值取当前时间。
	At time.Time
}

// OfficeStatusFromKind 把事件种类映射成标准态（结束类事件回落 idle）。
func OfficeStatusFromKind(kind OfficePresenceEventKind) OfficePresenceStatus {
	switch kind {
	case PresenceEventSearchStart:
		return OfficeStatusSearchingKB
	case PresenceEventDraftStart:
		return OfficeStatusDrafting
	case PresenceEventQueryStart:
		return OfficeStatusQueryingData
	case PresenceEventImageStart:
		return OfficeStatusGeneratingImage
	case PresenceEventApprovalStart:
		return OfficeStatusWaitingApproval
	case PresenceEventError:
		return OfficeStatusError
	default:
		// 所有 *_end 事件都回到 idle（设计上不做「上一个状态栈」，
		// 因为并发任务下栈语义会误导看板）。
		return OfficeStatusIdle
	}
}

// OfficeBadgeFor 是显示器看板短标题（中文，≤12 字）。
func OfficeBadgeFor(status OfficePresenceStatus) string {
	switch status {
	case OfficeStatusSearchingKB:
		return "检索知识库"
	case OfficeStatusDrafting:
		return "起草公文中"
	case OfficeStatusQueryingData:
		return "问数分析中"
	case OfficeStatusGeneratingImage:
		return "出图生成中"
	case OfficeStatusWaitingApproval:
		return "待验收"
	case OfficeStatusError:
		return "遇到问题"
	default:
		return "空闲待命"
	}
}

// TimelineKindFor 把事件种类映射成时间轴动作类型。
func TimelineKindFor(kind OfficePresenceEventKind) string {
	switch kind {
	case PresenceEventSearchStart, PresenceEventSearchEnd:
		return "search"
	case PresenceEventDraftStart, PresenceEventDraftEnd:
		return "draft"
	case PresenceEventQueryStart, PresenceEventQueryEnd:
		return "query"
	case PresenceEventImageStart, PresenceEventImageEnd:
		return "image"
	case PresenceEventApprovalStart, PresenceEventApprovalEnd:
		return "approval"
	default:
		return "other"
	}
}

// TimelineLabelFor 是时间轴动作的脱敏描述。
func TimelineLabelFor(kind string) string {
	switch kind {
	case "search":
		return "检索知识库"
	case "draft":
		return "起草文档"
	case "query":
		return "问数分析"
	case "image":
		return "生成图片"
	case "approval":
		return "提交审批"
	default:
		return "其他活动"
	}
}
