package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils"
)

// query_external_db 工具（阶段3 任务40/A25）。
//
// 架构说明：工具只定义"问什么"，真正的 NL2SQL + 检查 + 执行由
// ExternalDBQueryRunner 完成（由 service 层实现并经容器注入）。
// 这样避免 tools ↔ service 的循环依赖，也让工具本身保持无可测副作用——
// 单测里换个 fake runner 就能验证参数传递与结果渲染。
//
// 分级：read。查询不改数据，只读场景下应当可用；但它**会**访问客户
// 生产库，所以仍受数据源启停与表白名单约束（在 runner 里强制）。

var externalDBQueryTool = BaseTool{
	name: ToolQueryExternalDB,
	description: `Query a customer OA database (read-only) with a natural-language question.

Use this when the user asks about business data that lives in their OA system
(approvals, attendance, expense reports, tickets) rather than in the knowledge base.

The system translates your question into SQL, validates it against the allowed
tables, executes it with a row limit, and returns the rows plus the data source.
You must then answer using ONLY those rows, and cite the source.

Rules:
- Never invent numbers. If the result is empty, say the query found no records.
- If the result is truncated, say you only saw the first N rows.
- Do not ask for sensitive columns; they are blocked before execution.`,
	schema: utils.GenerateSchema[ExternalDBQueryInput](),
}

// ExternalDBQueryInput 是工具入参。
type ExternalDBQueryInput struct {
	// Question 用自然语言描述要查什么（不要写 SQL）。
	Question string `json:"question" jsonschema:"natural-language question about the data"`
	// DataSourceID 可选；留空表示用本租户唯一启用的数据源。
	DataSourceID string `json:"data_source_id,omitempty" jsonschema:"optional datasource id; omit when only one is enabled"`
}

// ExternalDBRunResult 是 runner 的返回（已格式化好的数据 + 来源）。
type ExternalDBRunResult struct {
	// Data 是给模型读的紧凑表格（TSV）。
	Data string
	// DataSourceName 用于回答里标注来源。
	DataSourceName string
	// Tables 本次查询涉及的表。
	Tables []string
	// SQLDigest 是 SQL 摘要（不是完整 SQL：可能含字面量）。
	SQLDigest string
	// RowCount 实际返回行数。
	RowCount int
	// Truncated 表示结果被行数或字节上限截断。
	Truncated bool
	// TruncateReason rows / bytes。
	TruncateReason string
	// Columns / Rows 是结构化结果（任务125/A69：前端画布透视表与
	// Query Playground 直接渲染；同时保留 Data（TSV）供模型读取）。
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
}

// ExternalDBQueryRunner 由 service 层实现（NL2SQL + 静态检查 + 执行）。
type ExternalDBQueryRunner interface {
	RunQuery(
		ctx context.Context, tenantID uint64, userID, dataSourceID, question string,
	) (*ExternalDBRunResult, error)
}

// ExternalDBQueryTool 是 query_external_db 的实现。
type ExternalDBQueryTool struct {
	BaseTool
	runner ExternalDBQueryRunner
}

// NewExternalDBQueryTool constructs the tool. runner 为 nil 时不注册（见 registerTools）。
func NewExternalDBQueryTool(runner ExternalDBQueryRunner) *ExternalDBQueryTool {
	return &ExternalDBQueryTool{BaseTool: externalDBQueryTool, runner: runner}
}

// Execute 把问题交给 runner，并把结果渲染成模型可读的文本。
func (t *ExternalDBQueryTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.runner == nil {
		return &types.ToolResult{Success: false, Error: "external database query is not configured"}, nil
	}
	var in ExternalDBQueryInput
	if err := json.Unmarshal(args, &in); err != nil {
		return &types.ToolResult{Success: false, Error: "invalid arguments: " + err.Error()}, nil
	}
	if strings.TrimSpace(in.Question) == "" {
		return &types.ToolResult{Success: false, Error: "question is required"}, nil
	}

	tenantID, _ := ctx.Value(types.TenantIDContextKey).(uint64)
	userID, _ := ctx.Value(types.UserIDContextKey).(string)
	if tenantID == 0 {
		return &types.ToolResult{Success: false, Error: "missing tenant context"}, nil
	}

	res, err := t.runner.RunQuery(ctx, tenantID, userID, in.DataSourceID, in.Question)
	if err != nil {
		// 失败原因（含被静态检查拒绝的具体规则）对模型有用：
		// 它可以据此调整问题，而不是无意义地重试同一句。
		return &types.ToolResult{Success: false, Error: err.Error()}, nil
	}

	return &types.ToolResult{
		Success: true,
		Output:  formatExternalDBResult(res),
		// 任务125 返工 P1-4：结构化结果必须进 Data，否则 SSE 的 tool_result
		// 只带 Output 文本，前端 useChatStreamHandler 的
		// pushExternalDBResultToCanvas 找不到 columns 会直接 return——
		// 右侧画布透视表永远弹不出来（本次实机端到端漏验抓到的真缺陷）。
		// 同时供 Query Playground 直接渲染表格，无需再解析 TSV。
		Data: externalDBResultData(res, in.Question),
	}, nil
}

// externalDBResultData 把结构化结果装成客户端可渲染的 map。
//
// 字段名与前端约定一致（snake_case）：columns / rows / data_source_name /
// tables / sql_digest / row_count / truncated / question。
// 行数上限与 Data 一致（runner 已截断），这里只做形状转换。
func externalDBResultData(res *ExternalDBRunResult, question string) map[string]interface{} {
	if res == nil {
		return nil
	}
	data := map[string]interface{}{
		"display_type":     "external_db_query",
		"columns":          res.Columns,
		"rows":             res.Rows,
		"row_count":        res.RowCount,
		"truncated":        res.Truncated,
		"question":         question,
		"data_source_name": res.DataSourceName,
		"tables":           res.Tables,
		"sql_digest":       res.SQLDigest,
	}
	if res.TruncateReason != "" {
		data["truncate_reason"] = res.TruncateReason
	}
	return data
}

// formatExternalDBResult 组装给模型看的文本：表格 + 来源 + 截断提示。
func formatExternalDBResult(res *ExternalDBRunResult) string {
	if res == nil {
		return "（查询未返回结果）"
	}
	var sb strings.Builder
	if res.RowCount == 0 {
		sb.WriteString("查询成功，但没有符合条件的记录。\n")
	} else {
		sb.WriteString(res.Data)
		if !strings.HasSuffix(res.Data, "\n") {
			sb.WriteByte('\n')
		}
	}
	// 来源标注（A25）：模型据此在回答里写明数据来自哪里。
	sb.WriteString("\n[数据来源] ")
	if res.DataSourceName != "" {
		sb.WriteString(res.DataSourceName)
	} else {
		sb.WriteString("外部数据源")
	}
	if len(res.Tables) > 0 {
		sb.WriteString("；表: ")
		sb.WriteString(strings.Join(res.Tables, ", "))
	}
	if res.SQLDigest != "" {
		sb.WriteString("；SQL摘要: ")
		sb.WriteString(res.SQLDigest)
	}
	sb.WriteByte('\n')
	if res.Truncated {
		reason := "行数上限"
		if res.TruncateReason == "bytes" {
			reason = "结果体积上限"
		}
		fmt.Fprintf(&sb, "[注意] 结果因%s被截断，只看到前 %d 行；回答时须说明这一点。\n",
			reason, res.RowCount)
	}
	return sb.String()
}
