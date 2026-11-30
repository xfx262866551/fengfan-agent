package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 任务176b/A87⑤：图谱子图召回接入别名扩展链路。
//
// 本组测试覆盖交付单 §4 的 ①②④⑤：
//   - 未接线 / 未开库级图谱 / 图库未配置 → 一律优雅降级，主检索不受影响；
//   - 图谱返回的分块必须过三连校验（图谱服务自己的权限校验不作数）；
//   - 图谱召回走带 depth 的 ctx，不会触发二次别名扩展。

// graphRecallSpy 记录调用次数并按需返回结果或错误。
type graphRecallSpy struct {
	calls  int
	err    error
	chunks []types.GraphSearchSourceChunk
	// queries 记录收到的标准名，便于断言「按 canonical 逐个查」。
	queries []string
}

func (g *graphRecallSpy) Search(
	_ context.Context, _ *types.KnowledgeBase, req types.GraphSearchRequest,
) (*types.GraphSearchResult, error) {
	g.calls++
	g.queries = append(g.queries, req.Query)
	if g.err != nil {
		return nil, g.err
	}
	return &types.GraphSearchResult{SourceChunks: g.chunks}, nil
}

// graphKBLookupStub 提供 recallGraphSubgraph 用到的 GetKnowledgeBaseByIDs。
type graphKBLookupStub struct {
	interfaces.KnowledgeBaseRepository
	kbs map[string]*types.KnowledgeBase
}

func (s *graphKBLookupStub) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb, ok := s.kbs[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}

// A87⑤②：未配置图库（Search 返回 ServiceUnavailable）时优雅降级，不 panic 不阻断。
func TestGraphRecallDegradesWhenGraphUnavailable(t *testing.T) {
	spy := &graphRecallSpy{err: errors.New("Knowledge graph backend is not configured")}
	svc := &knowledgeBaseService{
		graphSubgraph: spy,
		repo: &graphKBLookupStub{kbs: map[string]*types.KnowledgeBase{
			"kb-1": graphEnabledKB("kb-1"),
		}},
	}
	got := svc.recallGraphSubgraph(context.Background(), []string{"研发制度"}, []string{"kb-1"})
	assert.Empty(t, got, "unavailable graph must degrade to zero chunks")
	assert.Equal(t, 1, spy.calls, "it must still attempt the call so the log shows why")
}

// A87⑤①：未接线（nil）时零调用。
func TestGraphRecallNoopWithoutRecaller(t *testing.T) {
	svc := &knowledgeBaseService{}
	assert.Empty(t, svc.recallGraphSubgraph(context.Background(), []string{"x"}, []string{"kb-1"}))
}

// 库未开启图谱抽取：跳过（不算错误，也不应调用图库）。
func TestGraphRecallSkipsKBWithoutGraphEnabled(t *testing.T) {
	spy := &graphRecallSpy{}
	svc := &knowledgeBaseService{
		graphSubgraph: spy,
		repo: &graphKBLookupStub{kbs: map[string]*types.KnowledgeBase{
			"kb-1": {ID: "kb-1", TenantID: 11, Name: "未开图谱"},
		}},
	}
	got := svc.recallGraphSubgraph(context.Background(), []string{"研发制度"}, []string{"kb-1"})
	assert.Empty(t, got)
	assert.Equal(t, 0, spy.calls, "graph disabled on the KB must not reach the graph backend")
}

// 正常命中：图谱返回的分块被转成 IndexWithScore，且带图谱专属降权。
func TestGraphRecallConvertsSourceChunks(t *testing.T) {
	spy := &graphRecallSpy{chunks: []types.GraphSearchSourceChunk{
		{ID: "c-graph-1", KnowledgeID: "k-1", Content: "图谱关联内容"},
		{ID: "c-graph-1", KnowledgeID: "k-1"}, // 同分块重复：必须去重
	}}
	svc := &knowledgeBaseService{
		graphSubgraph: spy,
		repo: &graphKBLookupStub{kbs: map[string]*types.KnowledgeBase{
			"kb-1": graphEnabledKB("kb-1"),
		}},
	}
	got := svc.recallGraphSubgraph(context.Background(), []string{"研发制度"}, []string{"kb-1"})
	require.Len(t, got, 1, "duplicate source chunks must be deduplicated")
	assert.Equal(t, "c-graph-1", got[0].ChunkID)
	assert.Equal(t, "kb-1", got[0].KnowledgeBaseID)
	assert.InDelta(t, graphSubgraphExpansionWeight, got[0].Score, 1e-9)
}

// A87⑤④：图谱分块必须过三连校验——不在库内 / 查不到 chunk 行的分块全部丢弃。
func TestGraphRecallChunksStillPassTripleCheck(t *testing.T) {
	spy := &graphRecallSpy{chunks: []types.GraphSearchSourceChunk{
		{ID: "c-ghost", KnowledgeID: "k-ghost", Content: "图谱编造的分块"},
	}}
	svc := &knowledgeBaseService{
		graphSubgraph: spy,
		repo: &graphKBLookupStub{kbs: map[string]*types.KnowledgeBase{
			"kb-1": graphEnabledKB("kb-1"),
		}},
		// chunkRepo 为 nil：三连校验查不到行 → fail-closed 丢弃。
	}
	got := svc.recallGraphSubgraph(context.Background(), []string{"研发制度"}, []string{"kb-1"})
	require.Len(t, got, 1, "recall itself returns the chunk")

	// 再走扩展链路的三连校验：该 chunk 在 chunks 表里不存在，必须被丢弃。
	approved, err := svc.filterExpansionChunks(context.Background(), []string{"kb-1"}, got)
	require.NoError(t, err)
	assert.Empty(t, approved,
		"graph chunks must not bypass the (tenant_id, kb_id, knowledge_id) check")
}

// A87⑤⑤：图谱召回使用带 depth 的 ctx，不会触发二次别名扩展。
func TestGraphRecallUsesDepthLimitedContext(t *testing.T) {
	// 已经处于扩展内部（depth == max）时，再进 applyEntityAliasExpansion 直接返回。
	depthCtx := withAliasExpansionDepth(context.Background(), maxAliasExpansionDepth)
	spy := &aliasExpansionSpy{result: []types.EntityAliasExpansion{
		{MatchedAlias: "研发制度", CanonicalName: "研发部制度", AliasID: "a1"},
	}}
	svc := &knowledgeBaseService{
		entityAliasExpander:      spy,
		graphHybridRetrievalGate: func(context.Context) bool { return true },
	}
	existing := []*types.IndexWithScore{{ChunkID: "c0", Score: 1}}
	merged, extra := svc.applyEntityAliasExpansion(
		depthCtx, "研发制度", []string{"kb-1"}, types.SearchParams{}, existing)
	assert.Equal(t, 0, spy.calls, "nested expansion must be suppressed")
	assert.Equal(t, existing, merged)
	assert.Empty(t, extra)
}

// graphEnabledKB 构造一个「已开启图谱抽取」的库（IsGraphEnabled 需要两个开关同时为真）。
func graphEnabledKB(id string) *types.KnowledgeBase {
	return &types.KnowledgeBase{
		ID: id, TenantID: 11, Name: "图谱库",
		IndexingStrategy: types.IndexingStrategy{GraphEnabled: true},
		ExtractConfig:    &types.ExtractConfig{Enabled: true},
	}
}
