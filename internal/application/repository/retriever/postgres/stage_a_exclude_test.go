package postgres

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/clause"
)

func TestStageABuildKeywordsCTEQueryIncludesExcludeKnowledgeAndChunkIDs(t *testing.T) {
	params := types.RetrieveParams{
		Query:                         "采购制度",
		TopK:                          5,
		KnowledgeBaseIDs:              []string{"kb-1"},
		ExcludeGeneratedQuestionKBIDs: []string{"kb-1"},
		ExcludeKnowledgeIDs:           []string{"doc-expired-1", "doc-expired-2"},
		ExcludeChunkIDs:               []string{"chunk-expired-9"},
	}

	excl := buildKeywordExclusionClause(params)
	require.NotNil(t, excl)
	expr, ok := excl.(clause.Expr)
	require.True(t, ok)

	sqlStr, args := buildKeywordsCTEQuery(params, "paradedb.score", expr)
	assert.Contains(t, sqlStr, "knowledge_id NOT IN (?, ?)")
	assert.Contains(t, sqlStr, "chunk_id NOT IN (?)")
	assert.Contains(t, sqlStr, "WITH scored AS")
	assert.Contains(t, args, "doc-expired-1")
	assert.Contains(t, args, "doc-expired-2")
	assert.Contains(t, args, "chunk-expired-9")
}

func TestStageABuildKeywordExclusionClauseOnlyExcludeDocsTriggersCTE(t *testing.T) {
	params := types.RetrieveParams{
		Query:               "报销标准",
		TopK:                5,
		ExcludeKnowledgeIDs: []string{"doc-old"},
	}
	excl := buildKeywordExclusionClause(params)
	require.NotNil(t, excl)
	expr, ok := excl.(clause.Expr)
	require.True(t, ok)
	assert.Equal(t, "knowledge_id NOT IN (?)", expr.SQL)
	assert.Equal(t, []interface{}{"doc-old"}, expr.Vars)
}
