package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// newEvalFixture 建库 + 分层门 + 溯源判定核（租户 100 内可读）。
func newEvalFixture(t *testing.T) *EvalPipeline {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{},
	))
	require.NoError(t, db.Exec(
		`INSERT INTO enterprise_platform_settings (id, enterprise_agreement_signed) VALUES (1, true)`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO knowledge_bases (id, tenant_id, creator_id, name, hierarchy, data_level)
		 VALUES ('kb-1', 100, 'creator-1', '研发部知识库', 'department', 'normal')`).Error)

	meta := tierMetaLookup{db: db}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return kbTenantID == 100, nil
		},
		Agreement: tierAgreementGate{db: db},
	}
	return &EvalPipeline{TraceChecker: NewCitationTraceChecker(gates, meta)}
}

// A16 正例：黄金集加载 → 跑批 → 报告输出（溯源 100% + 库命中 + 短语命中）
func TestEvalPipelineRun(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.EnterprisePlatformSettings{}, &types.EnterpriseKBColumns{},
		&types.KBAccessRequest{},
	))
	require.NoError(t, db.Exec(
		`INSERT INTO enterprise_platform_settings (id, enterprise_agreement_signed) VALUES (1, true)`).Error)
	require.NoError(t, db.Exec(
		`INSERT INTO knowledge_bases (id, tenant_id, creator_id, name, hierarchy, data_level)
		 VALUES ('kb-1', 100, 'creator-1', '研发部知识库', 'department', 'normal')`).Error)

	meta := tierMetaLookup{db: db}
	gates := access.EnterpriseGates{
		Meta: meta,
		ShareReadable: func(ctx context.Context, kbID string, kbTenantID uint64, required types.OrgMemberRole) (bool, error) {
			return kbTenantID == 100, nil
		},
		Agreement: tierAgreementGate{db: db},
	}
	checker := NewCitationTraceChecker(gates, meta)
	// 同一批引用服务全部用例：内容含「报销」以满足短语判定
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100,
			Content: "报销标准：差旅费按职级报销"},
	}
	pipeline := &EvalPipeline{
		RunQuery: func(ctx context.Context, tenantID uint64, question string) []CitationRef {
			return citations
		},
		TraceChecker: checker,
	}
	cases := []EvalCase{
		{Question: "报销标准", ExpectedKBIDs: []string{"kb-1"}, ExpectedKeyPhrases: []string{"报销"}},
		{Question: "年假天数", ExpectedKBIDs: []string{"kb-1"}},
	}
	report := pipeline.RunEval(context.Background(), 100, cases)
	assert.Equal(t, 2, report.Total)
	assert.Equal(t, 2, report.Passed)
	assert.Equal(t, 0, report.Failed)
}

// A16 负例：短语未命中 → 该用例失败并给出原因
func TestEvalPipelinePhraseMissFails(t *testing.T) {
	pipeline := newEvalFixture(t)
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100,
			Content: "差旅费按职级报销"},
	}
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef { return citations }
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "年假", ExpectedKBIDs: []string{"kb-1"}, ExpectedKeyPhrases: []string{"年假"}},
	})
	assert.Equal(t, 1, report.Failed)
	assert.Contains(t, report.Results[0].Detail, "missing phrases")
}

// A16 负例：期望库未命中 → 失败
func TestEvalPipelineExpectedKBMissFails(t *testing.T) {
	pipeline := newEvalFixture(t)
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100, Content: "x"},
	}
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef { return citations }
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "社保", ExpectedKBIDs: []string{"kb-root"}},
	})
	assert.Equal(t, 1, report.Failed)
	assert.Contains(t, report.Results[0].Detail, "expected KB not hit")
}

// A16 负例：引用不可溯源 → 失败（fail-closed）
func TestEvalPipelineUntraceableFails(t *testing.T) {
	pipeline := newEvalFixture(t)
	// 缺 chunk_id → 结构不完整，不可溯源
	citations := []CitationRef{{KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100}}
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef { return citations }
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{{Question: "q"}})
	assert.Equal(t, 1, report.Failed)
	assert.False(t, report.Results[0].Traceable)
}

// A16 负例：黄金集文件不存在
func TestLoadGoldenSetMissing(t *testing.T) {
	_, err := LoadGoldenSet("/nonexistent/eval.yaml")
	require.Error(t, err)
}

// 黄金集 YAML 写入与加载
func TestGoldenSetYAMLRoundTrip(t *testing.T) {
	yamlContent := "- question: \"报销标准\"\n  expected_kb_ids: [\"kb-1\"]\n  expected_key_phrases: [\"报销\"]\n- question: \"年假天数\"\n  expected_kb_ids: [\"kb-1\"]\n"
	path := filepath.Join(t.TempDir(), "eval.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yamlContent), 0644))
	cases, err := LoadGoldenSet(path)
	require.NoError(t, err)
	require.Len(t, cases, 2)
	assert.Equal(t, "报销标准", cases[0].Question)
}
