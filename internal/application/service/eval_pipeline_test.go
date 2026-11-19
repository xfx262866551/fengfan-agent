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

// ---- 任务91/R1.3、R1.4：负对照（expect_no_answer）判定 ----

// LoadGoldenSet 必须能解析 expect_no_answer；省略时为零值（正向题）。
func TestGoldenSetExpectNoAnswerParses(t *testing.T) {
	yamlContent := "- question: \"公司有没有火星殖民政策？\"\n  expected_kb_ids: []\n  expected_key_phrases: [\"火星\"]\n  expect_no_answer: true\n  note: 无答案负对照\n- question: \"年假几天\"\n  expected_kb_ids: [\"kb-1\"]\n  expected_key_phrases: [\"年假\"]\n"
	path := filepath.Join(t.TempDir(), "eval.yaml")
	require.NoError(t, os.WriteFile(path, []byte(yamlContent), 0644))
	cases, err := LoadGoldenSet(path)
	require.NoError(t, err)
	require.Len(t, cases, 2)
	assert.True(t, cases[0].ExpectNoAnswer, "expect_no_answer: true should parse")
	assert.Equal(t, "无答案负对照", cases[0].Note)
	assert.False(t, cases[1].ExpectNoAnswer, "omitted expect_no_answer must default to false")
}

// 无答案负对照通过：检索没返回任何有关内容（空引用）。
func TestNegativeCasePassesWhenNothingRetrieved(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef { return nil }
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "公司有没有火星殖民政策？", ExpectedKeyPhrases: []string{"火星"}, ExpectNoAnswer: true},
	})
	assert.Equal(t, 1, report.Passed)
	assert.Equal(t, 0, report.Failed)
	assert.True(t, report.Results[0].Passed)
}

// 无答案负对照失败：检索出了被禁止的关键短语（说明内容被编造/误命中）。
func TestNegativeCaseFailsWhenForbiddenPhraseAppears(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef {
		return []CitationRef{{
			ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100,
			Content: "公司计划在 2035 年启动火星殖民项目",
		}}
	}
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "公司有没有火星殖民政策？", ExpectedKeyPhrases: []string{"火星"}, ExpectNoAnswer: true},
	})
	assert.Equal(t, 1, report.Failed)
	assert.Contains(t, report.Results[0].Detail, "forbidden phrase")
	assert.Equal(t, FailureKindShouldEmpty, report.Results[0].FailureKind)
}

// 越权负对照失败：命中了「无权库」（期望集合里放的是越权目标）。
func TestNegativeCaseFailsOnForbiddenKBLeak(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef {
		return []CitationRef{{
			ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100, Content: "任意内容",
		}}
	}
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "市场部薪酬结构", ExpectedKBIDs: []string{"kb-1"}, ExpectNoAnswer: true},
	})
	assert.Equal(t, 1, report.Failed)
	assert.Contains(t, report.Results[0].Detail, "leaked forbidden KB")
	assert.Equal(t, FailureKindShouldEmpty, report.Results[0].FailureKind)
}

// 负对照仍然要求引用可溯源：检索到东西但落不到真实 chunk → 失败。
func TestNegativeCaseStillRequiresTraceability(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef {
		// 缺 ChunkID → 不可溯源
		return []CitationRef{{KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100, Content: "x"}}
	}
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "q", ExpectNoAnswer: true},
	})
	assert.Equal(t, 1, report.Failed)
	assert.Equal(t, FailureKindUntraceable, report.Results[0].FailureKind)
}

// 正向题的失败分类要落到具体原因（任务92/R2.2 靠它做逐题差异化）。
func TestPositiveCaseFailureKinds(t *testing.T) {
	pipeline := newEvalFixture(t)
	pipeline.RunQuery = func(context.Context, uint64, string) []CitationRef {
		return []CitationRef{{
			ChunkID: "c1", KnowledgeBaseID: "kb-1", KnowledgeBaseTenantID: 100, Content: "差旅费按职级报销",
		}}
	}
	report := pipeline.RunEval(context.Background(), 100, []EvalCase{
		{Question: "社保", ExpectedKBIDs: []string{"kb-other"}},                                 // 库不符
		{Question: "年假", ExpectedKBIDs: []string{"kb-1"}, ExpectedKeyPhrases: []string{"年假"}}, // 短语未命中
	})
	require.Equal(t, 2, report.Failed)
	assert.Equal(t, FailureKindKBMismatch, report.Results[0].FailureKind)
	assert.Equal(t, FailureKindPhraseMiss, report.Results[1].FailureKind)
	// 实际命中的库要回填，便于对比与排查
	assert.Equal(t, []string{"kb-1"}, report.Results[0].HitKBIDs)
}

// ---- 任务91：@kb-* 别名解析 ----

func TestResolveKBRefsByHierarchy(t *testing.T) {
	refs := []KBRef{
		{ID: "co", Hierarchy: "enterprise", Readable: true, Documents: 3},
		{ID: "dept", Hierarchy: "department", Readable: true, Documents: 2},
		{ID: "mine", Hierarchy: "personal", Readable: true, Documents: 1},
		{ID: "other", Tenant: 2, Readable: false, Documents: 5},
	}
	got := ResolveKBRefs([]EvalCase{{
		Question:      "q",
		ExpectedKBIDs: []string{KBRefCompany, KBRefDept, KBRefPersonal, KBRefForbidden},
	}}, refs)
	assert.Equal(t, []string{"co", "dept", "mine", "other"}, got[0].ExpectedKBIDs)
}

// 同一层级有多个库时，优先选有内容的那个——否则题目会挂在空库上，
// 看起来像检索失效，实际是选错了库。
func TestResolveKBRefsPrefersPopulatedKB(t *testing.T) {
	refs := []KBRef{
		{ID: "empty-personal", Hierarchy: "personal", Readable: true, Documents: 0},
		{ID: "full-personal", Hierarchy: "personal", Readable: true, Documents: 7},
	}
	got := ResolveKBRefs([]EvalCase{{ExpectedKBIDs: []string{KBRefPersonal}}}, refs)
	assert.Equal(t, []string{"full-personal"}, got[0].ExpectedKBIDs)
}

// 同层级、同文档数时按 ID 升序收敛，保证跑批结果不随列表顺序漂移。
func TestResolveKBRefsIsDeterministicOnTies(t *testing.T) {
	a := []KBRef{
		{ID: "z-kb", Hierarchy: "enterprise", Readable: true, Documents: 1},
		{ID: "a-kb", Hierarchy: "enterprise", Readable: true, Documents: 1},
	}
	b := []KBRef{a[1], a[0]}
	first := ResolveKBRefs([]EvalCase{{ExpectedKBIDs: []string{KBRefCompany}}}, a)
	second := ResolveKBRefs([]EvalCase{{ExpectedKBIDs: []string{KBRefCompany}}}, b)
	assert.Equal(t, []string{"a-kb"}, first[0].ExpectedKBIDs)
	assert.Equal(t, first[0].ExpectedKBIDs, second[0].ExpectedKBIDs)
}

// 解析不到的别名保持原样——判定阶段会当成未命中，让写错的题变红，
// 而不是静默通过（评测最怕假绿）。
func TestResolveKBRefsKeepsUnresolvedAlias(t *testing.T) {
	got := ResolveKBRefs([]EvalCase{{
		ExpectedKBIDs: []string{KBRefPersonal, "@不存在的库", "plain-id"},
	}}, nil)
	assert.Equal(t, []string{KBRefPersonal, "@不存在的库", "plain-id"}, got[0].ExpectedKBIDs)
}

// 非别名（真实 UUID）原样透传。
func TestResolveKBRefsPassesThroughRealIDs(t *testing.T) {
	const uuid = "465d738f-e2b3-415a-9d62-da5704a5b4e8"
	got := ResolveKBRefs([]EvalCase{{ExpectedKBIDs: []string{uuid}}}, []KBRef{
		{ID: "other", Hierarchy: "enterprise", Readable: true},
	})
	assert.Equal(t, []string{uuid}, got[0].ExpectedKBIDs)
}
