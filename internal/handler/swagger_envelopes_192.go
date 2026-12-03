package handler

// 任务192/A103 返工：若干列表/详情响应的 Swagger 包装。
//
// handler 的既有回包形状不是统一的 DataResponse；操作目录需要真实类型做字段
// 投影。类型只用于文档声明，handler 代码不动。

import (
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/types"
)

// DepartmentStatsResponse 是部门维度用量归因的响应体。
//
// 真实回包：`{"success":true,"report":{...}}` —— report 与 success 同级，
// 不在 data 下，所以必须声明顶层 report 键，否则投影取不到。
type DepartmentStatsResponse struct {
	Success bool                           `json:"success"`
	Report  *service.DepartmentUsageReport `json:"report" extensions:"x-agent"`
}

// MemberListResponse 是成员分页列表的响应体。
type MemberListResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Members  []*types.TenantMemberResponse `json:"members" extensions:"x-agent"`
		Total    int64                         `json:"total" extensions:"x-agent"`
		Page     int                           `json:"page" extensions:"x-agent"`
		PageSize int                           `json:"page_size" extensions:"x-agent"`
	} `json:"data"`
}

// InvitationListResponse 是邀请列表的响应体。
type InvitationListResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Invitations []*types.TenantInvitationResponse `json:"invitations" extensions:"x-agent"`
	} `json:"data"`
}

// BorrowRequestsTopResponse 是借调申请的响应体。
//
// 真实回包是**顶层** `{"requests":[...]}`（无 success/data 层）。
type BorrowRequestsTopResponse struct {
	Requests []*types.KBBorrowRequestView `json:"requests" extensions:"x-agent"`
}

// BorrowRequestTopResponse 对应单条 `{"request":{...}}`（审批返回）。
type BorrowRequestTopResponse struct {
	Request *types.KBBorrowRequestView `json:"request" extensions:"x-agent"`
}

// KBGrantsTopResponse 对应该授权列表的**顶层** `{"grants":[...]}`。
//
// 键名是 grants 而不是 requests：上一轮沿用 requests 导致投影取不到值。
type KBGrantsTopResponse struct {
	Grants []*types.KBGrantView `json:"grants" extensions:"x-agent"`
}

// KBGrantTopResponse 对应单条 `{"grant":{...}}`（分享个人库返回）。
type KBGrantTopResponse struct {
	Grant *types.KBGrantView `json:"grant" extensions:"x-agent"`
}

// AgentSharesEnvelope 是 `data.shares` 的形状（agent.list_shares）。
//
// 真实回包：`{"success":true,"data":{"shares":[...],"total":N}}`。
// share_id 必须在投影里——agent.unshare 靠它指认要解除的那一条。
type AgentSharesEnvelope struct {
	Shares []*types.AgentShareResponse `json:"shares" extensions:"x-agent"`
	Total  int                         `json:"total" extensions:"x-agent"`
}

// ExternalDSScanResponse 对应 `{"success":true,"tables":N,"columns":N}`。
//
// 探测只回计数：表/列明细要走 list_tables / ListColumns，避免把整库结构塞进
// 一次 probe 的上下文。
type ExternalDSScanResponse struct {
	Success bool `json:"success"`
	Tables  int  `json:"tables" extensions:"x-agent"`
	Columns int  `json:"columns" extensions:"x-agent"`
}

// PortalDetailResponse 是只读知识门户的响应体。
type PortalDetailResponse struct {
	Success   bool            `json:"success"`
	Data      *portalResponse `json:"data" extensions:"x-agent"`
	Published bool            `json:"published" extensions:"x-agent"`
}
