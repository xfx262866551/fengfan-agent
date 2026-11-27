package postgres

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

// countPlaceholders 数 SQL 文本里的 ? 占位符个数（引号内的 ? 不存在于本 SQL 中）。
func countPlaceholders(sql string) int {
	return strings.Count(sql, "?")
}

// 任务99：需要排除生成问句时，关键词检索必须走两段式 CTE——
// paradedb.score() 与 NOT(...) 反连接不能共存（Unsupported query shape）。
// 这些用例锁死生成 SQL 的结构约定。
func TestBuildKeywordsCTEQueryShape(t *testing.T) {
	params := types.RetrieveParams{
		Query:                         "年假",
		TopK:                          5,
		KnowledgeBaseIDs:              []string{"kb-a", "kb-b"},
		ExcludeGeneratedQuestionKBIDs: []string{"kb-a"},
	}
	exclusion := generatedQuestionExclusionClause(params.ExcludeGeneratedQuestionKBIDs)
	require.NotNil(t, exclusion)
	expr, ok := exclusion.(clause.Expr)
	require.True(t, ok, "exclusion must be a clause.Expr for raw-SQL embedding")

	sql, args := buildKeywordsCTEQuery(params, "paradedb.score", expr)

	// 结构：CTE 内层正向条件算分，外层才出现 NOT 过滤
	assert.True(t, strings.HasPrefix(sql, "WITH scored AS ("), "must start with the CTE")
	assert.Contains(t, sql, "paradedb.score(id) AS score")
	assert.Contains(t, sql, "content ||| ?")
	assert.Contains(t, sql, "ORDER BY score DESC LIMIT ?")
	// NOT 只出现在 CTE 之外（外层过滤），内层保持纯正向条件
	inner := sql[:strings.Index(sql, ") SELECT")]
	outer := sql[strings.Index(sql, ") SELECT"):]
	assert.NotContains(t, inner, "NOT (", "inner CTE must stay free of NOT — it breaks score extraction")
	assert.Contains(t, outer, "NOT (knowledge_base_id IN (")

	// 占位符与参数严格一一对应（raw SQL 最易错处，错位即静默错绑）
	assert.Equal(t, len(args), countPlaceholders(sql),
		"placeholder count must match arg count; sql=%s args=%v", sql, args)

	// 参数顺序：query → kb IDs → is_enabled → innerLimit → 排除 IDs → TopK
	assert.Equal(t, "年假", args[0])
	assert.Equal(t, "kb-a", args[1])
	assert.Equal(t, "kb-b", args[2])
	assert.Equal(t, true, args[3], "is_enabled bind")
	// innerLimit 位于正向条件之后（TopK=5 × 10 = 50）
	assert.Equal(t, 50, args[4])
	// 排除条件 vars 紧随其后
	assert.Equal(t, "kb-a", args[5])
	assert.Equal(t, 5, args[len(args)-1], "outer LIMIT must be TopK")
}

// 无 kb/knowledge/tag 过滤时也要成立（单库检索正是现场触发的形态）。
func TestBuildKeywordsCTEQueryMinimalFilters(t *testing.T) {
	params := types.RetrieveParams{
		Query:                         "自检",
		TopK:                          50,
		ExcludeGeneratedQuestionKBIDs: []string{"kb-x", "kb-y"},
	}
	expr := generatedQuestionExclusionClause(params.ExcludeGeneratedQuestionKBIDs).(clause.Expr)
	sql, args := buildKeywordsCTEQuery(params, "pgsearch.score", expr)

	assert.Equal(t, len(args), countPlaceholders(sql))
	assert.Contains(t, sql, "pgsearch.score(id) AS score")
	assert.NotContains(t, sql, "knowledge_id IN", "no filters requested → no extra clauses")
	// 参数顺序：query → is_enabled → innerLimit → 排除 IDs → TopK（无 IN 过滤）
	assert.Equal(t, "自检", args[0])
	assert.Equal(t, true, args[1], "is_enabled bind")
	assert.Equal(t, 500, args[2], "inner limit = TopK×10")
	assert.Equal(t, "kb-x", args[3])
	assert.Equal(t, "kb-y", args[4])
}

// 内层 LIMIT 必须放大：实测 72% 生成问句的库，×3 时 Top5 与基准只重合 4/5。
// 上限存在，避免超大 TopK 失控；但 TopK 超过上限时「至少 TopK」优先——
// 内层小于 TopK 会让外层永远拿不满，那正是任务 99 要防的静默退化。
func TestBuildKeywordsCTEQueryInnerLimitBounds(t *testing.T) {
	expr := generatedQuestionExclusionClause([]string{"kb-a"}).(clause.Expr)

	// 常规 TopK：×10
	sql, args := buildKeywordsCTEQuery(types.RetrieveParams{Query: "q", TopK: 5}, "paradedb.score", expr)
	innerLimit := args[len(args)-3]
	assert.Equal(t, 50, innerLimit, "inner limit = TopK×10")
	assert.Contains(t, sql, "ORDER BY score DESC LIMIT ?) SELECT")

	// 中等 TopK：×10 触上限，cap 生效（2000 ≥ TopK=300，不影响拿满）
	_, argsMid := buildKeywordsCTEQuery(types.RetrieveParams{Query: "q", TopK: 300}, "paradedb.score", expr)
	assert.Equal(t, keywordsCTEInnerLimitMax, argsMid[len(argsMid)-3],
		"inner limit capped at max while still >= TopK")

	// TopK 本身超过上限：至少 TopK 优先，cap 让位
	_, argsBig := buildKeywordsCTEQuery(types.RetrieveParams{Query: "q", TopK: 5000}, "paradedb.score", expr)
	assert.Equal(t, 5000, argsBig[len(argsBig)-3],
		"inner limit must never fall below TopK — capped value would silently truncate results")
}

// 不需要排除时不得构造 CTE——无排除路径保持原单层查询，零额外代价。
func TestGeneratedQuestionExclusionClauseNilWhenEmpty(t *testing.T) {
	assert.Nil(t, generatedQuestionExclusionClause(nil))
	assert.Nil(t, generatedQuestionExclusionClause([]string{}))
}

func TestCleanKeywordsQueryForBM25(t *testing.T) {
	assert.Equal(t, "可以报销", cleanKeywordsQueryForBM25("请问可以报销吗？"))
	assert.Equal(t, "能报销", cleanKeywordsQueryForBM25("能报销吧？"))
	assert.Equal(t, "出差目的 报销", cleanKeywordsQueryForBM25("出差目的是什么，如何报销？"))
	assert.Equal(t, "年假", cleanKeywordsQueryForBM25("年假？"))
	assert.Equal(t, "上海分公司前台", cleanKeywordsQueryForBM25("上海分公司前台"))
	assert.Equal(t, "总公司", cleanKeywordsQueryForBM25("总公司"))
	assert.Equal(t, "打的报销", cleanKeywordsQueryForBM25("打的报销"))
	assert.Equal(t, "贴吧", cleanKeywordsQueryForBM25("贴吧"))
	assert.Equal(t, "贴吧", cleanKeywordsQueryForBM25("贴吧？"))
	assert.Equal(t, "请问是什么？", cleanKeywordsQueryForBM25("请问是什么？"))
	assert.Equal(t, "的", cleanKeywordsQueryForBM25("的"))
	assert.NotEmpty(t, cleanKeywordsQueryForBM25("请问公司员工的差旅住宿标准是什么？"))
	assert.Contains(t, cleanKeywordsQueryForBM25("请问公司员工的差旅住宿标准是什么？"), "差旅住宿标准")
}
