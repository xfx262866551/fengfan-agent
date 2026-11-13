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

// A16 正例：黄金集加载 → 跑批 → 报告输出（溯源 100%）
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
	citations := []CitationRef{
		{ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100},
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
