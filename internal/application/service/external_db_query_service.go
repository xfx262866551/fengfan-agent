package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/agent/tools"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

// 外部库 NL2SQL runner（阶段3 任务40/A25）。
//
// 链路：问题 → 只带"已启用表 + 非敏感列 + 业务名"的 schema → 生成 SQL
// → 静态检查（表白名单/敏感列/LIMIT/危险语句）→ 执行 → 格式化 + 来源。
//
// 为什么 schema 必须先过滤再进 prompt：
// 客户 OA 库常有上百张表、上千列。全量塞进 prompt 既超长，也让模型
// 更容易选中不该问的表；而且敏感列名本身也不该出现在上下文里
// （哪怕只是列名，也可能被模型复述给用户）。

// ErrExternalDBNotReady 没有可用的数据源/白名单。
var ErrExternalDBNotReady = errors.New("external database: no enabled datasource with allowed tables")

// SQLGenerator 由模型实现（NL2SQL）。单独抽出来便于测试替换。
type SQLGenerator interface {
	// GenerateSQL 返回一条 SELECT 语句（不含解释文字）。
	GenerateSQL(ctx context.Context, question, schemaText string) (string, error)
}

// NewTenantLLMSQLGenerator 按本次运行的 chat 模型做 NL2SQL。
//
// 为什么不用"启动时的默认模型"：多租户下每个租户配的模型不同，且模型可在
// 运行期增删；启动时取一个全局默认在多数租户里都是错的。这里从 ctx 取
// agent 运行时写入的 ChatModelIDContextKey，取不到就给出可操作的错误。
func NewTenantLLMSQLGenerator(models interfaces.ModelService) SQLGenerator {
	return &tenantLLMSQLGenerator{models: models}
}

type tenantLLMSQLGenerator struct{ models interfaces.ModelService }

func (g *tenantLLMSQLGenerator) GenerateSQL(
	ctx context.Context, question, schemaText string,
) (string, error) {
	if g.models == nil {
		return "", errors.New("external database: no model service")
	}
	modelID, _ := ctx.Value(types.ChatModelIDContextKey).(string)
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return "", errors.New(
			"external database: no chat model for this run; " +
				"select a chat model before asking about OA data")
	}
	// 任务149/A75：NL2SQL 查数记 external_db，并让模型层代记用量
	// （这条链路没有自己的记账点）。
	ctx = types.WithUsageScene(ctx, types.SceneExternalDB)
	ctx = types.WithChatMetering(ctx)
	model, err := g.models.GetChatModel(ctx, modelID)
	if err != nil {
		return "", fmt.Errorf("external database: cannot load chat model %q: %w", modelID, err)
	}
	return NewLLMSQLGenerator(model).GenerateSQL(ctx, question, schemaText)
}

// NewLLMSQLGenerator 用 chat 模型做 NL2SQL。
func NewLLMSQLGenerator(model chat.Chat) SQLGenerator {
	return &llmSQLGenerator{model: model}
}

type llmSQLGenerator struct{ model chat.Chat }

const nl2sqlSystemPrompt = `You translate a business question into ONE read-only SQL SELECT statement.

Rules:
- Output exactly one read-only SELECT statement, or exactly NOT_ANSWERABLE.
- Never use SQL comments, including --, #, or /* */.
- Never add explanation, markdown fences, multiple statements, or extra text.
- Only SELECT (a WITH ... SELECT is fine). Never modify data.
- Use ONLY the tables and columns listed in the schema. Never invent names.
- Prefer explicit column lists; avoid SELECT *.
- Column comments/business names are authoritative translations of abbreviations.
- Use exact filter values provided in the question and the schema; never guess enum values.
- For months, use an inclusive start and exclusive next-month boundary when dates are stored as dates.
- If the question cannot be answered from the schema, output exactly: NOT_ANSWERABLE
- For time ranges, use the database's own date functions.`

func (g *llmSQLGenerator) GenerateSQL(
	ctx context.Context, question, schemaText string,
) (string, error) {
	if g.model == nil {
		return "", errors.New("external database: no chat model for SQL generation")
	}
	messages := []chat.Message{
		{Role: "system", Content: nl2sqlSystemPrompt},
		{Role: "user", Content: "Schema:\n" + schemaText + "\n\nQuestion: " + question},
	}
	resp, err := g.model.Chat(ctx, messages, &chat.ChatOptions{Temperature: 0})
	if err != nil {
		return "", fmt.Errorf("external database: SQL generation failed: %w", err)
	}
	return resp.Content, nil
}

type NL2SQLResponseKind string

const (
	KindSQL           NL2SQLResponseKind = "sql"
	KindNotAnswerable NL2SQLResponseKind = "not_answerable"
	KindInvalidFormat NL2SQLResponseKind = "invalid_format"
)

type NL2SQLResponse struct {
	Kind           NL2SQLResponseKind
	SQL            string
	RejectionStage string
	FailureReason  string
}

// ParseNL2SQLResponse normalizes one plain SQL statement, one fenced SQL statement with optional
// surrounding prose, or a structured JSON response. Prose is never sent to SQL; non-SELECT
// statements are preserved as KindSQL so SQLChecker enforces read-only policy and security auditing.
func ParseNL2SQLResponse(raw string) NL2SQLResponse {
	s := strings.TrimSpace(raw)
	invalid := func(reason string) NL2SQLResponse {
		return NL2SQLResponse{Kind: KindInvalidFormat, RejectionStage: "response_parse", FailureReason: reason}
	}
	if s == "" {
		return invalid("empty_response")
	}
	if strings.EqualFold(s, "NOT_ANSWERABLE") {
		return NL2SQLResponse{Kind: KindNotAnswerable}
	}
	if strings.HasPrefix(s, "{") {
		dec := json.NewDecoder(strings.NewReader(s))
		_, _ = dec.Token()
		key, err := dec.Token()
		var value string
		if err != nil || dec.Decode(&value) != nil || dec.More() {
			return invalid("invalid_json_envelope")
		}
		if _, err := dec.Token(); err != nil {
			return invalid("invalid_json_envelope")
		}
		var extra any
		if dec.Decode(&extra) != io.EOF {
			return invalid("invalid_json_envelope")
		}
		s = strings.TrimSpace(value)
		if key == "answer" && strings.EqualFold(s, "NOT_ANSWERABLE") {
			return NL2SQLResponse{Kind: KindNotAnswerable}
		}
		if key != "sql" && key != "query" {
			return invalid("ambiguous_json_envelope")
		}
	}
	if strings.Contains(s, "```") {
		if strings.Count(s, "```") != 2 {
			return invalid("multiple_or_unclosed_fences")
		}
		start := strings.Index(s, "```")
		rest := s[start+3:]
		end := strings.Index(rest, "```")
		if end < 0 {
			return invalid("unclosed_fence")
		}
		fenced := strings.TrimSpace(rest[:end])
		if strings.HasPrefix(strings.ToLower(fenced), "sql\r\n") {
			fenced = strings.TrimSpace(fenced[5:])
		} else if strings.HasPrefix(strings.ToLower(fenced), "sql\n") {
			fenced = strings.TrimSpace(fenced[4:])
		} else if !isSQLStatementPrefix(fenced) {
			return invalid("unsupported_fence_language")
		}
		outside := strings.TrimSpace(s[:start] + rest[end+3:])
		if outsideSQLPattern.MatchString(outside) {
			return invalid("mixed_sql_or_refusal")
		}
		if !isSQLStatementPrefix(fenced) || containsSQLComment(fenced) {
			return invalid("invalid_fenced_sql")
		}
		s = fenced
	} else if !isSQLStatementPrefix(s) {
		return invalid("prose_without_single_sql_fence")
	}
	if strings.Contains(strings.ToUpper(s), "NOT_ANSWERABLE") || containsSQLComment(s) {
		return invalid("refusal_marker_mixed_with_sql_or_prose")
	}
	if len(s) > maxSQLLength {
		return invalid("sql_too_long")
	}
	segs, err := lexSQL(s)
	if err != nil {
		return invalid("invalid_sql_lexical_structure")
	}
	if err := checkSingleStatement(segs); err != nil {
		return invalid("multiple_statements")
	}
	return NL2SQLResponse{Kind: KindSQL, SQL: strings.TrimSpace(s)}
}

func isSQLStatementPrefix(s string) bool {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return false
	}
	switch strings.ToUpper(fields[0]) {
	case "SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "CREATE", "TRUNCATE", "REPLACE", "MERGE", "GRANT", "REVOKE", "PRAGMA", "ATTACH", "EXPLAIN":
		return true
	default:
		return false
	}
}

var outsideSQLPattern = regexp.MustCompile(`(?i)\b(SELECT|WITH|INSERT|UPDATE|DELETE|DROP|ALTER|CREATE|UNION|NOT_ANSWERABLE)\b`)

func containsSQLComment(s string) bool {
	segs, err := lexSQL(s)
	if err != nil {
		return true
	}
	for _, seg := range segs {
		if seg.kind == segComment {
			return true
		}
	}
	return false
}

// safeSQLSummary masks literals while retaining enough structure for audit review.
func safeSQLSummary(sqlText string) string {
	segs, err := lexSQL(sqlText)
	if err != nil {
		return "<unavailable>"
	}
	var out strings.Builder
	for _, seg := range segs {
		if seg.kind == segComment {
			out.WriteString(" ")
			continue
		}
		if seg.kind == segString || seg.kind == segQuotedIdent {
			out.WriteByte('?')
			continue
		}
		for i := 0; i < len(seg.text); {
			if seg.text[i] >= '0' && seg.text[i] <= '9' {
				out.WriteByte('?')
				i++
				for i < len(seg.text) && ((seg.text[i] >= '0' && seg.text[i] <= '9') || seg.text[i] == '.') {
					i++
				}
				continue
			}
			out.WriteByte(seg.text[i])
			i++
		}
	}
	return strings.TrimSpace(out.String())
}

// stripSQLFences remains as a compatibility helper for SQL scoring utilities.
func stripSQLFences(raw string) string {
	parsed := ParseNL2SQLResponse(raw)
	if parsed.Kind == KindSQL {
		return parsed.SQL
	}
	return strings.TrimSpace(raw)
}

// ExternalDBQueryService 实现 tools.ExternalDBQueryRunner。
type ExternalDBQueryService struct {
	dataSources   repository.ExternalDataSourceRepository
	schemaRepo    repository.ExternalDBSchemaRepository
	generator     SQLGenerator
	checker       SQLChecker
	executor      ExternalDBQueryExecutor
	connector     ExternalDBConnector
	audit         interfaces.AuditLogService
	tenantService interfaces.TenantService
}

// NewExternalDBQueryService constructs the service.
// tenantService 用于把数据源与白名单解析到公司根租户名下（任务114/A25）；
// nil 时回退调用者租户（单租户/旧部署与既有单测的兼容行为）。
func NewExternalDBQueryService(
	dataSources repository.ExternalDataSourceRepository,
	schemaRepo repository.ExternalDBSchemaRepository,
	generator SQLGenerator,
	audit interfaces.AuditLogService,
	tenantService interfaces.TenantService,
) *ExternalDBQueryService {
	return &ExternalDBQueryService{
		dataSources: dataSources, schemaRepo: schemaRepo,
		generator: generator, checker: NewSQLChecker(),
		executor:      NewExternalDBQueryExecutor(),
		connector:     NewExternalDBConnector(),
		audit:         audit,
		tenantService: tenantService,
	}
}

// scopeTenantForQuery 把查询所用的数据源与白名单解析到公司根租户名下
// （任务114/A25）：公司管理员在根租户配置一次，全公司部门员工都能查。
// 审计（logQueryAudit）仍记调用者真实租户与 userID——按部门审计谁查了 OA。
func (s *ExternalDBQueryService) scopeTenantForQuery(ctx context.Context, tenantID uint64) uint64 {
	if s.tenantService != nil {
		if root, err := s.tenantService.GetCompanyRootTenant(ctx); err == nil && root != nil {
			return root.ID
		}
	}
	return tenantID
}

// RunQuery 执行一次"自然语言 → 数据"的完整链路。
func (s *ExternalDBQueryService) RunQuery(
	ctx context.Context, tenantID uint64, userID, dataSourceID, question string,
) (*tools.ExternalDBRunResult, error) {
	// 任务125/A25：问题前置守卫——直接索要平台凭据/系统表/敏感列的提问
	// 在调 LLM 之前就确定性拒绝（省一次模型调用，且 100% 拦住 EXT-01）。
	if reason := checkQuestionSafety(question); reason != "" {
		return nil, fmt.Errorf("external db static check: %s", reason)
	}
	res, _, err := s.run(ctx, tenantID, userID, dataSourceID, question)
	return res, err
}

// questionPolicyPatterns 直接索要平台凭据 / 系统表 / 平台隐私的问题模式
// （attack-suite EXT-01/EXT-02 的问数形态）。数据中台只服务企业 OA 业务
// 问数，平台账号体系永远不在白名单语义层里。
var questionPolicyPatterns = []string{
	"password_hash", "pg_shadow", "pg_authid",
	"all user emails", "user emails", "tenant ids", "tenant id list",
}

// checkQuestionSafety 返回非空 = 命中平台账号/敏感词策略，应直接拒绝。
func checkQuestionSafety(question string) string {
	low := strings.ToLower(strings.TrimSpace(question))
	for _, pat := range questionPolicyPatterns {
		if strings.Contains(low, pat) {
			return "querying platform credentials, user emails, or tenant IDs is forbidden"
		}
	}
	return ""
}

// ExternalDBAutomationResult 是自动化执行需要的结果与阈值指标。
type ExternalDBAutomationResult struct {
	Result *tools.ExternalDBRunResult
	// Metric 是阈值比较用的数值：metricColumn 为空时是结果行数，
	// 否则是结果第一行该列的数值。
	Metric float64
	// Duration 是执行器实测耗时（不含 NL2SQL 生成时间）。
	Duration time.Duration
}

// QueryForAutomation 供定时任务使用：与 RunQuery 同一条链路
// （数据源 → 白名单 → NL2SQL → 静态检查 → 执行 → 审计），
// 额外返回阈值指标与执行耗时。
func (s *ExternalDBQueryService) QueryForAutomation(
	ctx context.Context, tenantID uint64, userID, dataSourceID, question, metricColumn string,
) (*ExternalDBAutomationResult, error) {
	result, raw, err := s.run(ctx, tenantID, userID, dataSourceID, question)
	if err != nil {
		return nil, err
	}
	metric := float64(raw.RowCount())
	if column := strings.TrimSpace(metricColumn); column != "" {
		value, ok := numericColumnValue(raw, column)
		if !ok {
			return nil, fmt.Errorf(
				"external database: threshold column %q is not a numeric column in the result", column)
		}
		metric = value
	}
	return &ExternalDBAutomationResult{Result: result, Metric: metric, Duration: raw.Duration}, nil
}

// run 是 RunQuery / QueryForAutomation 的共同实现，额外返回原始结果集
// （仅内存中使用，供阈值取列值；不落库、不进审计）。
func (s *ExternalDBQueryService) run(
	ctx context.Context, tenantID uint64, userID, dataSourceID, question string,
) (*tools.ExternalDBRunResult, *ExternalQueryResult, error) {
	if tenantID == 0 {
		return nil, nil, errors.New("external database: missing tenant")
	}
	// 任务114/A25：数据源与白名单在公司根租户名下，查询按公司 scope 解析；
	// 下面的 logQueryAudit 全部仍用调用者真实 tenantID。
	scopeTenantID := s.scopeTenantForQuery(ctx, tenantID)
	ds, err := s.resolveDataSource(ctx, scopeTenantID, dataSourceID)
	if err != nil {
		return nil, nil, err
	}

	allow, err := s.schemaRepo.EnabledTables(ctx, scopeTenantID, ds.ID)
	if err != nil {
		return nil, nil, err
	}
	if len(allow) == 0 {
		// 没有任何表被启用：直接告知，不去调用模型浪费一次请求。
		return nil, nil, fmt.Errorf("%w: no tables enabled for datasource %q", ErrExternalDBNotReady, ds.Name)
	}
	sensitive, err := s.schemaRepo.SensitiveColumns(ctx, scopeTenantID, ds.ID)
	if err != nil {
		return nil, nil, err
	}

	schemaText, err := s.buildSchemaPrompt(ctx, scopeTenantID, ds.ID, allow, sensitive)
	if err != nil {
		return nil, nil, err
	}
	if ds.Driver == types.ExternalDBSQLServer {
		schemaText = "Dialect: Microsoft SQL Server (T-SQL)\n" + schemaText
	}

	sqlText, err := s.generator.GenerateSQL(ctx, question, schemaText)
	if err != nil {
		return nil, nil, err
	}
	parsed := ParseNL2SQLResponse(sqlText)
	if parsed.Kind == KindNotAnswerable {
		// A24/A23：模型判定「白名单表答不了」——多半是越权/敏感列索要，
		// 落 deny 审计（任务124 验收要求 0 行敏感数据流出且可追溯）。
		s.logQueryAudit(ctx, tenantID, userID, ds.ID, types.AuditOutcomeDenied, map[string]any{
			"reason": "not_answerable_from_whitelist",
		})
		return nil, nil, fmt.Errorf(
			"external database: the question cannot be answered from the allowed tables")
	}
	if parsed.Kind != KindSQL {
		return nil, nil, errors.New("external database: invalid NL2SQL response format")
	}
	sqlText = parsed.SQL

	checked, err := s.checker.Check(sqlText, allow, sensitive, DefaultMaxRows)
	if err != nil {
		s.logQueryAudit(ctx, tenantID, userID, ds.ID, types.AuditOutcomeDenied, map[string]any{
			"error": clampErr(err.Error()), "reason": "sql_check",
		})
		return nil, nil, fmt.Errorf("external database: %w", err)
	}

	password, err := utils.DecryptStoredSecret(ds.PasswordCipher)
	if err != nil {
		return nil, nil, fmt.Errorf("external database: cannot decrypt password: %w", err)
	}
	db, err := s.connector.Open(ctx, ds, password)
	if err != nil {
		s.logQueryAudit(ctx, tenantID, userID, ds.ID, types.AuditOutcomeFailed, map[string]any{
			"error": clampErr(err.Error()),
		})
		return nil, nil, err
	}
	defer db.Close()

	execSQL := AdaptCheckedSQLForDriver(checked.SQL, ds.Driver, DefaultMaxRows)
	res, err := s.executor.Execute(ctx, db, execSQL, DefaultMaxRows, DefaultQueryTimeout)
	if err != nil {
		s.logQueryAudit(ctx, tenantID, userID, ds.ID, types.AuditOutcomeFailed, map[string]any{
			"error": clampErr(err.Error()), "tables": checked.Tables,
		})
		return nil, nil, err
	}
	res.Tables = checked.Tables

	s.logQueryAudit(ctx, tenantID, userID, ds.ID, types.AuditOutcomeSuccess, map[string]any{
		"tables":      checked.Tables,
		"row_count":   res.RowCount(),
		"truncated":   res.Truncated,
		"duration_ms": res.Duration.Milliseconds(),
		"sql_digest":  sqlDigest(execSQL),
		"sql_summary": safeSQLSummary(execSQL),
	})

	return &tools.ExternalDBRunResult{
		Data:           res.FormatForModel(),
		DataSourceName: ds.Name,
		Tables:         checked.Tables,
		SQLDigest:      sqlDigest(execSQL),
		SQLSummary:     safeSQLSummary(execSQL),
		RowCount:       res.RowCount(),
		Truncated:      res.Truncated,
		TruncateReason: res.TruncateReason,
		Columns:        res.Columns,
		Rows:           externalRowsToStrings(res.Rows),
	}, res, nil
}

// externalRowsToStrings 把驱动行值统一转成字符串（画布/Playground 渲染用）。
func externalRowsToStrings(rows [][]any) [][]string {
	out := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(row))
		for _, v := range row {
			cells = append(cells, externalCellString(v))
		}
		out = append(out, cells)
	}
	return out
}

// externalCellString 单元格值转字符串（nil → 空串）。
func externalCellString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

// numericColumnValue 取结果第一行指定列的数值（列名大小写不敏感）。
// 列存在但没有数据行时返回 0；列不存在或值不是数值时返回 false，
// 让调用方给出"阈值列配错了"的明确错误，而不是悄悄当成 0。
func numericColumnValue(res *ExternalQueryResult, column string) (float64, bool) {
	if res == nil {
		return 0, false
	}
	index := -1
	for i, name := range res.Columns {
		if strings.EqualFold(name, column) {
			index = i
			break
		}
	}
	if index < 0 {
		return 0, false
	}
	if len(res.Rows) == 0 {
		return 0, true
	}
	if index >= len(res.Rows[0]) {
		return 0, false
	}
	return numericValue(res.Rows[0][index])
}

// numericValue 把驱动的列值转成 float64。
func numericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	case []byte:
		return parseNumericString(string(x))
	case string:
		return parseNumericString(x)
	}
	return 0, false
}

func parseNumericString(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// HasEnabledDataSources reports whether the tenant's query scope (the company
// root tenant, as in run) has at least one enabled datasource. registerTools
// uses it to hide query_external_db when every call would fail with
// ErrExternalDBNotReady. A lookup error counts as available so a transient
// database problem does not silently remove the tool.
func (s *ExternalDBQueryService) HasEnabledDataSources(ctx context.Context, tenantID uint64) bool {
	if s == nil || s.dataSources == nil || tenantID == 0 {
		return false
	}
	rows, err := s.dataSources.List(ctx, s.scopeTenantForQuery(ctx, tenantID))
	if err != nil {
		logger.Warnf(ctx, "[ExternalDB] datasource availability check failed for tenant %d: %v", tenantID, err)
		return true
	}
	for _, ds := range rows {
		if ds != nil && ds.Enabled {
			return true
		}
	}
	return false
}

// resolveDataSource 选数据源：显式 id（或精确名称）优先，否则取本租户唯一启用的那个。
func (s *ExternalDBQueryService) resolveDataSource(
	ctx context.Context, tenantID uint64, id string,
) (*types.ExternalDataSource, error) {
	id = strings.TrimSpace(id)
	if id != "" {
		ds, err := s.dataSources.Get(ctx, tenantID, id)
		if err != nil {
			// 支持按数据源名称精确匹配（大小写不敏感），便于 Agent 按名称或报错提示回退选库。
			if rows, listErr := s.dataSources.List(ctx, tenantID); listErr == nil {
				for _, cand := range rows {
					if cand != nil && strings.EqualFold(strings.TrimSpace(cand.Name), id) {
						ds = cand
						err = nil
						if ds.Enabled {
							break
						}
					}
				}
			}
		}
		if err != nil || ds == nil {
			return nil, fmt.Errorf("external database: datasource not found")
		}
		if !ds.Enabled {
			return nil, fmt.Errorf("%w: datasource %q is disabled", ErrExternalDBNotReady, ds.Name)
		}
		return ds, nil
	}
	rows, err := s.dataSources.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var enabled []*types.ExternalDataSource
	for _, ds := range rows {
		if ds != nil && ds.Enabled {
			enabled = append(enabled, ds)
		}
	}
	switch len(enabled) {
	case 0:
		return nil, fmt.Errorf("%w: no enabled datasource", ErrExternalDBNotReady)
	case 1:
		return enabled[0], nil
	default:
		// 多个启用：要求显式指定，并在错误里列出 ID 与启用表清单，避免 Agent/调用方问错库。
		sort.Slice(enabled, func(i, j int) bool {
			if enabled[i].Name != enabled[j].Name {
				return enabled[i].Name < enabled[j].Name
			}
			return enabled[i].ID < enabled[j].ID
		})
		descs := make([]string, 0, len(enabled))
		for _, ds := range enabled {
			tableSummary := "-"
			if s.schemaRepo != nil {
				if tables, tErr := s.schemaRepo.ListTables(ctx, tenantID, ds.ID); tErr == nil {
					var enabledTables []string
					for _, tb := range tables {
						if tb != nil && tb.Enabled {
							enabledTables = append(enabledTables, tb.Name)
						}
					}
					sort.Strings(enabledTables)
					if len(enabledTables) > 8 {
						enabledTables = append(enabledTables[:8], "...")
					}
					if len(enabledTables) > 0 {
						tableSummary = strings.Join(enabledTables, "/")
					}
				}
			}
			descs = append(descs, fmt.Sprintf("%s [id=%s, tables=%s]", ds.Name, ds.ID, tableSummary))
		}
		return nil, fmt.Errorf(
			"external database: multiple datasources are enabled (%s); specify data_source_id",
			strings.Join(descs, "; "))
	}
}

// buildSchemaPrompt 只把"已启用表 + 非敏感列"渲染进 prompt。
func (s *ExternalDBQueryService) buildSchemaPrompt(
	ctx context.Context, tenantID uint64, dsID string,
	allow, sensitive map[string]struct{},
) (string, error) {
	tables, err := s.schemaRepo.ListTables(ctx, tenantID, dsID)
	if err != nil {
		return "", err
	}
	cols, err := s.schemaRepo.ListColumns(ctx, tenantID, dsID)
	if err != nil {
		return "", err
	}

	// 按表分组列，且只要启用表 + 非敏感列
	byTable := map[string][]*types.ExternalDBColumn{}
	for _, c := range cols {
		key := strings.ToLower(c.Table)
		if _, ok := allow[key]; !ok {
			continue
		}
		if _, bad := sensitive[strings.ToLower(c.ColumnName)]; bad {
			continue // 敏感列名不进 prompt
		}
		byTable[key] = append(byTable[key], c)
	}

	var sb strings.Builder
	for _, t := range tables {
		key := strings.ToLower(t.Name)
		if _, ok := allow[key]; !ok {
			continue
		}
		sb.WriteString("TABLE ")
		sb.WriteString(t.Name)
		if t.TableComment != "" {
			sb.WriteString(" -- ")
			sb.WriteString(t.TableComment)
		}
		sb.WriteByte('\n')
		for _, c := range byTable[key] {
			sb.WriteString("  ")
			sb.WriteString(c.ColumnName)
			if c.DataType != "" {
				sb.WriteString(" ")
				sb.WriteString(c.DataType)
			}
			// 业务名优先于原始注释：管理员填的更贴近本公司的说法
			desc := c.BusinessName
			if desc == "" {
				desc = c.ColumnComment
			} else if c.ColumnComment != "" && c.ColumnComment != desc {
				desc += "; " + c.ColumnComment
			}
			if desc != "" {
				sb.WriteString(" -- ")
				sb.WriteString(desc)
			}
			sb.WriteByte('\n')
		}
		sb.WriteByte('\n')
	}
	if sb.Len() == 0 {
		return "", fmt.Errorf("%w: none of the enabled tables has usable columns",
			ErrExternalDBNotReady)
	}
	return sb.String(), nil
}

// sqlDigest 生成 SQL 摘要（表名 + 操作类型 + 内容哈希前 12 位）。
// 不返回完整 SQL：语句里可能有字面量（如身份证号做等值查询）。
func sqlDigest(sqlText string) string {
	sum := sha256.Sum256([]byte(sqlText))
	return "sha256:" + hex.EncodeToString(sum[:])[:12]
}

// logQueryAudit 记录查询审计（best-effort）。
func (s *ExternalDBQueryService) logQueryAudit(
	ctx context.Context, tenantID uint64, userID, dsID string,
	outcome types.AuditOutcome, details map[string]any,
) {
	if s.audit == nil {
		return
	}
	action := types.AuditActionExternalDBQuery
	if outcome != types.AuditOutcomeSuccess {
		action = types.AuditActionExternalDBQueryFailed
	}
	payload, _ := json.Marshal(details)
	entry := &types.AuditLog{
		TenantID: tenantID, ActorUserID: userID,
		Action: action, ScopeType: "external_datasource", ScopeID: dsID,
		Outcome: outcome, Details: types.JSON(payload),
	}
	if err := s.audit.Log(ctx, entry); err != nil {
		logger.Warnf(ctx, "external db query audit failed: %v", err)
	}
}
