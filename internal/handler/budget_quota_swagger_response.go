package handler

// 任务192/A103：预算配额端点的 Swagger 响应包装。
//
// handler 按 `{"success":true,"data":X}` 回包；操作目录需要真实类型做字段
// 投影。类型只用于文档声明，handler 代码不动。

import "github.com/Tencent/WeKnora/internal/application/service"

// BudgetQuotaListEnvelope 是配额列表的 data 形状。
type BudgetQuotaListEnvelope = service.BudgetQuotaListResult

// BudgetQuotaRowEnvelope 是单条配额的 data 形状。
type BudgetQuotaRowEnvelope = service.BudgetQuotaView
