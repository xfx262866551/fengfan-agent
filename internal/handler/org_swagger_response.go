package handler

// 任务192/A103（二轮返工 P1-2）：组织架构端点的 Swagger 响应包装。
//
// **改正上一轮的误判**：handler 的真实回包是**顶层业务键**，没有 `data` 层——
//   - `c.JSON(200, gin.H{"departments": ...})`
//   - `c.JSON(200, gin.H{"department": ...})`
//   - `c.JSON(200, gin.H{"members": ...})`
//   - `c.JSON(200, gin.H{"request": ...})` / `{"requests": ...}`
//   - `c.JSON(200, gin.H{"managers": ...})` / `{"entries": ...}`
//
// 上一轮把它们声明成 `handler.DataResponse{data=X}`，于是操作目录按 root="data"
// 取值取到 nil，`op.Project()` 返回空 `{}`，模型什么都看不到。这里改为声明
// **顶层包装类型**（字段名与真实键一致），投影就能直接从响应根读到业务字段。
//
// 既有 REST 回包格式一行未改：这些类型只服务 Swagger 与操作目录。

import "github.com/Tencent/WeKnora/internal/types"

// DepartmentTopResponse 对应 `{"department": {...}}`（创建/改状态/改管理者）。
type DepartmentTopResponse struct {
	Department *types.Organization `json:"department" extensions:"x-agent"`
}

// DepartmentsTopResponse 对应 `{"departments": [...]}`。
type DepartmentsTopResponse struct {
	Departments []*types.DepartmentSummary `json:"departments" extensions:"x-agent"`
}

// DepartmentKBsTopResponse 对应 `{"entries": [...]}`（部门库目录）。
type DepartmentKBsTopResponse struct {
	Entries []*types.DepartmentKBEntry `json:"entries" extensions:"x-agent"`
}

// DepartmentManagersTopResponse 对应 `{"managers": [...]}`。
type DepartmentManagersTopResponse struct {
	Managers []*types.DepartmentManagerInfo `json:"managers" extensions:"x-agent"`
}

// DepartmentManagerTopResponse 对应 `{"manager": {...}}`（指定管理者）。
type DepartmentManagerTopResponse struct {
	Manager *types.DepartmentManagerInfo `json:"manager" extensions:"x-agent"`
}

// CompanyMembersTopResponse 对应 `{"members": [...]}`。
type CompanyMembersTopResponse struct {
	Members []*types.CompanyMemberInfo `json:"members" extensions:"x-agent"`
}

// JoinRequestTopResponse 对应 `{"request": {...}}`。
type JoinRequestTopResponse struct {
	Request *types.DepartmentJoinRequest `json:"request" extensions:"x-agent"`
}

// JoinRequestsTopResponse 对应 `{"requests": [...]}`。
type JoinRequestsTopResponse struct {
	Requests []*types.DepartmentJoinRequest `json:"requests" extensions:"x-agent"`
}

// OKResponse 对应 `{"ok": true}`（无内容可投影的确认动作）。
type OKResponse struct {
	OK bool `json:"ok" extensions:"x-agent"`
}
