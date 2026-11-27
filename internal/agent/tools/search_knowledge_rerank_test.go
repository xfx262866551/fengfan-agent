package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/models/rerank"
	"github.com/Tencent/WeKnora/internal/reranking"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// stubReranker returns canned scores (or an error) without any network call.
type stubReranker struct {
	scores    []float64
	err       error
	calls     int
	documents []string
}

func (s *stubReranker) Rerank(
	_ context.Context, _ string, documents []string,
) ([]rerank.RankResult, error) {
	s.calls++
	s.documents = documents
	if s.err != nil {
		return nil, s.err
	}
	out := make([]rerank.RankResult, 0, len(documents))
	for i := range documents {
		score := 0.0
		if i < len(s.scores) {
			score = s.scores[i]
		}
		out = append(out, rerank.RankResult{Index: i, RelevanceScore: score})
	}
	return out, nil
}

func (s *stubReranker) GetModelName() string { return "stub-rerank" }
func (s *stubReranker) GetModelID() string   { return "stub-rerank-id" }

func newRerankTestTool(model rerank.Reranker) *SearchKnowledgeTool {
	return &SearchKnowledgeTool{
		rerankModel: model,
		config: &config.Config{
			Conversation: &config.ConversationConfig{RerankThreshold: 0.3},
		},
	}
}

func newRerankTestResults() []*searchResultWithMeta {
	return []*searchResultWithMeta{
		{SearchResult: &types.SearchResult{ID: "c1", Content: "alpha", Score: 0.02}},
		{SearchResult: &types.SearchResult{ID: "c2", Content: "beta", Score: 0.01}},
	}
}

// A rerank API failure must degrade to the raw retrieval order rather than
// dropping the recall set or re-scoring it with a chat model.
func TestRerankResults_modelErrorKeepsRawResults(t *testing.T) {
	t.Parallel()
	model := &stubReranker{err: errors.New("upstream 500")}
	tool := newRerankTestTool(model)
	results := newRerankTestResults()

	out, err := tool.rerankResults(context.Background(), "query", results, false)
	if err != nil {
		t.Fatalf("rerankResults returned error: %v", err)
	}
	if len(out) != len(results) {
		t.Fatalf("expected raw results to be preserved, got %d", len(out))
	}
	for i := range out {
		if out[i] != results[i] {
			t.Fatalf("result %d was replaced: %#v", i, out[i])
		}
	}
	if model.calls != 1 {
		t.Fatalf("expected exactly one rerank call, got %d", model.calls)
	}
}

// Scores below DefaultFallbackMinScore mean nothing is relevant; the tool
// must return empty instead of resurrecting the candidates.
func TestRerankResults_allBelowFallbackFloorReturnsEmpty(t *testing.T) {
	t.Parallel()
	tool := newRerankTestTool(&stubReranker{scores: []float64{0.08, 0.04}})

	out, err := tool.rerankResults(context.Background(), "query", newRerankTestResults(), false)
	if err != nil {
		t.Fatalf("rerankResults returned error: %v", err)
	}
	if len(out) != 0 {
		t.Fatalf("expected no results, got %#v", out)
	}
}

func TestRerankResults_keepsCandidatesAboveThreshold(t *testing.T) {
	t.Parallel()
	tool := newRerankTestTool(&stubReranker{scores: []float64{0.9, 0.05}})

	out, err := tool.rerankResults(context.Background(), "query", newRerankTestResults(), false)
	if err != nil {
		t.Fatalf("rerankResults returned error: %v", err)
	}
	if len(out) != 1 || out[0].ID != "c1" {
		t.Fatalf("expected only the strong candidate, got %#v", out)
	}
}

func TestRerankResults_withoutModelIsPassthrough(t *testing.T) {
	t.Parallel()
	tool := newRerankTestTool(nil)
	results := newRerankTestResults()

	out, err := tool.rerankResults(context.Background(), "query", results, false)
	if err != nil {
		t.Fatalf("rerankResults returned error: %v", err)
	}
	if len(out) != len(results) {
		t.Fatalf("expected passthrough, got %d results", len(out))
	}
}

// Execute must surface rerank_rejected through Data and the empty statement
// when the model scores every retrieved candidate below the fallback floor.
func TestExecuteReportsRerankRejection(t *testing.T) {
	t.Parallel()
	model := &stubReranker{scores: []float64{0.08, 0.04}}
	svc := &stubKnowledgeBaseService{
		results: []*types.SearchResult{
			{
				ID: "c1", Content: "comments section", KnowledgeID: "d1", KnowledgeBaseID: "kb-1",
				KnowledgeTitle: "Show HN: Echo", Score: 0.8,
			},
			{
				ID: "c2", Content: "unrelated notes", KnowledgeID: "d2", KnowledgeBaseID: "kb-1",
				KnowledgeTitle: "Other", Score: 0.7,
			},
		},
	}
	tool := NewSearchKnowledgeTool(
		svc, nil, nil,
		types.SearchTargets{{
			Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-1", TenantID: 1,
		}},
		model,
		&config.Config{Conversation: &config.ConversationConfig{RerankThreshold: 0.3}},
	)
	res, err := tool.Execute(context.Background(), json.RawMessage(
		`{"query":"Why does Echo use open-weight models to cut cost?"}`,
	))
	if err != nil || res == nil || !res.Success {
		t.Fatalf("Execute: res=%+v err=%v", res, err)
	}
	if got, _ := res.Data["rerank_rejected"].(int); got != 2 {
		t.Fatalf("rerank_rejected = %v, want 2; data=%+v", res.Data["rerank_rejected"], res.Data)
	}
	if !strings.Contains(res.Output, "found 2 candidate chunks") ||
		!strings.Contains(res.Output, "Repeating the same query") ||
		!strings.Contains(res.Output, "mode=keyword") {
		t.Fatalf("empty statement = %q", res.Output)
	}
	if strings.Contains(res.Output, "switching mode will not help") {
		t.Fatalf("statement must not forbid a keyword retry: %q", res.Output)
	}
}

func TestRerankThreshold_default(t *testing.T) {
	t.Parallel()
	tool := &SearchKnowledgeTool{}
	if got := tool.rerankThreshold(); got != reranking.DefaultThreshold {
		t.Fatalf("default threshold = %v, want %v", got, reranking.DefaultThreshold)
	}
}

type failingSearchKBService struct {
	stubKnowledgeBaseService
	err error
}

func (s *failingSearchKBService) HybridSearch(
	context.Context, string, types.SearchParams,
) ([]*types.SearchResult, error) {
	return nil, s.err
}

// A search that failed is not an empty search: the model must not read a
// vector-store outage as "the knowledge base has no answer".
func TestExecuteReportsSearchFailure(t *testing.T) {
	t.Parallel()
	tool := NewSearchKnowledgeTool(
		&failingSearchKBService{err: errors.New("vector store unavailable")}, nil, nil,
		types.SearchTargets{{Type: types.SearchTargetTypeKnowledgeBase, KnowledgeBaseID: "kb-1", TenantID: 1}},
		nil, &config.Config{Conversation: &config.ConversationConfig{}},
	)
	res, err := tool.Execute(context.Background(), json.RawMessage(`{"query":"refund policy"}`))
	if err != nil || res == nil {
		t.Fatalf("Execute: res=%+v err=%v", res, err)
	}
	if res.Success || !strings.Contains(res.Error, "vector store unavailable") ||
		!strings.Contains(res.Error, "not evidence") {
		t.Fatalf("failure not reported: %+v", res)
	}
}

// In keyword mode the rerank model orders exact-term hits but does not reject
// them: identifiers score low with rerank models.
func TestRerankResults_keywordModeOrdersWithoutFiltering(t *testing.T) {
	t.Parallel()
	tool := newRerankTestTool(&stubReranker{scores: []float64{0.01, 0.05}})

	out, err := tool.rerankResults(context.Background(), "ERR_4012", newRerankTestResults(), true)
	if err != nil {
		t.Fatalf("rerankResults returned error: %v", err)
	}
	if len(out) != 2 || out[0].ID != "c2" {
		t.Fatalf("expected both hits ordered by model score, got %#v", out)
	}
}

func TestEmptySearchStatementDoesNotSendKeywordModeBackToKeyword(t *testing.T) {
	t.Parallel()
	msg := emptySearchStatement("ERR_4012", map[string]interface{}{"mode": SearchModeKeyword}, 1)
	if strings.Contains(msg, "retry with mode=keyword") {
		t.Fatalf("keyword-mode statement suggests keyword mode: %q", msg)
	}
}

type stubParentChunkRepo struct {
	interfaces.ChunkRepository
	chunks       map[string]*types.Chunk
	calledWithT  []uint64
	calledIDOnly bool
}

func (r *stubParentChunkRepo) ListChunksByID(_ context.Context, tenantID uint64, ids []string) ([]*types.Chunk, error) {
	r.calledWithT = append(r.calledWithT, tenantID)
	var out []*types.Chunk
	for _, id := range ids {
		if c, ok := r.chunks[id]; ok {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *stubParentChunkRepo) ListChunksByIDOnly(ctx context.Context, ids []string) ([]*types.Chunk, error) {
	r.calledIDOnly = true
	return r.ListChunksByID(ctx, 0, ids)
}

type stubParentChunkService struct {
	interfaces.ChunkService
	repo interfaces.ChunkRepository
}

func (s *stubParentChunkService) GetRepository() interfaces.ChunkRepository {
	return s.repo
}

func TestSearchKnowledgeTool_FAQPriorityAndRetrievalOverrides(t *testing.T) {
	t.Parallel()

	model := &stubReranker{scores: []float64{0.80, 0.72}}
	tool := NewSearchKnowledgeTool(nil, nil, nil, nil, model, nil).
		WithFAQPriority(true, 1.5).
		WithRetrievalOverrides(25, 0.28, 0.35, 0.40)

	topK, vThresh, kThresh := tool.retrievalParams(5)
	if topK != 25 || vThresh != 0.28 || kThresh != 0.35 || tool.rerankThreshold() != 0.40 {
		t.Fatalf("overrides not applied: topK=%d v=%.2f k=%.2f rr=%.2f",
			topK, vThresh, kThresh, tool.rerankThreshold())
	}

	results := []*searchResultWithMeta{
		{SearchResult: &types.SearchResult{ID: "doc-1", Content: "regular doc", ChunkType: string(types.ChunkTypeText), Score: 0.6}},
		{SearchResult: &types.SearchResult{ID: "faq-1", Content: "faq answer", ChunkType: string(types.ChunkTypeFAQ), Score: 0.6}},
	}
	out, err := tool.rerankResults(context.Background(), "query", results, false)
	if err != nil {
		t.Fatalf("rerankResults: %v", err)
	}
	if len(out) != 2 || out[0].ID != "faq-1" || out[0].Metadata["faq_boosted"] != "true" {
		t.Fatalf("expected FAQ boosted to top-1, got %+v", out)
	}
}

func TestSearchKnowledgeTool_EnrichParentChunkContext(t *testing.T) {
	t.Parallel()

	repo := &stubParentChunkRepo{
		chunks: map[string]*types.Chunk{
			"p1": {
				ID: "p1", TenantID: 1, KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1",
				ChunkType: types.ChunkTypeParentText, Content: "第一章 总则\n完整父块正文，包含完整审批规则与金额上限说明。", IsEnabled: true,
			},
			"p2": {
				ID: "p2", TenantID: 1, KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1",
				ChunkType: types.ChunkTypeParentText, Content: strings.Repeat("超", 2001), IsEnabled: true,
			},
			"p-foreign": {
				ID: "p-foreign", TenantID: 1, KnowledgeBaseID: "kb-other", KnowledgeID: "doc-other",
				ChunkType: types.ChunkTypeParentText, Content: "来自其他知识库的敏感父块正文内容不应替换子块", IsEnabled: true,
			},
			"p-wrongtype": {
				ID: "p-wrongtype", TenantID: 1, KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1",
				ChunkType: types.ChunkTypeImageOCR, Content: "非文本父块类型内容不应替换文本子块正文", IsEnabled: true,
			},
		},
	}
	tool := &SearchKnowledgeTool{
		chunkService:  &stubParentChunkService{repo: repo},
		searchTargets: types.SearchTargets{{KnowledgeBaseID: "kb-root", TenantID: 1}},
	}
	child1 := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "c1", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeText),
			ParentChunkID: "p1", Content: "子块1", Score: 0.90,
		},
	}
	child2Sibling := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "c2", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeText),
			ParentChunkID: "p1", Content: "子块2", Score: 0.70,
		},
	}
	imgCaption := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "img-cap", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeImageCaption),
			ParentChunkID: "p1", Content: "图片描述", Score: 0.68,
		},
	}
	childOversizedParent := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "c3", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeText),
			ParentChunkID: "p2", Content: "子块3原内容", Score: 0.65,
		},
	}
	childForeignParent := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "c4", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeText),
			ParentChunkID: "p-foreign", Content: "子块4原内容", Score: 0.60,
		},
	}
	childWrongTypeParent := &searchResultWithMeta{
		KnowledgeBaseID: "kb-root",
		SearchResult: &types.SearchResult{
			ID: "c5", KnowledgeBaseID: "kb-root", KnowledgeID: "doc-1", ChunkType: string(types.ChunkTypeText),
			ParentChunkID: "p-wrongtype", Content: "子块5原内容", Score: 0.55,
		},
	}

	got := tool.enrichParentChunkContext(context.Background(), []*searchResultWithMeta{
		child1, child2Sibling, imgCaption, childOversizedParent, childForeignParent, childWrongTypeParent,
	})
	if len(got) != 5 {
		t.Fatalf("expected 5 results (only text sibling deduplicated; image_caption kept), got %d", len(got))
	}
	if got[0].ID != "c1" || got[0].Content != repo.chunks["p1"].Content {
		t.Fatalf("expected c1 promoted to parent content, got %+v", got[0].SearchResult)
	}
	if child1.Content != "子块1" {
		t.Fatalf("original child pointer must not be mutated, got %q", child1.Content)
	}
	if got[1].ID != "img-cap" || got[1].Content != "图片描述" {
		t.Fatalf("image_caption sharing p1 must be preserved intact, got %+v", got[1].SearchResult)
	}
	if got[2].ID != "c3" || got[2].Content != "子块3原内容" {
		t.Fatalf("oversized parent (>2000 runes) must not replace child content: %q", got[2].Content)
	}
	if got[3].ID != "c4" || got[3].Content != "子块4原内容" {
		t.Fatalf("cross-KB/doc parent must be rejected, got %q", got[3].Content)
	}
	if got[4].ID != "c5" || got[4].Content != "子块5原内容" {
		t.Fatalf("non-text parent chunk type must be rejected, got %q", got[4].Content)
	}
	if len(repo.calledWithT) != 1 || repo.calledWithT[0] != 1 {
		t.Fatalf("expected parent fetch under owning tenant 1, got %v", repo.calledWithT)
	}

	// Missing SearchTargets falls back to ctx tenant and never calls ListChunksByIDOnly.
	toolNoTarget := &SearchKnowledgeTool{chunkService: &stubParentChunkService{repo: repo}}
	ctxWithTenant := types.WithExecutionTenant(context.Background(), 1)
	ctxOut := toolNoTarget.enrichParentChunkContext(ctxWithTenant, []*searchResultWithMeta{child1})
	if len(ctxOut) != 1 || ctxOut[0].Content != repo.chunks["p1"].Content {
		t.Fatalf("expected ctx tenant fallback to promote p1, got %+v", ctxOut)
	}
	if repo.calledIDOnly {
		t.Fatalf("ListChunksByIDOnly must never be called")
	}
	if noTenantOut := toolNoTarget.enrichParentChunkContext(context.Background(), []*searchResultWithMeta{child1}); noTenantOut[0].Content != "子块1" || repo.calledIDOnly {
		t.Fatalf("zero tenant must fail closed without ListChunksByIDOnly")
	}
}
