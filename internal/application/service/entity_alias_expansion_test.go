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

// 任务176/A87：别名扩展接入检索链路的守门行为。
//
// 本组测试不碰向量库，只验证 applyEntityAliasExpansion 自身的三个边界——
// 开关关闭、扩容器未装配、命中别名后补充召回——以及三连校验对脏数据的拦截。

// aliasExpansionSpy 记录被调用的次数与入参，用于断言「开关关闭时一次都不调」。
type aliasExpansionSpy struct {
	calls   int
	targets types.SearchTargets
	query   string
	result  []types.EntityAliasExpansion
	err     error
}

func (s *aliasExpansionSpy) LoadExpansions(
	_ context.Context, targets types.SearchTargets, query string,
) ([]types.EntityAliasExpansion, error) {
	s.calls++
	s.targets = targets
	s.query = query
	return s.result, s.err
}

// 开关关闭时绝不加载词表：检索行为与任务 175 基线逐字节一致（安全回滚点）。
func TestEntityAliasExpansionOffByDefault(t *testing.T) {
	spy := &aliasExpansionSpy{result: []types.EntityAliasExpansion{
		{MatchedAlias: "研发制度", CanonicalName: "研发部制度", AliasID: "a1"},
	}}
	svc := &knowledgeBaseService{entityAliasExpander: spy}
	// 未装配开关 = nil = 关闭。
	existing := []*types.IndexWithScore{{ChunkID: "c1", Score: 0.9}}

	merged, extra := svc.applyEntityAliasExpansion(
		context.Background(), "研发制度是什么", []string{"kb-dept11"}, types.SearchParams{MatchCount: 5}, existing)

	assert.Equal(t, 0, spy.calls, "switch off must not touch the alias table at all")
	assert.Equal(t, existing, merged, "switch off must return the input unchanged")
	assert.Empty(t, extra)

	// 显式 false 的开关同样是关闭。
	svc.graphHybridRetrievalGate = func(context.Context) bool { return false }
	_, _ = svc.applyEntityAliasExpansion(
		context.Background(), "研发制度是什么", []string{"kb-dept11"}, types.SearchParams{}, existing)
	assert.Equal(t, 0, spy.calls)
}

// 扩容器未装配时（旧装配 / 测试）同样零调用、零改动。
func TestEntityAliasExpansionWithoutExpanderIsNoop(t *testing.T) {
	svc := &knowledgeBaseService{}
	svc.graphHybridRetrievalGate = func(context.Context) bool { return true }
	existing := []*types.IndexWithScore{{ChunkID: "c1", Score: 0.9}}
	merged, extra := svc.applyEntityAliasExpansion(
		context.Background(), "研发制度", []string{"kb-dept11"}, types.SearchParams{}, existing)
	assert.Equal(t, existing, merged)
	assert.Empty(t, extra)
}

// 开关打开且命中别名、但补充召回一条都没回来时，结果仍是原样。
func TestEntityAliasExpansionNoHitsKeepsOriginal(t *testing.T) {
	spy := &aliasExpansionSpy{result: []types.EntityAliasExpansion{
		{MatchedAlias: "研发制度", CanonicalName: "研发部制度", AliasID: "a1"},
	}}
	svc := &knowledgeBaseService{
		entityAliasExpander:      spy,
		graphHybridRetrievalGate: func(context.Context) bool { return true },
	}
	existing := []*types.IndexWithScore{{ChunkID: "c1", Score: 0.9}}
	// 标准名已在查询原文里 → 不做补充召回（避免重复检索同样内容）。
	merged, extra := svc.applyEntityAliasExpansion(
		context.Background(), "研发部制度是什么", []string{"kb-dept11"}, types.SearchParams{MatchCount: 3}, existing)
	assert.Equal(t, 1, spy.calls, "switch on must query the alias table")
	assert.Empty(t, extra, "canonical already present in the query must not be re-recalled")
	assert.Equal(t, existing, merged)
}

// 词表读取失败不阻断主检索（别名只是锦上添花）。
func TestEntityAliasExpansionLookupErrorIsNonFatal(t *testing.T) {
	spy := &aliasExpansionSpy{err: errors.New("alias table down")}
	svc := &knowledgeBaseService{
		entityAliasExpander:      spy,
		graphHybridRetrievalGate: func(context.Context) bool { return true },
	}
	existing := []*types.IndexWithScore{{ChunkID: "c1", Score: 0.9}}
	merged, extra := svc.applyEntityAliasExpansion(
		context.Background(), "研发制度", []string{"kb-dept11"}, types.SearchParams{}, existing)
	assert.Equal(t, existing, merged)
	assert.Empty(t, extra)
}

// 递归防护：已经处于扩展补充召回里时，绝不再套一层（杜绝 A→B→A）。
func TestEntityAliasExpansionDoesNotRecurse(t *testing.T) {
	spy := &aliasExpansionSpy{result: []types.EntityAliasExpansion{
		{MatchedAlias: "研发制度", CanonicalName: "研发部制度", AliasID: "a1"},
	}}
	svc := &knowledgeBaseService{
		entityAliasExpander:      spy,
		graphHybridRetrievalGate: func(context.Context) bool { return true },
	}
	existing := []*types.IndexWithScore{{ChunkID: "c1", Score: 0.9}}
	deepCtx := withAliasExpansionDepth(context.Background(), maxAliasExpansionDepth)

	merged, extra := svc.applyEntityAliasExpansion(
		deepCtx, "研发制度", []string{"kb-dept11"}, types.SearchParams{}, existing)

	assert.Equal(t, 0, spy.calls, "nested expansion must be suppressed")
	assert.Equal(t, existing, merged)
	assert.Empty(t, extra)
}

// 三连校验：跨库/串租户的脏分块必须被丢弃。
//
// 用最小 stub 直接驱动 knowledgeBaseService.filterExpansionChunks，不依赖向量库。
// 关键断言是 fail-closed：chunkRepo 未装配（或查不到行）时一条都不放行。
func TestEntityAliasExpansionTripleCheckDropsDirtyChunks(t *testing.T) {
	_, _, kbStub, _ := newEntityAliasHarness(t)
	svc := &knowledgeBaseService{
		repo:      &aliasKBLookupStub{inner: kbStub},
		chunkRepo: nil, // 显式不装配：模拟查不到行
	}

	cleaned, err := svc.filterExpansionChunks(context.Background(), []string{"kb-dept11"}, []*types.IndexWithScore{
		{ChunkID: "c-ok", KnowledgeBaseID: "kb-dept11", KnowledgeID: "k1", Score: 0.5},
		{ChunkID: "c-foreign-kb", KnowledgeBaseID: "kb-dept12", KnowledgeID: "k2", Score: 0.6},
		{ChunkID: "c-no-knowledge", KnowledgeBaseID: "kb-dept11", Score: 0.7},
	})
	require.NoError(t, err)
	assert.Empty(t, cleaned,
		"without a verified chunk row, every candidate must be dropped (fail-closed)")
}

// aliasKBLookupStub 只满足 filterExpansionChunks 用到的 GetKnowledgeBaseByIDs。
type aliasKBLookupStub struct {
	interfaces.KnowledgeBaseRepository
	inner *aliasKBStub
}

func (s *aliasKBLookupStub) GetKnowledgeBaseByIDs(
	_ context.Context, ids []string,
) ([]*types.KnowledgeBase, error) {
	out := make([]*types.KnowledgeBase, 0, len(ids))
	for _, id := range ids {
		if kb, ok := s.inner.kbs[id]; ok {
			out = append(out, kb)
		}
	}
	return out, nil
}
