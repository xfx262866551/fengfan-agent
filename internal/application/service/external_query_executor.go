package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// 外部库查询执行器（阶段3 任务39/A26）。
//
// 这里的每一项限制都对应一个真实的失败模式：
//   - 超时：客户 OA 的慢查询会把我们的连接与对方库一起拖住
//   - 行数上限：SELECT * 从一张百万行表拉回来会撑爆内存与上下文
//   - 字节上限：行数不多但每行都很宽（长文本/JSON 列）同样撑爆
//   - 并发上限：不能让一次批量问询把客户生产库打到不可用
//
// 截断是**显式**的：结果带 Truncated 标记，回答必须说明"只看到前 N 行"，
// 不能让模型拿部分数据当成全量下结论。

// 查询执行的默认与上限。
const (
	// DefaultQueryTimeout 单次查询超时。
	DefaultQueryTimeout = 15 * time.Second
	// DefaultMaxRows 单次查询默认返回行数上限。
	DefaultMaxRows = 200
	// MaxRowsCeiling 行数上限的天花板：即使调用方要求更多也不给。
	MaxRowsCeiling = 1000
	// MaxResultBytes 结果序列化后的字节上限（约 256KB）。
	MaxResultBytes = 256 << 10
)

// ErrExternalDBQueryTimeout 查询超时（与连接错误区分，便于前端提示）。
var ErrExternalDBQueryTimeout = errors.New("external datasource: query timed out")

// ExternalQueryResult 是一次外部查询的结果。
type ExternalQueryResult struct {
	// Columns 列名（按结果集顺序）。
	Columns []string
	// Rows 行数据；值可能是 nil / int64 / float64 / string / []byte / time.Time。
	Rows [][]any
	// Truncated 表示结果因行数或字节上限被截断。
	Truncated bool
	// TruncateReason 说明被什么限制截断（rows / bytes）。
	TruncateReason string
	// Duration 实际耗时。
	Duration time.Duration
	// Tables 语句引用的表（由检查器给出，用于审计与来源标注）。
	Tables []string
}

// RowCount 返回实际取到的行数。
func (r *ExternalQueryResult) RowCount() int {
	if r == nil {
		return 0
	}
	return len(r.Rows)
}

// ExternalDBQueryExecutor 执行一条已通过静态检查的 SQL。
type ExternalDBQueryExecutor interface {
	Execute(
		ctx context.Context, db *sql.DB, query string, maxRows int, timeout time.Duration,
	) (*ExternalQueryResult, error)
}

// NewExternalDBQueryExecutor constructs the executor.
func NewExternalDBQueryExecutor() ExternalDBQueryExecutor {
	return &externalDBQueryExecutor{}
}

type externalDBQueryExecutor struct{}

func (e *externalDBQueryExecutor) Execute(
	ctx context.Context, db *sql.DB, query string, maxRows int, timeout time.Duration,
) (*ExternalQueryResult, error) {
	if db == nil {
		return nil, errors.New("external datasource: nil connection")
	}
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("external datasource: empty query")
	}
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	if maxRows > MaxRowsCeiling {
		maxRows = MaxRowsCeiling
	}
	if timeout <= 0 {
		timeout = DefaultQueryTimeout
	}

	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	rows, err := db.QueryContext(qctx, query)
	if err != nil {
		return nil, classifyQueryError(qctx, err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	res := &ExternalQueryResult{Columns: cols}
	byteBudget := MaxResultBytes

	for rows.Next() {
		if len(res.Rows) >= maxRows {
			res.Truncated = true
			res.TruncateReason = "rows"
			break
		}
		// 用 []any + 指针切片扫描：不假设列类型，兼容三种驱动。
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		// 估算这一行占用的字节；超出预算就停止并标记。
		cost := estimateRowBytes(vals)
		if cost > byteBudget {
			res.Truncated = true
			res.TruncateReason = "bytes"
			break
		}
		byteBudget -= cost
		res.Rows = append(res.Rows, vals)
	}
	// rows.Err() 会把超时暴露出来（驱动在 ctx 到期时返回 context 错误）。
	if err := rows.Err(); err != nil {
		return nil, classifyQueryError(qctx, err)
	}
	res.Duration = time.Since(start)
	return res, nil
}

// classifyQueryError 把超时与其它错误分开：超时要给出"查询太慢"的明确提示，
// 而不是笼统的连接失败。
func classifyQueryError(ctx context.Context, err error) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%w: %v", ErrExternalDBQueryTimeout, err)
	}
	return err
}

// estimateRowBytes 粗略估算一行序列化后的字节数。
// 只用于预算控制，不需要精确——宁可高估（提前截断）也不能低估（撑爆内存）。
func estimateRowBytes(vals []any) int {
	total := 0
	for _, v := range vals {
		switch x := v.(type) {
		case nil:
			total += 4 // "null"
		case []byte:
			total += len(x)
		case string:
			total += len(x)
		case time.Time:
			total += 32
		default:
			total += 24 // 数字/布尔等
		}
	}
	total += len(vals) // 分隔符
	return total
}

// FormatForModel 把结果渲染成紧凑的文本表格，交给模型阅读。
//
// 为什么用制表符分隔而不是 JSON：同样的数据 JSON 要多花一倍以上 token，
// 而模型读 TSV 表格的准确率与 JSON 相当。宽表先按列截断，避免单列撑爆上下文。
func (r *ExternalQueryResult) FormatForModel() string {
	if r == nil || len(r.Columns) == 0 {
		return ""
	}
	const maxCellLen = 200
	var sb strings.Builder
	sb.WriteString(strings.Join(r.Columns, "\t"))
	sb.WriteByte('\n')
	for _, row := range r.Rows {
		for i, v := range row {
			if i > 0 {
				sb.WriteByte('\t')
			}
			sb.WriteString(formatCell(v, maxCellLen))
		}
		sb.WriteByte('\n')
	}
	if r.Truncated {
		reason := "行数上限"
		if r.TruncateReason == "bytes" {
			reason = "结果体积上限"
		}
		fmt.Fprintf(&sb, "(结果因%s被截断，仅显示前 %d 行)\n", reason, len(r.Rows))
	}
	return sb.String()
}

// formatCell 把单个值转成可读文本，并做长度截断。
func formatCell(v any, maxLen int) string {
	var s string
	switch x := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		s = string(x)
	case string:
		s = x
	case time.Time:
		s = x.Format(time.RFC3339)
	default:
		s = fmt.Sprint(x)
	}
	// 单元格里的换行/制表符会破坏 TSV 结构，替换掉。
	s = strings.NewReplacer("\t", " ", "\r", " ", "\n", " ").Replace(s)
	if len(s) > maxLen {
		s = s[:maxLen] + "…"
	}
	return s
}
