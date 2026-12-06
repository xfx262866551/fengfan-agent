package operations

import (
	"net/http"
	"sync"

	docs "github.com/Tencent/WeKnora/docs"
)

var (
	builtinOnce    sync.Once
	builtinCatalog *Catalog
	builtinErr     error
)

func extraEnterpriseReadOperations() []Operation {
	return []Operation{
		{
			ID:      "me.todos",
			Summary: "获取我的统一待办事项（批示、待审公文、待确认操作、待授权自动化与未读通知）",
			Description: "Aggregates ALL pending supervisor directives, document workflow reviews, agent HITL prompts, " +
				"automation grant approvals, visual workflow approvals, and unread notifications in ONE call. " +
				"When items is empty, the user has no pending tasks — report that directly without probing individual domains.",
			Risk:   RiskRead,
			Method: http.MethodGet,
			Route:  "/api/v1/me/todos",
			Result: Result{
				Root: "data.items",
				List: true,
				Fields: []Field{
					{From: "id"},
					{From: "kind"},
					{From: "urgency"},
					{From: "title"},
					{From: "summary"},
					{From: "created_at"},
					{From: "deep_link"},
				},
			},
		},
		{
			ID:          "workflow.list",
			Summary:     "列出当前工作区的可视化 Agent 工作流编排列表",
			Description: "Lists visual Agent DAG workflows in the current workspace, optionally filtered to published workflows.",
			Risk:        RiskRead,
			Method:      http.MethodGet,
			Route:       "/api/v1/workflows",
			Params: []Param{
				{
					Name:        "published_only",
					In:          InQuery,
					Type:        TypeBoolean,
					Description: "仅返回已发布的工作流",
				},
			},
			Result: Result{
				Root: "data.items",
				List: true,
				Fields: []Field{
					{From: "id"},
					{From: "name"},
					{From: "description"},
					{From: "trigger_type"},
					{From: "version"},
					{From: "is_published"},
					{From: "updated_at"},
				},
				Meta: []Field{
					{From: "data.total", As: "total"},
				},
			},
		},
	}
}

// Builtin returns the catalog compiled from the Swagger document embedded in
// the binary: every operation annotated with x-agent. It panics on an invalid
// declaration, which tests catch before release.
func Builtin() *Catalog {
	builtinOnce.Do(func() {
		var ops []Operation
		ops, builtinErr = FromSpec([]byte(docs.SwaggerInfo.ReadDoc()))
		if builtinErr == nil {
			seen := make(map[string]bool, len(ops))
			for _, existing := range ops {
				seen[existing.ID] = true
			}
			for _, extra := range extraEnterpriseReadOperations() {
				if !seen[extra.ID] {
					ops = append(ops, extra)
					seen[extra.ID] = true
				}
			}
			builtinCatalog, builtinErr = NewCatalog(ops...)
		}
	})
	if builtinErr != nil {
		panic(builtinErr)
	}
	return builtinCatalog
}
