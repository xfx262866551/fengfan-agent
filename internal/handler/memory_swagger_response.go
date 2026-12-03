package handler

import "github.com/Tencent/WeKnora/internal/types"

// 任务192/A103：/tenants/{id}/memories 的 Swagger 响应包装。
//
// handler 按 `{"success":true,"memories":[...]}` 的既有形状回包，操作目录需要
// 真实类型才能投影。类型只用于文档声明，handler 代码不动。

// MemoriesEnvelope 是记忆列表的响应体。
type MemoriesEnvelope struct {
	Success  bool                `json:"success"`
	Memories []*types.MemoryItem `json:"memories" extensions:"x-agent"`
}
