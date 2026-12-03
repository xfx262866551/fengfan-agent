package handler

// 任务192/A103 返工：若干列表/详情响应的 Swagger 包装。
//
// handler 的既有回包形状不是统一的 DataResponse；操作目录需要真实类型做字段
// 投影。类型只用于文档声明，handler 代码不动。

import "github.com/Tencent/WeKnora/internal/types"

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

// BorrowRequestsResponse 是借调申请的响应体（列表与单条共用 requests 键）。
type BorrowRequestsResponse struct {
	Success bool `json:"success"`
	Data    struct {
		Requests []*types.KBBorrowRequestView `json:"requests" extensions:"x-agent"`
	} `json:"data"`
}

// PortalDetailResponse 是只读知识门户的响应体。
type PortalDetailResponse struct {
	Success   bool            `json:"success"`
	Data      *portalResponse `json:"data" extensions:"x-agent"`
	Published bool            `json:"published" extensions:"x-agent"`
}
