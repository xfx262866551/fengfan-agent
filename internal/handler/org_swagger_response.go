package handler

// 任务192/A103：组织架构端点的 Swagger 响应包装。
//
// handler 的实现按 `{"success":true,"data":{"department":...}}` 等既有形状
// 回包（不是通用 DataResponse）。操作目录的投影以**响应根**为起点，所以这里
// 声明成 `handler.DataResponse{data=X}` —— 即 data 字段就是 X，与实现一致；
// X 内部再包一层真实业务键。这样 root 保持默认的 "data"，投影不会落到
// allOf 嵌套引用上（swag 会把 `data.department` 写成 allOf，解析器读不到
// 其中的 properties）。

import "github.com/Tencent/WeKnora/internal/types"

// DepartmentEnvelope 是创建/修改部门的 data 形状。
type DepartmentEnvelope struct {
	Department *types.Organization `json:"department" extensions:"x-agent"`
}

// DepartmentsEnvelope 是部门列表的 data 形状。
type DepartmentsEnvelope struct {
	Departments []*types.Organization `json:"departments" extensions:"x-agent"`
}

// MembersEnvelope 是公司员工列表的 data 形状。
type MembersEnvelope struct {
	Members []*types.CompanyMemberInfo `json:"members" extensions:"x-agent"`
}

// JoinRequestEnvelope 是单条加入申请的 data 形状。
type JoinRequestEnvelope struct {
	Request *types.DepartmentJoinRequest `json:"request" extensions:"x-agent"`
}

// JoinRequestsEnvelope 是加入申请列表的 data 形状。
type JoinRequestsEnvelope struct {
	Requests []*types.DepartmentJoinRequest `json:"requests" extensions:"x-agent"`
}
